package ui

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestAddAppQuotaOpensAccountSettings(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellWithTheme(t, lang == languageEnglish)
		tt.SetReduceMotion(true)
		tt.Resize(testDIP820, testDIP600)
		v.ctx = t.Context()
		v.language.Set(lang)
		v.page.Set(pageLibrary)
		tt.Frame()
		a, err := app.Open(v.ctx, t.TempDir(), true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Close() })
		v.app = a
		v.post = func(f func()) { f() }
		v.background = v.post
		cause := network.ErrBudget
		a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
			return nil, cause
		})
		click(t, tt, v.tr(keyAddApp)())
		tt.Type(urlGithubComORIssues17)
		click(t, tt, v.tr(keyAddRepo)())
		tt.Advance(testMilliseconds300 * time.Millisecond)
		action := v.tr(keyQuotaSettings)()
		button, ok := tt.Find(action)
		tab, _ := tt.Find(v.tr(pageMarket)())
		if !ok || button.Y <= tab.Y+tab.H || button.Y > testDIP144 || !tt.HasText(v.tr(keyQuotaLogin)()) || tt.HasText(v.tr(keyCheckLimited)()) {
			t.Fatal(tab, button, tt.Texts())
		}
		menuPreview(t, tt, libraryQuotaEvent+lang)
		click(t, tt, action)
		if v.page.Peek() != pageSettings || v.settingsTab.Peek() != accountTab || tt.HasText(action) {
			t.Fatal(v.page.Peek(), v.settingsTab.Peek(), tt.Texts())
		}
		click(t, tt, v.tr(pageLibrary)())
		if !v.categories.adding.Peek() {
			click(t, tt, v.tr(keyAddApp)())
		}
		cause = &network.StatusError{Status: http.StatusTooManyRequests}
		click(t, tt, v.tr(keyAddRepo)())
		if !tt.HasText(action) {
			t.Fatal(tt.Texts())
		}
		cause = &network.StatusError{Status: http.StatusForbidden}
		click(t, tt, v.tr(keyAddRepo)())
		if tt.HasText(action) || !tt.HasText(v.tr(keyPermissionDenied)()) || !tt.HasText(v.tr(keyDismiss)()) {
			t.Fatal(tt.Texts())
		}
	}
}

func TestMarketRefreshSuccessFeedback(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		var finish func(error)
		var v *desktopShell
		tt := ui.NewTester(func() {
			v = &desktopShell{language: ui.NewSignal(lang), window: ui.Current()}
			d := v.newCatalogUI()
			d.quick = ui.NewSignal[*marketDownload](nil)
			d.marketRefreshButton(func(done func(error)) {
				d.busy.Set(true)
				finish = func(err error) {
					d.busy.Set(false)
					done(err)
				}
			})
		}, testDIP240, testDIP72)
		t.Cleanup(tt.Close)
		tt.Advance(time.Second)
		label := v.tr(keyRefreshPage)()
		before, ok := tt.Find(label)
		if !ok {
			t.Fatal(tt.Texts())
		}
		click(t, tt, label)
		tt.Advance(testMilliseconds200 * time.Millisecond)
		if finish == nil || !tt.HasText(v.tr(keyMarketRefreshing)()) {
			t.Fatal(tt.Texts())
		}
		finish(nil)
		tt.Frame()
		tt.Advance(testMilliseconds200 * time.Millisecond)
		result, ok := tt.Find(v.tr(keyMarketRefreshed)())
		if !ok || result.X < before.X || result.X+result.W > before.X+before.W || tt.HasText(v.tr(keyMarketRefreshing)()) {
			t.Fatal(before, result, tt.Texts())
		}
		menuPreview(t, tt, keyMarketRefreshed+lang)
		tt.Advance(resultDuration + time.Second)
		if after, ok := tt.Find(label); !ok || after != before || tt.HasText(v.tr(keyMarketRefreshed)()) {
			t.Fatal(before, after, tt.Texts())
		}
	}
}

func TestMarketRefreshFailureFeedback(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageMarket)
	tt.Frame()
	tt.Advance(time.Second)
	view := &app.CatalogView{}
	view.Binding.Reason = catRetained
	v.market.view.Set(view)
	tt.Frame()
	count := fmt.Sprintf(v.tr(keyMarketCount)(), len(view.Items))
	beforeCount, ok := tt.Find(count)
	if !ok {
		t.Fatal(tt.Texts())
	}
	v.app = &app.App{} // Recommendations off: the request fails before network I/O.
	v.ctx = t.Context()
	var job func()
	v.background = func(f func()) { job = f }
	v.post = func(f func()) { f() }
	label := v.tr(keyRefreshPage)()
	before, ok := tt.Find(label)
	if !ok || before.W <= dip36 {
		t.Fatal(before, tt.Texts())
	}
	click(t, tt, label)
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if job == nil || !v.market.busy.Peek() || !tt.HasText(v.tr(keyMarketRefreshing)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, catLoading)
	job()
	tt.Frame()
	tt.Advance(testMilliseconds200 * time.Millisecond)
	if after, found := tt.Find(count); !found || after != beforeCount || v.market.view.Peek() != view {
		t.Fatal(beforeCount, after, tt.Texts())
	}
	result, ok := tt.Find(v.tr(catRetained)())
	if !ok || v.market.busy.Peek() || tt.HasText(v.tr(keyMarketRefreshed)()) || !tt.HasText(label) || !tt.HasText(v.tr(keyDismiss)()) {
		t.Fatal(before, result, tt.Texts())
	}
	menuPreview(t, tt, keyMarketRefreshFailed)
	tt.Advance(errorToastTimeout + time.Second)
	if after, ok := tt.Find(label); !ok || after != before || tt.HasText(v.tr(catRetained)()) {
		t.Fatal(before, after, tt.Texts())
	}
}
