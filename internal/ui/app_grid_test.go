package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	gridSecondBatch = wantCount30 * sampleCount2
	gridThirdBatch  = wantCount30 * sampleCount3
)

func checkAppGrid(t *testing.T, tt *ui.Tester, label string, want int) ui.Rect {
	t.Helper()
	tt.Frame()
	tt.Frame()
	n, found := tt.AccessByRole(ui.RoleList, label)
	if !found || n.SetSize != want {
		t.Fatal(label, n.SetSize, want, n.Bounds)
	}
	return n.Bounds
}

func TestDefaultWindowAppGrid(t *testing.T) {
	const fullGridHeight = sampleCount3*appCellPitch - appCellGap
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.cards.Set(sampleCards(cardCount100))
	view := classPreview(t, false)
	view.Binding.ID = sampleID1
	v.market.update(view)
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		opts := mainWindowOptions(lang, false, false)
		for _, scale := range []float32{sampleCount1, testRatio1p5} {
			tt.SetScale(scale)
			for _, page := range []string{pageLibrary, pageMarket} {
				tt.Resize(float32(opts.Width), float32(opts.Height))
				v.page.Set(page)
				box := checkAppGrid(t, tt, v.tr(page)(), wantCount30)
				if v.appGridColumns(false) != sampleCount3 || box.H < fullGridHeight || box.H > sampleCount3*appCellPitch {
					t.Error(lang, page, scale, opts.Width, opts.Height, v.appGridColumns(false), box)
				}
				if scale == testRatio1p5 {
					menuPreview(t, tt, t.Name()+hyphen+page+hyphen+lang)
				}
				tt.Resize(float32(opts.Width), float32(opts.Height)+appCellPitch)
				box = checkAppGrid(t, tt, v.tr(page)(), wantCount30)
				if box.H < fullGridHeight+appCellPitch {
					t.Error(lang, page, scale, box)
				}
			}
		}
	}
}

func TestAppGridPreload(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.cards.Set(sampleCards(cardCount100))
	v.page.Set(pageLibrary)
	label := v.tr(pageLibrary)()
	box := checkAppGrid(t, tt, label, wantCount30)
	const page = sampleCount10 * appCellPitch
	// Three rows left is too early. One row left must already load more.
	tt.Scroll(box.Center(), dip0, page-box.H-sampleCount3*appCellPitch)
	checkAppGrid(t, tt, label, wantCount30)
	tt.Scroll(box.Center(), dip0, sampleCount2*appCellPitch)
	checkAppGrid(t, tt, label, gridSecondBatch)
	menuPreview(t, tt, pageLibrary)
	tt.Scroll(box.Center(), dip0, page)
	checkAppGrid(t, tt, label, gridThirdBatch)
	v.page.Set(pageMarket)
	tt.Frame()
	v.page.Set(pageLibrary)
	checkAppGrid(t, tt, label, gridThirdBatch)
	last := v.categories.filtered()[cardCount100-lastIndexOffset]
	v.categories.search.Set(last.Repo)
	checkAppGrid(t, tt, label, singleItem)
	if _, ok := tt.Find(last.Repo); !ok {
		t.Fatal(last.Repo)
	}
	v.categories.search.Set(emptyString)
	checkAppGrid(t, tt, label, gridThirdBatch)
	tt.Scroll(box.Center(), dip0, page)
	checkAppGrid(t, tt, label, cardCount100)
	tt.Scroll(box.Center(), dip0, -page)
	checkAppGrid(t, tt, label, cardCount100)
}

func TestAppGridMarketPreload(t *testing.T) {
	tt, v := shellWithTheme(t, true)
	tt.SetReduceMotion(true)
	view := classPreview(t, false)
	view.Binding.ID = sampleID1
	v.market.update(view)
	v.page.Set(pageMarket)
	label := v.tr(pageMarket)()
	box := checkAppGrid(t, tt, label, wantCount30)
	tt.Scroll(box.Center(), dip0, sampleCount10*appCellPitch-box.H-appCellPitch)
	checkAppGrid(t, tt, label, len(view.Items))
	menuPreview(t, tt, pageMarket)
	v.market.order.Set(marketByName)
	checkAppGrid(t, tt, label, wantCount30)
}

func TestAppGridEnd(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.cards.Set(sampleCards(cardCount100))
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Key(noModifiers, ui.KeyEnd)
	checkAppGrid(t, tt, v.tr(pageLibrary)(), cardCount100)
	last := v.categories.filtered()[cardCount100-lastIndexOffset]
	if _, ok := tt.Find(last.Repo); !ok {
		t.Fatal(last.Repo)
	}
}

func TestAppGridSelectAll(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP820, testDIP600)
	v.cards.Set(sampleCards(cardCount100))
	v.page.Set(pageLibrary)
	checkAppGrid(t, tt, v.tr(pageLibrary)(), wantCount30)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	if count := v.categories.selected.PeekLen(); count != cardCount100 {
		t.Fatal(count)
	}
}

func TestAppGridLargeViewport(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP2560, testDIP1920)
	v.cards.Set(sampleCards(cardCount100))
	v.page.Set(pageLibrary)
	checkAppGrid(t, tt, v.tr(pageLibrary)(), gridSecondBatch)
}

// Compare the rendered silhouettes, ignoring the toggle's selected colors.
func densityGlyph(t *testing.T, tt *ui.Tester, label string) [testDIP16 * testDIP16]bool {
	t.Helper()
	tt.MoveTo(ui.Point{})
	tt.Frame()
	button, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatal(label)
	}
	img := tt.Image()
	center := button.Bounds.Center()
	x, y := int(center.X)-testDIP8, int(center.Y)-testDIP8
	background := img.RGBAAt(x, y).G
	var contrast [testDIP16 * testDIP16]uint8
	var peak uint8
	for i := range contrast {
		ink := img.RGBAAt(x+i%testDIP16, y+i/testDIP16).G
		contrast[i] = max(ink, background) - min(ink, background)
		peak = max(peak, contrast[i])
	}
	if peak < wantCount65 {
		t.Fatal(label, peak)
	}
	var glyph [len(contrast)]bool
	for i, delta := range contrast {
		glyph[i] = delta > peak/sampleCount2
	}
	return glyph
}

func TestCompactAppGrids(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			p := v.prefs.Peek()
			p.Language = languageEnglish
			v.savePreferences(p)
			tt.Resize(testDIP820, testDIP600)
		}
		v.cards.Set(sampleCards(cardCount100))
		view := classPreview(t, false)
		view.Binding.ID = sampleID1
		v.market.update(view)
		for _, page := range []string{pageLibrary, pageMarket} {
			v.page.Set(page)
			checkAppGrid(t, tt, v.tr(page)(), wantCount30)
			before := densityGlyph(t, tt, v.tr(keyGridShowCompact)())
			click(t, tt, v.tr(keyGridShowCompact)())
			checkAppGrid(t, tt, v.tr(page)(), wantCount30)
			after := densityGlyph(t, tt, v.tr(keyGridShowStandard)())
			changed := emptyCount
			for i := range before {
				if before[i] != after[i] {
					changed++
				}
			}
			if changed < wantCount20 {
				t.Error(page, dark, changed)
			}
			if !v.compactLibrary() || v.compactMarket() != (page == pageMarket) || tt.HasExactText(v.tr(keyLibraryDownloaded)()) {
				t.Fatal(page, v.compactLibrary(), v.compactMarket(), tt.Texts())
			}
			menuPreview(t, tt, t.Name()+hyphen+page+hyphen+v.language.Peek())
		}
		v.page.Set(pageLibrary)
		box := checkAppGrid(t, tt, v.tr(pageLibrary)(), wantCount30)
		a := &v.categories
		cards := a.filtered()
		pitch := appGridCell(true).pitch()
		cols := v.appGridColumns(true)
		if delta := a.cardAnchors[cards[cols].ID].Bounds().Y - a.cardAnchors[cards[firstIndex].ID].Bounds().Y; delta != pitch {
			t.Fatal(delta, pitch)
		}
		tt.Scroll(box.Center(), dip0, float32(wantCount30/cols-indexStep)*pitch-box.H)
		checkAppGrid(t, tt, v.tr(pageLibrary)(), gridSecondBatch)
		click(t, tt, v.tr(keyGridShowStandard)())
		checkAppGrid(t, tt, v.tr(pageLibrary)(), gridSecondBatch)
		if v.compactLibrary() || !v.compactMarket() || !tt.HasExactText(v.tr(keyLibraryDownloaded)()) {
			t.Fatal(v.prefs.Peek(), tt.Texts())
		}
	}
}

func TestCardCopyActions(t *testing.T) {
	tt, v := categoryFixture(t, false)
	card := v.categories.filtered()[firstIndex]
	for _, compact := range []bool{false, true} {
		p := v.prefs.Peek()
		p.CompactLibrary = compact
		v.prefs.Set(p)
		tt.Frame()
		for key, want := range map[string]string{keyCopyName: card.Name(), keyCopyRepository: card.Repo} {
			tt.RightClickAt(categoryPoint(t, tt, card.Name()))
			tt.Frame()
			menuPreview(t, tt, keyCopyName)
			click(t, tt, v.tr(key)())
			if tt.Clipboard() != want || v.inspecting.Peek().id != unsetID || v.categories.dragging.Peek() {
				t.Fatal(key, tt.Clipboard(), tt.Texts())
			}
		}
	}
}

func TestSelectableCardTitle(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	card := a.filtered()[firstIndex]
	for _, text := range []string{card.Name(), card.Repo} {
		node, ok := tt.AccessByRole(ui.RoleLink, text)
		if !ok {
			t.Fatal(text)
		}
		box := node.Bounds
		from, to := box.Center(), box.Center()
		from.X = box.X + dip1
		to.X = box.X + box.W - dip1
		tt.Press(from, primaryPointerButton)
		tt.MoveTo(to)
		tt.Frame()
		if a.dragging.Peek() {
			t.Fatal(text)
		}
		tt.Release(to)
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		if got := tt.Clipboard(); got != text || v.inspecting.Peek().id != unsetID || a.sortBy.Peek() != keyByAdded {
			t.Fatal(text, got, box, v.inspecting.Peek())
		}
	}
}

func TestAppGridDensityAnchor(t *testing.T) {
	for _, width := range []float32{testDIP1180, testDIP1100} {
		tt, v := shellFixture(t)
		tt.SetReduceMotion(true)
		tt.Resize(width, testDIP840)
		v.cards.Set(sampleCards(cardCount100))
		v.page.Set(pageLibrary)
		box := checkAppGrid(t, tt, v.tr(pageLibrary)(), wantCount30)
		tt.Scroll(box.Center(), dip0, sampleCount3*appCellPitch+testDIP180)
		tt.Frame()
		a := &v.categories
		id := a.filtered()[sampleCount3*v.appGridColumns(false)].ID
		before := a.cardAnchors[id].Bounds()
		click(t, tt, v.tr(keyGridShowCompact)())
		tt.Frame()
		after := a.cardAnchors[id].Bounds()
		if after.Empty() || after.Y > box.Y+dip6 || after.Y+after.H <= box.Y {
			t.Fatal(width, box, before, after)
		}
	}
}

func TestCompactAppGridOrder(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	p := v.prefs.Peek()
	p.CompactLibrary = true
	v.prefs.Set(p)
	tt.Frame()
	a := &v.categories
	cards := a.filtered()
	cols := v.appGridColumns(true)
	from := a.cardAnchors[cards[firstIndex].ID].Bounds()
	to := a.cardAnchors[cards[cols].ID].Bounds()
	// Reorder across rows while the compact grid has more columns.
	tt.Drag(ui.Point{X: from.X + from.W - testDIP80, Y: from.Y + testDIP20}, ui.Point{X: to.X + to.W - testDIP32, Y: to.Center().Y})
	run()
	if a.sortBy.Peek() != keyByCustom || a.filtered()[cols].ID != cards[firstIndex].ID {
		t.Fatal(a.sortBy.Peek(), a.filtered()[cols].ID)
	}
}

const (
	compactTestSize     = "42MB"
	compactTestTag      = "v4.0.0-nightly-20261228-arm64"
	compactTestPrevious = "v3.9.1-canary-20261227-windows"
)

func TestCompactConfirmedState(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	p := v.prefs.Peek()
	p.CompactLibrary = true
	v.savePreferences(p)
	v.page.Set(pageLibrary)
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.Pinned = false
	c.Latest = github.Release{Tag: testV200, ID: sampleID2}
	c.History = []store.History{{Tag: testV1, ReleaseID: sampleID1}, {Tag: testV200, ReleaseID: sampleID2}}
	c.State = library.Schedule{}.Version(c.Latest, c.History)
	v.cards.Set(cards)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.AccessNamed(v.tr(keyDownloadedLatest)()); !ok {
		t.Error(c.State, tt.Texts())
	}
	for _, problem := range []string{keyRefreshFailed, keyLibraryPending, keyIdentityChanged} {
		next := *c
		next.History = c.History[:singleItem]
		next.State = library.Schedule{}.Version(next.Latest, next.History)
		if problem == keyLibraryPending {
			next.Candidate = testV300
		} else {
			next.Problem = problem
		}
		v.cards.Set([]library.Card{next})
		tt.Frame()
		tt.Frame()
		_, action := tt.AccessByRole(ui.RoleButton, v.tr(keyDownloadUpdate)())
		_, warning := tt.AccessNamed(v.tr(problem)())
		if !warning || action != (problem != keyIdentityChanged) {
			t.Error(problem, next.State, warning, action, tt.Texts())
		}
	}
}

func TestCompactCardStatesAndActions(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellWithTheme(t, lang == languageEnglish)
		tt.SetReduceMotion(true)
		p := v.prefs.Peek()
		p.Language = lang
		p.CompactLibrary = true
		v.savePreferences(p)
		cards := sampleCards(cardCount100)
		for n := range cards {
			cards[n].Latest.Assets = []github.Asset{{ID: sampleID1, Name: testWindowsX64Exe, Size: int64(n+sampleCount4) * million}}
		}
		cards[firstIndex].History = nil
		cards[firstIndex].State = keyNotDownloaded
		cards[firstIndex].Latest.Prerelease = true
		cards[firstIndex].Latest.Tag = compactTestTag
		cards[secondIndex].Latest.Tag = compactTestTag
		cards[secondIndex].History[firstIndex].Tag = compactTestPrevious
		cards[secondIndex].Subscribed = true
		cards[thirdIndex].Problem = keyRefreshFailed
		library.IndexTargets(cards, nil, v.language.Peek())
		v.cards.Set(cards)
		v.page.Set(pageLibrary)
		for _, width := range []float32{testDIP1920, testDIP1440, testDIP820} {
			tt.Resize(width, testDIP900)
			tt.Frame()
			tt.Frame()
			want := wantCount8
			if width == testDIP1440 {
				want = wantCount6
			} else if width == testDIP820 {
				want = wantCount4
			}
			if cols := v.appGridColumns(true); cols != want {
				t.Fatal(width, cols)
			}
			if !tt.HasExactText(v.tr(keyCompactPreview)()) || !tt.HasExactText(compactTestTag) || tt.HasExactText(compactTestPrevious) {
				t.Fatal(lang, width)
			}
			for _, key := range []string{keyReleasePreview, keyRefreshFailed} {
				mark, ok := tt.AccessNamed(v.tr(key)())
				if !ok || mark.Bounds.W < dip16 || mark.Bounds.H < dip16 {
					t.Error(lang, width, key, mark.Bounds)
				}
			}
			menuPreview(t, tt, t.Name()+hyphen+lang+hyphen+fmt.Sprint(width))
			title, ok := tt.AccessByRole(ui.RoleLink, cards[secondIndex].Name())
			action, found := tt.AccessByRole(ui.RoleButton, v.tr(keyCompactVersions)())
			detail, seen := tt.AccessByRole(ui.RoleButton, v.tr(keyAppDetails)())
			tile := v.categories.cardAnchors[cards[secondIndex].ID].Bounds()
			if !ok || !found || !seen || title.Bounds.W < dip16 || detail.Bounds.Y+detail.Bounds.H > title.Bounds.Y || title.Bounds.Y+title.Bounds.H > action.Bounds.Y || action.Bounds.X < tile.X || action.Bounds.X+action.Bounds.W > tile.X+tile.W || detail.Bounds.W != compactArtSide || detail.Bounds.Center().X < tile.Center().X-dip1 || detail.Bounds.Center().X > tile.Center().X+dip1 {
				t.Error(width, title.Bounds, action.Bounds, detail.Bounds)
			}

		}
		click(t, tt, v.tr(keyCompactVersions)())
		if v.inspecting.Peek().id != cards[secondIndex].ID || v.inspecting.Peek().tab != keyReleaseAssets {
			t.Fatal(v.inspecting.Peek())
		}
	}
}

func TestCompactMarketToolbar(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	view := classPreview(t, false)
	view.Binding.ID = sampleID1
	v.market.update(view)
	v.page.Set(pageMarket)
	tt.Frame()
	click(t, tt, v.tr(keyGridShowCompact)())
	for _, width := range []float32{testDIP820, testDIP1440, testDIP1920} {
		tt.Resize(width, testDIP900)
		tt.Frame()
		tt.Frame()
		search, ok := tt.AccessNamed(v.tr(keyMarketSearch)())
		sort, found := tt.AccessNamed(v.tr(keySortOrder)())
		density, seen := tt.AccessNamed(v.tr(keyGridShowStandard)())
		if !ok || !found || !seen || search.Bounds.X+search.Bounds.W > sort.Bounds.X || sort.Bounds.X+sort.Bounds.W > density.Bounds.X || sort.Bounds.Center().Y != density.Bounds.Center().Y || tt.HasExactText(v.tr(catPendingApps)()) || tt.HasExactText(v.tr(catLibraryApps)()) {
			t.Fatal(width, search.Bounds, sort.Bounds, density.Bounds)
		}
	}
	menuPreview(t, tt, t.Name())
	for _, order := range []marketOrder{marketByStars, marketByRelease, marketByName, marketByListing} {
		click(t, tt, v.tr(keySortOrder)())
		click(t, tt, v.tr(string(order))())
		if v.market.order.Peek() != order || !v.compactMarket() {
			t.Fatal(order)
		}
	}
	click(t, tt, v.tr(keyAppDetails)())
	if v.market.item.Peek() == nil {
		t.Fatal(keyAppDetails)
	}
}

func TestAppGridDensityPreloadAndRemount(t *testing.T) {
	for _, snapshot := range []bool{false, true} {
		checkGridDensityRemount(t, snapshot)
	}
}

func checkGridDensityRemount(t *testing.T, snapshot bool) {
	t.Helper()
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP820, testDIP600)
	cards := sampleCards(cardCount100)
	if snapshot {
		a, view := libraryMarketFixture(t)
		i := &view.Items[firstIndex]
		c := &cards[firstIndex]
		c.RepositoryID = i.Package.Repository.NumericID()
		c.Repo = marketRepo(i.Package)
		c.Latest = github.Release{}
		v.market.view.Set(view)
		v.cardView = view
		if err := a.ShareMarketSnapshots(t.Context(), view, cards[:singleItem], false); err != nil || c.Snapshot == nil {
			t.Fatal(err, c)
		}
	}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	label := v.tr(pageLibrary)()
	box := checkAppGrid(t, tt, label, wantCount30)
	tt.Scroll(box.Center(), dip0, sampleCount4*appCellPitch)
	tt.Frame()
	click(t, tt, v.tr(keyGridShowCompact)())
	tt.Frame()
	checkAppGrid(t, tt, label, wantCount30)
	a := &v.categories
	id := a.filtered()[sampleCount4*v.appGridColumns(false)].ID
	before := a.cardAnchors[id].Bounds()
	if before.Empty() {
		t.Fatal(id, before)
	}
	a.search.Set(introSampleChinese)
	tt.Frame()
	tt.Frame()
	if len(a.filtered()) != emptyCount {
		t.Fatal(len(a.filtered()))
	}
	a.search.Set(emptyString)
	tt.Frame()
	tt.Frame()
	if after := a.cardAnchors[id].Bounds(); after != before {
		t.Fatal(id, before, after)
	}
}

func TestCompactTileMenuAndSelection(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	cards := sampleCards(sampleCount4)
	cards[secondIndex].RecommendedBytes = sampleID42 * million
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keyGridShowCompact)())
	tt.Frame()
	if !tt.HasExactText(compactTestSize) || !tt.HasExactText(starCount(cards[firstIndex].Metadata.Stars)) || !tt.HasExactText(testGo) {
		t.Fatal(tt.Texts())
	}
	if _, ok := tt.AccessNamed(fmt.Sprintf(v.tr(keyCategoryMore)(), cards[firstIndex].Name())); ok {
		t.Fatal(cards[firstIndex].Name())
	}
	tile := v.categories.cardAnchors[cards[firstIndex].ID].Bounds()
	tt.RightClickAt(ui.Point{X: tile.X + dip12, Y: tile.Center().Y})
	tt.Frame()
	if !tt.HasExactText(v.tr(keyPinApp)()) {
		t.Fatal(tt.Texts())
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	label := fmt.Sprintf(v.tr(keyCategoryMore)(), cards[secondIndex].Name())
	more, ok := tt.AccessNamed(label)
	art, found := tt.AccessByRole(ui.RoleButton, v.tr(keyAppDetails)())
	if !ok || !found || more.Bounds.X < art.Bounds.X+art.Bounds.W {
		t.Fatal(more.Bounds, art.Bounds)
	}
	click(t, tt, label)
	if !tt.HasExactText(v.tr(keyUnpinApp)()) {
		t.Fatal(tt.Texts())
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Frame()
	target := v.categories.cardAnchors[cards[secondIndex].ID].Bounds().Center()
	tt.Press(target, primaryPointerButton)
	tt.Release(target)
	tt.Frame()
	if !v.categories.selected.Has(cards[secondIndex].ID) || v.inspecting.Peek().id != unsetID {
		t.Fatal(v.categories.selected.PeekLen(), v.inspecting.Peek())
	}
}

func TestCompactSizeClearance(t *testing.T) {
	const (
		minimumGridWidth = 1420
		smallBytes       = 16 * million
		largeBytes       = 12400 * million
		largeLabel       = "12.4GB"
		belowGB          = "1000MB"
	)
	if got := compactFileSize(compactGigabyte - singleItem); got != belowGB {
		t.Fatal(got)
	}
	if got := compactFileSize(largeBytes); got != largeLabel {
		t.Fatal(got)
	}
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.SetScale(testRatio1p5)
	cards := sampleCards(cardCount1)
	c := &cards[firstIndex]
	c.RecommendedBytes = testDIP300 * million
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keyGridShowCompact)())
	for _, width := range []float32{testDIP820, testDIP1180, minimumGridWidth, testDIP1440, testDIP1920} {
		tt.Resize(width, testDIP900)
		tt.Frame()
		tt.Advance(time.Second)
		more, ok := tt.AccessNamed(fmt.Sprintf(v.tr(keyCategoryMore)(), c.Name()))
		art, found := tt.AccessByRole(ui.RoleButton, v.tr(keyAppDetails)())
		tile := v.categories.cardAnchors[c.ID].Bounds()
		if !ok || !found || more.Bounds.X < art.Bounds.X+art.Bounds.W+dip6 || tile.X+tile.W-more.Bounds.X-more.Bounds.W < dip7 {
			t.Error(width, art.Bounds, more.Bounds)
		}
		menuPreview(t, tt, fmt.Sprint(t.Name(), hyphen, width))
	}
	const wideBytes = 88800 * million
	for _, n := range []int64{smallBytes, testDIP300 * million, compactGigabyte - singleItem, largeBytes, wideBytes} {
		updated := *c
		updated.RecommendedBytes = n
		v.cards.Set([]library.Card{updated})
		tt.Frame()
		tt.Advance(time.Second)
		button, ok := tt.AccessNamed(fmt.Sprintf(v.tr(keyCategoryMore)(), c.Name()))
		label := compactFileSize(n)
		text, found := tt.Find(label)
		if !ok || !found || button.Bounds.H > dip18 || text.X < button.Bounds.X+dip3 || text.X+text.W > button.Bounds.X+button.Bounds.W-dip3 {
			t.Error(label, text, button.Bounds)
		}
		menuPreview(t, tt, t.Name()+hyphen+label)
	}
}

func TestCompactCornerContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.Resize(testDIP820, testDIP600)
		p := v.prefs.Peek()
		p.CompactLibrary = true
		v.prefs.Set(p)
		cards := sampleCards(sampleCount2)
		cards[firstIndex].Latest.Tag = testV300
		v.cards.Set(cards)
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		// The update tag is centered on its own, without a second download glyph.
		tile := v.categories.cardAnchors[cards[firstIndex].ID].Bounds()
		tag, found := tt.Find(testV300)
		if !found || tag.Center().X < tile.Center().X-dip1 || tag.Center().X > tile.Center().X+dip1 {
			t.Error(dark, tag, tile)
		}
		for _, key := range []string{keyDownloadUpdate, keyUnpinApp} {
			label := v.tr(key)()
			node, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok {
				t.Fatal(key)
			}
			center := node.Bounds.Center()
			// Exclude the outer ring and the surrounding card from the sample.
			glyph := ui.Rect{X: center.X - dip8, Y: center.Y - dip8, W: dip16, H: dip16}
			checkIdle := func() {
				t.Helper()
				// Sample both the icon and the fill, inside the circular edge.
				const maxGraySpread = 12
				img := tt.Image()
				for y := int(center.Y) - dip6; y < int(center.Y)+dip6; y++ {
					for x := int(center.X) - dip6; x < int(center.X)+dip6; x++ {
						c := img.RGBAAt(x, y)
						if max(c.R, c.G, c.B)-min(c.R, c.G, c.B) > maxGraySpread {
							t.Errorf(compactHoverReport, key, dark, c, x, y)
							return
						}
					}
				}
			}
			checkIdle()
			assertTextContrast(t, tt, label, glyph)
			tt.MoveTo(center)
			for range sampleCount8 {
				tt.Frame()
				assertTextContrast(t, tt, label, glyph)
			}
			tt.Advance(time.Second)
			menuPreview(t, tt, t.Name()+hyphen+key+hyphen+fmt.Sprint(dark))
			assertTextContrast(t, tt, label, glyph)
			tt.Press(center, primaryPointerButton)
			tt.Frame()
			tt.Advance(time.Second)
			assertTextContrast(t, tt, label, glyph)
			tt.MoveTo(ui.Point{})
			tt.Release(ui.Point{})
			for range sampleCount8 {
				tt.Frame()
				assertTextContrast(t, tt, label, glyph)
			}
			tt.Advance(time.Second)
			checkIdle()
		}
		click(t, tt, v.tr(keyDownloadUpdate)())
		if got := v.inspecting.Peek(); got.id != cards[firstIndex].ID || got.tab != keyReleaseAssets {
			t.Fatal(got)
		}
	}
}

const (
	compactHoverReport = "%s %v %v %d %d"
	// Require a visible shift after compositing the glass over the page.
	compactHoverMinChange = 60
)

// Average a strip below the title, away from the controls.
func compactShade(tt *ui.Tester, box ui.Rect) int {
	img := tt.Image()
	sum := emptyCount
	for dx := dip14; dx < dip26; dx++ {
		c := img.RGBAAt(int(box.X)+dx, int(box.Center().Y+dip8))
		sum += int(c.R) + int(c.G) + int(c.B)
	}
	return sum / (dip26 - dip14)
}

func TestCompactGlassLayersAndMotion(t *testing.T) {
	const (
		minLayerChange     = 30
		maxGlassVariation  = 12 // The page gradient shows through at different positions.
		maxHighlightChange = 18
		frameGap           = delayMillis50 * time.Millisecond
	)
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(false)
		p := v.prefs.Peek()
		p.CompactLibrary = true
		v.prefs.Set(p)
		cards := sampleCards(sampleCount8)
		v.cards.Set(cards)
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		regular := v.categories.cardAnchors[cards[firstIndex].ID].Bounds()
		pinned := v.categories.cardAnchors[cards[secondIndex].ID].Bounds()
		if regular.Empty() || pinned.Empty() {
			t.Fatal(regular, pinned)
		}
		page := tt.Image().RGBAAt(int(regular.X-dip6), int(regular.Center().Y))
		canvas := int(page.R) + int(page.G) + int(page.B)
		base, pin := compactShade(tt, regular), compactShade(tt, pinned)
		if base-canvas < minLayerChange || max(pin-base, base-pin) > maxGlassVariation {
			t.Error(dark, canvas, base, pin)
		}
		// The empty strip above the artwork should not form a bright band.
		for _, box := range []ui.Rect{regular, pinned} {
			top := tt.Image().RGBAAt(int(box.Center().X), int(box.Y+dip6))
			highlight := int(top.R) + int(top.G) + int(top.B)
			middle := compactShade(tt, box)
			if max(highlight-middle, middle-highlight) > maxHighlightChange {
				t.Error(dark, box, highlight, middle)
			}
		}
		between := func(a, mid, b int) bool { return min(a, b) < mid && mid < max(a, b) }
		var regularHover int
		for _, tile := range []ui.Rect{regular, pinned} {
			shade := func() int { return compactShade(tt, tile) }
			idle := shade()
			tt.MoveTo(tile.Center())
			tt.Advance(frameGap)
			enter := shade()
			tt.Advance(time.Second)
			over := shade()
			if tile == regular {
				regularHover = over
			} else if max(regularHover-over, over-regularHover) > maxGlassVariation {
				t.Error(dark, regularHover, over)
			}
			tt.MoveTo(ui.Point{})
			tt.Advance(frameGap)
			leave := shade()
			tt.Advance(time.Second)
			if !between(idle, enter, over) || !between(over, leave, idle) || shade() != idle {
				t.Error(dark, idle, enter, over, leave, shade())
			}
		}
		// Reverse in flight without jumping to either endpoint.
		tt.MoveTo(regular.Center())
		tt.Advance(frameGap)
		mid := compactShade(tt, regular)
		tt.MoveTo(pinned.Center())
		tt.Advance(frameGap)
		if back := compactShade(tt, regular); !between(mid, back, base) {
			t.Error(dark, base, mid, back)
		}
	}
}

func TestCompactTileHover(t *testing.T) {
	checkGridTileHover(t, true)
}

func TestStandardTileHover(t *testing.T) {
	checkGridTileHover(t, false)
}

func checkGridTileHover(t *testing.T, compact bool) {
	t.Helper()
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		p := v.prefs.Peek()
		p.CompactLibrary, p.CompactMarket = compact, compact
		v.prefs.Set(p)
		cards := sampleCards(sampleCount8)
		cards[thirdIndex].Problem = keyRefreshFailed
		v.cards.Set(cards)
		view := classPreview(t, false)
		view.Binding.ID = sampleID1
		v.market.update(view)
		settle := func() { tt.Frame(); tt.Frame() }
		check := func(box ui.Rect, label string) {
			t.Helper()
			if box.Empty() {
				t.Fatal(label)
			}
			shade := func() int {
				if compact {
					return compactShade(tt, box)
				}
				// Read the clear padding beside the standard version comparison.
				pixel := tt.Image().RGBAAt(int(box.X+dip8), int(box.Center().Y))
				return int(pixel.R) + int(pixel.G) + int(pixel.B)
			}
			tt.MoveTo(ui.Point{})
			settle()
			idle := shade()
			for _, point := range []ui.Point{{X: box.X + dip12, Y: box.Center().Y}, {X: box.Center().X, Y: box.Y + dip44}, {X: box.Center().X, Y: box.Y + testDIP90}} {
				tt.MoveTo(point)
				settle()
				if hover := shade(); max(hover-idle, idle-hover) < compactHoverMinChange {
					t.Errorf(compactHoverReport, label, dark, point, idle, hover)
					break
				}
			}
			menuPreview(t, tt, t.Name()+hyphen+label+hyphen+fmt.Sprint(dark))
			tt.MoveTo(ui.Point{})
			settle()
			if after := shade(); after != idle {
				t.Error(label, after, idle)
			}
		}
		v.page.Set(pageLibrary)
		settle()
		for _, c := range cards[:sampleCount3] {
			check(v.categories.cardAnchors[c.ID].Bounds(), c.Name())
		}
		v.page.Set(pageMarket)
		settle()
		art, ok := tt.AccessByRole(ui.RoleButton, v.tr(keyAppDetails)())
		if !ok {
			t.Fatal(keyAppDetails)
		}
		var box ui.Rect
		for _, panel := range v.market.anchors {
			if panel.Bounds().Contains(art.Bounds.Center()) {
				box = panel.Bounds()
				break
			}
		}
		check(box, pageMarket)
	}
}

func TestCompactGlassPreferences(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		p := v.prefs.Peek()
		p.CompactLibrary = true
		v.prefs.Set(p)
		cards := sampleCards(singleItem)
		v.cards.Set(cards)
		v.page.Set(pageLibrary)
		for _, pref := range []ui.Preferences{{ReduceTransparency: true}, {HighContrast: true}, {}} {
			tt.SetPreferences(pref)
			tt.Frame()
			tt.Advance(time.Second)
			box := v.categories.cardAnchors[cards[firstIndex].ID].Bounds()
			if box.Empty() {
				t.Fatal(box)
			}
			// The page tint only shows through when transparency is enabled.
			img := tt.Image()
			upper := img.RGBAAt(int(box.X+dip16), int(box.Y+dip48))
			lower := img.RGBAAt(int(box.X+box.W-dip16), int(box.Y+box.H-dip60))
			if (upper == lower) != (pref.ReduceTransparency || pref.HighContrast) {
				t.Fatal(dark, pref, upper, lower)
			}
		}
	}
}

func TestCompactOrganizeSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		p := v.prefs.Peek()
		p.CompactLibrary = true
		v.prefs.Set(p)
		cards := sampleCards(sampleCount8)
		cards[secondIndex].RecommendedBytes = sampleID42 * million
		v.cards.Set(cards)
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Frame()
		click(t, tt, v.tr(keyOrganizeApps)())
		tt.Frame()
		a := &v.categories
		rows := a.filtered()
		first := rows[firstIndex]
		label := fmt.Sprintf(v.tr(keySelectApp)(), first.Name())
		if !tt.HasExactText(testV200) || !tt.HasExactText(compactTestSize) {
			t.Fatal(dark, tt.Texts())
		}
		for _, key := range []string{keyUnpinApp, keyDownloadUpdate, keyAppDetails, keyCompactVersions} {
			if _, ok := tt.AccessByRole(ui.RoleButton, v.tr(key)()); ok {
				t.Error(dark, key)
			}
		}
		selectTile := func(c library.Card, mods ui.Modifiers) {
			at := a.cardAnchors[c.ID].Bounds().Center()
			tt.Press(at, mods)
			tt.Release(at)
			tt.Frame()
		}
		tt.MoveTo(ui.Point{})
		tile := a.cardAnchors[first.ID].Bounds()
		if tile.H != dip208 {
			t.Fatal(tile)
		}
		fill := func() int {
			tt.Advance(time.Second)
			pixel := tt.Image().RGBAAt(int(tile.X+dip20), int(tile.Center().Y))
			return int(pixel.R) + int(pixel.G) + int(pixel.B)
		}
		idle := fill()
		selectTile(first, noModifiers)
		hover := fill()
		tt.MoveTo(ui.Point{})
		selected := fill()
		if dark && !(idle < selected && selected < hover) || !dark && !(idle > selected && selected > hover) {
			t.Error(dark, idle, selected, hover)
		}
		tt.Frame()
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || !button.Selected || v.inspecting.Peek().id != unsetID {
			t.Fatal(label, button.Selected, v.inspecting.Peek())
		}
		box := button.Bounds
		assertTextContrast(t, tt, label, ui.Rect{X: box.X + dip14, Y: box.Y + dip14, W: dip16, H: dip16})
		menuPreview(t, tt, t.Name()+hyphen+fmt.Sprint(dark))
		m := movingCard{card: first, selected: a.selected.PeekHas(first.ID)}
		drag := ui.NewTester(func() { v.drawDragCard(m, true, sampleCount1) }, box.W, box.H)
		t.Cleanup(drag.Close)
		drag.Frame()
		assertTextContrast(t, drag, label, ui.Rect{X: dip14, Y: dip14, W: dip16, H: dip16})
		selectTile(rows[thirdIndex], ui.Shift)
		if a.selected.PeekLen() != sampleCount3 {
			t.Fatal(a.selected.PeekLen())
		}
		if err := tt.Focus(label); err != nil {
			t.Fatal(err)
		}
		tt.Key(noModifiers, ui.KeySpace)
		tt.Frame()
		if a.selected.PeekHas(first.ID) || a.selected.PeekLen() != sampleCount2 {
			t.Fatal(a.selected.PeekLen())
		}
	}
}

const (
	categoryToolbarChineseWidth = 1320
	categoryToolbarEnglishWidth = 1370
)

func TestLibraryCategoryToolbarBounds(t *testing.T) {
	tt, v := categoryFixture(t, false)
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		for _, id := range []int64{uncategorizedID, sampleID1} {
			v.categories.active.Set(id)
			for _, width := range []float32{categoryToolbarChineseWidth, categoryToolbarEnglishWidth, testDIP1440, testDIP1920} {
				tt.Resize(width, testDIP900)
				tt.Frame()
				tt.Frame()
				search, a := tt.AccessNamed(v.tr(keySearchApps)())
				filter, b := tt.AccessNamed(v.tr(keyCategoryFilter)())
				sort, c := tt.AccessNamed(v.tr(keySortOrder)())
				density, d := tt.AccessNamed(v.tr(keyGridShowCompact)())
				right := width - v.layout.Peek().margin
				t.Log(lang, id, width, search.Bounds, filter.Bounds, sort.Bounds, density.UnclippedBounds, right)
				if id == sampleID1 && (width == categoryToolbarChineseWidth && lang == languageChinese || width == categoryToolbarEnglishWidth && lang == languageEnglish) {
					menuPreview(t, tt, t.Name()+hyphen+lang)
				}
				if !a || !b || !c || !d || search.Bounds.X+search.Bounds.W > filter.Bounds.X || filter.Bounds.X+filter.Bounds.W > sort.Bounds.X || sort.Bounds.X+sort.Bounds.W > density.Bounds.X || density.Bounds.W < dip36 || density.UnclippedBounds.X+density.UnclippedBounds.W > right {
					t.Error(lang, id, width, search.Bounds, filter.Bounds, sort.Bounds, density.UnclippedBounds, right)
				}
			}
		}
	}
}
