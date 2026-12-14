package ui

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

func (v *desktopShell) observeLibrary() {
	list, err := v.app.Library.Categories(v.ctx)
	if err != nil {
		v.report(err)
	} else {
		v.post(func() { v.categories.list.Set(list) })
	}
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
		recent, err := v.app.Recent(v.ctx)
		if err != nil {
			v.report(err)
			continue
		}
		v.post(func() {
			if policy.IncludePrereleases != v.app.Preferences().Library.IncludePrereleases {
				return
			}
			if v.categories.revision.Load() != revision {
				v.app.Library.Notify()
				return
			}
			v.cards.Set(cards)
			v.recent.Set(recent)
			if id := v.inspecting.Peek().id; id != 0 {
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
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (v *desktopShell) batch(id int64) {
	if v.running.Peek() || v.app == nil {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	v.stopBatch = cancel
	v.progress.Set(library.Progress{})
	v.running.Set(true)
	v.work(func() {
		defer cancel()
		var final library.Progress
		err := v.app.Library.Check(ctx, v.app.Preferences().Library, true, id, func(p library.Progress) {
			final = p
			v.post(func() { v.progress.Set(p) })
		})
		v.post(func() {
			v.running.Set(false)
			v.progress.Set(library.Progress{})
			if err == nil && final.Issue != nil {
				v.toastError(libraryCheckEvent, checkMessage(v.language.Get(), final))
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
			if v.inspecting.Peek().id == id {
				v.inspecting.Set(appInspection{})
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

func (v *desktopShell) putArt(ctx context.Context, id int64, data []byte) {
	var pic *ui.Bitmap
	if len(data) > 0 {
		var err error
		pic, err = ui.DecodeBitmap(data)
		if err != nil {
			return
		}
	}
	v.post(func() {
		if ctx.Err() != nil {
			return
		}
		items := maps.Clone(v.artwork.Peek())
		if pic == nil {
			delete(items, id)
		} else {
			items[id] = pic
		}
		v.artwork.Set(items)
	})
}

// NewMenuIconSVG rasterizes the template. Reuse it across menus and
// category rows, all of which are built on the window's UI thread.
func (v *desktopShell) menuIcon(name string) *mygo.MenuIcon {
	if icon := v.menuIcons[name]; icon != nil {
		return icon
	}
	icon, err := mygo.NewMenuIconSVG(icons.Must(name), true)
	if err != nil {
		panic(err)
	}
	if v.menuIcons == nil {
		v.menuIcons = make(map[string]*mygo.MenuIcon)
	}
	v.menuIcons[name] = icon
	return icon
}

func (v *desktopShell) appIconMenu(c library.Card) {
	art := iconControl(v.tr(keyManageIcon), nil).Style(titleButtonStyle, s.Width(42), s.Height(42),
		s.Padding(0, 2, 2, 0), s.Margin(0, 6, 0, 0), s.Radius(10), s.Pressed(s.Shadow(s.BoxShadow{})))
	art.Children(func() {
		v.art(c)
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Right(0), s.Bottom(0),
			s.Width(17), s.Height(17), s.Radius(9), hairline, s.Background(pair(whiteHex, hex303643)),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: pair(hex00000024, hex00000050)}),
			s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.Must(iconMore)).Style(s.Width(14), s.Height(14))
		})
	})
	art.PopoverMenuButton(func(menu *ui.Menu) {
		menu.Item(v.tr(keyChangeIcon)()).Icon(v.menuIcon(iconFolder)).OnClick(func() { v.chooseArt(c, false) })
		menu.Item(v.tr(keyAutoIcon)()).Icon(v.menuIcon(iconRestart)).OnClick(func() { v.chooseArt(c, true) })
	}, ui.PopoverMenuButtonOptions{
		Placement: ui.Placement{Side: ui.SideBottom, Offset: 5},
		Panel:     s.Of(hairline, s.Background(pair(whiteHex, hex212733)), s.Radius(11), s.Padding(4)),
		Item:      s.Of(s.Height(28), s.Radius(7), s.Padding(0, 9), s.FontSize(13)),
	})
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
			if len(files) == 0 {
				return
			}
			f, err := os.Open(files[0])
			if err != nil {
				v.report(err)
				return
			}
			data, err = io.ReadAll(io.LimitReader(f, (1<<20)+1))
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
		v.putArt(v.ctx, c.ID, image)
	})
}

// The native renderer resolves local fragments only. Reject active content
// and external references before parsing, and cache only the resulting pixels.
func renderProjectSVG(data []byte) (image.Image, error) {
	if len(data) > 128<<10 {
		return nil, library.ErrInvalidIcon
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, library.ErrInvalidIcon
		}
		switch el := token.(type) {
		case xml.Directive:
			return nil, library.ErrInvalidIcon
		case xml.StartElement:
			switch el.Name.Local {
			case scriptElement, imageElement, svgForeignObject, iframeElement:
				return nil, library.ErrInvalidIcon
			}
			for _, a := range el.Attr {
				if strings.HasPrefix(a.Name.Local, eventAttributePrefix) || a.Name.Local == hrefAttribute && !strings.HasPrefix(strings.TrimSpace(a.Value), hashSign) {
					return nil, library.ErrInvalidIcon
				}
			}
		}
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
	if !(side > 0 && side <= 2048 && min(w, h) >= .8*side) {
		return nil, library.ErrInvalidIcon
	}
	img := doc.Image(int(128*w/side), int(128*h/side), nil)
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			return img, nil
		}
	}
	return nil, library.ErrInvalidIcon
}

// Only mounted grid cells request art. Hidden pages and recycled cells stop
// their own requests without disturbing the shared metadata refresh.
func (v *desktopShell) watchArt(c library.Card) {
	if v.app == nil {
		return
	}
	ui.Watch(func() bool { return v.page.Get() == pageLibrary }, func(show, _ bool) {
		if !show {
			return
		}
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		v.background(func() {
			icons := v.app.Library.Icons
			data, err := icons.Load(ctx, c.ID, c.Repo)
			if err != nil && ctx.Err() == nil {
				v.app.RecordEvent(eventLoadIcon, err)
			} else if len(data) > 0 && ctx.Err() == nil {
				v.putArt(ctx, c.ID, data)
			}
			if c.Problem == keyIdentityChanged || ctx.Err() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(400 * time.Millisecond):
			}
			data, err = icons.RefreshVisible(ctx, c, renderProjectSVG)
			if err != nil && ctx.Err() == nil {
				v.app.RecordEvent(eventRefreshIcon, err)
			} else if len(data) > 0 && ctx.Err() == nil {
				// A manual selection may have been made during discovery.
				if data, err = icons.Load(ctx, c.ID, c.Repo); err == nil {
					v.putArt(ctx, c.ID, data)
				} else if ctx.Err() == nil {
					v.app.RecordEvent(eventLoadIcon, err)
				}
			}
		})
	})
}

func (v *desktopShell) art(c library.Card) {
	ui.Box().IgnoreInput(true).Style(s.Width(40), s.Height(40), s.Justify(s.Center), s.Align(s.Center), s.Shrink(0)).Children(func() {
		ui.Show(func() bool { return v.artwork.Get()[c.ID] != nil }, func() {
			ui.Image(func() ui.ImageSource { return v.artwork.Get()[c.ID] }).Style(s.Width(36), s.Height(36))
		}, func() {
			ui.Text(strings.ToUpper(string([]rune(c.Name() + questionMark)[0]))).Style(s.FontSize(20), s.FontWeight(s.Semibold), s.TextColor(accentText))
		})
	})
}

// MyGo beta.11 adds 6 DIP on each side of every virtual grid cell.
const (
	appCellHeight = 274 + 12
	appCellGap    = 16 - 12
)

func (v *desktopShell) addAppDialog(open *ui.Signal[bool], added func(int64, int64)) {
	ui.Dialog(open, func(panel ui.Element) {
		v.categories.dialog(panel, keyAddApp)
		categoryDraft := ui.NewSignal[*categoryEdit](nil)
		input, message := ui.NewSignal(emptyString), ui.NewSignal(emptyString)
		category := ui.NewSignal(max(int64(0), v.categories.active.Peek()))
		busy := ui.NewSignal(false)
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		submit := func() {
			if busy.Peek() || categoryDraft.Peek() != nil {
				return
			}
			q, err := github.Parse(input.Peek())
			if err != nil || q.AssetURL != emptyString {
				message.Set(v.tr(keyInvalidRepo)())
				return
			}
			busy.Set(true)
			message.Set(emptyString)
			categoryID := category.Peek()
			v.work(func() {
				id, err := v.app.Library.Add(ctx, q, categoryID)
				cached := false
				if err == nil {
					_, cached = v.app.GitHub.CachedLatest(ctx, q.Owner, q.Repo, v.app.Preferences().Library.IncludePrereleases)
				}
				v.post(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					if errors.Is(err, library.ErrAlreadyAdded) {
						message.Set(v.tr(keyAppExists)())
					} else if err != nil {
						message.Set(errorText(v.language.Peek(), err, false))
					} else {
						open.Set(false)
						added(id, categoryID)
						if !cached {
							v.batch(id)
						}
					}
				})
			})
		}
		ui.TextInput(input).Placeholder(v.tr(keyRepoInput)).OnSubmit(submit).Label(v.tr(keyRepoInput)).
			OnChange(func() { message.Set(emptyString) }).
			Style(s.Width(s.Fill), s.Height(36), bodyStyle).Disabled(busy.Get).AutoFocus()
		line(func() {
			ui.Text(v.tr(keyAppCategory)).Style(labelStyle)
			space()
			v.categories.picker(category.Get, category.Set, 256, busy.Get, categoryDraft)
		})
		// Share the action row so validation and network errors never resize the dialog.
		ui.Row().Style(rowStyle, s.Height(32), s.Shrink(0)).Children(func() {
			ui.Text(message.Get).Style(flexible, captionStyle, s.TextColor(s.Palette.Danger), s.MaxLines(2), s.LineHeight(1.2)).TooltipTruncated()
			ui.Button(v.tr(keyCancel)).Style(controlStyle, s.Shrink(0)).OnClick(func() { cancel(); open.Set(false) })
			v.progressButton(emptyString, v.tr(keyAddRepo), busy.Get, nil).Style(primaryStyle, s.Shrink(0)).Disabled(func() bool {
				return busy.Get() || categoryDraft.Get() != nil || strings.TrimSpace(input.Get()) == emptyString
			}).OnClick(submit)
		})
	})
}

func (v *desktopShell) applicationGrid() {
	anchors := make(map[int64]ui.Element)
	v.initCategories()
	a := &v.categories
	v.details(anchors)
	search := ui.NewSignal(emptyString)
	filter := a.status
	order := ui.NewSignal(keyByAdded)
	scoped := ui.NewMemoFunc(func() []library.Card {
		id := a.active.Get()
		cards := v.cards.Get()
		if id < 0 {
			return cards
		}
		var out []library.Card
		for _, c := range cards {
			if c.CategoryID == id {
				out = append(out, c)
			}
		}
		return out
	}, nil).Get
	filtered := ui.NewMemoFunc(func() []library.Card {
		return (library.Filter{Search: search.Get(), Order: order.Get(), Updates: a.active.Get() == updatedApps || filter.Get() == keyAvailable, Pinned: a.active.Get() == pinnedApps || filter.Get() == keyPinned}).Apply(scoped())
	}, nil).Get
	ui.WatchFunc(filtered, func(cards, _ []library.Card) {
		if a.selected.PeekLen() == 0 {
			return
		}
		var visible []int64
		for _, c := range cards {
			if a.selected.PeekHas(c.ID) {
				visible = append(visible, c.ID)
			}
		}
		a.selected.Replace(visible...)
	}, nil)
	adding := a.adding
	revealAdded := ui.NewSignal(int64(0))
	v.addAppDialog(adding, func(id, categoryID int64) {
		if a.active.Peek() < 0 {
			a.choose(allCategories)
		} else {
			a.choose(categoryID)
		}
		search.Set(emptyString)
		revealAdded.Set(id)
	})
	v.pageHeader(pageLibrary, nil, func() {
		ui.Button(func() string {
			if a.organizing.Get() {
				return v.tr(keyFinishOrganizing)()
			}
			return v.tr(keyOrganizeApps)()
		}).Style(controlStyle, s.Height(36), s.Radius(10)).Disabled(func() bool { return len(v.cards.Get()) == 0 }).OnClick(func() {
			if a.organizing.Peek() {
				a.finish()
			} else {
				a.organizing.Set(true)
			}
		})
		v.ioAction(iconAdd, v.tr(keyAddApp), func() { adding.Set(true) }).Style(
			controlStyle, s.Direction(s.Horizontal), s.Gap(6), s.Height(36), s.MinWidth(116), s.Radius(10), s.Shrink(0),
			s.FontWeight(s.Medium), s.TextColor(accentText), s.Background(navSelectionColor),
			s.Hover(s.Background(pair(hexCBDCFF, hex324678))),
		)
		label := func() string {
			if v.running.Get() {
				return v.tr(keyStopCheck)()
			}
			return v.tr(keyCheckUpdates)()
		}
		ui.Button(emptyString).Label(label).Style(v.pageActionStyle()).Disabled(func() bool { return !v.running.Get() && len(v.cards.Get()) == 0 }).OnClick(func() {
			if v.running.Peek() {
				v.stopBatch()
			} else {
				v.batch(0)
			}
		}).Children(func() {
			icon := s.Of(s.Width(16), s.Height(16), s.TextColor(onInverse))
			ui.Show(v.running, func() { ui.Spinner().Label(v.tr(keyWaitingIo)).Style(icon) }, func() { ui.Icon(icons.Must(keyRefresh)).Style(icon) })
			ui.Text(label).Style(s.SingleLine(true))
		})
	})
	empty := func() bool { return len(v.cards.Get()) == 0 && !v.running.Get() }

	ui.Row().Hidden(empty).Style(panelStyle, s.Padding(12, 18), s.Gap(10), s.Align(s.Center), s.Shrink(0)).Children(func() {
		ui.Icon(icons.Must(iconApps2)).Style(s.Width(18), s.Height(18), s.TextColor(accentText))
		ui.Text(func() string {
			lang := v.language.Get()
			if v.running.Get() {
				p := v.progress.Get()
				return fmt.Sprintf(locales.T(lang, keyBatchProgress), p.Done, p.Total, p.Waiting, p.Failed)
			}
			cards := v.cards.Get()
			updates, failed := 0, 0
			for _, c := range cards {
				if c.State == keyUpdateAvailable {
					updates++
				}
				if c.Problem == keyIdentityChanged || c.Problem == keyRefreshFailed || c.Problem == keyCheckLimited {
					failed++
				}
			}
			return fmt.Sprintf(locales.T(lang, keyLibrarySummary), len(cards), updates, failed)
		}).Style(labelStyle, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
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

	// Track the preview between categories. Only a category row commits a drop.
	body := ui.Row().Style(pageFill, s.Gap(categoryRailGap))
	body.OnDragMove(a.positionDrag).OnDrop(func(appDrag, ui.Point) {})
	body.Children(func() {
		ui.Show(func() bool { return !a.narrow() }, func() {
			ui.Column().Style(surfaceStyle, s.Width(categoryRailWidth), s.Height(s.Fill), s.Padding(10), s.Shrink(0), s.Radius(18)).Children(a.navigation)
		})
		ui.Column().Style(flexible, s.Height(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(rowStyle, s.Shrink(0), s.Padding(0, 4)).Children(func() {
				ui.Show(a.narrow, a.compactNavigation)
				ui.Row().Style(searchStyle, flexible, s.Height(36), s.Shrink(1), s.MinWidth(100), s.Align(s.Center), s.Gap(4), s.Background(panelColor),
					s.FocusWithin(s.BorderColor(s.Palette.Focus), s.Shadow(s.BoxShadow{Inset: true, Spread: 1, Color: s.Palette.Focus}))).Children(func() {
					ui.Icon(icons.Must(iconSearch)).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
					// MyGo paints the empty field's caret at the placeholder's origin.
					label := v.tr(keySearchApps)
					ui.TextInput(search).Placeholder(func() string { return singleSpace + label() }).Label(label).Style(
						flexible, s.Height(32), s.FontSize(12), s.Padding(0), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(float32(0)),
						s.CaretWidth(2), s.CaretColor(s.Palette.Focus))
				})

				ui.Show(func() bool { return a.active.Get() >= 0 }, func() {
					selectKey(v, filter, []string{keyLibraryAll, keyAvailable, keyPinned}, keyCategoryFilter)
				})
				selectKey(v, order, []string{keyByAdded, keyByRelease, keyByStars, keyByName}, keySortOrder)
			})
			ui.Show(func() bool { return len(filtered()) == 0 }, func() {
				emptyState(iconApps2, func() string {
					if len(v.cards.Get()) == 0 {
						return v.tr(keyEmptyLibrary)()
					}
					if id := a.active.Get(); id >= 0 && a.count(id) == 0 {
						return v.tr(keyCategoryEmpty)()
					}
					return v.tr(keyNoMatches)()
				})
			}, func() {
				grid := ui.GridView(filtered, func(c library.Card) int64 { return c.ID }, func(c library.Card, row ui.ListRow) {
					row.Element().PopoverMenu(func(m *ui.Menu) { a.cardMenu(m, c) })
					v.watchArt(c)
					panel := v.card(c, func() bool { return filter.Get() == keyLibraryAll && a.active.Get() == allCategories })
					a.bindCardDrag(row.Element(), panel, c)
					anchors[c.ID] = panel
					ui.OnCleanup(func() {
						if anchors[c.ID] == panel {
							delete(anchors, c.ID)
						}
					})
				}).CellSize(300, appCellHeight).ItemLabel(func(c library.Card) string { return c.Name() }).OnActivate(func(c library.Card) {
					if a.organizing.Peek() {
						a.selected.Toggle(c.ID)
						return
					}
					v.inspecting.Set(appInspection{id: c.ID})
				}).Style(pageFill, s.Gap(appCellGap), s.Dynamic(func() s.Attr {
					l := v.layout.Get()
					w := l.width
					if !a.narrow() {
						w -= categoryRailWidth + categoryRailGap
					}
					bottom := float32(0)
					if a.organizing.Get() {
						bottom = 68
					}
					return l.edgeScroll(w, 0, bottom)
				}))
				// The library observer can publish the new card before or after
				// the add dialog closes. Reveal it once, in the user's sort order.
				ui.Watch(func() int {
					if id := revealAdded.Get(); id != 0 {
						for i, c := range filtered() {
							if c.ID == id {
								return i
							}
						}
					}
					return -1
				}, func(i, _ int) {
					if i >= 0 {
						grid.ScrollTo(i, s.Start)
						revealAdded.Set(0)
					}
				})
			})

			ui.Show(a.organizing.Get, func() { a.toolbar(filtered) })
		})
	})
}

func (v *desktopShell) favoriteStamp() {
	ink := pair(hexD13415, hexFF977D)
	frame := s.Of(hairline, s.BorderColor(ink), s.Align(s.Center), s.Justify(s.Center))
	ui.Box().IgnoreInput(true).Style(frame, s.Position(s.Absolute), s.Left(15), s.Top(13),
		s.Width(96), s.Height(96), s.Radius(12), s.Rotate(-12), s.Opacity(.14)).Children(func() {
		ui.Box().Style(frame, s.Width(88), s.Height(88), s.Radius(8)).Children(func() {
			ui.Text(v.tr(keyFavoriteStamp)).Style(s.TextColor(ink), s.FontWeight(s.Bold), s.Dynamic(func() s.Attr {
				if v.language.Get() == languageEnglish {
					return s.FontSize(36)
				}
				return s.Of(s.FontSize(72), s.Y(-4))
			}))
		})
	})
}

func (v *desktopShell) card(c library.Card, allApps func() bool) ui.Element {
	update := c.State == keyUpdateAvailable
	checking := func() bool { return v.progress.Get().Current == c.ID }
	open := func() { v.inspecting.Set(appInspection{id: c.ID}) }
	gold := pair(hexA75A00, hexFFCA76)
	star := func() { ui.Icon(icons.Must(iconStar)).Style(s.Width(14), s.Height(14), s.TextColor(gold), s.Shrink(0)) }
	panel := ui.Column().Style(panelStyle, s.Height(s.Fill), s.Padding(16), s.Gap(10))
	size := panel.Size()
	panel.Children(func() {
		if c.Pinned {
			ui.Show(allApps, v.favoriteStamp)
		}
		ui.Row().Style(rowStyle, s.Gap(4), s.Height(40), s.Align(s.Start), s.Shrink(0)).Children(func() {
			ui.Button(emptyString).Label(c.Repo).IgnoreInput(v.categories.organizing).Style(titleButtonStyle, s.Padding(0), flexible, s.Height(40), s.Gap(7), s.Align(s.Start)).OnClick(open).Children(func() {
				v.art(c)
				ui.Column().Style(flexible, s.Gap(1), s.Height(40), s.Justify(s.Center)).Children(func() {
					ui.Row().Style(rowStyle, s.Gap(5)).Children(func() {
						ui.Text(c.Name()).Style(headingStyle, s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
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
						}).Style(badgeStyle(s.Palette.TextMuted, insetColor), s.Padding(2, 5), s.MaxWidth(118), s.Dynamic(func() s.Attr {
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
			ui.Show(func() bool { return !v.categories.organizing.Get() }, func() {
				iconButton(iconMore, func() string { return fmt.Sprintf(v.tr(keyCategoryMore)(), c.Name()) }, nil).Style(s.Width(24), s.Height(24), s.Margin(-2, -5, 0, 0), s.Padding(4), s.TextColor(s.Palette.TextMuted)).PopoverMenuButton(func(m *ui.Menu) { v.categories.cardMenu(m, c) }, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4}})
			})
		})
		ui.Text(orDash(c.Metadata.Description)).Style(bodyStyle, s.TextColor(s.Palette.TextMuted), s.LineHeight(16/bodyFontSize), s.Height(48), s.MaxLines(3)).TooltipTruncated()
		ui.Row().Style(rowStyle, s.Gap(5)).Children(func() {
			star()
			ui.Text(starCount(c.Metadata.Stars)).Style(captionStyle, s.Font(monospaceFont))
			if c.Metadata.Language != emptyString {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(accentText), s.Shrink(0))
				ui.Text(c.Metadata.Language).Style(captionStyle, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).TooltipTruncated()
			}
			if c.CategoryID > 0 {
				ui.Show(func() bool { return v.categories.active.Get() < 0 && size.Get().Width >= 350 }, func() {
					ui.Text(func() string { return v.categories.name(c.CategoryID) }).Style(captionStyle, s.SingleLine(true), s.Shrink(2), s.MaxWidth(88), s.MinWidth(0), s.Margin(0, 0, 0, 4)).TooltipTruncated()
				})
			}
			space()
			ui.Text(func() string {
				switch {
				case checking():
					return v.tr(keyLibraryChecking)()
				case c.Problem == keyRefreshFailed && c.Latest.Tag != emptyString:
					return v.tr(keyLibraryRetained)()
				case c.Problem != emptyString && c.Problem != keyTrackingPaused:
					return v.tr(c.Problem)()
				case c.Candidate != emptyString:
					return v.tr(keyPendingVersion)()
				case update && !c.Latest.PublishedAt.IsZero():
					return v.tr(keyReleaseDate)() + singleSpace + c.Latest.PublishedAt.Local().Format(dateLayout)
				case !c.Checked.IsZero():
					return v.tr(keyLastChecked)() + singleSpace + c.Checked.Local().Format(clockLayout)
				}
				return emptyString
			}).Style(captionStyle, s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Dynamic(func() s.Attr {
				if checking() {
					return s.TextColor(accentText)
				}
				if c.Problem == keyRefreshFailed || c.Problem == keyIdentityChanged {
					return s.TextColor(s.Palette.Danger)
				}
				return s.Of()
			})).TooltipTruncated()
		})
		ui.Row().Style(rowStyle, s.Radius(11), s.Height(60), s.Background(insetColor), s.Padding(0, 10), s.Shrink(0)).Children(func() {
			ui.Column().Style(flexible, s.Gap(3)).Children(func() {
				ui.Text(v.tr(keyLibraryDownloaded)).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
				ui.Text(orDash(c.Last().Tag)).Style(versionStyle).TooltipTruncated()
			})
			if c.State == keyDownloadedLatest && c.Last().Tag == c.Latest.Tag {
				ui.Text(v.tr(keyLibrarySame)).Style(badgeStyle(s.Palette.TextMuted, separatorColor))
			} else if len(c.History) != 0 && c.Latest.Tag != emptyString {
				ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(18), s.Height(18), s.TextColor(accentText))
			}
			ui.Column().Style(flexible, s.Gap(3), s.Align(s.End)).Children(func() {
				ui.Text(func() string { return v.versionLabel(c) }).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
				ui.Text(orDash(c.Latest.Tag)).Style(versionStyle).TooltipTruncated()
			})
		})
		ui.Show(v.categories.organizing.Get, func() { v.categories.cardSelection(c) }, func() {
			ui.Row().Style(rowStyle, s.Height(36), s.Shrink(0)).Children(func() {
				action := s.Of(flexible, s.Height(36), s.Radius(10))
				label, initial := keySeeVersions, keyReleaseNotes
				style := s.Of(controlStyle, hairline)
				if update {
					label, initial, style = keyDownloadUpdate, keyReleaseAssets, primaryStyle
				}
				version := appInspection{id: c.ID, tab: initial}
				trigger := ui.Button(v.tr(label)).Style(style, action).Disabled(c.Problem == keyIdentityChanged).OnClick(func() { v.inspecting.Set(version) })
				// A refresh can replace the original focus target mid-dialog.
				if current := v.inspecting.Peek(); current.id == c.ID && current.tab != emptyString {
					ui.Watch(v.inspecting.Get, func(now, prev appInspection) {
						if prev == current && now.id == 0 && v.page.Peek() == pageLibrary {
							trigger.Focus()
						}
					})
				}
				iconControl(v.tr(keyAppDetails), open).Style(controlStyle, s.Padding(0), s.Width(36), s.Height(36), s.Radius(10)).Children(func() {
					ui.Icon(icons.Must(iconInformation)).Style(s.Width(18), s.Height(18))
				})
			})
		})
	})
	return panel
}

func starCount(n *int64) string {
	switch {
	case n == nil:
		return emDash
	case *n >= 1000000:
		return fmt.Sprintf(millionFormat, float64(*n)/1000000)
	case *n >= 1000:
		return fmt.Sprintf(thousandFormat, float64(*n)/1000)
	default:
		return fmt.Sprint(*n)
	}
}

func (v *desktopShell) versionStale(c library.Card) bool {
	return c.Problem != emptyString || c.Candidate != emptyString || v.clock.Get().Sub(c.Checked) > time.Duration(v.prefs.Get().Library.CheckHours)*time.Hour
}

func (v *desktopShell) versionLabel(c library.Card) string {
	if c.Latest.Prerelease {
		if v.versionStale(c) {
			return v.tr(keyLastPreview)()
		}
		return v.tr(keyReleasePreview)()
	}
	if c.Latest.Tag != emptyString && v.versionStale(c) {
		return v.tr(keyLastKnown)()
	}
	if c.Latest.Tag == emptyString && v.prefs.Get().Library.IncludePrereleases {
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

func appDialogMotion(anchor ui.Element, size ui.Size) s.Attr {
	r := anchor.LayoutBounds()
	if r.W <= 0 || r.H <= 0 || anchor.Shown().H <= 0 {
		return detailMotion
	}
	scale := min(1, r.W/readingWidth(size))
	from := s.Of(s.X(r.Center().X-size.Width/2), s.Y(r.Center().Y-size.Height/2),
		s.Scale(scale), s.Radius(20/scale))
	return s.Of(dialogTransition, s.Enter(from, s.Opacity(.92)), s.Exit(from, s.Opacity(0)))
}

type appInspection struct {
	remove bool
	id     int64
	tab    string
}

func (v *desktopShell) details(anchors map[int64]ui.Element) {
	ui.DialogFor(v.inspecting, func(view appInspection, panel ui.Element) {
		id := view.id
		// A resize can reflow the grid while the dialog is open. After
		// layout, follow the current cell or fade if it has left the grid.
		panelSize := panel.Size()
		motion := s.Dynamic(func() s.Attr {
			if v.window.Preferences().ReduceMotion {
				return ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: -1}, ExitDuration: -1})
			}
			panelSize.Get()
			return appDialogMotion(anchors[id], v.viewport.Get())
		})
		// Keep card and panel headings mounted in their own coordinate systems.
		// The panel alone travels to and from the card.
		panel.Style(v.readingDialog(motion), s.Dynamic(func() s.Attr { return s.Height(readingHeight(v.viewport.Get())) }))
		initial := view.tab
		if initial == emptyString {
			initial = keyAppDetails
		}
		tab := ui.NewSignal(initial)
		current := ui.NewMemo(func() *library.Card {
			cards := v.cards.Get()
			for i := range cards {
				if cards[i].ID == id {
					return &cards[i]
				}
			}
			return nil
		}).Get
		ui.For(func() []library.Card {
			if c := current(); c != nil {
				return []library.Card{*c}
			}
			return nil
		}, func(c library.Card) string {
			return fmt.Sprint(c.ID, c.Checked, c.Problem, c.Latest.Tag, c.Candidate, c.Latest.FetchedAt, c.Metadata.FetchedAt, len(c.History))
		}, func(c library.Card) {
			ui.Row().Style(rowStyle, s.Gap(4), s.Shrink(0)).Children(func() {
				v.appIconMenu(c)
				ui.Text(c.Repo).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true), dialogTitleStyle).TooltipTruncated()
				iconButton(iconExternalLink, v.tr(keyOpenRepo), func() { v.openPolicy(githubBaseURL + c.Repo) }).Disabled(c.Problem == keyIdentityChanged)
				space()
				iconButton(iconClose, v.tr(keyDismiss), func() { v.inspecting.Set(appInspection{}) })
			})
			v.appTabs(c, tab)
		})
		// A library refresh rebuilds the content above. Keep the controls
		// mounted so the active button retains its focus and feedback.
		ui.Show(func() bool {
			c := current()
			return c != nil && (tab.Get() == keyAppDetails || c.Latest.Tag == emptyString || c.Problem == keyIdentityChanged)
		}, func() { v.appControls(id, current) })
	})
}

// All entry points read the same persisted, confirmed release. Opening
// the dialog or switching tabs never initiates a metadata request.
func (v *desktopShell) appTabs(c library.Card, tab *ui.Signal[string]) {
	r := c.Latest
	available := r.Tag != emptyString && c.Problem != keyIdentityChanged
	checking := func() bool { return v.progress.Get().Current == c.ID }
	ui.Row().Style(rowStyle, s.Shrink(0)).Children(func() {
		ui.Column().Style(flexible, s.Gap(4)).Children(func() {
			if available {
				ui.Text(func() string { return v.versionLabel(c) + doubleSpace + r.Tag }).Style(headingStyle).TooltipTruncated()
				if !r.PublishedAt.IsZero() {
					ui.Text(func() string { return v.tr(keyReleaseDate)() + singleSpace + date(r.PublishedAt) }).Style(captionStyle)
				}
			} else {
				ui.Text(v.tr(keyUnknownVersion)).Style(headingStyle)
			}
			if c.Problem != emptyString || c.Candidate != emptyString {
				key := c.Problem
				if key == emptyString {
					key = keyPendingVersion
				}
				ui.Text(v.tr(key)).Style(captionStyle)
			}
		})
		if link := releaseURL(r); available && link != emptyString {
			v.ioButton(v.tr(keyReleaseGithub), func() { v.openPolicy(link) }).Style(controlStyle)
		}
		v.progressButton(emptyString, v.tr(keyRecheck), checking, nil).Style(controlStyle).Disabled(v.running).OnClick(func() { v.batch(c.ID) })
	})

	keys := []string{keyAppDetails}
	hasNotes := available && strings.TrimSpace(r.Body) != emptyString
	if hasNotes {
		keys = append(keys, keyReleaseNotes)
	}
	if available {
		keys = append(keys, keyReleaseAssets)
	}
	if available && !hasNotes && tab.Peek() == keyReleaseNotes {
		tab.Set(keyReleaseAssets)
	}
	if available {
		ui.Row().Style(downloadTabsStyle, s.Padding(2), s.Height(28), s.Radius(9), s.Shrink(0), s.AlignSelf(s.Start)).Children(func() { v.tabStrip(keys, tab, true) })
	}
	ui.Column().Hidden(func() bool { return available && tab.Get() != keyAppDetails }).Style(pageFill, s.Gap(10)).Children(func() {
		v.appOverview(c)
	})
	if hasNotes {
		ui.ScrollView().Hidden(func() bool { return tab.Get() != keyReleaseNotes }).Style(pageFill, s.Padding(0, 12, 0, 0)).Children(func() {
			v.markdownNotes(func() string { return r.Body })
		})
	}
	if available {
		ui.Column().Hidden(func() bool { return tab.Get() != keyReleaseAssets }).Style(pageFill, s.Gap(8)).Children(func() {
			v.releaseAssets(func() github.Release { return r }, false)
		})
	}
}

func (v *desktopShell) appOverview(c library.Card) {
	ui.ScrollView().Style(pageFill, s.Padding(0, 12, 0, 0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			if c.Metadata.Description != emptyString {
				ui.Text(c.Metadata.Description).Style(bodyStyle, s.LineHeight(1.4))
			}
			ui.Text(func() string { return v.tr(keyLastChecked)() + doubleSpace + date(c.Checked) }).Style(captionStyle)
			ui.Text(v.tr(keyHistory)).Style(headingStyle)
			if len(c.History) == 0 {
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
	line(func() {
		ui.Text(v.tr(keyAppCategory)).Style(labelStyle)
		space()
		v.categories.picker(func() int64 {
			if c := current(); c != nil {
				return c.CategoryID
			}
			return 0
		}, func(id int64) {
			if c := current(); c != nil {
				v.categories.move([]library.Card{*c}, id)
			}
		}, 208, v.categories.busy.Get, ui.NewSignal[*categoryEdit](nil))
	})
	ui.Row().Style(rowStyle, s.Shrink(0)).Children(func() {
		ui.Show(confirm.Get, func() {
			ui.Text(v.tr(keyRemoveAppHint)).Style(flexible, bodyStyle)
			ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { confirm.Set(false) }).AutoFocus()
			v.ioButton(v.tr(keyConfirmRemove), func() { v.removeApp(id) }).Style(controlStyle, s.TextColor(s.Palette.Danger))
		}, func() {
			v.appToggle(id, func() (string, string) {
				if c := current(); c != nil && c.Pinned {
					return keyUnpinApp, keyAppUnpinned
				}
				return keyPinApp, keyAppPinned
			}).Style(s.Width(96))
			v.appToggle(id, func() (string, string) {
				if c := current(); c != nil && !c.Tracking {
					return keyResumeTracking, keyChecksResumed
				}
				return keyStopTracking, keyChecksPaused
			}).Style(s.Width(func() float32 {
				if v.language.Get() == languageEnglish {
					return 192
				}
				return 116
			})).Tooltip(func() string {
				if c := current(); c != nil && c.Tracking {
					return v.tr(keyStopTrackingHint)()
				}
				return emptyString
			})
			space()
			ui.Button(v.tr(keyRemoveApp)).Style(controlStyle, s.TextColor(s.Palette.Danger)).Tooltip(v.tr(keyRemoveAppHint)).OnClick(func() { confirm.Set(true) })
		})
	})
}

// Fast local writes should not flash a spinner over the action label.
func (v *desktopShell) appToggle(id int64, action func() (string, string)) ui.Element {
	label := func() string {
		key, _ := action()
		return v.tr(key)()
	}
	result, done := v.buttonResult()
	slow := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	})
	return v.progressButton(emptyString, label, slow.Get, result).Style(controlStyle, s.Dynamic(func() s.Attr {
		if result.Get() != emptyString {
			return s.TextColor(s.Palette.Success)
		}
		return s.TextColor(s.Palette.Text)
	})).OnClick(func() {
		if v.app == nil || cancel != nil || result.Peek() != emptyString {
			return
		}
		key, success := action()
		cancel = v.window.After(250*time.Millisecond, func() { slow.Set(true) })
		v.background(func() {
			err := v.app.Library.Change(v.ctx, id, key)
			if err != nil {
				v.report(err)
			} else if key == keyResumeTracking {
				v.app.Wake()
			}
			v.post(func() {
				if cancel == nil {
					return
				}
				cancel()
				cancel = nil
				slow.Set(false)
				if err == nil {
					done(success)
				}
			})
		})
	})
}

func (v *desktopShell) historyRow(h store.History) {
	ui.Row().Style(listRowStyle, s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(orDash(h.Tag)+tripleSpace+filepath.Base(h.Path)).Style(bodyStyle, s.SingleLine(true)).Tooltip(h.Path)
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
