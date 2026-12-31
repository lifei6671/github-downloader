package ui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPageActionStaysInPlace(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		for _, width := range []float32{testDIP820, testDIP1180, testDIP1440} {
			tt.Resize(width, testDIP800)
			var anchor ui.Rect
			for _, item := range []struct{ page, action string }{
				{pageOverview, keyCheckAll}, {pageRelease, keyRefreshPage}, {pageDownloads, keyNewDownload},
				{pageLibrary, keyCheckUpdates}, {pageDiagnostics, keyDiagRetry}, {pageIPs, keyUpdateNow}, {pageChannels, keyCheckRelays},
			} {
				if item.page == pageIPs || item.page == pageChannels {
					v.openSettings(item.page)
				} else {
					v.page.Set(item.page)
				}
				tt.Frame()
				tt.Frame()
				r, ok := tt.Find(v.tr(item.action)())
				if !ok || r.H != testDIP36 || r.W < testDIP100 {
					t.Fatal(lang, width, item.page, r)
				}
				if item.page == pageLibrary {
					add, found := tt.Find(v.tr(keyAddApp)())
					if !found || add.Y != r.Y || add.H != r.H || add.X+add.W >= r.X {
						t.Fatal(lang, width, sampleLibraryActions, add, r)
					}
				}
				if item.page == pageOverview {
					anchor = r
				} else if r != anchor {
					t.Fatal(lang, width, item.page, r, sampleWant, anchor)
				}
			}
		}
	}
}

func TestLibraryAuthToast(t *testing.T) {
	const (
		lightPreview = "library-auth-light.png"
		darkPreview  = "library-auth-dark.png"
	)
	for _, lang := range []string{languageChinese, languageEnglish} {
		dark := lang == languageEnglish
		tt, v := categoryFixture(t, dark)
		v.language.Set(lang)
		tt.Resize(testDIP820, testDIP600)
		tt.Frame()
		tt.Frame()
		find := func(label string) ui.Rect {
			t.Helper()
			box, ok := tt.Find(label)
			if !ok {
				t.Fatal(lang, label, tt.Texts())
			}
			return box
		}
		summary := fmt.Sprintf(v.tr(keyLibrarySummary)(), cardCount6, sampleCount3, emptyCount)
		original := find(summary)
		search := find(v.tr(keySearchApps)())
		card := find(testMotrix)
		notice := v.tr(keyLibraryAuthRetry)()
		v.authPaused.Set(true)
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		row := find(notice)
		texts := tt.Texts()
		first := slices.Index(texts, notice)
		if find(summary) != original || find(v.tr(keySearchApps)()) != search || find(testMotrix) != card ||
			row.X+row.W > testDIP820 || first < firstIndex || slices.Contains(texts[first+indexStep:], notice) ||
			tt.HasText(v.tr(keyLibraryPending)()) || !tt.HasText(v.tr(keyDismiss)()) {
			t.Fatal(lang, row, original, tt.Texts())
		}
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			file := lightPreview
			if dark {
				file = darkPreview
			}
			savePreview(t, filepath.Join(dir, file), tt.Image())
		}
		click(t, tt, v.tr(keyDismiss)())
		tt.MoveTo(card.Center())
		v.cards.Set(slices.Clone(v.cards.Peek()))
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if tt.HasText(notice) {
			t.Fatal(msgToastLeftBehind, tt.Texts())
		}
		v.authPaused.Set(false)
		tt.Frame()
		v.authPaused.Set(true)
		tt.Frame()
		tt.Advance(testSeconds7 * time.Second)
		find(notice)
		tt.Advance(testSeconds2 * time.Second)
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if tt.HasText(notice) {
			t.Fatal(msgToastLeftBehind, tt.Texts())
		}
		v.authPaused.Set(false)
		tt.Frame()
		v.authPaused.Set(true)
		tt.Frame()
		find(notice)
		v.authPaused.Set(false)
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		if tt.HasText(notice) || find(summary) != original {
			t.Fatal(lang, tt.Texts())
		}
	}
}

func TestLibraryHeaderModes(t *testing.T) {
	// Fractional advances can leave a subpixel rounding error after flex layout.
	sameSlot := func(a, b ui.Rect) bool {
		return math.Abs(float64(a.X-b.X)) < testDIPp001 && a.Y == b.Y && a.W == b.W && a.H == b.H
	}
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := categoryFixture(t, lang == languageEnglish)
		v.language.Set(lang)
		box := func(key string) ui.Rect {
			t.Helper()
			r, ok := tt.Find(v.tr(key)())
			if !ok {
				t.Fatal(lang, key)
			}
			return r
		}
		for _, width := range []float32{testDIP820, testDIP1040, testDIP1200, testDIP1440} {
			tt.Resize(width, testDIP800)
			tt.Frame()
			tt.Frame()
			if tt.HasText(v.tr(catTitle)()) {
				t.Fatal(lang, width, catTitle)
			}
			search, systems, cpus, sortBy := box(keySearchApps), box(keyReleasePlatform), box(keyReleaseArch), box(keySortOrder)
			if systems.H != testDIP32 || systems.H != cpus.H || systems.Y != cpus.Y || systems.X+systems.W >= cpus.X || search.W < testDIP100 {
				t.Fatal(lang, width, search, systems, cpus)
			}
			for _, tab := range []ui.Rect{systems, cpus} {
				var group ui.Rect
				for _, node := range tt.AccessAll() {
					if node.Role == ui.RoleTabList {
						r := node.Bounds
						if r.Contains(tab.Center()) {
							group = r
							break
						}
					}
				}
				if group.H != sortBy.H || group.Center().Y != tab.Center().Y ||
					group.Y+group.H > sortBy.Y && (group.Y != sortBy.Y || group.Center().Y != search.Center().Y || group.X+group.W >= search.X) {
					t.Fatal(lang, width, group, tab, search, sortBy)
				}
			}
			if width <= testDIP1040 && systems.Y+systems.H > search.Y ||
				width >= testDIP1440 && (cpus.X+cpus.W >= search.X || search.X+search.W >= sortBy.X || systems.Center().Y != search.Center().Y) {
				t.Fatal(lang, width, search, systems, cpus, sortBy)
			}
			importStars, add, organize, check := box(keyStarsImport), box(keyAddApp), box(keyOrganizeApps), box(keyCheckUpdates)
			if dir := os.Getenv(testStitchPreview); dir != emptyString {
				if lang == languageEnglish && width == testDIP820 {
					savePreview(t, filepath.Join(dir, fileToolbarDarkPng), tt.Image())
				}
				if lang == languageChinese && width == testDIP1200 {
					savePreview(t, filepath.Join(dir, fileToolbarLightPng), tt.Image())
				}
			}
			if importStars.Y != add.Y || importStars.H != add.H || importStars.X+importStars.W >= add.X || check.X+check.W > width {
				t.Fatal(lang, width, importStars, add, organize, check)
			}
			grid, _ := tt.Find(testMotrix)
			if add.X+add.W >= organize.X || organize.X+organize.W >= check.X {
				t.Fatal(lang, width, add, organize, check)
			}
			click(t, tt, v.tr(keyAddApp)())
			if tt.HasText(v.tr(keyStarsImport)()) {
				t.Fatal(msgImportActionOverlapsTheAddForm)
			}
			repo, category, confirm := box(keyRepoInput), box(keyAppCategory), box(keyAddRepo)
			if !tt.Focused(v.tr(keyRepoInput)()) || repo.Y != add.Y || repo.W < testDIP150 ||
				repo.X+repo.W > category.X || category.X >= confirm.X || confirm.Y != add.Y || box(keyCancel).X <= confirm.X {
				t.Fatal(lang, width, repo, category, confirm)
			}
			if width >= testDIP1200 && (!sameSlot(confirm, add) || !sameSlot(box(keyCheckUpdates), check)) {
				t.Fatal(msgConfirmShouldReplaceAddInPlace, lang, width, add, confirm)
			}
			if r, ok := tt.Find(testMotrix); !ok || r != grid {
				t.Fatal(msgOpeningTheFormShiftedTheGrid, grid, r)
			}
			click(t, tt, v.tr(keyCancel)())
			tt.Frame()
			if !tt.Focused(v.tr(keyAddApp)()) {
				t.Fatal(msgCancelDidNotReturnFocusToAdd)
			}
			click(t, tt, v.tr(keyOrganizeApps)())
			if !sameSlot(box(keyFinishOrganizing), organize) || box(keyMoveToCategory).Y >= grid.Y || box(keyClearSelection).Y >= grid.Y {
				t.Fatal(msgOrganizeControlsMovedOrMissingAboveCards, lang, width)
			}
			click(t, tt, v.tr(keyFinishOrganizing)())
		}
	}
}

func TestResponsiveLayout(t *testing.T) {
	tt, v := shellFixture(t)
	populateLayout(v)
	tt.SetTitleBar(ui.TitleBar{Height: testDIP36, Right: testDIP144})
	locate := func(label string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf(msgMissingIn, label, v.viewport.Get())
		}
		return rect
	}
	for i, wh := range windowSizes {
		w, h := float32(wh[firstIndex]), float32(wh[secondIndex])
		tt.Resize(w, h)
		v.page.Set(pageOverview)
		tt.Frame()
		tt.Frame()
		left, right := locate(wantAverageResponse), locate(wantCheckAll)
		margin := []float32{testDIP16, testDIP16, testDIP24, testDIP32, testDIP32, testDIP32}[i]
		if left.X < margin || left.X > margin+testDIP30 || math.Abs(float64(right.X+right.W-w+margin)) > wantCount2 {
			t.Fatalf(msgPageEdges, wh, left, right)
		}
		center, source := locate(wantHttpsChecks), locate(wantHostsSource)
		if i == firstIndex {
			if center.Y <= left.Y+testDIP100 || source.X <= center.X {
				t.Fatalf(msgCompactPanelsDidNotWrap, left, center, source)
			}
		} else {
			// Insets are the same for each heading. Subtract the two gutters.
			ratio := (center.X - left.X - testDIP16) / (source.X - center.X - testDIP16)
			if math.Abs(float64(ratio)-testDIP1p25) > testDIPp03 || math.Abs(float64(center.Y-left.Y)) > wantCount6 {
				t.Fatalf(msgCardGeometry, wh, left, center, source)
			}
			second := locate(wantDomainConnections)
			if delta := second.Y - left.Y; delta < wantCount300 || delta > wantCount390 {
				t.Fatalf(msgFirstRowExtent, wh, delta)
			}
		}
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Frame()
		first := locate(testOwner0Motrix)
		columns := []int{sampleCount2, sampleCount3, sampleCount3, sampleCount3, sampleCount5, sampleCount7}[i]
		next := locate(v.cards.Peek()[columns].Repo)
		if next.Y <= first.Y+testDIP200 {
			t.Fatalf(msgGridNextRow, wh, first, next)
		}
		if columns > wantCount2 {
			last := locate(v.cards.Peek()[columns-unitStep].Repo)
			if last.Y != first.Y || last.X < w*testDIPp55 {
				t.Fatalf(msgGridDidNotFill, wh, first, last)
			}
		}
		v.openSettings(pageIPs)
		tt.Frame()
		tt.Frame()
		src, pref := locate(wantHostsSource), locate(wantLocalSelect)
		if (pref.Y > src.Y+testDIP30) != (i == firstIndex) || i == firstIndex && pref.Y > src.Y+testDIP85 {
			t.Fatalf(msgSettingsWidth, wh, src, pref)
		}
		// Each settings page should reach the right margin, allowing for
		// the inset of its last control or label inside the card.
		for _, item := range []struct{ tab, edge string }{
			{keyAppearance, keyThemeDark}, {keyNetwork, keyNetworkScope},
			{pageIPs, keyUpdateNow}, {pageChannels, keyCheckRelays},
			{keyDownloadPrefs, keyTaskChangeDir}, {keyData, keyRetentionHint}, {keyAbout, keyCheckSelf},
		} {
			v.openSettings(item.tab)
			tt.Frame()
			tt.Frame()
			action := locate(v.tr(item.edge)())
			if gap := w - margin - action.X - action.W; gap < -unitStep || gap > testDIP32 {
				t.Errorf(msgFormWidth, wh, item.tab, action)
			}
		}
	}
}

func TestDiagnosisExpansionSurvivesResize(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	v.page.Set(pageDiagnostics)
	tt.Resize(testDIP1920, testDIP1080)
	tt.Frame()
	click(t, tt, v.tr(keyExpand)())
	for _, wh := range [][pairLength]int{{testDIP820, testDIP600}, {testDIP2560, testDIP1440}} {
		tt.Resize(float32(wh[firstIndex]), float32(wh[secondIndex]))
		tt.Frame()
		if !tt.HasText(v.tr(keyCollapse)()) || !tt.HasText(v.tr(keyCopyReport)()) {
			t.Fatalf(msgDetailsLostAt, wh)
		}
	}
}

func TestLibraryKeepsVisibleItemWhenColumnCountChanges(t *testing.T) {
	tt, v := shellFixture(t)
	cards := sampleCards(cardCount100)
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Resize(testDIP1000, testDIP680)
	tt.Frame()
	tt.Frame()
	card, ok := tt.Find(cards[firstIndex].Repo)
	if !ok {
		t.Fatal(msgFirstGridRowMissing)
	}
	tt.Scroll(ui.Point{X: card.X + testDIP5, Y: card.Y + testDIP5}, testDIP0, testDIP6*(appCellHeight+appCellGap))
	tt.Frame()
	tt.Frame()
	anchor := cards[sampleCount18].Repo
	for _, wh := range [][pairLength]int{{testDIP1000, testDIP680}, {testDIP1920, testDIP1080}, {testDIP2560, testDIP1440}} {
		tt.Resize(float32(wh[firstIndex]), float32(wh[secondIndex]))
		tt.Frame()
		tt.Frame()
		r, ok := tt.Find(anchor)
		if !ok || r.Y < testDIP0 || r.Y >= float32(wh[secondIndex]) {
			t.Fatalf(msgGridLostAt, anchor, wh, r)
		}
	}
}

func TestOverviewKeepsThreeRouteColumns(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	for _, wh := range [][pairLength]int{{testDIP820, testDIP600}, {testDIP1000, testDIP680}, {testDIP1280, testDIP800}, {testDIP2560, testDIP1440}, {testDIP1280, testDIP800}} {
		tt.Resize(float32(wh[firstIndex]), float32(wh[secondIndex]))
		tt.Frame()
		tt.Frame()
		ip, foundIP := tt.Find(v.tr(keyRoutePreferred)())
		dns, foundDNS := tt.Find(v.tr(keyRouteDirect)())
		relay, foundRelay := tt.Find(v.tr(keyDiagRelays)())
		if !foundIP || !foundDNS || !foundRelay || relay.X >= ip.X || ip.X >= dns.X || ip.Y != dns.Y || dns.Y != relay.Y {
			t.Fatalf(msgUnexpectedRouteGroupPlacementAt, wh, dns, relay)
		}
	}
}

func TestToolbarsAndSettingsReflow(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	find := func(key string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(v.tr(key)())
		if !ok {
			t.Fatalf(msgMissingIn, key, v.viewport.Get())
		}
		return rect
	}
	for _, width := range []float32{testDIP1280, testDIP820, testDIP1280} {
		tt.Resize(width, testDIP800)
		v.page.Set(pageDownloads)
		tt.Frame()
		tt.Frame()
		search := find(keySearchTasks)
		right := float32(sampleCount0)
		for _, key := range []string{keyPauseAll, keyResumeAll, keyRetryAll, keyRefreshPage} {
			button := find(key)
			if button.Y >= search.Y+search.H || button.Y+button.H <= search.Y || button.X < right || button.X+button.W > search.X || search.X+search.W > width {
				t.Fatalf(msgToolbarSearch, width, search, key, button)
			}
			right = button.X + button.W
		}
		v.openSettings(keyData)
		tt.Frame()
		tt.Frame()
		a, b := find(keyMappingCache), find(keyDownloadFootprint)
		if (b.Y > a.Y+testDIP10) != (width == testDIP820) {
			t.Fatalf(msgDataGrid, width, a, b)
		}
		v.openSettings(pageChannels)
		tt.Frame()
		tt.Frame()
		if tt.HasText(v.tr(keyRelayPriority)()) != (width == testDIP1280) {
			t.Fatalf(msgUnexpectedFallbackHeaderAt, width)
		}
	}
}

func TestRightEdgeScrollbarDrag(t *testing.T) {
	for _, page := range []string{pageLibrary, pageDownloads, pageRelease, pageDiagnostics, pageOverview, pageSettings} {
		for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, testRatio1p75, sampleCount2} {
			t.Run(fmt.Sprintf(formatSG, page, scale), func(t *testing.T) {
				tt, v := shellFixture(t)
				tt.SetReduceMotion(true)
				populateLayout(v)
				w, h := float32(testDIP1920), float32(testDIP1080)
				label := testOwner0Motrix
				switch page {
				case pageLibrary:
					v.cards.Set(sampleCards(cardCount100))
				case pageRelease:
					release := v.release.Peek()
					release.Assets = slices.Clone(release.Assets)
					for i := range release.Assets {
						release.Assets[i].Name = fmt.Sprintf(testAssetZip, i)
						release.Assets[i].URL = fmt.Sprintf(urlGithubComORReleasesDownloadV1AssetZip, i)
					}
					v.showTestRelease(release)
					label = testAsset00Zip
				case pageDownloads:
					label = v.tasks.Peek()[firstIndex].Path
				case pageDiagnostics:
					label = v.tr(keyConnectionChecked)()
					w, h = testDIP1000, testDIP640
				case pageOverview:
					label = wantAverageResponse
					w, h = testDIP820, testDIP600
				case pageSettings:
					v.openSettings(pageIPs)
					label = v.tr(keyHostsSource)()
					w, h = testDIP820, testDIP600
				}
				tt.Resize(w, h)
				tt.SetScale(scale)
				v.page.Set(page)
				tt.Frame()
				tt.Frame()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatal(label, tt.Texts())
				}
				// Drag the last physical pixel of the scroll area, now inside
				// the version dialog for release assets.
				right := w
				if page == pageRelease {
					dialog, found := tt.AccessByRole(ui.RoleDialog, emptyString)
					want := min(readingWidth(v.viewport.Peek()), introExpectedDialogMax)
					if !found || dialog.Bounds.W < want-testDIP0p5 || dialog.Bounds.W > want+testDIP0p5 {
						t.Fatal(dialog.Bounds, want)
					}
					right = dialog.Bounds.X + dialog.Bounds.W - readingDialogInset + scrollTrack
				}
				from := ui.Point{X: right - testDIP1/scale, Y: r.Y + testDIP6}
				tt.MoveTo(from)
				tt.Frame()
				tt.Press(from, primaryPointerButton)
				tt.Frame()
				if after, ok := tt.Find(label); !ok || after.Y != r.Y {
					t.Fatal(msgTrackPagedOnPress, after)
				}
				to := ui.Point{X: from.X, Y: from.Y + testDIP150}
				tt.MoveTo(to)
				tt.Frame()
				tt.Release(to)
				tt.Frame()
				if after, ok := tt.Find(label); ok && after.Y >= r.Y-unitStep {
					t.Fatal(msgRightEdgeDidNotDrag, after)
				}
			})
		}
	}
}

const (
	cardCount100                                = 100
	fileToolbarDarkPng                          = "toolbar-dark.png"
	fileToolbarLightPng                         = "toolbar-light.png"
	formatSG                                    = "%s/%g"
	msgCancelDidNotReturnFocusToAdd             = "cancel did not return focus to add"
	msgConfirmShouldReplaceAddInPlace           = "confirm should replace add in place"
	msgImportActionOverlapsTheAddForm           = "import action overlaps the add form"
	msgOpeningTheFormShiftedTheGrid             = "opening the form shifted the grid"
	msgOrganizeControlsMovedOrMissingAboveCards = "organize controls moved or missing above cards"
	msgRightEdgeDidNotDrag                      = "right edge did not drag"
	msgTrackPagedOnPress                        = "track paged on press"
	sampleLibraryActions                        = "library actions"
	sampleWant                                  = "want"
)
