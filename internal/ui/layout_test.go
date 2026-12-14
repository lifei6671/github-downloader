package ui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPageActionStaysInPlace(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		for _, width := range []float32{820, 1180, 1440} {
			tt.Resize(width, 800)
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
				if !ok || r.H != 36 || r.W < 100 {
					t.Fatal(lang, width, item.page, r)
				}
				if item.page == pageLibrary {
					add, found := tt.Find(v.tr(keyAddApp)())
					if !found || add.Y != r.Y || add.H != r.H || add.X+add.W >= r.X {
						t.Fatal(lang, width, "library actions", add, r)
					}
				}
				if item.page == pageOverview {
					anchor = r
				} else if r != anchor {
					t.Fatal(lang, width, item.page, r, "want", anchor)
				}
			}
		}
	}
}

func TestResponsiveLayout(t *testing.T) {
	tt, v := shellFixture(t)
	populateLayout(v)
	tt.SetTitleBar(ui.TitleBar{Height: 36, Right: 144})
	locate := func(label string) ui.Rect {
		t.Helper()
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf(msgMissingIn, label, v.viewport.Get())
		}
		return rect
	}
	for i, wh := range windowSizes {
		w, h := float32(wh[0]), float32(wh[1])
		tt.Resize(w, h)
		v.page.Set(pageOverview)
		tt.Frame()
		tt.Frame()
		left, right := locate(wantAverageResponse), locate(wantCheckAll)
		margin := []float32{16, 16, 24, 32, 32, 32}[i]
		if left.X < margin || left.X > margin+30 || math.Abs(float64(right.X+right.W-w+margin)) > 2 {
			t.Fatalf(msgPageEdges, wh, left, right)
		}
		center, source := locate(wantHttpsChecks), locate(wantHostsSource)
		if i == 0 {
			if center.Y <= left.Y+100 || source.X <= center.X {
				t.Fatalf(msgCompactPanelsDidNotWrap, left, center, source)
			}
		} else {
			// Insets are the same for each heading. Subtract the two gutters.
			ratio := (center.X - left.X - 16) / (source.X - center.X - 16)
			if math.Abs(float64(ratio)-1.25) > .03 || math.Abs(float64(center.Y-left.Y)) > 6 {
				t.Fatalf(msgCardGeometry, wh, left, center, source)
			}
			second := locate(wantDomainConnections)
			if delta := second.Y - left.Y; delta < 300 || delta > 390 {
				t.Fatalf(msgFirstRowExtent, wh, delta)
			}
		}
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Frame()
		first := locate(testOwner0Motrix)
		columns := []int{2, 3, 3, 4, 5, 7}[i]
		next := locate(v.cards.Peek()[columns].Repo)
		if next.Y <= first.Y+200 {
			t.Fatalf(msgGridNextRow, wh, first, next)
		}
		if columns > 2 {
			last := locate(v.cards.Peek()[columns-1].Repo)
			if last.Y != first.Y || last.X < w*.55 {
				t.Fatalf(msgGridDidNotFill, wh, first, last)
			}
		}
		v.openSettings(pageIPs)
		tt.Frame()
		tt.Frame()
		src, pref := locate(wantHostsSource), locate(wantLocalSelect)
		if (pref.Y > src.Y+30) != (i == 0) || i == 0 && pref.Y > src.Y+85 {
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
			if gap := w - margin - action.X - action.W; gap < -1 || gap > 32 {
				t.Errorf(msgFormWidth, wh, item.tab, action)
			}
		}
	}
}

func TestDiagnosisExpansionSurvivesResize(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	v.page.Set(pageDiagnostics)
	tt.Resize(1920, 1080)
	tt.Frame()
	click(t, tt, v.tr(keyExpand)())
	for _, wh := range [][2]int{{820, 600}, {2560, 1440}} {
		tt.Resize(float32(wh[0]), float32(wh[1]))
		tt.Frame()
		if !tt.HasText(v.tr(keyCollapse)()) || !tt.HasText(v.tr(keyCopyReport)()) {
			t.Fatalf(msgDetailsLostAt, wh)
		}
	}
}

func TestLibraryKeepsVisibleItemWhenColumnCountChanges(t *testing.T) {
	tt, v := shellFixture(t)
	cards := sampleCards(100)
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Resize(1000, 680)
	tt.Frame()
	tt.Frame()
	card, ok := tt.Find(cards[0].Repo)
	if !ok {
		t.Fatal(msgFirstGridRowMissing)
	}
	tt.Scroll(ui.Point{X: card.X + 5, Y: card.Y + 5}, 0, 6*(appCellHeight+appCellGap))
	tt.Frame()
	tt.Frame()
	anchor := cards[18].Repo
	for _, wh := range [][2]int{{1000, 680}, {1920, 1080}, {2560, 1440}} {
		tt.Resize(float32(wh[0]), float32(wh[1]))
		tt.Frame()
		tt.Frame()
		r, ok := tt.Find(anchor)
		if !ok || r.Y < 0 || r.Y >= float32(wh[1]) {
			t.Fatalf(msgGridLostAt, anchor, wh, r)
		}
	}
}

func TestOverviewKeepsThreeRouteColumns(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	for _, wh := range [][2]int{{820, 600}, {1000, 680}, {1280, 800}, {2560, 1440}, {1280, 800}} {
		tt.Resize(float32(wh[0]), float32(wh[1]))
		tt.Frame()
		tt.Frame()
		ip, foundIP := tt.Find(v.tr(keyRoutePreferred)())
		dns, foundDNS := tt.Find(v.tr(keyRouteDirect)())
		relay, foundRelay := tt.Find(v.tr(keyDiagRelays)())
		if !foundIP || !foundDNS || !foundRelay || ip.X >= dns.X || dns.X >= relay.X || ip.Y != dns.Y || dns.Y != relay.Y {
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
	for _, width := range []float32{1280, 820, 1280} {
		tt.Resize(width, 800)
		v.page.Set(pageDownloads)
		tt.Frame()
		tt.Frame()
		search := find(keySearchTasks)
		right := float32(0)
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
		if (b.Y > a.Y+10) != (width == 820) {
			t.Fatalf(msgDataGrid, width, a, b)
		}
		v.openSettings(pageChannels)
		tt.Frame()
		tt.Frame()
		if tt.HasText(v.tr(keyRelayPriority)()) != (width == 1280) {
			t.Fatalf(msgUnexpectedFallbackHeaderAt, width)
		}
	}
}
