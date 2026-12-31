package ui

import (
	"context"
	"errors"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

// Only show library metadata for a unique verified repository.
func releaseCard(r github.Release, cards []library.Card) *library.Card {
	path := r.Owner + pathSlash + r.Repo
	var match *library.Card
	for i := range cards {
		c := &cards[i]
		if !subscriptionReady(c) || !matchesReleasePath(c, path, r.RepositoryID) || r.RepositoryID != unsetID && c.RepositoryID != r.RepositoryID {
			continue
		}
		if match != nil && match.RepositoryID != c.RepositoryID {
			return nil
		}
		match = c
	}
	return match
}

// A release lookup already resolved the requested tag. It may have no
// numeric repository ID, so render one normal row without a pager key.
func (p *projectSearch) exactProject() app.Project {
	v := p.v
	r := v.release.Get()
	row := app.Project{SearchResult: github.SearchResult{ID: r.RepositoryID, Owner: r.Owner, Repo: r.Repo, Stars: github.SearchStarsUnknown}}
	if card := releaseCard(r, v.cards.Get()); card != nil {
		row.EntryID, row.ID, row.Owned = card.ID, card.RepositoryID, true
		if card.Metadata.ID == card.RepositoryID {
			row.Description, row.Archived = card.Metadata.Description, card.Metadata.Archived
		}
	}
	return row
}

func (p *projectSearch) exactRow() {
	v := p.v
	current := ui.NewMemoFunc(p.exactProject, nil).Get
	metadata := func() {
		ui.Text(func() string {
			r := v.release.Get()
			parts := []string{r.Tag}
			if r.Provider == sourceOfficialAPI && !r.Draft {
				parts = append(parts, v.releaseKind(r))
			}
			if !r.PublishedAt.IsZero() {
				parts = append(parts, v.tr(keyReleaseDate)()+singleSpace+r.PublishedAt.Local().Format(dateLayout))
			}
			parts = append(parts, v.releaseAssetCount(r), v.releaseSource(r))
			return strings.Join(parts, fourSpaces)
		}).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
	}
	busy := ui.NewMemo(func() bool { return v.querying.Get() || p.checkingExact.Get() })
	p.exactButtons = v.projectRow(current, metadata, busy.Get, func(action projectAction) {
		if !p.hasExactResult() || busy.Get() {
			return
		}
		p.action = action
		if action == projectDownload && app.ClassifySearch(v.resultInput.Peek()).Query.Tag == emptyString {
			r := v.release.Peek()
			if asset, ok := nativeProjectAsset(r, runtime.GOOS, runtime.GOARCH, v.language.Peek()); ok && r.ID > unsetID && v.app != nil {
				p.verifyExactDownload(current(), r, asset)
				return
			}
		}
		p.exactOpen.Set(true)
	}, nil)
	p.exactButtons.Disabled(busy.Get)
}

func (p *projectSearch) saveButton(release func() github.Release, busy func() bool) {
	v := p.v
	// The library observer publishes its next snapshot asynchronously.
	added := ui.NewSignal(false)
	saved := ui.NewMemo(func() bool {
		return added.Get() || releaseCard(release(), v.cards.Get()) != nil
	})
	ui.DynamicOn(saved.Get, func(inLibrary bool) {
		icon, key := iconAdd, keyMarketSave
		if inLibrary {
			icon, key = iconCheck, catLibraryApps
		}
		v.ioAction(icon, v.tr(key), func() {
			r := release()
			choice := p.detail.Peek()
			q := github.Query{Owner: r.Owner, Repo: r.Repo}
			v.work(func() {
				check := github.NewReleaseCheck()
				id, err := v.app.Library.AddVerified(check.Context(v.ctx), q, uncategorizedID, r.RepositoryID)
				cached := err == nil && v.app.Library.FreshAddedRelease(v.ctx, id, v.app.Preferences().Library)
				v.post(func() {
					if err != nil && !errors.Is(err, library.ErrAlreadyAdded) {
						if errors.Is(err, github.ErrSubscriptionIdentity) {
							if choice == nil {
								if p.exactOpen.Peek() && v.release.Peek().RepositoryID == r.RepositoryID && v.release.Peek().FetchedAt.Equal(r.FetchedAt) {
									v.alert(p.failure(err, false))
								}
							} else if p.detail.Peek() == choice {
								p.choiceFailed(err)
							}
							return
						}
						v.alert(p.failure(err, false))
						return
					}
					added.Set(true)
					if err == nil && !cached {
						v.batch(id, check)
					}
				})
			})
		}).Style(detailHeaderAction, s.MinWidth(dip150)).Disabled(func() bool { return inLibrary || busy() || v.app == nil || v.app.Library == nil })
	})
}

// The dialog can open before verification, but a pending row must never
// authorize README, version or download requests.
func (p *projectSearch) projectDialogs() {
	v := p.v
	open := ui.NewSignal(false)
	ui.Watch(func() bool {
		return p.detail.Get() != nil || p.choosing.Get() != unsetID && p.action == projectAbout
	}, func(show, _ bool) { open.Set(show) })
	ui.Watch(open.Get, func(show, wasOpen bool) {
		if show || !wasOpen {
			return
		}
		if p.detail.Peek() != nil {
			p.detail.Set(nil)
		} else if p.choosing.Peek() != unsetID && p.action == projectAbout {
			p.cancelChoice()
			p.restoreFocus()
		}
	})
	ui.Dialog(open, func(panel ui.Element) {
		target := p.target
		dismiss := func() { open.Set(false) }
		v.appDialog(panel, func() ui.Element { return p.list.buttons[target].action(p.action) }, dismiss)
		panel.Style(detailFrame)
		p.inspector(p.selectedRow, p.detail, dismiss)
	})
	ui.Dialog(p.exactOpen, func(panel ui.Element) {
		dismiss := func() { p.exactOpen.Set(false) }
		v.appDialog(panel, func() ui.Element { return p.exactButtons.action(p.action) }, dismiss)
		panel.Style(detailFrame)
		p.inspector(p.exactProject(), nil, dismiss)
	})
}

// The overview stays mounted when hidden. Scope admission to a single
// visit to the tab so a late callback cannot act after a round trip.
func (p *projectSearch) downloadGuard(tab *ui.Signal[string], release func() github.Release, busy, latest func() bool, dismiss func()) func([]github.Asset, func()) {
	v := p.v
	if v.app == nil {
		return nil
	}
	var visit context.Context
	checking := make(map[github.Asset]bool)
	ui.Watch(tab.Get, func(_, _ string) {
		ctx, cancel := context.WithCancel(v.ctx)
		visit = ctx
		clear(checking)
		ui.OnCleanup(cancel)
	})
	return func(files []github.Asset, start func()) {
		if busy() {
			return
		}
		for _, file := range files {
			if checking[file] {
				return
			}
		}
		ctx := visit
		choice, r := p.detail.Peek(), release()
		r.RepositoryID = releaseRepositoryID(r, v.cards.Peek())
		tag := r.Tag
		if latest() {
			tag = emptyString
		}
		recommended := tab.Peek() == keyAppDetails
		git := v.app.GitHub
		account := git.AccountGeneration()
		for _, file := range files {
			checking[file] = true
		}
		var check func(bool)
		check = func(retry bool) {
			// Recheck local evidence once if the cache changes before dispatch.
			revision := git.DownloadRevision(r.Owner, r.Repo)
			replacement, err := git.DownloadReplacement(ctx, r, tag, recommended)
			v.post(func() {
				if ctx.Err() != nil || visit != ctx {
					return
				}
				if err == nil && retry && revision != git.DownloadRevision(r.Owner, r.Repo) {
					v.background(func() { check(false) })
					return
				}
				for _, file := range files {
					delete(checking, file)
				}
				current := release()
				if busy() || p.detail.Peek() != choice || git.AccountGeneration() != account ||
					current.ID != r.ID || current.Tag != r.Tag || !current.FetchedAt.Equal(r.FetchedAt) ||
					current.Owner != r.Owner || current.Repo != r.Repo || releaseRepositoryID(current, v.cards.Peek()) != r.RepositoryID {
					return
				}
				if choice != nil && !choice.Valid() {
					p.choiceFailed(github.ErrSubscriptionIdentity)
					return
				}
				if err == nil && revision != git.DownloadRevision(r.Owner, r.Repo) {
					v.alert(v.tr(keyResourceChanged)())
					return
				}
				if err == nil && replacement != nil {
					if choice != nil {
						p.previewOnly = false
						p.release.Set(*replacement)
					} else {
						v.release.Set(*replacement)
					}
					tab.Set(keyReleaseAssets)
					v.alert(v.tr(keyResourceChanged)())
					return
				}
				if err == nil {
					start()
					return
				}
				if errors.Is(err, github.ErrReleaseWithdrawn) {
					// An empty attachment tab would imply a lookup in progress.
					// Do not open a previously unread README just to recover.
					if choice != nil && recommended {
						p.previewOnly = false
						p.release.Set(github.Release{Owner: choice.Owner, Repo: choice.Repo, RepositoryID: choice.ID})
					} else {
						dismiss()
					}
					v.alert(v.tr(keyResourceChanged)())
					return
				}
				if choice == nil {
					if errors.Is(err, github.ErrSubscriptionIdentity) {
						dismiss()
					}
					v.alert(p.failure(err, false))
					return
				}
				p.choiceFailed(err)
			})
		}
		v.background(func() { check(true) })
	}
}

// Keyword selections keep their verified search session. Exact lookups reuse
// the accepted release and the normal release menu.
func (p *projectSearch) inspector(row app.Project, selection *ui.Signal[*app.SearchSelection], dismiss func()) {
	v := p.v
	var release func() github.Release
	var busy, latest func() bool
	var refresh func()
	var choose func(github.Release)
	var failed func(error)
	pending := func() bool { return selection != nil && selection.Get() == nil }
	if selection == nil {
		release = v.release.Get
		busy = v.querying.Get
		latest = func() bool { return app.ClassifySearch(v.resultInput.Get()).Query.Tag == emptyString }
		choose = func(item github.Release) { v.query(releaseURL(item)) }
		refresh = v.requery
		failed = v.report
	} else {
		// Mount the row immediately. Only the verified selection can provide a
		// release or authorize subsequent actions.
		preview := github.Release{Owner: row.Owner, Repo: row.Repo, RepositoryID: row.ID}
		release = func() github.Release {
			if pending() {
				return preview
			}
			return p.release.Get()
		}
		busy = func() bool { return pending() || p.choosing.Get() != unsetID }
		latest = func() bool { return p.tag == emptyString }
		choose = func(item github.Release) { p.lookup(selection.Peek(), app.Project{}, item.Tag, false) }
		refresh = func() { p.lookup(selection.Peek(), app.Project{}, p.tag, true) }
		failed = p.choiceFailed
	}
	name := row.Name
	if name == emptyString {
		name = row.Repo
	}
	artKey := row.EntryID
	if artKey == unsetID {
		artKey = -row.ID
	}
	art := v.artUsers[artKey]
	repo := row.Owner + pathSlash + row.Repo
	id := releaseRepositoryID(release(), v.cards.Peek())
	hasRelease := func() bool { return release().Tag != emptyString }
	initial := keyReleaseAssets
	if p.action == projectAbout {
		initial = keyAppDetails
	}
	tab := ui.NewSignal(initial)
	if selection != nil {
		p.detailTab = tab
	}
	// A tab is a view choice, independent of the shared release lookup.
	selectTab := func(key string) {
		tab.Set(key)
		if selection == nil || key == keyAppDetails || busy() {
			return
		}
		choice := selection.Peek()
		if p.previewOnly {
			// The sidebar snapshot may have expired or been invalidated while
			// the user was reading. Resolve it through the normal local cache.
			p.previewOnly = false
			p.release.Set(github.Release{Owner: choice.Owner, Repo: choice.Repo, RepositoryID: choice.ID})
		}
		if !hasRelease() {
			p.lookup(choice, app.Project{}, emptyString, false)
		}
	}
	if selection != nil {
		verifying := pending()
		ui.Watch(func() string {
			if busy() || p.picker.Get() != nil {
				return emptyString
			}
			return tab.Get()
		}, func(key, _ string) {
			if key == emptyString {
				return
			}
			verifiedNow := verifying
			verifying = false
			if key == keyAppDetails {
				return
			}
			if verifiedNow {
				// The user switched before the repository check finished.
				selectTab(key)
			} else if !hasRelease() {
				// The lookup failed, found no releases or the user dismissed the picker.
				tab.Set(keyAppDetails)
			}
		})
	}
	refreshing := ui.NewSignal(false)
	// Reuse the list's artwork and metadata. Missing fields do not trigger
	// catalog, repository or release lookups.
	card := ui.NewMemoFunc(func() *library.Card {
		c := &library.Card{Entry: store.Entry{Repo: repo, RepositoryID: id}, DisplayName: name}
		if saved := releaseCard(release(), v.cards.Get()); saved != nil {
			*c = *saved
		}
		// The result row already merges online and local metadata by freshness.
		if row.Description != emptyString {
			c.Metadata.Description = row.Description
		}
		if row.Language != emptyString {
			c.Metadata.Language = row.Language
		}
		if row.Stars != github.SearchStarsUnknown {
			stars := int64(row.Stars)
			c.Metadata.Stars = &stars
		}
		return c
	}, nil)
	assets := v.prepareInspectorAssets(release, nil)
	assets.authorize = p.downloadGuard(tab, release, busy, latest, dismiss)
	v.applicationDetail(appDetail{
		source: introSearch, tab: tab, chooseTab: selectTab, selection: selection, id: id, repo: repo, card: card.Get,
		version: assets.version(release), release: release,
		art: func() {
			detailArtwork(name, func() *ui.Bitmap {
				if art != nil {
					return art.image.Get()
				}
				return nil
			})
		},
		actions: func() {
			versionPicker := func(choice *app.SearchSelection) {
				trigger := v.inspectorVersion(release, func() bool { return hasRelease() && busy() && !refreshing.Get() }, latest).
					Style(detailHeaderAction, s.Reverse(true), s.When(func() bool { return readingWidth(v.viewport.Get()) < dip800 }, s.MaxWidth(dip125))).TooltipTruncated()
				if selection != nil && choice == nil {
					trigger.Disabled(true)
					return
				}
				v.releaseMenu(trigger, release, choice, busy, func(item github.Release) {
					refreshing.Set(false)
					if !hasRelease() {
						tab.Set(keyReleaseAssets)
					}
					choose(item)
				}, failed, nil, v.wideDetail)
			}
			if selection != nil {
				ui.DynamicOn(selection.Get, versionPicker)
			} else {
				versionPicker(nil)
			}
			ui.Show(hasRelease, func() {
				v.inspectorLink(release)
				v.progressButton(iconRestart, v.tr(catLive), func() bool { return busy() && refreshing.Get() }, nil).
					Style(detailHeaderAction).Disabled(busy).OnClick(func() {
					refreshing.Set(true)
					refresh()
				})
			})
			p.saveButton(release, busy)
			iconButton(iconClose, v.tr(keyDismiss), dismiss).Style(detailClose)
		},
		status: func() {
			space()
			ui.Show(hasRelease, func() {
				ui.Text(func() string { return v.releaseKind(release()) }).Style(detailBadgeStyle(s.Palette.Success, pair(subMatchLight, subMatchDark))).Hidden(func() bool { return tab.Get() == keyReleaseNotes || release().Provider != sourceOfficialAPI })
				ui.Text(func() string { return v.releaseSource(release()) }).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			})
		},
		download: func(file github.Asset) {
			if file.Name == emptyString || selection == nil && releaseRepositoryID(release(), v.cards.Get()) == unsetID {
				if len(release().Assets) == emptyCount {
					ui.Text(v.tr(keyMarketNoFiles)).Style(captionStyle)
					return
				}
				v.ioAction(keyDownload, v.tr(keyMarketDownload), func() { selectTab(keyReleaseAssets) }).Style(detailPrimary)
				return
			}
			state := func() assetStatus { return assets.status(file) }
			v.detailRecommended(file, state, busy, func(st assetStatus) {
				assets.submit([]github.Asset{file}, func() {
					if now := state(); now.state == st.state && now.id == st.id {
						v.startRecommendation(release(), file, now)
					}
				})
			})
		},
		files: func() { v.releaseAssets(release, tab, assets, assetQuery, nil) },
		extra: func() {},
	})
}
