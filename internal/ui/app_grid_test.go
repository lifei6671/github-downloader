package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

const (
	gridSecondBatch = wantCount30 * sampleCount2
	gridThirdBatch  = wantCount30 * sampleCount3
)

func checkAppGrid(t *testing.T, tt *ui.Tester, label string, want int) ui.Rect {
	t.Helper()
	tt.Frame()
	tt.Frame()
	for _, n := range tt.Access().Nodes {
		if n.Role == ui.RoleList && n.Label == label {
			if n.SetSize != want {
				t.Fatal(label, n.SetSize, want, n.Bounds)
			}
			b := n.Bounds
			return ui.Rect{X: float32(b.X), Y: float32(b.Y), W: float32(b.W), H: float32(b.H)}
		}
	}
	t.Fatal(label)
	return ui.Rect{}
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
