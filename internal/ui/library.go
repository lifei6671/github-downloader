package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
	"github.com/mozillazg/go-pinyin"
)

const appCellPitch = appCellHeight + appCellGap

func (v *desktopShell) observeLibrary() {
	list, err := v.app.Library.Categories(v.ctx)
	if err != nil {
		v.report(err)
	} else {
		v.post(func() { v.categories.list.Set(list) })
	}
	var previous []library.Card
	var previousMarket map[*app.CatalogItem]*trackedMarketRelease
	for {
		select {
		case <-v.ctx.Done():
			return
		case <-v.app.Library.Changed:
		}
		paused := v.app.Library.AuthPaused()
		v.post(func() { v.authPaused.Set(paused) })
		prefs := v.app.Preferences()
		policy := prefs.Library
		revision := v.categories.revision.Load()
		cards, err := v.app.Library.Cards(v.ctx, policy)
		if err != nil {
			v.report(err)
			continue
		}
		// Identifying a restored app can replace its local ID in the saved
		// order. Reload only on membership changes, not metadata updates.
		if previous == nil || !slices.EqualFunc(previous, cards, func(a, b library.Card) bool { return a.ID == b.ID }) {
			order, err := v.app.Library.AppOrder(v.ctx)
			if err != nil {
				v.report(err)
			} else {
				v.post(func() {
					if v.categories.revision.Load() == revision {
						v.categories.customOrder.Set(order)
					}
				})
			}
		}
		view := v.marketView.Load()
		removed, historyErr := v.app.RemovedMarketDownloads(v.ctx, view)
		if historyErr != nil {
			v.report(historyErr)
		}
		if err := v.app.ShareMarketSnapshots(v.ctx, view, cards, policy.IncludePrereleases); err != nil {
			v.report(err)
		}
		library.IndexTargets(cards, previous, prefs.Language)
		tracked := prepareTrackedMarketReleases(v.ctx, view, cards, policy.IncludePrereleases, previousMarket)
		previousMarket = tracked
		previous = cards
		recent, err := v.app.Recent(v.ctx)
		if err != nil {
			v.report(err)
			continue
		}
		v.post(func() {
			current := v.app.Preferences()
			if policy.IncludePrereleases != current.Library.IncludePrereleases || prefs.Language != current.Language {
				return
			}
			if v.categories.revision.Load() != revision || view != v.marketView.Load() {
				v.app.Library.Notify()
				return
			}
			v.cardView = view
			v.market.tracked = tracked
			if historyErr == nil {
				v.market.removedDownloads.Set(removed)
			}
			v.cards.Set(cards)
			v.recent.Set(recent)
			if id := v.inspecting.Peek().id; id != unsetID {
				for _, c := range cards {
					if c.ID == id {
						return
					}
				}
				v.inspecting.Set(appInspection{})
			}
		})
		select {
		case <-v.ctx.Done():
			return
		case <-time.After(delayMillis250 * time.Millisecond):
		}
	}
}

const (
	libraryQuotaEvent = "library-quota"
	libraryAuthEvent  = "library-auth"
	keyQuotaExhausted = "quota_exhausted"
	keyQuotaRetry     = "quota_retry"
	keyQuotaLogin     = "quota_login"
	keyQuotaSettings  = "quota_settings"
)

func (v *desktopShell) libraryQuota(start auth.Snapshot, message string) {
	now := v.app.Account.Snapshot()
	if now.Active != start.Active || now.Generation != start.Generation || now.ID != start.ID {
		return
	}
	v.acknowledgeProjectQuota(false)
	toast := ui.Toast{ID: libraryQuotaEvent, Type: fieldError, Title: message, Timeout: errorToastTimeout}
	if !now.Active {
		toast.Timeout = accountToastTimeout
		toast.Title += lineBreak + v.tr(keyQuotaLogin)()
		toast.Action = v.tr(keyQuotaSettings)()
		toast.OnAction = func() { v.openSettings(accountTab) }
	}
	v.window.AddToast(toast)
}

func (v *desktopShell) batch(id int64, afterAdd *github.ReleaseCheck) {
	v.runBatch(library.CheckRequest{ID: id, Manual: true, AfterAdd: afterAdd})
}

func (v *desktopShell) runBatch(request library.CheckRequest) {
	if v.running.Peek() || v.app == nil {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	v.stopBatch = cancel
	v.progress.Set(library.Progress{})
	v.running.Set(true)
	start := v.app.Account.Snapshot()
	v.work(func() {
		defer cancel()
		var final library.Progress
		err := v.app.Library.CheckWithSubscriptions(ctx, v.app.Preferences().Library, request, func(p library.Progress) {
			final = p
			v.post(func() { v.progress.Set(p) })
		}, func(ctx context.Context) error {
			return v.app.CheckSubscriptions(ctx, request.ID, request.Manual, v.subscriptions, time.Now().UTC())
		})
		v.post(func() {
			v.running.Set(false)
			v.progress.Set(library.Progress{})
			if err == nil && final.Issue != nil {
				message := checkMessage(v.language.Get(), final)
				if final.Issue.Reason == keyCheckLimited {
					v.libraryQuota(start, message)
					return
				}
				v.toastError(libraryCheckEvent, message)
			}
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			v.report(err)
		}
	})
}

func (v *desktopShell) removeApp(id int64) {
	if v.app == nil {
		return
	}
	v.work(func() {
		if err := v.app.Library.Change(v.ctx, id, keyRemoveApp); err != nil {
			v.report(err)
			return
		}
		v.post(func() {
			v.pinVersion++
			v.window.CloseToast(keyUndoPin)
			if v.inspecting.Peek().id == id {
				v.inspecting.Set(appInspection{})
				if v.page.Peek() == pageLibrary && v.categories.grid.Valid() {
					v.categories.grid.Focus(ui.FocusOptions{PreventScroll: true})
				}
			}
		})
	})
}

func (v *desktopShell) showFile(path string) {
	v.work(func() {
		if _, err := os.Stat(path); err != nil {
			// A queued file may not exist yet, or the user may have moved it.
			if errors.Is(err, os.ErrNotExist) {
				dir := filepath.Dir(path)
				if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
					if err := openLocalPath(dir); err != nil {
						v.report(err)
					}
					return
				}
			}
			v.report(err)
			return
		}
		mygo.Shell.ShowItemInFolder(path)
	})
}

// A bitmap is retained only while a grid cell or inspection header uses it.
type artLease struct {
	image  *ui.Signal[*ui.Bitmap]
	users  int
	cancel context.CancelFunc
	manual bool
	source artSource
}

func (v *desktopShell) putArt(ctx context.Context, id int64, data []byte, source *artLease) {
	var pic *ui.Bitmap
	if len(data) > emptyCount {
		var err error
		pic, err = ui.DecodeBitmap(data)
		if err != nil {
			return
		}
	}
	v.setArt(ctx, id, pic, source)
}

func (v *desktopShell) setArt(ctx context.Context, id int64, pic *ui.Bitmap, source *artLease) {
	v.post(func() {
		active := v.artUsers[id]
		if ctx.Err() != nil || active == nil || source != nil && (active != source || source.manual) {
			return
		}
		if source == nil {
			active.manual = true
		}
		active.image.Set(pic)
	})
}

func (v *desktopShell) appIconMenu(c library.Card) {
	art := iconControl(v.tr(keyManageIcon), nil).Style(titleButtonStyle, s.Width(dip56), s.Height(dip56), s.Padding(dip0), s.Radius(dip14), detailFlat)
	art.Children(func() {
		detailArtwork(c.Name(), v.watchArt(c, func() bool { return v.inspecting.Get().id == c.ID }))
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Right(-dip2), s.Bottom(-dip2),
			s.Width(dip18), s.Height(dip18), s.Radius(dip9), s.Background(detailBackdrop), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.Must(iconMore)).Style(s.Width(dip14), s.Height(dip14))
		})
	})
	styledMenu(art.MenuBase(ui.NewSignal(false)), []s.Attr{detailPopup}, func(m *ui.MenuParts) {
		menuAction(m, v.tr(keyChangeIcon)(), iconFolder).OnClick(func() { v.chooseArt(c, false) })
		menuAction(m, v.tr(keyAutoIcon)(), iconRestart).OnClick(func() { v.chooseArt(c, true) })
	}, ui.Placement{Side: ui.SideBottom, Offset: dip5})
}

func (v *desktopShell) chooseArt(c library.Card, reset bool) {
	if v.app == nil {
		return
	}
	title := v.tr(keyChangeIcon)()
	art := v.catalogArt(c.RepositoryID)
	v.work(func() {
		var data []byte
		if !reset {
			files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: *v.win, Title: title, Filters: []mygo.FileFilter{{Name: textPNGJPEG, Extensions: []string{pngFormat, jpgFormat, jpegFormat}}}})
			if err != nil {
				v.report(err)
				return
			}
			if len(files) == emptyCount {
				return
			}
			f, err := os.Open(files[firstIndex])
			if err != nil {
				v.report(err)
				return
			}
			data, err = io.ReadAll(io.LimitReader(f, library.MaxIconBytes+overflowByte))
			err = errors.Join(err, f.Close())
			if err != nil {
				v.report(err)
				return
			}
		}
		if reset {
			if err := v.app.Library.Icons.ClearLocal(v.ctx, c.ID, c.Repo); err != nil {
				v.report(err)
				return
			}
			pic, err := v.loadArt(v.ctx, c.ID, c.Repo, art)
			if err != nil {
				v.report(err)
				return
			}
			v.setArt(v.ctx, c.ID, pic, nil)
			return
		}
		image, err := v.app.Library.Icons.SetLocal(v.ctx, c.ID, c.Repo, data)
		if err != nil {
			v.report(err)
			return
		}
		v.putArt(v.ctx, c.ID, image, nil)
	})
}

// The native renderer resolves local fragments only. Reject active content
// and external references before parsing, and cache only the resulting pixels.
func renderProjectSVG(data []byte) (image.Image, error) {
	if err := library.ValidateIconSVG(data); err != nil {
		return nil, err
	}
	doc, err := ui.ParseSVG(data)
	if err != nil {
		return nil, library.ErrInvalidIcon
	}
	for _, feature := range doc.Unsupported() {
		if feature != filterElement {
			return nil, library.ErrInvalidIcon
		}
	}
	w, h := doc.Size()
	side := max(w, h)
	if !(side > dip0 && side <= maxSVGSize && min(w, h) >= minIconAspect*side) {
		return nil, library.ErrInvalidIcon
	}
	img := doc.Image(int(iconRasterSize*w/side), int(iconRasterSize*h/side), nil)
	for i := pixelAlphaIndex; i < len(img.Pix); i += pixelStride {
		if img.Pix[i] != transparentAlpha {
			return img, nil
		}
	}
	return nil, library.ErrInvalidIcon
}

type artSource struct {
	icon    catalog.ProjectIcon
	waiting bool
}

func (v *desktopShell) catalogArt(repositoryID int64) artSource {
	if v.market != nil && repositoryID != unsetID {
		if view := v.market.view.Get(); view != nil {
			if v.market.artwork != nil {
				if ready := v.market.artwork.Get(); ready != nil {
					return artSource{icon: ready.Icons[repositoryID]}
				}
			}
			return artSource{icon: view.Icons[repositoryID]}
		}
		// The library can mount before the local catalog has finished loading.
		return artSource{waiting: v.prefs.Get().Recommendations && v.market.busy.Get()}
	}
	return artSource{}
}

// Resolve the same artwork for cards, details and a reset to automatic mode.
func (v *desktopShell) loadArt(ctx context.Context, id int64, repo string, source artSource) (*ui.Bitmap, error) {
	art := source.icon
	icons := v.app.Library.Icons
	var data []byte
	var err error
	if id != unsetID {
		if source.waiting || art.Data != emptyString {
			data, err = icons.LoadProject(ctx, id, repo)
		} else {
			data, err = icons.Load(ctx, id, repo)
		}
	}
	if len(data) == emptyCount && art.Data != emptyString && ctx.Err() == nil {
		data, err = art.Bytes()
		if err == nil && art.SVG {
			img, err := renderProjectSVG(data)
			if err != nil {
				return nil, err
			}
			return ui.NewBitmap(img), nil
		}
	}
	if err != nil || len(data) == emptyCount {
		return nil, err
	}
	return ui.DecodeBitmap(data)
}

// Only mounted cells request art. Hidden pages and recycled cells stop
// their own requests without disturbing the shared metadata refresh.
func (v *desktopShell) watchArt(c library.Card, visible func() bool) func() *ui.Bitmap {
	current := ui.NewSignal[*artLease](nil)
	if v.app == nil {
		return func() *ui.Bitmap { return nil }
	}
	key := c.ID
	if key == unsetID {
		key = -c.RepositoryID
	}
	type artwork struct {
		show bool
		artSource
	}
	ui.Watch(func() artwork {
		a := artwork{show: visible()}
		if a.show {
			a.artSource = v.catalogArt(c.RepositoryID)
		}
		return a
	}, func(a, _ artwork) {
		if !a.show {
			return
		}
		page := v.page.Peek()
		cacheOnly := page == pageMarket || page == pageRelease
		entryID, repo := c.ID, c.Repo
		if cacheOnly && entryID == unsetID && v.market != nil && v.prefs.Peek().Recommendations {
			r := v.market.repository(c.RepositoryID)
			entryID, repo = r.EntryID, r.Repo
		}
		if page == pageRelease && entryID == unsetID && a.icon.Data == emptyString {
			// Online-only results have no local artwork to load.
			return
		}
		lease := v.artUsers[key]
		if lease == nil {
			// Collecting changes the lease key before the local icon is loaded.
			var initial *ui.Bitmap
			if cacheOnly && c.ID != unsetID {
				if previous := v.artUsers[-c.RepositoryID]; previous != nil {
					initial = previous.image.Peek()
				}
			}
			lease = &artLease{image: ui.NewSignal(initial)}
			v.artUsers[key] = lease
		}
		current.Set(lease)
		lease.users++
		ui.OnCleanup(func() {
			current.Set(nil)
			lease.users--
			if lease.users != emptyCount {
				return
			}
			lease.cancel()
			delete(v.artUsers, key)
			lease.image.Set(nil)
		})
		if lease.users > singleItem {
			// A card and its open detail share one request. Restart it once
			// when the catalog arrives, even if both remain mounted.
			if lease.source == a.artSource {
				return
			}
			lease.cancel()
			lease.manual = false
		}
		lease.source = a.artSource
		ctx, cancel := context.WithCancel(v.ctx)
		lease.cancel = cancel
		v.background(func() {
			icons := v.app.Library.Icons
			pic, err := v.loadArt(ctx, entryID, repo, a.artSource)
			if err != nil && ctx.Err() == nil {
				v.app.RecordEvent(eventLoadIcon, err)
			} else if pic != nil && ctx.Err() == nil {
				v.setArt(ctx, key, pic, lease)
			}
			if a.waiting || cacheOnly || a.icon.Data != emptyString || c.Problem == keyIdentityChanged || ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(delayMillis400 * time.Millisecond):
			}
			data, err := icons.RefreshVisible(ctx, c, renderProjectSVG)
			if err != nil && ctx.Err() == nil {
				v.app.RecordEvent(eventRefreshIcon, err)
			} else if len(data) > emptyCount && ctx.Err() == nil {
				// A manual selection may have been made during discovery.
				if data, err = icons.Load(ctx, c.ID, c.Repo); err == nil {
					v.putArt(ctx, key, data, lease)
				} else if ctx.Err() == nil {
					v.app.RecordEvent(eventLoadIcon, err)
				}
			}
		})
	})
	return func() *ui.Bitmap {
		if l := current.Get(); l != nil {
			return l.image.Get()
		}
		return nil
	}
}

func (v *desktopShell) cardArt(c library.Card, preview *movingCard) {
	var bitmap func() *ui.Bitmap
	if preview != nil {
		bitmap = func() *ui.Bitmap { return preview.icon }
	} else {
		bitmap = v.watchArt(c, func() bool { return v.page.Get() == pageLibrary })
	}
	gridCardArt(c.Name(), bitmap, v.compactLibrary())
}

// Reserve 6 DIP per side inside each grid cell.
const (
	appCellWidth  = 290
	appCellHeight = 274 + 12
	appCellGap    = 16 - 12
)

const libraryFormHeight = dip36

// MyGo moves focus before OnPressOutside runs. Closing a toast should
// leave the form open so the user can correct the input.
func (v *desktopShell) outsideLibraryForm(dismiss func()) func() {
	return func() {
		if !v.toastBox.FocusWithin() {
			dismiss()
		}
	}
}

// Keep the normal action slots when the address, picker and buttons all fit.
func (v *desktopShell) compactAddForm() bool {
	if v.language.Get() == languageEnglish {
		return v.layout.Get().width < dip1120
	}
	return v.layout.Get().width < dip1000
}

func (v *desktopShell) organizeButtonWidth() float32 {
	if v.language.Get() == languageEnglish {
		return dip178
	}
	return dip116
}

func (v *desktopShell) addButtonStyle() s.Attr {
	return s.Of(s.Direction(s.Horizontal), s.Gap(dip6), s.Height(dip36), s.Radius(dip10), s.Shrink(dip0), s.Dynamic(func() s.Attr {
		if v.language.Get() == languageEnglish {
			return s.Width(dip142)
		}
		return s.Width(dip116)
	}))
}

func (v *desktopShell) addAppForm(open *ui.Signal[bool], restoreFocus func(), added func(int64, int64)) {
	categoryDraft := ui.NewSignal[*categoryEdit](nil)
	input := ui.NewSignal(emptyString)
	category := ui.NewSignal(int64(uncategorizedID))
	var start, end int
	reset := func() {
		start, end = firstIndex, firstIndex
		input.Set(emptyString)
		categoryDraft.Set(nil)
		category.Set(uncategorizedID)
	}
	// In compact windows the returning actions need part of the form's space.
	// Clip the departing fields at that boundary without clipping active menus.
	form := ui.Row().Style(flexible, s.Height(libraryFormHeight), s.Gap(dip8), s.Align(s.Center),
		s.When(func() bool { return !open.Get() && !v.account.choosing(pageLibrary) && v.compactAddForm() }, s.Overflow(s.Clip)))
	form.Children(func() {
		v.starSourceForm(pageLibrary)
		ui.Show(open.Get, func() {
			if input.Peek() == emptyString && categoryDraft.Peek() == nil {
				category.Set(max(int64(uncategorizedID), v.categories.active.Peek()))
			} else if id := category.Peek(); id > unsetID && !slices.ContainsFunc(v.categories.list.Peek(), func(c store.Category) bool { return c.ID == id }) {
				category.Set(uncategorizedID)
			}
			busy := ui.NewSignal(false)
			ctx, cancel := context.WithCancel(v.ctx)
			ui.OnCleanup(cancel)
			clearNotice := func() { v.window.CloseToast(keyAddRepo) }
			ui.OnCleanup(clearNotice)
			dismiss := func() {
				if !busy.Peek() && !v.categories.busy.Peek() {
					open.Set(false)
				}
			}
			ui.Shortcut(noModifiers, ui.KeyEscape, func() {
				if categoryDraft.Peek() != nil {
					if !v.categories.busy.Peek() {
						categoryDraft.Set(nil)
					}
					return
				}
				dismiss()
				if !open.Peek() {
					restoreFocus()
				}
			})
			submit := func() {
				if busy.Peek() || categoryDraft.Peek() != nil {
					return
				}
				q, err := github.Parse(input.Peek())
				if err != nil || q.AssetURL != emptyString {
					v.toastError(keyAddRepo, v.tr(keyInvalidRepo)())
					return
				}
				busy.Set(true)
				clearNotice()
				v.window.CloseToast(libraryQuotaEvent)
				account := v.app.Account.Snapshot()
				categoryID := category.Peek()
				v.work(func() {
					check := github.NewReleaseCheck()
					id, err := v.app.Library.Add(check.Context(ctx), q, categoryID)
					cached := err == nil && v.app.Library.FreshAddedRelease(ctx, id, v.app.Preferences().Library)
					v.post(func() {
						if ctx.Err() != nil {
							return
						}
						busy.Set(false)
						if errors.Is(err, library.ErrAlreadyAdded) {
							v.window.AddToast(ui.Toast{ID: keyAddRepo, Title: v.tr(keyAppExists)(), Timeout: noticeToastTimeout})
						} else if quotaLimited(err) {
							text := v.tr(keyQuotaExhausted)()
							if retry := network.RetryAt(err); !retry.IsZero() {
								text = fmt.Sprintf(v.tr(keyQuotaRetry)(), retry.Local().Format(clockSecondsLayout))
							}
							v.libraryQuota(account, text)
						} else if err != nil {
							v.toastError(keyAddRepo, errorText(v.language.Peek(), err, false))
						} else {
							reset()
							open.Set(false)
							added(id, categoryID)
							if !cached {
								v.batch(id, check)
							}
						}
					})
				})
			}
			form.OnPressOutside(v.outsideLibraryForm(dismiss))
			ui.Row().Style(flexible, s.Height(dip36), s.Gap(dip8), s.Align(s.Center), s.Dynamic(func() s.Attr {
				if v.window.Preferences().ReduceMotion {
					return s.Of()
				}
				return addFormMotion
			})).Children(func() {
				field := ui.TextInput(input).Placeholder(v.tr(keyRepoInput)).OnTextKey(formKeys(submit, nil)).OnChange(clearNotice)
				if input.Peek() != emptyString {
					field.SetTextSelection(start, end)
				}
				ui.OnCleanup(func() {
					if input.Peek() != emptyString {
						start, end = field.TextSelection()
					}
				})
				field.Label(v.tr(keyRepoInput)).Style(flexible, s.Height(dip36), bodyStyle).Disabled(busy.Get).AutoFocus()
				ui.Text(v.tr(keyAppCategory)).Style(labelStyle, s.Shrink(dip0))
				ui.Box().Style(s.Height(dip36), s.Shrink(dip0)).Children(func() {
					v.categories.picker(category.Get, category.Set, dip190, busy.Get, categoryDraft)
				})
			})
			v.progressButton(iconCheckboxCircle, v.tr(keyAddRepo), busy.Get, nil).Style(primaryStyle, v.addButtonStyle()).Disabled(func() bool {
				return busy.Get() || categoryDraft.Get() != nil || strings.TrimSpace(input.Get()) == emptyString
			}).OnClick(submit)
			ui.Button(v.tr(keyCancel)).Style(controlStyle, s.Height(dip36), s.Radius(dip10), s.Shrink(dip0), s.Dynamic(func() s.Attr {
				if v.compactAddForm() {
					return s.Of()
				}
				return s.Width(v.organizeButtonWidth())
			})).Disabled(v.categories.busy).OnClick(func() {
				cancel()
				reset()
				open.Set(false)
				restoreFocus()
			})
		})
	})
}

// Preserve the bilingual aliases and known readings of built-in categories.
func categoryTerms(name string) string {
	for _, alias := range [...]struct{ key, terms string }{
		{keyCategoryDevelopment, developmentSearch}, {keyCategoryNetwork, networkSearch},
		{keyCategoryProductivity, productivitySearch}, {keyCategorySystem, systemSearch},
		{keyCategoryMedia, mediaSearch}, {keyCategoryDesign, designSearch},
	} {
		zh, en := locales.T(languageChinese, alias.key), locales.T(languageEnglish, alias.key)
		if name == zh || name == en {
			return zh + singleSpace + en + singleSpace + alias.terms
		}
	}
	var full, initial strings.Builder
	args := pinyin.NewArgs()
	for _, r := range name {
		if py := pinyin.SinglePinyin(r, args); len(py) > emptyCount && len(py[firstIndex]) > emptyCount {
			full.WriteString(py[firstIndex])
			initial.WriteByte(py[firstIndex][firstIndex])
		} else {
			full.WriteRune(r)
			initial.WriteRune(r)
		}
	}
	if full.String() == name {
		return name
	}
	return name + singleSpace + full.String() + singleSpace + initial.String()
}

func (v *desktopShell) libraryCard(c library.Card, includePrereleases bool) library.Card {
	i := v.market.published()[c.RepositoryID]
	matched := i != nil && i.MatchesCard(c)
	if c.Snapshot != nil {
		if !matched || v.cardView != v.market.view.Get() {
			c.Snapshot = nil
			c.RecommendedBytes = emptyCount
		}
		if len(c.History) != emptyCount && (c.Snapshot == nil || !i.MatchesTracking(includePrereleases)) {
			c.State = keyUnknownVersion
		}
	}
	if matched {
		c = v.market.sharedCard(i, c)
		if _, m := v.market.libraryRelease(c, c.DisplayRelease(), includePrereleases); m != nil {
			c.RecommendedBytes = m.installer().Size
		}
		if c.CategoryID == uncategorizedID {
			c.CategoryHint = v.market.marketCategory(i.Package)
		}
	}
	return c
}

func (v *desktopShell) applicationGrid() {
	a := &v.categories
	anchors := a.cardAnchors
	search := a.search
	filter := a.status
	order := a.sortBy
	if w := v.workspace; w != nil {
		order.Set(w.Order)
		a.active.Set(w.Category)
		ui.Watch(order.Get, func(now, _ string) {
			w.Order = now
			if v.app != nil {
				v.app.SetBackupOrder(now)
			}
		})
		ui.Watch(a.active.Get, func(now, _ int64) { w.Category = now })
	}
	pages := newAppGridPages()
	scroll := pages.scroll
	type viewKey struct {
		category      int64
		status, order string
		target        library.Target
		searching     bool
	}
	type position struct {
		id                 int64
		y, pitch           float32
		index, cols, limit int
	}
	offsets := make(map[viewKey]position)
	currentView := func() viewKey {
		return viewKey{a.active.Get(), filter.Get(), order.Get(), a.target(), strings.TrimSpace(search.Get()) != emptyString}
	}
	includePrereleases := ui.NewMemo(func() bool { return v.prefs.Get().Library.IncludePrereleases })
	scoped := ui.NewMemoFunc(func() []library.Card {
		id := a.active.Get()
		cards := v.cards.Get()
		var out []library.Card
		for _, c := range cards {
			if id >= unsetID && c.CategoryID != id {
				continue
			}
			out = append(out, v.libraryCard(c, includePrereleases.Get()))
		}
		return out
	}, nil).Get
	categoryNames := ui.NewMemoFunc(func() map[int64]string {
		names := map[int64]string{uncategorizedID: categoryTerms(v.tr(keyUncategorized)())}
		for _, c := range a.list.Get() {
			names[c.ID] = categoryTerms(c.Name)
		}
		return names
	}, nil)
	var displayed []library.Card
	filtered := ui.NewMemoFunc(func() []library.Card {
		if a.dragging.Get() {
			return displayed
		}
		f := library.Filter{
			Categories: categoryNames.Get(), Search: search.Get(), Order: order.Get(), Target: a.target(),
			Updates:    a.active.Get() == updatedApps || filter.Get() == keyAvailable,
			Subscribed: a.active.Get() == subscribedApps,
		}
		if f.Order == keyByCustom {
			f.CustomOrder = a.customOrder.Get()
		}
		displayed = f.Apply(scoped())
		return displayed
	}, func(a, b []library.Card) bool {
		return len(a) == len(b) && (len(a) == emptyCount || &a[firstIndex] == &b[firstIndex])
	}).Get
	a.filtered = filtered
	// MyGo preserves the first grid row on a resize. Rebase that row on its
	// repository ID when a refresh or a change of view replaces the records.
	columns := func() int { return v.appGridColumns(v.compactLibrary()) }
	pitch := func() float32 { return appGridCell(v.compactLibrary()).pitch() }
	lastView := currentView()
	lastQuery := search.Peek()
	keepDropPosition := false
	ui.WatchFunc(filtered, func(cards, before []library.Card) {
		next := currentView()
		query := search.Peek()
		cols := columns()
		y := scroll.Y()
		index := max(firstIndex, int(y/pitch())*cols)
		pos := position{y: y, pitch: pitch(), index: index, cols: cols, limit: pages.limit.Peek()}
		if index < len(before) {
			pos.id = before[index].ID
		}
		dropped := keepDropPosition
		keepDropPosition = false
		if next != lastView || lastQuery != query {
			if len(offsets) >= maxAnimatedCards {
				clear(offsets)
			}
			if !lastView.searching {
				offsets[lastView] = pos
			}
			pos = offsets[next]
			if !dropped {
				pages.restore(pos.limit)
			}
			lastView, lastQuery = next, query
		} else if y <= dip0 || pos.id == unsetID {
			return
		}
		if dropped {
			return
		}
		target := pos.y
		if pos.id != unsetID {
			i := slices.IndexFunc(cards, func(c library.Card) bool { return c.ID == pos.id })
			if i < firstIndex {
				i = min(pos.index, max(firstIndex, len(cards)-lastIndexOffset))
			}
			if pos.y > dip0 {
				pages.include(i + pages.fit + appGridPreloadRows*cols)
			}
			offset := (pos.y - float32(pos.index/pos.cols)*pos.pitch) / pos.pitch
			target = (float32(i/cols) + offset) * pitch()
		}
		// An empty search unmounts the grid before the pending reset to
		// zero can be applied. Replace that request on remount even if
		// the last rendered offset already matches the restored view.
		if _, pending, ok := scroll.Target(); target != y || ok && target != pending {
			scroll.ScrollTo(dip0, max(dip0, target))
		}
	}, nil)
	importing := func() bool { return v.account.choosing(pageLibrary) }
	ui.Shortcut(ui.Cmd, ui.KeyA, func() {
		if v.page.Peek() != pageLibrary || a.adding.Peek() || importing() || v.window.FocusTakesText() || len(filtered()) == emptyCount {
			return
		}
		a.organizing.Set(true)
		for _, c := range filtered() {
			a.selected.Add(c.ID)
		}
	})
	// Only visible IDs enter batch commands. Keep the rest for the next
	// view and forget entries that were actually removed.
	ui.WatchFunc(filtered, func(cards, _ []library.Card) {
		if a.selected.PeekLen() == emptyCount && len(a.parked) == emptyCount {
			return
		}
		for _, id := range a.selected.PeekKeys() {
			a.parked[id] = true
		}
		var visible []int64
		for _, c := range cards {
			if a.parked[c.ID] {
				visible = append(visible, c.ID)
				delete(a.parked, c.ID)
			}
		}
		if len(a.parked) > emptyCount {
			retained := make(map[int64]bool, len(a.parked))
			for _, c := range v.cards.Peek() {
				if a.parked[c.ID] {
					retained[c.ID] = true
				}
			}
			a.parked = retained
		}
		a.selected.Replace(visible...)
	}, nil)
	adding := a.adding
	revealAdded := ui.NewSignal(int64(unsetID))
	var add ui.Element
	restoreAddFocus := func() {
		v.window.Post(func() {
			if v.page.Peek() == pageLibrary && !adding.Peek() && add.Valid() {
				add.Focus()
			}
		})
	}
	ui.Row().Style(rowStyle, s.Shrink(dip0), s.Margin(dip0, dip0, dip8, dip0)).Children(func() {
		ui.Text(v.tr(pageLibrary)).Style(pageTitleStyle, s.Shrink(dip0), s.SingleLine(true))
		v.addAppForm(adding, restoreAddFocus, func(id, categoryID int64) {
			if a.active.Peek() < uncategorizedID {
				a.choose(allCategories)
			} else {
				a.choose(categoryID)
			}
			a.clearSearch()
			revealAdded.Set(id)
		})
		ui.Show(func() bool { return !adding.Get() }, func() {
			compactActions := func() bool { return v.language.Get() == languageEnglish && v.layout.Get().width < dip880 }
			var importButton ui.Element
			importButton = v.ioAction(iconStar, v.tr(keyStarsImport), func() { v.openStars(importButton) }).
				Hidden(importing).
				Style(controlStyle, s.Height(dip36), s.Radius(dip10), s.Gap(dip6), s.Shrink(dip0),
					s.When(compactActions, s.Padding(dip0, dip9))).Disabled(a.organizing)
			add = v.ioAction(iconAdd, v.tr(keyAddApp), func() { adding.Set(true) }).Hidden(importing).Style(
				controlStyle, v.addButtonStyle(),
				s.When(compactActions, s.Width(dip104), s.Padding(dip0, dip8)),
				s.FontWeight(s.Medium), s.TextColor(accentText), s.Background(navSelectionColor),
				s.Hover(s.Background(pair(hexCBDCFF, hex324678))),
			).Disabled(a.organizing)
			organizeLabel := func() string {
				if a.organizing.Get() {
					return v.tr(keyFinishOrganizing)()
				}
				return v.tr(keyOrganizeApps)()
			}
			ui.Button(emptyString).Label(organizeLabel).Hidden(importing).Style(controlStyle, s.Height(dip36), s.Radius(dip10), s.Gap(dip6), s.Shrink(dip0),
				s.Dynamic(func() s.Attr {
					width := v.organizeButtonWidth()
					if a.organizing.Get() {
						return s.Of(primaryStyle, s.Height(dip36), s.Width(width), s.Radius(dip10))
					}
					return s.Width(width)
				})).Disabled(func() bool { return !a.organizing.Get() && len(v.cards.Get()) == emptyCount }).OnClick(func() {
				if a.organizing.Peek() {
					a.finish()
				} else {
					a.organizing.Set(true)
					if a.grid.Valid() {
						a.grid.Focus(ui.FocusOptions{PreventScroll: true})
					}
				}
			}).Children(func() {
				icon := s.Of(s.Width(dip16), s.Height(dip16), s.Shrink(dip0))
				ui.Show(a.organizing.Get, func() { ui.Icon(icons.Must(iconCheckboxCircle)).Style(icon) }, func() { ui.Icon(icons.Must(iconApps2)).Style(icon) })
				ui.Text(organizeLabel).Style(s.SingleLine(true))
			})
			ui.Watch(v.inspecting.Get, func(next, prev appInspection) {
				if next.id != unsetID || prev.id == unsetID || v.page.Peek() != pageLibrary || slices.ContainsFunc(v.cards.Peek(), func(c library.Card) bool { return c.ID == prev.id }) {
					return
				}
				if len(filtered()) == emptyCount {
					add.Focus()
				} else if a.grid.Valid() {
					a.grid.Focus(ui.FocusOptions{PreventScroll: true})
				}
			})
		})
		label := func() string {
			if v.running.Get() {
				return v.tr(keyStopCheck)()
			}
			return v.tr(keyCheckUpdates)()
		}
		ui.Button(emptyString).Label(label).Tooltip(v.tr(keyAllCheckScope)).Hidden(func() bool { return (adding.Get() || importing()) && v.compactAddForm() }).Style(v.pageActionStyle()).Disabled(func() bool { return !v.running.Get() && len(v.cards.Get()) == emptyCount }).OnClick(func() {
			if v.running.Peek() {
				v.stopBatch()
			} else {
				v.batch(uncategorizedID, nil)
			}
		}).Children(func() {
			icon := s.Of(s.Width(dip16), s.Height(dip16), s.TextColor(onInverse))
			ui.Show(v.running, func() { ui.Spinner().Label(v.tr(keyWaitingIo)).Style(icon) }, func() { ui.Icon(icons.Must(keyRefresh)).Style(icon) })
			ui.Text(label).Style(s.SingleLine(true))
		})
	})
	empty := func() bool { return a.organizing.Get() || len(v.cards.Get()) == emptyCount && !v.running.Get() }

	ui.Show(a.organizing.Get, func() { a.toolbar(filtered) })
	ui.Row().Hidden(empty).Style(panelStyle, s.Padding(dip12, dip18), s.Gap(dip10), s.Align(s.Center), s.Shrink(dip0)).Children(func() {
		ui.Icon(icons.Must(iconApps2)).Style(s.Width(dip18), s.Height(dip18), s.TextColor(accentText))
		ui.Text(func() string {
			lang := v.language.Get()
			if v.running.Get() {
				p := v.progress.Get()
				return fmt.Sprintf(locales.T(lang, keyBatchProgress), p.Done, p.Total, p.Waiting, p.Failed)
			}
			cards := v.cards.Get()
			updates, failed := emptyCount, emptyCount
			for _, c := range cards {
				if c.State == keyUpdateAvailable {
					updates++
				}
				if c.Problem == keyIdentityChanged || c.Problem == keyRefreshFailed || c.Problem == keyCheckLimited {
					failed++
				}
			}
			return fmt.Sprintf(locales.T(lang, keyLibrarySummary), len(cards), updates, failed)
		}).Style(labelStyle, s.Grow(flexUnit), s.MinWidth(dip0), s.SingleLine(true)).TooltipTruncated()
		ui.Text(func() string {
			var latest time.Time
			for _, c := range v.cards.Get() {
				if c.Checked.After(latest) {
					latest = c.Checked
				}
			}
			if latest.IsZero() {
				return emptyString
			}
			return v.tr(keyLastChecked)() + doubleSpace + date(latest)
		}).Style(captionStyle, s.SingleLine(true))
	})

	// Keep the preview opacity continuous in the gaps between drop targets.
	body := ui.Row().Style(pageFill, s.Gap(categoryRailGap))
	body.OnDragMove(a.fadeDrag).OnDrop(func(appDrag, ui.Point) {})
	body.Children(func() {
		ui.Show(func() bool { return !a.narrow() }, func() {
			ui.Column().Style(surfaceStyle, s.Width(categoryRailWidth), s.Height(s.Fill), s.Padding(dip10), s.PaddingRight(scrollTrack), s.Shrink(dip0), s.Radius(dip18)).Children(a.navigation)
		})
		ui.Column().Style(flexible, s.Height(s.Fill), s.Gap(dip10)).Children(func() {
			hasStatus := func() bool { return a.active.Get() >= uncategorizedID }
			stackTabs := func() bool {
				minWidth := float32(dip1024)
				if v.language.Get() == languageEnglish {
					minWidth = dip1090
				}
				if hasStatus() {
					// Reserve the status selector and its gap next to the sort and density controls.
					minWidth += dip110
				}
				return a.narrow() || v.appGridWidth() < minWidth
			}
			tabs := func() { v.platformTabs(a.system, a.arch, toolbarTabs, nil, false) }
			ui.Show(stackTabs, func() {
				ui.Row().Style(s.Padding(dip0, dip4), s.Shrink(dip0)).Children(tabs)
			})
			ui.Row().Style(rowStyle, s.Shrink(dip0), s.Padding(dip0, dip4)).Children(func() {
				ui.Show(func() bool { return !stackTabs() }, tabs)
				ui.Show(a.narrow, a.compactNavigation)
				ui.Row().Style(searchStyle, flexible, s.Height(dip36), s.Shrink(flexUnit), s.MinWidth(percentScale), s.Align(s.Center), s.Gap(dip4), s.Background(panelColor),
					s.FocusWithin(s.BorderColor(s.Palette.Focus), s.Shadow(s.BoxShadow{Inset: true, Spread: dip1, Color: s.Palette.Focus}))).Children(func() {
					ui.Icon(icons.Must(iconSearch)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(s.Palette.TextMuted))
					// MyGo paints the empty field's caret at the placeholder's origin.
					label := v.tr(keySearchApps)
					field := ui.TextInput(search)
					v.find[pageLibrary] = func() { field.Focus(); field.SetTextSelection(firstIndex, len([]rune(search.Peek()))) }
					field.Placeholder(func() string { return singleSpace + label() }).Label(label).KeyShortcuts(ui.Cmd, ui.KeyF).Style(
						flexible, s.Height(dip32), s.FontSize(fontSize12), s.Padding(dip0), s.Radius(dip0), s.Background(s.Transparent), s.BorderWidth(float32(dip0)),
						s.CaretWidth(dip2), s.CaretColor(s.Palette.Focus))
				})

				ui.Show(hasStatus, func() {
					selectKey(v, filter, []string{keyLibraryAll, keyAvailable}, keyCategoryFilter)
				})
				selectKey(v, order, []string{keyByAdded, keyByRelease, keyByStars, keyByName, keyByCustom}, keySortOrder)
				v.densityButton(pageLibrary)
			})
			rows, leaving := v.libraryExitRows(filtered)
			ui.Show(func() bool { return len(rows()) == emptyCount }, func() {
				emptyStateWithAction(iconApps2, func() string {
					if len(v.cards.Get()) == emptyCount {
						return v.tr(keyEmptyLibrary)()
					}
					if id := a.active.Get(); id >= unsetID && a.count(id) == emptyCount {
						return v.tr(keyCategoryEmpty)()
					}
					return v.tr(keyNoMatches)()
				}, func() {
					ui.Show(func() bool {
						return len(v.cards.Get()) > emptyCount && (search.Get() != emptyString || a.target() != (library.Target{}) || filter.Get() != keyLibraryAll || a.active.Get() != allCategories)
					}, func() {
						ui.Button(v.tr(keyResetSearch)).Style(controlStyle).OnClick(func() { a.clearSearch(); a.choose(allCategories) })
					})
				})
			}, func() {
				cursor := ui.NewSignal(int64(unsetID))
				ui.Watch(v.inspecting.Get, func(next, _ appInspection) {
					if next.id != unsetID {
						cursor.Set(next.id)
					}
				})
				ui.WatchFunc(filtered, func(now, prev []library.Card) {
					id := cursor.Peek()
					if id == unsetID || len(now) == emptyCount || slices.ContainsFunc(now, func(c library.Card) bool { return c.ID == id }) {
						return
					}
					i := slices.IndexFunc(prev, func(c library.Card) bool { return c.ID == id })
					if i >= firstIndex {
						cursor.Set(now[min(i, len(now)-lastIndexOffset)].ID)
					}
				}, nil)
				motion := a.organizeMotion()
				preview := newCardOrderPreview()
				items := func() []library.Card {
					cards := preview.items.Get()
					if cards == nil {
						cards = rows()
					}
					return cards[:min(len(cards), pages.limit.Get())]
				}
				var press mygo.Point
				grid := ui.GridView(items, func(c library.Card) int64 { return c.ID }, func(c library.Card, row ui.ListRow) {
					exiting := func() bool { return leaving.Has(c.ID) }
					row.Element().IgnoreInput(exiting).AccessHidden(exiting)
					libraryMenu(ui.ContextMenuBase(row.Element(), ui.NewSignal(false)), func(m *ui.MenuParts) { a.cardMenu(m, c) })
					// Inset the panel so empty and populated cells have equal flex bases.
					// Override GridView's accent fill and inherited white text on selection.
					// Move the cell's clip with the card during a reorder.
					row.Element().Style(s.Padding(dip0), s.Background(s.Transparent), s.TextColor(s.Palette.Text), preview.motion(c.ID))
					ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(dip6), s.When(v.compactLibrary, s.Padding(compactInset)), cardExitMotion, s.When(exiting, s.Opacity(dip0), s.Scale(ratio0p94))).Children(func() {
						hover := ui.NewSignal(false)
						panel := ui.Box().OnHover(hover.Set).Style(s.Width(s.Fill), s.Height(s.Fill), a.sourceOpacity(c.ID))
						panel.Children(func() {
							tilt, shift := motion(c.ID, row)
							frame := ui.Box().IgnoreInput(true).Style(gridCardSurface, s.Width(s.Fill), s.Position(s.Absolute), s.Left(dip0), s.Top(dip0), s.Height(s.Fill), tilt)
							active := func() bool {
								return hover.Get() || row.Selected() && (a.grid.FocusVisible() || a.organizing.Get() && a.grid.Focused())
							}
							bindGridCardGlass(frame, active, func() (s.Color, s.Color) {
								if a.organizing.Get() && a.selected.Has(c.ID) {
									return gridCardSelected, gridCardSelectedHover
								}
								return gridCardBase, gridCardHover
							})
							v.cardContent(c, a.showPins, active, shift, nil)
							ui.Show(a.organizing.Get, func() { a.cardSelectionTarget(c) })
							a.bindCardDrag(row.Element(), panel, frame, c, &press)
						})
						anchors[c.ID] = panel
						ui.OnCleanup(func() {
							if anchors[c.ID] == panel {
								delete(anchors, c.ID)
							}
						})
					})
				}).Select(cursor).ItemLabel(func(c library.Card) string { return c.Name() }).OnActivate(func(c library.Card) {
					if leaving.PeekHas(c.ID) {
						return
					}
					if a.organizing.Peek() {
						a.selectCard(c.ID, v.window.Modifiers())
						return
					}
					v.inspecting.Set(appInspection{id: c.ID})
				}).Style(v.appGridArea(v.compactLibrary))
				a.grid = grid.Element
				a.bindCardOrder(preview, scroll, columns, func(ids []int64) {
					keepDropPosition = true
					a.customOrder.Set(ids)
					order.Set(keyByCustom)
				})
				if v.win != nil && desktopCardDrag {
					grid.OnPressInside(func() { press = mygo.Screen.CursorScreenPoint() })
				}
				trackGrid(grid, pages, v, v.compactLibrary)
				grid.Label(v.tr(pageLibrary))
				grid.OnKey(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyEnd && k.Mods == noModifiers && len(filtered()) > pages.limit.Peek() {
						cards := filtered()
						last := len(cards) - lastIndexOffset
						pages.include(last)
						cursor.Set(cards[last].ID)
						grid.ScrollTo(last, s.End)
						return true
					}
					if k.Key == ui.KeySpace && cursor.Peek() != unsetID && (k.Mods == noModifiers || k.Mods == ui.Cmd) {
						a.selectCard(cursor.Peek(), k.Mods)
						return true
					}
					if k.Mods != ui.Shift {
						return false
					}
					cards := filtered()
					i := slices.IndexFunc(cards, func(c library.Card) bool { return c.ID == cursor.Peek() })
					if i < firstIndex {
						return false
					}
					cols := columns()
					to := i
					switch k.Key {
					case ui.KeyLeft:
						to--
					case ui.KeyRight:
						to++
					case ui.KeyUp:
						to -= cols
					case ui.KeyDown:
						to += cols
					case ui.KeyPageDown, ui.KeyPageUp:
						step := max(singleColumn, int(grid.Bounds().H/pitch())) * cols
						if k.Key == ui.KeyPageUp {
							step = -step
						}
						to += step
					case ui.KeyHome:
						to = firstIndex
					case ui.KeyEnd:
						to = len(cards) - lastIndexOffset
					default:
						return false
					}
					to = min(len(cards)-lastIndexOffset, max(firstIndex, to))
					if a.pivot == unsetID {
						a.pivot = cards[i].ID
					}
					pages.include(to)
					cursor.Set(cards[to].ID)
					a.selectCard(cards[to].ID, ui.Shift)
					if el := anchors[cards[to].ID]; el.Valid() {
						el.ScrollIntoView(ui.ScrollIntoViewOptions{})
					} else {
						grid.ScrollTo(to, s.Start)
					}
					return true
				})
				ui.Watch(cursor.Get, func(next, _ int64) {
					if grid.Focused() && v.window.Modifiers()&ui.Shift == noModifiers {
						a.pivot = next
					}
				})
				// The library observer can publish the new card before or after
				// the add form closes. Reveal it once, in the user's sort order.
				ui.Watch(func() int {
					if id := revealAdded.Get(); id != unsetID {
						for i, c := range filtered() {
							if c.ID == id {
								return i
							}
						}
					}
					return missingIndex
				}, func(i, _ int) {
					if i >= firstIndex {
						pages.include(i)
						grid.ScrollTo(i, s.Start)
						revealAdded.Set(unsetID)
					}
				})
			})

		})
	})
}

func (v *desktopShell) cardDescription(c library.Card) string {
	desc := orDash(c.Metadata.Description)
	a := &v.categories
	if a.search == nil {
		return desc
	}
	for _, term := range strings.Fields(strings.ToLower(a.search.Get())) {
		if strings.Contains(strings.ToLower(c.Repo), term) || strings.Contains(strings.ToLower(c.Metadata.Language), term) {
			continue
		}
		if i := strings.Index(strings.ToLower(desc), term); i >= firstIndex {
			// Never slice the original at a byte offset from case-converted text.
			n := len([]rune(strings.ToLower(desc)[:i]))
			if n > maxDescriptionRunes {
				return ellipsis + string([]rune(desc)[n-descriptionTailRunes:])
			}
			return desc
		}
		if name := a.name(c.CategoryID); strings.Contains(strings.ToLower(categoryTerms(name)), term) {
			return v.tr(keyAppCategory)() + doubleSpace + name + lineBreak + desc
		}
	}
	return desc
}

func (v *desktopShell) cardVersions(c library.Card, source introEntry, label func() string) {
	r := c.DisplayRelease()
	fill := marketInset.Alpha(ratio0p75)
	hint := func(key string) func() string {
		return func() string {
			if cardStatusKey(c, v.progress.Get().Current == c.ID) != c.State {
				return emptyString
			}
			return v.tr(key)()
		}
	}
	ui.Row().Style(rowStyle, s.Radius(dip10), s.Height(dip56), s.Background(fill), s.Padding(dip0, dip10), s.Shrink(dip0)).Children(func() {
		var recent ui.Element
		if c.Last().Path != emptyString {
			recent = v.downloadLocation(c).Style(s.Direction(s.Vertical), s.Align(s.Start))
		} else {
			recent = ui.Column()
		}
		recent.Style(flexible, s.Gap(dip3)).Children(func() {
			ui.Text(v.tr(keyLibraryDownloaded)).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			last := ui.Text(orDash(c.Last().Tag)).Style(versionStyle)
			if source == introLibrary && c.State == keyNotDownloaded {
				last.Tooltip(hint(keyNotDownloadedHint))
			} else {
				last.TooltipTruncated()
			}
		})
		if source == introMarket {
			if c.State == keyDownloadedLatest && c.Last().Tag == r.Tag {
				ui.Text(v.tr(keyLibrarySame)).Style(badgeStyle(s.Palette.TextMuted, separatorColor))
			} else if len(c.History) != emptyCount && r.Tag != emptyString {
				ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip18), s.Height(dip18), s.TextColor(accentText))
			}
		}
		ui.Column().Style(flexible, s.Gap(dip3), s.Align(s.End)).Children(func() {
			ui.Text(label).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			ui.Row().Style(rowStyle, s.Justify(s.End), s.Gap(dip4)).Children(func() {
				tag := ui.Text(orDash(r.Tag)).Style(versionStyle, s.MinWidth(dip0), s.Shrink(flexUnit))
				why := gridCardProblem(c)
				dotStyle := s.Of(s.Width(dip6), s.Height(dip6), s.Radius(dip3), s.Shrink(dip0))
				if why != emptyString {
					tooltip := func() string { return orDash(r.Tag) + lineBreak + v.tr(why)() }
					tag.Tooltip(tooltip)
					dot := ui.Box().Style(dotStyle, s.Background(compactWarning)).Label(v.tr(why)).Tooltip(tooltip)
					if source == introLibrary && (c.State == keyUpdateAvailable || c.State == keyDifferentVersion) && c.Last().Tag != emptyString && c.Last().Tag != r.Tag {
						tag.Style(s.TextColor(accentText))
						dot.Label(func() string { return v.tr(c.State)() + fourSpaces + v.tr(why)() })
						return
					}
				} else {
					tag.TooltipTruncated()
				}
				if source == introMarket || r.Tag == emptyString || len(c.History) == emptyCount {
					return
				}
				switch c.State {
				case keyDownloadedLatest:
					tag.Style(s.TextColor(s.Palette.Success))
					ui.Icon(icons.Must(iconCheck)).Style(s.Width(dip15), s.Height(dip15), s.Shrink(dip0), s.TextColor(s.Palette.Success)).Label(v.tr(keyDownloadedLatest)).Tooltip(hint(keyDownloadedLatestHint))
				case keyUpdateAvailable, keyDifferentVersion:
					if c.Last().Tag == emptyString || c.Last().Tag == r.Tag {
						return
					}
					tag.Style(s.TextColor(accentText))
					dot := ui.Box().Style(dotStyle, s.Background(accentText)).Label(v.tr(c.State))
					if c.State == keyUpdateAvailable {
						dot.Tooltip(hint(keyUpdateAvailableHint))
					}
				}
			})
		})
	})
}

func (v *desktopShell) cardMore(name string, menu func(*ui.MenuParts)) {
	more := iconButton(iconMore, func() string { return fmt.Sprintf(v.tr(keyCategoryMore)(), name) }, nil).Style(s.Width(dip28), s.Height(dip28), s.Margin(-dip2, -dip5, dip0, dip0), s.Padding(dip6), s.TextColor(s.Palette.TextMuted))
	libraryMenu(more.MenuBase(ui.NewSignal(false)), menu, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip4})
}

func (v *desktopShell) cardInfo(open func()) ui.Element {
	return iconControl(v.tr(keyAppDetails), open).Style(gridCardButton, s.Padding(dip0), s.Width(dip36), s.Height(dip36), s.Radius(dip10)).Children(func() {
		ui.Icon(icons.Must(iconInformation)).Style(s.Width(dip18), s.Height(dip18))
	})
}

func cardStatusKey(c library.Card, checking bool) string {
	switch {
	case checking:
		return keyLibraryChecking
	case c.Problem == keyTrackingPaused || c.Problem == keyIdentityChanged:
		return c.Problem
	case c.Candidate != emptyString:
		return keyLibraryPending
	default:
		return c.State
	}
}

func (v *desktopShell) cardStatus(c library.Card, checking func() bool) {
	ui.DynamicOn(func() string { return cardStatusKey(c, checking()) }, func(key string) {
		switch key {
		case keyNotDownloaded, keyDownloadedLatest, keyUpdateAvailable:
			return
		}
		badge := ui.Text(v.tr(key)).Style(badgeStyle(s.Palette.TextMuted, insetColor), s.Padding(dip2, dip5), s.MaxWidth(dip118)).TooltipTruncated()
		if key == keyLibraryPending {
			badge.Style(s.TextColor(pair(hexA75A00, hexFFCA76)), s.Background(pair(hexFFF0CF, hex513918)))
		}
	})
}

func (v *desktopShell) cardMetadata(c library.Card, checking func() bool, update bool) {
	ui.Text(func() string { return renderEmoji(v.cardDescription(c)) }).Style(bodyStyle, s.TextColor(s.Palette.TextMuted), s.LineHeight(dip16/bodyFontSize), s.Height(dip48), s.MaxLines(dip3)).TooltipTruncated()
	// The third line's descenders extend below the description's line box.
	meta := ui.Row().Style(rowStyle, s.Gap(dip4), s.Margin(dip6, dip0, dip0, dip0))
	metaSize := meta.Size()
	compact := func() bool { return metaSize.Get().Width < dip320 }
	meta.Children(func() {
		ui.Icon(icons.Filled(iconStar)).Style(s.Width(dip13), s.Height(dip13), s.TextColor(marketTagInk), s.Shrink(dip0))
		ui.Text(starCount(c.Metadata.Stars)).Style(gridCardMeta, s.Shrink(dip0))
		if c.Metadata.Language != emptyString {
			ui.Text(c.Metadata.Language).Style(gridCardMeta, s.Margin(dip0, dip0, dip0, dip4), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
		}
		v.categories.cardCategory(c, standardCategoryStyle)
		space()
		var stamp, label string
		switch {
		case c.Candidate != emptyString:
			label = keyPendingVersion
		case update && !c.Latest.PublishedAt.IsZero():
			stamp, label = c.Latest.PublishedAt.Local().Format(dateLayout), keyReleaseDate
		case !c.Checked.IsZero():
			stamp, label = c.Checked.Local().Format(clockLayout), keyLastChecked
		}
		full := func() string {
			if checking() {
				return v.tr(keyLibraryChecking)()
			}
			if label == emptyString {
				return emptyString
			}
			if stamp == emptyString {
				return v.tr(label)()
			}
			return v.tr(label)() + singleSpace + stamp
		}
		short := func() bool { return stamp != emptyString && compact() && !checking() }
		if label == keyLastChecked {
			ui.Show(short, func() {
				ui.Icon(icons.Must(iconTime)).Style(s.Width(dip13), s.Height(dip13), s.Shrink(dip0), s.TextColor(s.Palette.TextMuted)).Tooltip(full)
			})
		}
		ui.Text(func() string {
			if short() {
				return stamp
			}
			return full()
		}).Style(captionStyle, s.SingleLine(true), s.Shrink(dip0), s.MaxWidth(dip126), s.When(compact, s.MaxWidth(dip80)), s.When(checking, s.TextColor(accentText))).Tooltip(full)
	})
}

func (v *desktopShell) cardContent(c library.Card, showPins, active func() bool, shift s.Attr, preview *movingCard) {
	update := c.State == keyUpdateAvailable
	checking := func() bool { return v.progress.Get().Current == c.ID }
	open := func() {
		if mods := v.window.Modifiers(); mods&(ui.Cmd|ui.Shift) != noModifiers {
			v.categories.selectCard(c.ID, mods)
			return
		}
		v.inspecting.Set(appInspection{id: c.ID})
	}
	// In compact organize mode only the full-card selection target is interactive.
	selecting := func() bool { return v.compactLibrary() && v.categories.organizing.Get() }
	panel := ui.Column().IgnoreInput(selecting).AccessHidden(selecting).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(float32(dip15p5), dip16p5), s.Gap(dip10), s.When(v.compactLibrary, compactLayout), shift)
	panel.OnClick(func() {
		if mods := v.window.Modifiers(); !v.categories.organizing.Peek() && mods&(ui.Cmd|ui.Shift) != noModifiers {
			v.categories.selectCard(c.ID, mods)
		}
	})
	transfer := func() progressSample {
		if c.Problem == keyIdentityChanged {
			return progressSample{}
		}
		return v.libraryTransfer(c.RepositoryID, c.Repo, c.DisplayRelease())
	}
	version := appInspection{id: c.ID, tab: keyReleaseAssets}
	inspect := func() { v.inspecting.Set(version) }
	bindTrigger := func(trigger ui.Element) {
		trigger.Disabled(c.Problem == keyIdentityChanged)
		// A refresh can replace the original focus target mid-dialog.
		if current := v.inspecting.Peek(); current.id == c.ID && current.tab != emptyString {
			ui.Watch(v.inspecting.Get, func(now, prev appInspection) {
				if prev == current && now.id == unsetID && v.page.Peek() == pageLibrary {
					trigger.Focus()
				}
			})
		}
	}
	compactPrimary := func() {
		r := c.DisplayRelease()
		r.RepositoryID = c.RepositoryID
		r.Owner, r.Repo, _ = strings.Cut(c.Repo, pathSlash)
		matches := v.observeAssetMatches(pageLibrary, func() github.Release { return r }, func() []github.Asset { return r.Assets })
		showDetails := func() bool {
			return c.Problem != keyIdentityChanged && v.compactOpensDetails(matches())
		}
		ui.Show(showDetails, func() {
			bindTrigger(v.compactVersionButton(c, keyAppDetails, open))
		}, func() {
			label := keyCompactVersions
			if update {
				label = keyDownload
			}
			bindTrigger(v.compactVersionButton(c, label, inspect))
		})
	}
	primary := func() {
		action := s.Of(flexible, s.Height(dip36), s.Radius(dip10))
		label := keySeeVersions
		style := gridCardButton
		if update {
			label, style = keyDownloadUpdate, gridDownload
			if active != nil {
				style = s.Of(style, s.When(active, marketActionActive))
			}
		}
		v.inlineDownload(transfer, action, inspect, func() {
			bindTrigger(ui.Button(v.tr(label)).Style(style, action).OnClick(inspect))
		})
	}
	panel.Children(func() {
		ui.Show(v.compactLibrary, func() {
			v.compactLibraryCard(c, preview, showPins, checking, open, compactPrimary)
		}, func() {
			ui.Row().Style(rowStyle, s.Gap(dip4), s.Height(dip40), s.Align(s.Start), s.Shrink(dip0)).Children(func() {
				ui.Row().IgnoreInput(v.categories.organizing).Style(flexible, s.Height(dip40), s.Gap(dip7), s.Align(s.Start)).Children(func() {
					ui.Button(emptyString).Label(c.Repo).Style(titleButtonStyle, s.Padding(dip0), s.Width(dip40), s.Height(dip40), s.Shrink(dip0)).OnClick(open).Children(func() { v.cardArt(c, preview) })
					menu := func(m *ui.MenuParts) { v.categories.cardMenu(m, c) }
					ui.Column().Style(flexible, s.Gap(dip1), s.Height(dip40), s.Justify(s.Center)).Children(func() {
						ui.Row().Style(rowStyle, s.Gap(dip5)).Children(func() {
							title := selectableTitle(c.Name, open).Style(headingStyle, s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
							if preview == nil {
								libraryMenu(ui.ContextMenuBase(title, ui.NewSignal(false)), menu)
							}
							space()
							v.cardStatus(c, checking)
						})
						path := selectableLink(func() string { return c.Repo }, open, s.Palette.TextMuted).Style(captionStyle, s.SingleLine(true), s.AlignSelf(s.Start), s.MaxWidth(s.Fill)).TooltipTruncated()
						if preview == nil {
							libraryMenu(ui.ContextMenuBase(path, ui.NewSignal(false)), menu)
						}
					})
				})
				if c.Subscribed {
					ui.Text(v.tr(keySubRecurring)).Style(captionStyle, s.TextColor(accentText), s.Shrink(dip0))
				}
				if c.Pinned {
					ui.Show(showPins, func() {
						ui.Box().Style(gridCardPin, s.Shrink(dip0)).Tooltip(v.tr(keyAppPinned)).Children(func() {
							ui.Icon(icons.Filled(iconPushpin)).Style(s.Width(dip13), s.Height(dip13)).Label(v.tr(keyPinnedApp))
						})
					})
				}
				ui.Show(func() bool { return !v.categories.organizing.Get() }, func() {
					v.cardMore(c.Name(), func(m *ui.MenuParts) { v.categories.cardMenu(m, c) })
				})
			})
			v.cardMetadata(c, checking, update)
			v.cardVersions(c, introLibrary, func() string { return v.versionLabel(c) })
			ui.Show(v.categories.organizing.Get, func() { v.categories.cardSelection(c, preview != nil) }, func() {
				ui.Row().Style(rowStyle, s.Height(dip36), s.Shrink(dip0)).Children(func() {
					primary()
					v.cardInfo(open)
				})
			})
		})
	})
}

func starCount(n *int64) string {
	switch {
	case n == nil:
		return emDash
	case *n >= million:
		return fmt.Sprintf(millionFormat, float64(*n)/million)
	case *n >= thousand:
		return fmt.Sprintf(thousandFormat, float64(*n)/thousand)
	default:
		return fmt.Sprint(*n)
	}
}

func (v *desktopShell) versionStale(c library.Card) bool {
	ttl := min(github.ReleaseCacheTTL, time.Duration(v.prefs.Get().Library.CheckHours)*time.Hour)
	return c.Snapshot != nil || c.Latest.LegacyOrder || c.Problem != emptyString || c.Candidate != emptyString || v.clock.Get().Sub(c.Checked) >= ttl
}

func (v *desktopShell) versionLabel(c library.Card) string {
	r := c.DisplayRelease()
	if r.Prerelease {
		if v.versionStale(c) {
			return v.tr(keyLastPreview)()
		}
		return v.tr(keyReleasePreview)()
	}
	if r.Tag != emptyString && v.versionStale(c) {
		return v.tr(keyTaskVersion)()
	}
	if r.Tag == emptyString && v.prefs.Get().Library.IncludePrereleases {
		return v.tr(keyTaskVersion)()
	}
	return v.tr(keyStableRelease)()
}

func orDash(s string) string {
	if s == emptyString {
		return emDash
	}
	return s
}
func date(at time.Time) string {
	if at.IsZero() {
		return emDash
	}
	return at.Local().Format(dateTimeLayout)
}

func appDialogMotion(anchor ui.Element, size ui.Size, panelWidth float32) s.Attr {
	r := anchor.LayoutBounds()
	if panelWidth <= dip0 || r.W <= dip0 || r.H <= dip0 || anchor.Shown().H <= dip0 {
		return detailMotion
	}
	scale := min(nativeScale, r.W/panelWidth)
	from := s.Of(s.X(r.Center().X-size.Width/centerDivisor), s.Y(r.Center().Y-size.Height/centerDivisor),
		s.Scale(scale), s.Radius(dip20/scale))
	return s.Of(dialogTransition, s.Enter(from, s.Opacity(ratio0p92)), s.Exit(from, s.Opacity(dip0)))
}

const (
	primaryPointerButton = 0
	backdropDoubleClick  = 2
)

type appInspection struct {
	id  int64
	tab string
}

func (v *desktopShell) appDialog(panel ui.Element, anchor func() ui.Element, dismiss func()) {
	// A resize can reflow the grid while the dialog is open. After
	// layout, follow the current cell or fade if it has left the grid.
	panelSize := panel.Size()
	motion := s.Dynamic(func() s.Attr {
		if v.window.Preferences().ReduceMotion {
			return ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: disableAnimation}, ExitDuration: disableAnimation})
		}
		return appDialogMotion(anchor(), v.viewport.Get(), panelSize.Get().Width)
	})
	// Keep card and panel headings mounted in their own coordinate systems.
	// The panel alone travels to and from the card.
	panel.Style(v.readingDialog(motion), s.Dynamic(func() s.Attr { return s.Height(readingHeight(v.viewport.Get())) }))
	// Take backdrop presses before DialogFor dismisses on outside input.
	// Leave the panel, nested menus and Escape to MyGo.
	bar := ui.Current().TitleBar()
	ui.Overlay(func() {
		outside := func(x, y float32, _ ui.Rect) bool {
			return !panel.Bounds().Contains(ui.Point{X: x, Y: y})
		}
		// A rapid second click on the card that opened the dialog must not dismiss it.
		pressedBackdrop := false
		ui.Box().AccessHidden(true).HitTest(outside).OnPointer(func(event ui.PointerEvent) {
			if event.Kind != ui.PointerPress || event.Button != primaryPointerButton {
				return
			}
			if pressedBackdrop && event.Clicks == backdropDoubleClick {
				dismiss()
			}
			pressedBackdrop = true
		}).
			Style(s.Position(s.Absolute), s.Top(dip0), s.Left(dip0), s.Right(dip0), s.Bottom(dip0))
		ui.Box().AccessHidden(true).HitTest(outside).DragWindow().
			Style(s.Position(s.Absolute), s.Top(dip0), s.Left(dip0), s.Right(dip0), s.Dynamic(func() s.Attr {
				return s.Height(titleExtent(v.viewport.Get(), bar.Get().Height))
			}))
	})
}

func (v *desktopShell) details(anchors map[int64]ui.Element) {
	ui.DialogFor(v.inspecting, func(view appInspection, panel ui.Element) {
		id := view.id
		v.appDialog(panel, func() ui.Element {
			if v.page.Get() == pageMarket {
				return v.market.anchors[id]
			}
			return anchors[id]
		}, func() { v.inspecting.Set(appInspection{}) })
		panel.Style(detailFrame)
		initial := view.tab
		if initial == emptyString {
			initial = keyAppDetails
		}
		tab := ui.NewSignal(initial)
		current := ui.NewMemoFunc(func() *library.Card {
			cards := v.cards.Get()
			for i := range cards {
				if cards[i].ID == id {
					c := v.libraryCard(cards[i], v.prefs.Get().Library.IncludePrereleases)
					return &c
				}
			}
			return nil
		}, func(a, b *library.Card) bool { return a == b || reflect.DeepEqual(a, b) }).Get
		// Keep a selection across routine card updates, never across repository changes.
		type repository struct {
			path string
			id   int64
		}
		ui.DynamicOn(func() repository {
			if c := current(); c != nil && c.Problem != keyIdentityChanged {
				return repository{c.Repo, c.RepositoryID}
			}
			return repository{}
		}, func(repo repository) {
			v.appInspector(id, repo.id, repo.path, current, tab)
		})
	})
}

func (v *desktopShell) repoLink(repo string, disabled bool) {
	selectableLink(func() string { return repo }, func() { v.openPolicy(githubBaseURL + repo) }, s.Palette.TextMuted).
		Label(v.tr(keyOpenRepo)).Disabled(disabled).Tooltip(repo).
		Style(captionStyle, s.SingleLine(true), s.Background(insetColor), s.MinWidth(dip0), s.Shrink(flexUnit), s.Padding(dip4, dip6), s.Radius(dip6))
}

func (v *desktopShell) releaseAssetCount(r github.Release) string {
	return v.assetCountLabel(len(r.Assets))
}

func (v *desktopShell) assetCountLabel(count int) string {
	if count == singleItem {
		return v.tr(keyReleaseSingleAsset)()
	}
	return fmt.Sprintf(v.tr(keyReleaseAssetCount)(), count)
}

func (v *desktopShell) inspectorLink(release func() github.Release) {
	ui.Show(func() bool { return releaseURL(release()) != emptyString }, func() {
		v.ioAction(iconExternalLink, v.tr(keyReleaseGithub), func() { v.openPolicy(releaseURL(release())) }).Style(detailHeaderAction, s.Reverse(true))
	})
}

func (assets inspectorAssets) version(release func() github.Release) func() detailVersion {
	return ui.NewMemo(func() detailVersion {
		r := release()
		info := detailVersion{tag: r.Tag, published: r.PublishedAt, count: len(r.Assets)}
		if index := assets.ranking.Get(); index != nil {
			if len(index.rows) > emptyCount && index.rows[firstIndex].Recommended {
				info.installer = index.rows[firstIndex].Asset
			}
			var names []string
			for _, system := range marketSystems {
				if len(index.targets[prefixRelease+string(system.platform)]) != emptyCount {
					names = append(names, system.name)
				}
			}
			info.platforms = strings.Join(names, spacedSlash)
		}
		return info
	}).Get
}

func (v *desktopShell) releaseRecommendation(release func() github.Release, assets inspectorAssets, file github.Asset) {
	state := func() assetStatus { return assets.status(file) }
	v.detailRecommended(file, state, nil, func(st assetStatus) {
		v.startRecommendation(release(), file, st)
	})
}

func (v *desktopShell) startRecommendation(r github.Release, file github.Asset, st assetStatus) {
	switch {
	case st.state == downloader.StateCompleted:
		pick := v.releaseSelection(r, file)
		pick.Redownload = true
		v.downloadBatch([]downloader.Selection{pick})
	case st.available():
		v.downloadRelease(r, file)
	default:
		v.resumeReleaseAsset(r, file, st)
	}
}

func (v *desktopShell) appInspector(id, repositoryID int64, repo string, current func() *library.Card, tab *ui.Signal[string]) {
	selected := ui.NewSignal(librarySelection{})
	// Reapply changed matching rules to the selected historical release
	// without fetching it again or switching the user back to the head.
	type rematch struct {
		item    *app.CatalogItem
		release *github.Release
	}
	ui.Watch(func() rematch {
		s := selected.Get()
		if s.release != nil {
			if item := v.market.published()[repositoryID]; item != nil && !s.matches(item) {
				return rematch{item, s.release}
			}
		}
		return rematch{}
	}, func(job, _ rematch) {
		if job.item == nil {
			return
		}
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		v.work(func() {
			next := selectLibraryRelease(ctx, job.item, *job.release)
			v.post(func() {
				if ctx.Err() == nil && selected.Peek().release == job.release {
					selected.Set(next)
				}
			})
		})
	})
	request := ui.NewSignal(detailReleaseRequest{})
	release := func() github.Release {
		if r := selected.Get().release; r != nil {
			return *r
		}
		if c := current(); c != nil && c.Problem != keyIdentityChanged {
			return c.DisplayRelease()
		}
		return github.Release{}
	}
	shared := func() (*app.CatalogItem, *marketRelease) {
		if c := current(); c != nil {
			item := v.market.published()[repositoryID]
			if s := selected.Get(); s.market != nil && s.matches(item) && item.MatchesCard(*c) {
				return item, s.market
			}
			return v.market.libraryRelease(*c, release(), v.prefs.Get().Library.IncludePrereleases)
		}
		return nil, nil
	}
	assets := v.prepareInspectorAssets(release, func() *marketRelease { _, m := shared(); return m })
	configurable := func() bool { return subscriptionReady(current()) && v.app != nil && v.app.Store != nil }
	v.applicationDetail(appDetail{
		source: introLibrary,
		tab:    tab, id: repositoryID, repo: repo, card: current, version: assets.version(release),
		release: release, canSubscribe: configurable,
		refreshNotes: func() {
			loading := func() bool { return request.Get().tag != emptyString || v.progress.Get().Current == id }
			v.progressButton(iconRestart, v.tr(keyRefreshPage), loading, nil).Style(detailLinkAction).Disabled(func() bool { return loading() || v.running.Get() }).OnClick(func() {
				if r := selected.Peek().release; r != nil {
					request.Set(detailReleaseRequest{tag: r.Tag, refresh: true})
					return
				}
				v.runBatch(library.CheckRequest{ID: id, Manual: true, RefreshNotes: true})
			})
		},
		art: func() {
			ui.DynamicOn(current, func(c *library.Card) {
				if c != nil {
					v.appIconMenu(*c)
				}
			})
		},
		actions: func() {
			if repo != emptyString {
				v.appReleasePicker(repo, repositoryID, current, release, selected, request)
				v.inspectorLink(release)
			}
			ui.Show(func() bool { return current() != nil }, func() {
				checking := func() bool { return v.progress.Get().Current == id }
				v.progressButton(iconRestart, v.tr(keyRecheck), checking, nil).Style(detailHeaderAction).Disabled(v.running).OnClick(func() { v.batch(id, nil) })
			})
			iconButton(iconClose, v.tr(keyDismiss), func() { v.inspecting.Set(appInspection{}) }).Style(detailClose)
		},
		status: func() {
			ui.Show(func() bool { return tab.Get() != subTab }, func() {
				ui.DynamicOn(current, func(c *library.Card) {
					if c != nil {
						ui.DynamicOn(selected.Get, func(s librarySelection) { v.appReleaseStatus(*c, s.release, tab) })
					}
				})
			})
		},
		download: func(file github.Asset) {
			if file.Name == emptyString {
				if len(release().Assets) == emptyCount {
					ui.Text(v.tr(keyMarketNoFiles)).Style(captionStyle)
					return
				}
				v.detailReleaseTransfer(func() github.Release {
					r := release()
					r.RepositoryID = repositoryID
					r.Owner, r.Repo, _ = strings.Cut(repo, pathSlash)
					return r
				}, func() []github.Asset { return release().Assets }, func() {
					v.ioAction(keyDownload, v.tr(keyMarketDownload), func() {
						if item, m := shared(); m != nil {
							v.market.startQuick(item, m, nil)
							return
						}
						tab.Set(keyReleaseAssets)
					}).Style(detailPrimary).Disabled(v.market.busy)
				})
				return
			}
			v.releaseRecommendation(release, assets, file)
		},
		extra: func() {
			ui.DynamicOn(current, func(c *library.Card) {
				if c != nil {
					v.appOverview(*c)
				}
			})
		},
		files: func() {
			list := assets
			list.status = v.withAdmission(assets.status)
			v.releaseAssets(release, tab, list, assetDetail, nil)
		},
	})
	ui.Show(configurable, func() {
		c := ui.Untrack(current)
		v.subscriptionTab(c.ID, c.RepositoryID, tab, func() github.Release {
			if card := current(); card != nil && selected.Get().release == nil && card.Snapshot != nil {
				return github.Release{}
			}
			return release()
		})
	})
	ui.Show(func() bool { return current() != nil && tab.Get() == keyAppDetails }, func() { v.appControls(id, current) })
}

const appLatestTagFormat = "%s (%s)"

func (v *desktopShell) inspectorVersion(release func() github.Release, loading, latest func() bool) ui.Element {
	return v.progressButton(iconArrowDownS, func() string {
		if release().Tag != emptyString {
			if latest() && !release().LegacyOrder {
				return fmt.Sprintf(appLatestTagFormat, release().Tag, v.tr(keyLatestTag)())
			}
			return release().Tag
		}
		return v.tr(keyReleaseVersions)()
	}, loading, nil).Label(v.tr(keyReleaseVersions)).Style(controlStyle, s.Direction(s.Horizontal), s.Gap(dip4), s.Shrink(dip0), s.MaxWidth(dip185))
}

type detailReleaseRequest struct {
	tag     string
	refresh bool
}

func (v *desktopShell) appReleasePicker(repo string, repositoryID int64, current func() *library.Card, release func() github.Release, selected *ui.Signal[librarySelection], request *ui.Signal[detailReleaseRequest]) {
	owner, name, _ := strings.Cut(repo, pathSlash)
	// The selected tag and the official head can arrive in either order.
	ui.Watch(func() bool {
		r, c := selected.Get().release, current()
		return r != nil && c != nil && r.ID != unsetID && r.ID == c.Latest.ID && r.Tag == c.Latest.Tag
	}, func(isHead, _ bool) {
		if isHead {
			selected.Set(librarySelection{})
		}
	})
	loading := func() bool { return request.Get().tag != emptyString }
	trigger := v.inspectorVersion(release, loading, func() bool {
		c := current()
		return selected.Get().release == nil && c != nil && !v.versionStale(*c)
	}).Style(detailHeaderAction, s.Reverse(true))
	failed := func(err error) {
		// A missing alternative tag must not dismiss the release being read.
		tag := request.Peek().tag
		withdrawn := tag != emptyString && tag == release().Tag && errors.Is(err, github.ErrReleaseWithdrawn)
		if withdrawn || repositoryID != unsetID && (errors.Is(err, github.ErrSubscriptionIdentity) || github.ReleaseAccessDenied(err)) {
			// The dialog can hold a selected tag even for legacy downloads
			// without a repository ID.
			v.inspecting.Set(appInspection{})
			v.app.Library.Notify()
		}
		v.report(err)
	}
	v.releaseMenu(trigger, func() github.Release {
		return github.Release{Owner: owner, Repo: name, RepositoryID: repositoryID, Tag: release().Tag}
	}, nil, loading, func(item github.Release) {
		if c := current(); c != nil && c.Latest.Tag == item.Tag {
			selected.Set(librarySelection{})
			return
		}
		request.Set(detailReleaseRequest{tag: item.Tag})
	}, failed, func(list github.ReleaseListPage) {
		// The mixed head is already published by MenuReleases. Only
		// GitHub's latest endpoint can confirm a new stable release.
		c := current()
		if c == nil || repositoryID == unsetID || v.prefs.Peek().Library.IncludePrereleases {
			return
		}
		head := c.DisplayRelease()
		if !slices.ContainsFunc(list.Items, func(r github.Release) bool {
			return !r.Prerelease && app.NewerMenuRelease(r, head)
		}) {
			return
		}
		v.work(func() {
			_, err := v.app.LookupRepositoryRelease(v.ctx, github.Query{Owner: owner, Repo: name}, repositoryID, true)
			if err != nil {
				v.app.RecordEvent(eventReleaseList, err)
			}
			v.app.Library.Notify()
		})
	}, v.wideDetail)
	ui.Watch(request.Get, func(req, _ detailReleaseRequest) {
		tag := req.tag
		if tag == emptyString {
			return
		}
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		item := v.market.published()[repositoryID]
		v.work(func() {
			r, err := v.app.LookupRepositoryRelease(ctx, github.Query{Owner: owner, Repo: name, Tag: tag}, repositoryID, req.refresh)
			var selection librarySelection
			if err == nil {
				selection = selectLibraryRelease(ctx, item, r)
			}
			v.post(func() {
				if ctx.Err() != nil {
					return
				}
				defer request.Set(detailReleaseRequest{})
				if err != nil {
					if req.refresh && github.CanReuseRelease(ctx, err) {
						current := release()
						current.Fallback = true
						previous := selected.Peek()
						previous.release = &current
						selected.Set(previous)
					}
					failed(err)
					return
				}
				selected.Set(selection)
			})
		})
	})
}

func (v *desktopShell) appReleaseStatus(c library.Card, selected *github.Release, tab *ui.Signal[string]) {
	r := c.DisplayRelease()
	if selected != nil {
		r = *selected
	}
	available := r.Tag != emptyString && c.Problem != keyIdentityChanged
	showHeading := available && (selected != nil || r.Prerelease)
	showSource := func() bool {
		return available && tab.Get() != keyReleaseNotes && (selected != nil || r.Cached && v.versionStale(c))
	}
	showProblem := selected == nil && (c.Problem != emptyString || c.Candidate != emptyString)
	ui.Row().Hidden(func() bool { return !showHeading && !showProblem && !showSource() }).Style(flexible, s.Align(s.Center), s.Justify(s.End), s.Gap(dip8)).Children(func() {
		if showHeading {
			ui.Text(func() string {
				if selected != nil {
					return v.releaseKind(r) + doubleSpace + r.Tag
				}
				return v.versionLabel(c) + doubleSpace + r.Tag
			}).Selectable().Style(detailBadgeStyle(accentText, panelColor), s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
		}
		ui.Show(showSource, func() {
			ui.Text(func() string { return v.releaseSource(r) }).Style(captionStyle, s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
		})
		if showProblem {
			key := c.Problem
			if key == emptyString {
				key = keyPendingVersion
			}
			ui.Text(v.tr(key)).Style(captionStyle, s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
		}
	})
}

func (v *desktopShell) appOverview(c library.Card) {
	if !c.Checked.IsZero() {
		v.detailValue(keyLastChecked, date(c.Checked))
	}
	if len(c.History) != emptyCount {
		detailSectionGap()
		ui.Text(v.tr(keyHistory)).Style(headingStyle, s.FontSize(fontSize13))
		for _, h := range c.History {
			v.historyRow(h)
		}
	}
}

func (v *desktopShell) appControls(id int64, current func() *library.Card) {
	draft := ui.NewSignal[*categoryEdit](nil)
	ui.Row().Style(rowStyle, s.Shrink(dip0), s.Justify(s.End), s.Gap(dip6)).Children(func() {
		action := s.Of(detailFlat, quietButtonStyle, s.Height(dip36), s.FontSize(fontSize13), s.Padding(dip0, dip10), s.Shrink(dip0), s.Radius(dip8))
		ui.Show(v.categories.showPins, func() {
			v.appToggle(id, func() (string, string) {
				if c := current(); c != nil && c.Pinned {
					return keyUnpinApp, keyAppUnpinned
				}
				return keyPinApp, keyAppPinned
			}).Style(action, s.Width(dip96))
		})
		v.appToggle(id, func() (string, string) {
			if c := current(); c != nil && !c.Tracking {
				return keyResumeTracking, keyChecksResumed
			}
			return keyStopTracking, keyChecksPaused
		}).Style(action, s.Width(func() float32 {
			if v.language.Get() == languageEnglish {
				return dip192
			}
			return dip116
		})).Tooltip(func() string {
			if c := current(); c != nil && c.Tracking {
				return v.tr(keyStopTrackingHint)()
			}
			return emptyString
		})
		v.categories.picker(func() int64 {
			if c := current(); c != nil {
				return c.CategoryID
			}
			return unsetID
		}, func(id int64) {
			if c := current(); c != nil {
				v.categories.move([]library.Card{*c}, id, false)
			}
		}, dip208, v.categories.busy.Get, draft, detailSoftControl, s.Background(panelColor), s.Height(dip36))
		v.ioButton(v.tr(keyRemoveApp), func() { v.removeApp(id) }).Style(controlStyle, action, s.TextColor(s.Palette.Danger)).Tooltip(v.tr(keyRemoveAppHint))
	})
}

// The menu and inspector share a single undo token. A later pin command
// invalidates the previous action before its worker can publish a stale toast.
func (v *desktopShell) changeApp(id int64, key string, done func(bool)) {
	pin := key == keyPinApp || key == keyUnpinApp
	if pin {
		if v.pinBusy[id] {
			return
		}
		v.pinBusy[id] = true
		v.pinVersion++
		v.window.CloseToast(keyUndoPin)
	}
	version := v.pinVersion
	v.work(func() {
		err := v.app.Library.Change(v.ctx, id, key)
		if err != nil {
			v.report(err)
		} else if key == keyResumeTracking {
			v.app.Wake()
		}
		v.post(func() {
			if pin {
				delete(v.pinBusy, id)
				if err == nil && version == v.pinVersion {
					for _, card := range v.cards.Peek() {
						if card.ID == id {
							v.pinUndo(id, version, key, card.Name())
							break
						}
					}
				}
			}
			if done != nil {
				done(err == nil)
			}
		})
	})
}

func (v *desktopShell) pinUndo(id int64, version uint64, key, name string) {
	title, opposite := keyPinChanged, keyUnpinApp
	if key == keyUnpinApp {
		title, opposite = keyUnpinChanged, keyPinApp
	}
	v.window.AddToast(ui.Toast{ID: keyUndoPin, Title: fmt.Sprintf(v.tr(title)(), name), Type: statusSuccess, Timeout: librarySeconds5 * time.Second, Action: v.tr(keyUndoPin)(), OnAction: func() {
		if version != v.pinVersion || v.pinBusy[id] {
			return
		}
		v.pinBusy[id] = true
		v.work(func() {
			err := v.app.Library.Change(v.ctx, id, opposite)
			if err != nil {
				v.report(err)
			}
			v.post(func() {
				delete(v.pinBusy, id)
				if version != v.pinVersion {
					return
				}
				if err != nil {
					v.pinUndo(id, version, key, name)
					return
				}
				v.pinVersion++
			})
		})
	}})
}

// Fast local writes should not flash a spinner over the action label.
func (v *desktopShell) appToggle(id int64, action func() (string, string)) ui.Element {
	label := func() string {
		key, _ := action()
		return v.tr(key)()
	}
	result, done := v.buttonResult()
	slow := ui.NewSignal(false)
	pending := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	})
	return v.renderProgress(emptyString, label, slow.Get, result, noProgress).Busy(pending.Get).Style(controlStyle, s.Dynamic(func() s.Attr {
		if result.Get() != emptyString {
			return s.TextColor(s.Palette.Success)
		}
		return s.TextColor(s.Palette.Text)
	})).OnClick(func() {
		if v.app == nil || cancel != nil || result.Peek() != emptyString {
			return
		}
		key, success := action()
		if v.pinBusy[id] {
			return
		}
		pending.Set(true)
		cancel = v.window.After(delayMillis250*time.Millisecond, func() { slow.Set(true) })
		v.changeApp(id, key, func(ok bool) {
			if cancel == nil {
				return
			}
			cancel()
			cancel = nil
			pending.Set(false)
			slow.Set(false)
			if ok {
				done(success)
			}
		})
	})
}

func (v *desktopShell) historyRow(h store.History) {
	ui.Row().Style(rowStyle, s.Padding(dip4, dip0)).Children(func() {
		ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
			ui.Text(orDash(h.Tag)+tripleSpace+filepath.Base(h.Path)).Selectable().Style(bodyStyle, s.SingleLine(true)).Tooltip(h.Path)
			if h.CatalogOrigin != emptyString {
				ui.Text(func() string {
					return v.catalogLabel(h.CatalogOrigin, h.ExpectedSHA256 != emptyString && strings.EqualFold(h.ExpectedSHA256, h.FinalSHA256))
				}).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			}
			ui.Text(func() string {
				key := keyUnverified
				if h.Verified {
					key = keyVerified
				}
				return date(h.CompletedAt) + tripleSpace + v.tr(key)()
			}).Style(captionStyle)
		})
		iconButton(iconFolder, v.tr(keyShowFile), func() { v.showFile(h.Path) })
	})
}

const (
	descriptionTailRunes = 12
	designSearch         = "tuxingsheji txsj"
	developmentSearch    = "kaifagongju kfgj"
	disableAnimation     = -1
	ellipsis             = "…"
	iconRasterSize       = 128
	librarySeconds5      = 5
	maxAnimatedCards     = 128
	maxDescriptionRunes  = 24
	maxSVGSize           = 2048
	mediaSearch          = "yingyinyule yyyl"
	million              = 1000000
	minIconAspect        = .8

	networkSearch      = "wangluogongju wlgj"
	overflowByte       = 1
	pixelAlphaIndex    = 3
	pixelStride        = 4
	productivitySearch = "xiaolvgongju xlgj"
	systemSearch       = "xitonggongju xtgj"
	thousand           = 1000
)
