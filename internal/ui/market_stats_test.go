package ui

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

func TestDetailTopicBadges(t *testing.T) {
	const topics = "android apple-ecosystem connect electron remote-control remote-desktop screen-sharing windows windows-macos-linux-android-cross-platform-desktop"
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	cards := sampleCards(singleItem)
	card := &cards[firstIndex]
	card.Metadata.Topics = strings.Fields(topics)
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	v.inspecting.Set(appInspection{id: card.ID})
	for _, width := range []float32{testDIP1440, testDIP820} {
		tt.Resize(width, testDIP1080)
		tt.Frame()
		tt.Advance(time.Second)
		title, ok := tt.Find(v.tr(keyDetailTopics)())
		if !ok {
			t.Fatal(tt.Texts())
		}
		var firstY, lastY float32
		for i, topic := range card.Metadata.Topics {
			bounds, ok := tt.Find(topic)
			if !ok || bounds.Y < lastY || bounds.Y < title.Y+title.H || bounds.W > detailSidebarWidth-dip2*detailReadmeInset {
				t.Fatal(topic, bounds, tt.Texts())
			}
			if i == firstIndex {
				firstY = bounds.Y
			}
			lastY = bounds.Y
		}
		link, ok := tt.Find(v.tr(keyMarketRepo)())
		if !ok || lastY <= firstY || link.Y <= lastY {
			t.Fatal(firstY, lastY, link)
		}
	}
}

const (
	marketStatsFixture  = `{"id":123456,"private":false,"full_name":"example-owner/example-app","language":"Rust","stargazers_count":0,"topics":["annotation"]}`
	marketStatsLanguage = "Rust"
	marketStatsTopic    = "annotation"
)

func TestMarketStatsWhileDetailOpen(t *testing.T) {
	for _, missing := range []bool{false, true} {
		a, view := libraryMarketFixture(t)
		item := &view.Items[firstIndex]
		a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case fixtureRoot:
				return projectResponse(http.StatusOK, marketStatsFixture), nil
			case fixtureLatest:
				if missing {
					return projectResponse(http.StatusNotFound, emptyString), nil
				}
				return projectResponse(http.StatusOK, fixtureLiveRelease), nil
			case fixtureLiveAssets:
				return projectResponse(http.StatusOK, fixtureLiveFiles), nil
			default:
				return nil, network.ErrBudget
			}
		})
		tt, v := shellWithTheme(t, false)
		tt.SetReduceMotion(true)
		v.app, v.ctx = a, t.Context()
		v.background = func(fn func()) { fn() }
		v.post = v.background
		d := v.market
		d.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		click(t, tt, item.Package.Name)
		tt.Frame()
		click(t, tt, v.tr(catLive)())
		tt.Frame()
		check := func() {
			t.Helper()
			m := d.marketCardData(item, nil).Metadata
			if m.Stars == nil || *m.Stars != emptyCount || m.Language != marketStatsLanguage || len(m.Topics) != singleItem || m.Topics[firstIndex] != marketStatsTopic ||
				!tt.HasText(marketStatsLanguage) || !tt.HasText(marketStatsTopic) {
				t.Error(missing, m, tt.Texts())
			}
		}
		check()
		if !missing {
			// Reopen before the next clock tick. The cached release carries no repository stats.
			click(t, tt, v.tr(keyMarketBack)())
			tt.Frame()
			click(t, tt, item.Package.Name)
			tt.Frame()
			check()
		}
	}
}
