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
	order, err := v.app.Library.AppOrder(v.ctx)
	if err != nil {
		v.report(err)
	} else {
		v.post(func() { v.categories.customOrder.Set(order) })
	}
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
		policy := v.app.Preferences().Library
		revision := v.categories.revision.Load()
		cards, err := v.app.Library.Cards(v.ctx, policy)
		if err != nil {
			v.report(err)
			continue
		}
		view := v.marketView.Load()
		if err := v.app.ShareMarketSnapshots(v.ctx, view, cards, policy.IncludePrereleases); err != nil {
			v.report(err)
		}
		library.IndexTargets(cards, previous)
		tracked := prepareTrackedMarketReleases(v.ctx, view, cards, policy.IncludePrereleases, previousMarket)
		previousMarket = tracked
		previous = cards
		recent, err := v.app.Recent(v.ctx)
		if err != nil {
			v.report(err)
			continue
		}
		v.post(func() {
			if policy.IncludePrereleases != v.app.Preferences().Library.IncludePrereleases {
				return
			}
			if v.categories.revision.Load() != revision || view != v.marketView.Load() {
				v.app.Library.Notify()
				return
			}
			v.cardView = view
			v.market.tracked = tracked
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
	toast := ui.Toast{ID: libraryQuotaEvent, Type: fieldError, Title: message, Timeout: toastSeconds6 * time.Second}
	if !now.Active {
		toast.Title += lineBreak + v.tr(keyQuotaLogin)()
		toast.Action = v.tr(keyQuotaSettings)()
		toast.OnAction = func() { v.openSettings(accountTab) }
	}
	v.window.AddToast(toast)
}

func (v *desktopShell) batch(id int64, afterAdd *github.ReleaseCheck) {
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
		request := library.CheckRequest{ID: id, Manual: true, AfterAdd: afterAdd}
		err := v.app.Library.CheckWithSubscriptions(ctx, v.app.Preferences().Library, request, func(p library.Progress) {
			final = p
			v.post(func() { v.progress.Set(p) })
		}, func(ctx context.Context) error {
			return v.app.CheckSubscriptions(ctx, id, true, v.subscriptions, time.Now().UTC())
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
					v.report(mygo.Shell.OpenPath(dir))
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
	art := iconControl(v.tr(keyManageIcon), nil).Style(titleButtonStyle, s.Width(dip42), s.Height(dip42),
		s.Padding(dip0, dip2, dip2, dip0), s.Margin(dip0, dip6, dip0, dip0), s.Radius(dip10), s.Pressed(s.Shadow(s.BoxShadow{})))
	art.Children(func() {
		cardArt(c, v.watchArt(c, func() bool { return v.inspecting.Get().id == c.ID }))
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Right(dip0), s.Bottom(dip0),
			s.Width(dip17), s.Height(dip17), s.Radius(dip9), hairline, s.Background(pair(whiteHex, hex303643)),
			s.Shadow(s.BoxShadow{Y: dip1, Blur: dip3, Color: pair(hex00000024, hex00000050)}),
			s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.Must(iconMore)).Style(s.Width(dip14), s.Height(dip14))
		})
	})
	libraryMenu(art.MenuBase(ui.NewSignal(false)), func(m *ui.MenuParts) {
		menuAction(m, v.tr(keyChangeIcon)(), iconFolder).OnClick(func() { v.chooseArt(c, false) })
		menuAction(m, v.tr(keyAutoIcon)(), iconRestart).OnClick(func() { v.chooseArt(c, true) })
	}, ui.Placement{Side: ui.SideBottom, Offset: dip5})
}

func (v *desktopShell) chooseArt(c library.Card, reset bool) {
	if v.app == nil {
		return
	}
	title := v.tr(keyChangeIcon)()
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
		icon catalog.ProjectIcon
	}
	ui.Watch(func() artwork {
		a := artwork{show: visible()}
		if a.show && v.market != nil {
			if view := v.market.view.Get(); view != nil {
				a.icon = view.Icons[c.RepositoryID]
			}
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
			return
		}
		ctx, cancel := context.WithCancel(v.ctx)
		lease.cancel = cancel
		art := a.icon
		v.background(func() {
			icons := v.app.Library.Icons
			var data []byte
			var err error
			if !cacheOnly && art.Data != emptyString && c.Problem != keyIdentityChanged && len(c.History) != emptyCount {
				// Check the downloaded package before falling back to the store.
				// An empty branch keeps this lookup local, even on a cache miss.
				local := c
				local.Metadata.DefaultBranch = emptyString
				data, err = icons.RefreshVisible(ctx, local, renderProjectSVG)
			} else if entryID != unsetID {
				data, err = icons.Load(ctx, entryID, repo)
			}
			if len(data) == emptyCount && art.Data != emptyString && ctx.Err() == nil {
				data, err = art.Bytes()
				if err == nil && art.SVG {
					var img image.Image
					img, err = renderProjectSVG(data)
					if err == nil {
						v.setArt(ctx, key, ui.NewBitmap(img), lease)
						return
					}
				}
			}
			if err != nil && ctx.Err() == nil {
				v.app.RecordEvent(eventLoadIcon, err)
			} else if len(data) > emptyCount && ctx.Err() == nil {
				v.putArt(ctx, key, data, lease)
			}
			if cacheOnly || art.Data != emptyString || c.Problem == keyIdentityChanged || ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(delayMillis400 * time.Millisecond):
			}
			data, err = icons.RefreshVisible(ctx, c, renderProjectSVG)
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

func (v *desktopShell) art(c library.Card) {
	cardArt(c, v.watchArt(c, func() bool { return v.page.Get() == pageLibrary }))
}

func cardArt(c library.Card, bitmap func() *ui.Bitmap) {
	inspectorArt(c.Name(), bitmap)
}

func inspectorArt(name string, bitmap func() *ui.Bitmap) {
	ui.Box().IgnoreInput(true).Style(s.Width(dip40), s.Height(dip40), s.Justify(s.Center), s.Align(s.Center), s.Shrink(dip0)).Children(func() {
		ui.Show(func() bool { return bitmap() != nil }, func() {
			ui.Image(func() ui.ImageSource { return bitmap() }).Style(s.Width(dip36), s.Height(dip36))
		}, func() {
			ui.Text(strings.ToUpper(string([]rune(name + questionMark)[firstIndex]))).Style(s.FontSize(fontSize20), s.FontWeight(s.Semibold), s.TextColor(accentText))
		})
	})
}

// Reserve 6 DIP per side inside each grid cell.
const (
	appCellWidth  = dip300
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
							v.window.AddToast(ui.Toast{ID: keyAddRepo, Title: v.tr(keyAppExists)()})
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

func (v *desktopShell) libraryCard(c library.Card) library.Card {
	i := v.market.published()[c.RepositoryID]
	matched := i != nil && i.MatchesCard(c)
	if c.Snapshot != nil && (!matched || v.cardView != v.market.view.Get() || !i.MatchesTracking(v.prefs.Get().Library.IncludePrereleases)) {
		c.Snapshot = nil
		if len(c.History) != emptyCount {
			c.State = keyUnknownVersion
		}
	}
	if matched {
		c = v.market.sharedCard(i, c)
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
		ui.Watch(order.Get, func(now, _ string) { w.Order = now })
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
		y                  float32
		index, cols, limit int
	}
	offsets := make(map[viewKey]position)
	currentView := func() viewKey {
		return viewKey{a.active.Get(), filter.Get(), order.Get(), a.target(), strings.TrimSpace(search.Get()) != emptyString}
	}
	scoped := ui.NewMemoFunc(func() []library.Card {
		id := a.active.Get()
		cards := v.cards.Get()
		var out []library.Card
		for _, c := range cards {
			if id >= unsetID && c.CategoryID != id {
				continue
			}
			out = append(out, v.libraryCard(c))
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
			Pinned:     a.active.Get() == pinnedApps || filter.Get() == keyPinned,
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
	columns := v.appGridColumns
	lastView := currentView()
	lastQuery := search.Peek()
	keepDropPosition := false
	ui.WatchFunc(filtered, func(cards, before []library.Card) {
		next := currentView()
		query := search.Peek()
		cols := columns()
		y := scroll.Y()
		index := max(firstIndex, int(y/appCellPitch)*cols)
		pos := position{y: y, index: index, cols: cols, limit: pages.limit.Peek()}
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
			target += float32(i/cols-pos.index/pos.cols) * appCellPitch
		}
		if target != y {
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
			stackTabs := func() bool {
				minWidth := float32(dip1024)
				if v.language.Get() == languageEnglish {
					minWidth = dip1100
				}
				return a.narrow() || v.layout.Get().width-categoryRailWidth-categoryRailGap < minWidth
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

				ui.Show(func() bool { return a.active.Get() >= uncategorizedID }, func() {
					selectKey(v, filter, []string{keyLibraryAll, keyAvailable, keyPinned}, keyCategoryFilter)
				})
				selectKey(v, order, []string{keyByAdded, keyByRelease, keyByStars, keyByName, keyByCustom}, keySortOrder)
			})
			ui.Show(func() bool { return len(filtered()) == emptyCount }, func() {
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
						cards = filtered()
					}
					return cards[:min(len(cards), pages.limit.Get())]
				}
				var press mygo.Point
				grid := ui.GridView(items, func(c library.Card) int64 { return c.ID }, func(c library.Card, row ui.ListRow) {
					libraryMenu(ui.ContextMenuBase(row.Element(), ui.NewSignal(false)), func(m *ui.MenuParts) { a.cardMenu(m, c) })
					// Inset the panel so empty and populated cells have equal flex bases.
					// Override GridView's accent fill and inherited white text on selection.
					// Move the cell's clip with the card during a reorder.
					row.Element().Style(s.Padding(dip0), s.Background(s.Transparent), s.TextColor(s.Palette.Text), preview.motion(c.ID))
					ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(dip6)).Children(func() {
						panel := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), a.sourceOpacity(c.ID))
						panel.Children(func() {
							tilt, shift := motion(c.ID, row)
							frame := ui.Box().IgnoreInput(true).Style(panelStyle, s.Position(s.Absolute), s.Left(dip0), s.Top(dip0), s.Height(s.Fill), tilt,
								s.When(func() bool {
									return row.Selected() && (!a.organizing.Get() || a.grid.Focused())
								}, s.BorderColor(accentText)))
							v.cardContent(c, func() bool { return filter.Get() == keyLibraryAll && a.active.Get() == allCategories }, shift, nil)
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
				}).CellSize(appCellWidth, appCellHeight).Select(cursor).ItemLabel(func(c library.Card) string { return c.Name() }).OnActivate(func(c library.Card) {
					if a.organizing.Peek() {
						a.selectCard(c.ID, v.window.Modifiers())
						return
					}
					v.inspecting.Set(appInspection{id: c.ID})
				}).Style(pageFill, s.Gap(appCellGap), s.Dynamic(func() s.Attr {
					return v.layout.Get().edgeScroll(v.appGridWidth(), dip0, dip0)
				}))
				a.grid = grid.Element
				a.bindCardOrder(preview, scroll, columns, func(ids []int64) {
					keepDropPosition = true
					a.customOrder.Set(ids)
					order.Set(keyByCustom)
				})
				if v.win != nil && desktopCardDrag {
					grid.OnPressInside(func() { press = mygo.Screen.CursorScreenPoint() })
				}
				pages.track(grid.Element, v)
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
						step := max(singleColumn, int(grid.Bounds().H/appCellPitch)) * cols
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

func (v *desktopShell) favoriteStamp() {
	ink := pair(hexD13415, hexFF977D)
	frame := s.Of(hairline, s.BorderColor(ink), s.Align(s.Center), s.Justify(s.Center))
	ui.Box().IgnoreInput(true).Style(frame, s.Position(s.Absolute), s.Left(dip15), s.Top(dip13),
		s.Width(dip96), s.Height(dip96), s.Radius(dip12), s.Rotate(-dip12), s.Opacity(ratio0p14)).Children(func() {
		ui.Box().Style(frame, s.Width(dip88), s.Height(dip88), s.Radius(dip8)).Children(func() {
			ui.Text(v.tr(keyFavoriteStamp)).Style(s.TextColor(ink), s.FontWeight(s.Bold), s.Dynamic(func() s.Attr {
				if v.language.Get() == languageEnglish {
					return s.FontSize(fontSize36)
				}
				return s.Of(s.FontSize(fontSize72), s.Y(-dip4))
			}))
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

func (v *desktopShell) cardVersions(c library.Card, fill s.Color, label func() string) {
	r := c.DisplayRelease()
	ui.Row().Style(rowStyle, s.Radius(dip11), s.Height(dip56), s.Background(fill), s.Padding(dip0, dip10), s.Shrink(dip0)).Children(func() {
		ui.Column().Style(flexible, s.Gap(dip3)).Children(func() {
			ui.Text(v.tr(keyLibraryDownloaded)).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			ui.Text(orDash(c.Last().Tag)).Style(versionStyle).TooltipTruncated()
		})
		if c.State == keyDownloadedLatest && c.Last().Tag == r.Tag {
			ui.Text(v.tr(keyLibrarySame)).Style(badgeStyle(s.Palette.TextMuted, separatorColor))
		} else if len(c.History) != emptyCount && r.Tag != emptyString {
			ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip18), s.Height(dip18), s.TextColor(accentText))
		}
		ui.Column().Style(flexible, s.Gap(dip3), s.Align(s.End)).Children(func() {
			ui.Text(label).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			ui.Text(orDash(r.Tag)).Style(versionStyle).TooltipTruncated()
		})
	})
}

func (v *desktopShell) cardMore(name string, menu func(*ui.MenuParts)) {
	more := iconButton(iconMore, func() string { return fmt.Sprintf(v.tr(keyCategoryMore)(), name) }, nil).Style(s.Width(dip28), s.Height(dip28), s.Margin(-dip2, -dip5, dip0, dip0), s.Padding(dip6), s.TextColor(s.Palette.TextMuted))
	libraryMenu(more.MenuBase(ui.NewSignal(false)), menu, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip4})
}

func (v *desktopShell) cardInfo(open func()) ui.Element {
	return iconControl(v.tr(keyAppDetails), open).Style(controlStyle, s.Padding(dip0), s.Width(dip36), s.Height(dip36), s.Radius(dip10)).Children(func() {
		ui.Icon(icons.Must(iconInformation)).Style(s.Width(dip18), s.Height(dip18))
	})
}

func (v *desktopShell) cardContent(c library.Card, allApps func() bool, shift s.Attr, preview *movingCard) {
	update := c.State == keyUpdateAvailable
	checking := func() bool { return v.progress.Get().Current == c.ID }
	open := func() {
		if mods := v.window.Modifiers(); mods&(ui.Cmd|ui.Shift) != noModifiers {
			v.categories.selectCard(c.ID, mods)
			return
		}
		v.inspecting.Set(appInspection{id: c.ID})
	}
	gold := pair(hexA75A00, hexFFCA76)
	star := func() {
		ui.Icon(icons.Must(iconStar)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(gold), s.Shrink(dip0))
	}
	// Include the half-pixel border now painted by the separate frame.
	panel := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(float32(dip15p5), dip16p5), s.Gap(dip10), shift)
	panel.OnClick(func() {
		if mods := v.window.Modifiers(); !v.categories.organizing.Peek() && mods&(ui.Cmd|ui.Shift) != noModifiers {
			v.categories.selectCard(c.ID, mods)
		}
	})
	panel.Children(func() {
		if c.Pinned {
			ui.Show(allApps, v.favoriteStamp)
		}
		ui.Row().Style(rowStyle, s.Gap(dip4), s.Height(dip40), s.Align(s.Start), s.Shrink(dip0)).Children(func() {
			ui.Button(emptyString).Label(c.Repo).IgnoreInput(v.categories.organizing).Style(titleButtonStyle, s.Padding(dip0), flexible, s.Height(dip40), s.Gap(dip7), s.Align(s.Start)).OnClick(open).Children(func() {
				if preview != nil {
					cardArt(c, func() *ui.Bitmap { return preview.icon })
				} else {
					v.art(c)
				}
				ui.Column().Style(flexible, s.Gap(dip1), s.Height(dip40), s.Justify(s.Center)).Children(func() {
					ui.Row().Style(rowStyle, s.Gap(dip5)).Children(func() {
						ui.Text(c.Name()).Style(headingStyle, s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
						if c.Pinned {
							ui.Show(func() bool { return !allApps() }, star)
						}
						space()
						ui.Text(func() string {
							if checking() {
								return v.tr(keyLibraryChecking)()
							}
							if c.Problem == keyTrackingPaused || c.Problem == keyIdentityChanged {
								return v.tr(c.Problem)()
							}
							if c.Candidate != emptyString || c.Problem != emptyString && !update {
								return v.tr(keyLibraryPending)()
							}
							return v.tr(c.State)()
						}).Style(badgeStyle(s.Palette.TextMuted, insetColor), s.Padding(dip2, dip5), s.MaxWidth(dip118), s.Dynamic(func() s.Attr {
							switch {
							case checking(), c.Problem == keyTrackingPaused, c.Problem == keyIdentityChanged:
								return s.Of()
							case c.Candidate != emptyString || c.Problem != emptyString && !update:
								return s.Of(s.TextColor(gold), s.Background(pair(hexFFF0CF, hex513918)))
							case update:
								return s.Of(s.TextColor(accentText), s.Background(pair(hexE9EFFF, hex11264D)))
							case c.State == keyDownloadedLatest:
								return s.Of(s.TextColor(s.Palette.Success), s.Background(pair(hexD8F5E5, hex123C31)))
							}
							return s.Of()
						})).TooltipTruncated()
					})
					ui.Text(c.Repo).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
				})
			})
			if c.Subscribed {
				ui.Text(v.tr(keySubRecurring)).Style(captionStyle, s.TextColor(accentText), s.Shrink(dip0))
			}
			ui.Show(func() bool { return !v.categories.organizing.Get() }, func() {
				v.cardMore(c.Name(), func(m *ui.MenuParts) { v.categories.cardMenu(m, c) })
			})
		})
		ui.Text(func() string { return renderEmoji(v.cardDescription(c)) }).Style(bodyStyle, s.TextColor(s.Palette.TextMuted), s.LineHeight(dip16/bodyFontSize), s.Height(dip48), s.MaxLines(dip3)).TooltipTruncated()
		// The third line's descenders extend below the description's line box.
		meta := ui.Row().Style(rowStyle, s.Gap(dip4), s.Margin(dip6, dip0, dip0, dip0))
		metaSize := meta.Size()
		compact := func() bool { return metaSize.Get().Width < dip320 }
		meta.Children(func() {
			star()
			ui.Text(starCount(c.Metadata.Stars)).Style(captionStyle, s.Font(monospaceFont), s.Shrink(dip0))
			if c.Metadata.Language != emptyString {
				ui.Box().Style(s.Width(dip7), s.Height(dip7), s.Radius(dip4), s.Background(accentText), s.Shrink(dip0), s.Margin(dip0, dip0, dip0, dip5))
				ui.Text(c.Metadata.Language).Style(captionStyle, s.SingleLine(true), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
			}
			v.categories.cardCategory(c, compact)
			space()
			var stamp, label string
			switch {
			case c.Problem == keyRefreshFailed && c.Latest.Tag != emptyString:
				label = keyLibraryRetained
			case c.Problem != emptyString && c.Problem != keyTrackingPaused:
				label = c.Problem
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
			}).Style(captionStyle, s.SingleLine(true), s.Shrink(dip0), s.MaxWidth(dip126), s.When(compact, s.MaxWidth(dip80)), s.Dynamic(func() s.Attr {
				if checking() {
					return s.TextColor(accentText)
				}
				if c.Problem == keyRefreshFailed || c.Problem == keyIdentityChanged {
					return s.TextColor(s.Palette.Danger)
				}
				return s.Of()
			})).Tooltip(full)
		})
		v.cardVersions(c, insetColor, func() string { return v.versionLabel(c) })
		ui.Show(v.categories.organizing.Get, func() { v.categories.cardSelection(c, preview != nil) }, func() {
			ui.Row().Style(rowStyle, s.Height(dip36), s.Shrink(dip0)).Children(func() {
				action := s.Of(flexible, s.Height(dip36), s.Radius(dip10))
				label := keySeeVersions
				style := s.Of(controlStyle, hairline)
				if update {
					label, style = keyDownloadUpdate, primaryStyle
				}
				version := appInspection{id: c.ID, tab: keyReleaseAssets}
				inspect := func() { v.inspecting.Set(version) }
				v.inlineDownload(func() progressSample {
					if c.Problem == keyIdentityChanged {
						return progressSample{}
					}
					r := c.DisplayRelease()
					return v.releaseTransfer(c.RepositoryID, c.Repo, r.Tag, r.ID, nil)
				}, action, inspect, func() {
					trigger := ui.Button(v.tr(label)).Style(style, action).Disabled(c.Problem == keyIdentityChanged).OnClick(inspect)
					// A refresh can replace the original focus target mid-dialog.
					if current := v.inspecting.Peek(); current.id == c.ID && current.tab != emptyString {
						ui.Watch(v.inspecting.Get, func(now, prev appInspection) {
							if prev == current && now.id == unsetID && v.page.Peek() == pageLibrary {
								trigger.Focus()
							}
						})
					}
				})
				v.cardInfo(open)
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
	remove bool
	id     int64
	tab    string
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
		initial := view.tab
		if initial == emptyString {
			initial = keyAppDetails
		}
		tab := ui.NewSignal(initial)
		current := ui.NewMemoFunc(func() *library.Card {
			cards := v.cards.Get()
			for i := range cards {
				if cards[i].ID == id {
					c := v.libraryCard(cards[i])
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
	ui.Button(emptyString).Label(v.tr(keyOpenRepo)).Style(quietButtonStyle, s.Background(insetColor), s.MinWidth(dip0), s.Shrink(flexUnit), s.Height(dip24), s.Padding(dip0, dip6)).
		Tooltip(repo).Disabled(disabled).OnClick(func() { v.openPolicy(githubBaseURL + repo) }).Children(func() {
		ui.Text(repo).Style(captionStyle, s.MinWidth(dip0), s.Shrink(flexUnit), s.SingleLine(true))
	})
}

func (v *desktopShell) inspectorTabs(keys []string, tab *ui.Signal[string]) {
	horizontalScroll(ui.Row()).Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(downloadTabsStyle, s.Padding(dip2), s.Height(dip28), s.Radius(dip9), s.Shrink(dip0), s.AlignSelf(s.Start)).Children(func() { v.tabStrip(keys, tab, compactTabs) })
}

func (v *desktopShell) releaseAssetCount(r github.Release) string {
	if len(r.Assets) == singleItem {
		return v.tr(keyReleaseSingleAsset)()
	}
	return fmt.Sprintf(v.tr(keyReleaseAssetCount)(), len(r.Assets))
}

func (v *desktopShell) inspectorHeading(name, repo string, disabled bool, release func() github.Release, badge func() string) {
	ui.Column().Style(flexible, s.Gap(dip5)).Children(func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(name).Hidden(func() bool {
				return v.page.Get() == pageRelease && readingWidth(v.viewport.Get()) < dip800 && strings.HasSuffix(repo, pathSlash+name)
			}).Style(dialogTitleStyle, s.MinWidth(dip0), s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
			v.repoLink(repo, disabled)
			ui.Text(badge).Hidden(func() bool { return release().Tag == emptyString }).Style(badgeStyle(s.Palette.Success, pair(hexD8F5E5, hex123C31)), s.MaxWidth(dip125)).TooltipTruncated()
		})
		ui.Text(func() string {
			r := release()
			if r.Tag == emptyString {
				return v.tr(keyUnknownVersion)()
			}
			parts := []string{v.releaseAssetCount(r)}
			if !r.PublishedAt.IsZero() {
				parts = append([]string{v.tr(keyReleaseDate)() + singleSpace + date(r.PublishedAt)}, parts...)
			}
			return strings.Join(parts, spacedSlash)
		}).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
	})
}

func (v *desktopShell) inspectorLink(release func() github.Release, icon string) {
	ui.Show(func() bool { return releaseURL(release()) != emptyString }, func() {
		button := v.ioAction(icon, v.tr(keyReleaseGithub), func() { v.openPolicy(releaseURL(release())) }).Style(controlStyle)
		if icon != emptyString {
			button.Style(projectActionStyle)
		}
	})
}

func (v *desktopShell) appInspector(id, repositoryID int64, repo string, current func() *library.Card, tab *ui.Signal[string]) {
	selected := ui.NewSignal[*github.Release](nil)
	release := func() github.Release {
		if r := selected.Get(); r != nil {
			return *r
		}
		if c := current(); c != nil && c.Problem != keyIdentityChanged {
			return c.DisplayRelease()
		}
		return github.Release{}
	}
	ui.Row().Style(rowStyle, s.Gap(dip4), s.MinHeight(dip50), s.Shrink(dip0)).Children(func() {
		ui.DynamicOn(current, func(c *library.Card) {
			if c != nil {
				v.appIconMenu(*c)
				v.inspectorHeading(c.Name(), c.Repo, c.Problem == keyIdentityChanged, release, func() string { return release().Tag })
			}
		})
		if repo != emptyString {
			v.appReleasePicker(repo, repositoryID, current, release, selected, tab)
			v.inspectorLink(release, emptyString)
		}
		ui.Show(func() bool { return current() != nil }, func() {
			checking := func() bool { return v.progress.Get().Current == id }
			v.progressButton(emptyString, v.tr(keyRecheck), checking, nil).Style(controlStyle).Disabled(v.running).OnClick(func() { v.batch(id, nil) })
		})
		iconButton(iconClose, v.tr(keyDismiss), func() { v.inspecting.Set(appInspection{}) })
	})
	v.appTabs(current, tab, release, selected)
	ui.Show(func() bool {
		return current() != nil && tab.Get() != subTab && (tab.Get() == keyAppDetails || release().Tag == emptyString)
	}, func() { v.appControls(id, current) })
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

func (v *desktopShell) appReleasePicker(repo string, repositoryID int64, current func() *library.Card, release func() github.Release, selected *ui.Signal[*github.Release], tab *ui.Signal[string]) {
	owner, name, _ := strings.Cut(repo, pathSlash)
	request := ui.NewSignal(emptyString)
	loading := func() bool { return request.Get() != emptyString }
	trigger := v.inspectorVersion(release, loading, func() bool {
		c := current()
		return selected.Get() == nil && c != nil && !v.versionStale(*c)
	})
	show := func(r *github.Release) {
		selected.Set(r)
		if tab.Peek() == subTab {
			return
		}
		if strings.TrimSpace(release().Body) == emptyString {
			tab.Set(keyReleaseAssets)
		} else if tab.Peek() == keyAppDetails {
			tab.Set(keyReleaseNotes)
		}
	}
	failed := func(err error) {
		if repositoryID != unsetID && (errors.Is(err, github.ErrSubscriptionIdentity) || github.ReleaseAccessDenied(err)) {
			// The persisted revocation cannot clear a selected tag held by this
			// dialog. Drop it before the next library snapshot arrives.
			v.inspecting.Set(appInspection{})
			v.app.Library.Notify()
		}
		v.report(err)
	}
	v.releaseMenu(trigger, func() github.Release {
		return github.Release{Owner: owner, Repo: name, RepositoryID: repositoryID, Tag: release().Tag}
	}, nil, loading, func(item github.Release) {
		if c := current(); c != nil && c.Latest.Tag == item.Tag {
			show(nil)
			return
		}
		request.Set(item.Tag)
	}, failed, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip5})
	ui.Watch(request.Get, func(tag, _ string) {
		if tag == emptyString {
			return
		}
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		v.work(func() {
			r, err := v.app.LookupRepositoryRelease(ctx, github.Query{Owner: owner, Repo: name, Tag: tag}, repositoryID, false)
			v.post(func() {
				if ctx.Err() != nil {
					return
				}
				request.Set(emptyString)
				if err != nil {
					failed(err)
					return
				}
				show(&r)
			})
		})
	})
}

func (v *desktopShell) appReleaseStatus(c library.Card, selected *github.Release) {
	r := c.DisplayRelease()
	if selected != nil {
		r = *selected
	}
	available := r.Tag != emptyString && c.Problem != keyIdentityChanged
	showHeading := available && (selected != nil || r.Prerelease)
	showSource := func() bool { return available && (selected != nil || r.Cached && v.versionStale(c)) }
	showProblem := selected == nil && (c.Problem != emptyString || c.Candidate != emptyString)
	ui.Column().Hidden(func() bool { return !showHeading && !showProblem && !showSource() }).Style(s.Width(s.Fill), s.Shrink(dip0), s.Gap(dip4)).Children(func() {
		if showHeading {
			ui.Text(func() string {
				if selected != nil {
					return v.releaseKind(r) + doubleSpace + r.Tag
				}
				return v.versionLabel(c) + doubleSpace + r.Tag
			}).Selectable().Style(headingStyle, s.SingleLine(true)).TooltipTruncated()
		}
		ui.Show(showSource, func() {
			ui.Text(func() string { return v.releaseSource(r) }).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
		})
		if showProblem {
			key := c.Problem
			if key == emptyString {
				key = keyPendingVersion
			}
			ui.Text(v.tr(key)).Style(captionStyle)
		}
	})
}

func (v *desktopShell) appTabs(current func() *library.Card, tab *ui.Signal[string], release func() github.Release, selected *ui.Signal[*github.Release]) {
	available := func() bool { return release().Tag != emptyString }
	configurable := func() bool {
		c := current()
		return subscriptionReady(c) && v.app != nil && v.app.Store != nil
	}
	body := ui.NewMemo(func() string { return release().Body }).Get
	hasNotes := func() bool { return strings.TrimSpace(body()) != emptyString }
	ui.Show(func() bool { return available() || configurable() }, func() {
		type options struct{ notes, assets, sub bool }
		ui.DynamicOn(func() options { return options{hasNotes(), available(), configurable()} }, func(opts options) {
			keys := []string{keyAppDetails}
			if opts.notes {
				keys = append(keys, keyReleaseNotes)
			} else if tab.Peek() == keyReleaseNotes {
				tab.Set(keyReleaseAssets)
			}
			if opts.assets {
				keys = append(keys, keyReleaseAssets)
			}
			if opts.sub {
				keys = append(keys, subTab)
			} else if tab.Peek() == subTab {
				tab.Set(keyAppDetails)
			}
			v.inspectorTabs(keys, tab)
		})
	})
	ui.Show(func() bool { return tab.Get() != subTab }, func() {
		ui.DynamicOn(current, func(c *library.Card) {
			if c != nil {
				ui.DynamicOn(selected.Get, func(r *github.Release) { v.appReleaseStatus(*c, r) })
			}
		})
	})
	ui.Column().Hidden(func() bool { return tab.Get() == subTab || available() && tab.Get() != keyAppDetails }).Style(pageFill, s.Gap(dip10)).Children(func() {
		ui.DynamicOn(current, func(c *library.Card) {
			if c != nil {
				v.appOverview(*c)
			}
		})
	})
	v.inspectorPanels(tab, release, body)
	ui.Show(configurable, func() {
		c := ui.Untrack(current)
		v.subscriptionTab(c.ID, c.RepositoryID, tab, func() github.Release {
			if card := current(); card != nil && selected.Get() == nil && card.Snapshot != nil {
				return github.Release{}
			}
			return release()
		})
	})
}

func (v *desktopShell) inspectorPanels(tab *ui.Signal[string], release func() github.Release, body func() string) {
	available := func() bool { return release().Tag != emptyString }
	ui.Show(func() bool { return available() && strings.TrimSpace(body()) != emptyString }, func() {
		scroll := scrollView().Hidden(func() bool { return tab.Get() != keyReleaseNotes }).
			Style(flexible, insetScrollStyle)
		ui.Watch(func() string { return release().Tag }, func(_, _ string) { scroll.ScrollTo(dip0, dip0) })
		scroll.Children(func() {
			v.markdownNotes(body)
		})
	})
	ui.Show(available, func() {
		ui.Column().Hidden(func() bool { return tab.Get() != keyReleaseAssets }).Style(pageFill, s.Gap(dip8)).Children(func() {
			v.releaseAssets(release, tab)
		})
	})
}

func (v *desktopShell) appOverview(c library.Card) {
	scrollView().Style(flexible, insetScrollStyle).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(dip10)).Children(func() {
			if c.Metadata.Description != emptyString {
				ui.Text(renderEmoji(c.Metadata.Description)).Selectable().Style(bodyStyle, s.LineHeight(dip1p4))
			}
			ui.Text(func() string { return v.tr(keyLastChecked)() + doubleSpace + date(c.Checked) }).Style(captionStyle)
			ui.Text(v.tr(keyHistory)).Style(headingStyle)
			if len(c.History) == emptyCount {
				ui.Text(v.tr(keyNotDownloaded)).Style(captionStyle)
			}
			for _, h := range c.History {
				v.historyRow(h)
			}
		})
	})
}

func (v *desktopShell) appControls(id int64, current func() *library.Card) {
	confirm := ui.NewSignal(v.inspecting.Peek().remove)
	draft := ui.NewSignal[*categoryEdit](nil)
	ui.Row().Style(rowStyle, s.Shrink(dip0)).Children(func() {
		ui.Show(confirm.Get, func() {
			ui.Text(v.tr(keyRemoveAppHint)).Style(flexible, bodyStyle)
			dialogActions(func() {
				ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { confirm.Set(false) }).AutoFocus()
			}, func() {
				v.ioButton(v.tr(keyConfirmRemove), func() { v.removeApp(id) }).Style(controlStyle, s.TextColor(s.Palette.Danger))
			})
		}, func() {
			action := s.Of(s.Height(dip36), s.Shrink(dip0), s.Radius(dip10))
			v.appToggle(id, func() (string, string) {
				if c := current(); c != nil && c.Pinned {
					return keyUnpinApp, keyAppUnpinned
				}
				return keyPinApp, keyAppPinned
			}).Style(action, s.Width(dip96))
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
			space()
			v.categories.picker(func() int64 {
				if c := current(); c != nil {
					return c.CategoryID
				}
				return unsetID
			}, func(id int64) {
				if c := current(); c != nil {
					v.categories.move([]library.Card{*c}, id, false)
				}
			}, dip208, v.categories.busy.Get, draft)
			ui.Button(v.tr(keyRemoveApp)).Style(controlStyle, action, s.TextColor(s.Palette.Danger)).Tooltip(v.tr(keyRemoveAppHint)).OnClick(func() { confirm.Set(true) })
		})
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
		return v.tr(v.categories.actionLabel(key))()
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
				done(v.categories.actionLabel(success))
			}
		})
	})
}

func (v *desktopShell) historyRow(h store.History) {
	ui.Row().Style(listRowStyle, s.Align(s.Center), s.Gap(dip8)).Children(func() {
		ui.Column().Style(s.Grow(flexUnit), s.MinWidth(dip0), s.Gap(dip4)).Children(func() {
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
