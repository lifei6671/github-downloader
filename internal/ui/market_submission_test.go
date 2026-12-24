package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
)

const submitMenuPreview = "library-submit-"

const submitListedPreview = "library-listed"

func TestMarketSubmissionLiveListing(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := v.cards.Peek()
	cards[firstIndex].RepositoryID = sampleID42
	v.cards.Set(cards)
	old := app.CatalogView{}
	old.Binding.Revision = sampleID1
	tt.Frame()
	tt.RightClickAt(categoryPoint(t, tt, testMotrix))
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMarketSubmit)()) {
		t.Fatal(tt.Texts())
	}
	v.submissionError(sampleID42, github.ErrMarketPending)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMarketSubmit)()) {
		t.Fatal(tt.Texts())
	}
	v.submissionError(sampleID42, &app.MarketListing{Revision: old.Binding.Revision})
	tt.Frame()
	if tt.HasExactText(v.tr(keyMarketSubmit)()) || !v.showMarketSubmission(sampleID1) {
		t.Fatal(tt.Texts())
	}
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	// A delayed cache load and another read of that same revision both
	// predate the live check.
	v.market.update(&old)
	v.market.update(&old)
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix))
	if tt.HasExactText(v.tr(keyMarketSubmit)()) || !tt.HasExactText(v.tr(keyRemoveApp)()) {
		t.Fatal(tt.Texts())
	}
	newer := old
	newer.Binding.Revision++
	newer.Items = []app.CatalogItem{{Package: catalog.Package{Repository: catalog.Repository{ID: fmt.Sprint(sampleID42)}}}}
	v.market.update(&newer)
	tt.Frame()
	if tt.HasExactText(v.tr(keyMarketSubmit)()) {
		t.Fatal(tt.Texts())
	}
	removed := old
	removed.Binding.Revision = newer.Binding.Revision + singleItem
	v.market.update(&removed)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMarketSubmit)()) {
		t.Fatal(tt.Texts())
	}
}

func TestMarketSubmissionListingAcrossReopen(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := v.cards.Peek()
	cards[firstIndex].RepositoryID = sampleID42
	v.cards.Set(cards)
	view := app.CatalogView{}
	view.Binding.Revision = sampleID1
	v.market.update(&view)
	confirmed := &app.MarketListing{Revision: view.Binding.Revision + singleItem}
	v.submissionError(sampleID42, confirmed)
	reopen := func(next app.CatalogView, visible bool) {
		t.Helper()
		prefs := v.prefs.Peek()
		prefs.Recommendations = false
		v.prefs.Set(prefs)
		tt.Frame()
		if v.market.view.Peek() != nil {
			t.Fatal(v.market.view.Peek())
		}
		prefs.Recommendations = true
		v.prefs.Set(prefs)
		tt.Frame()
		v.market.update(&next)
		tt.Frame()
		tt.RightClickAt(categoryPoint(t, tt, testMotrix))
		tt.Frame()
		if !tt.HasExactText(v.tr(keyRemoveApp)()) || tt.HasExactText(v.tr(keyMarketSubmit)()) != visible {
			t.Fatal(next.Binding.Revision, visible, tt.Texts())
		}
		tt.KeyPress(noModifiers, ui.KeyEscape)
		tt.Frame()
	}
	reopen(view, false)
	view.Binding.Revision++
	reopen(view, false)
	view.Binding.Revision++
	reopen(view, true)
	v.submissionError(sampleID42, confirmed)
	if !v.showMarketSubmission(sampleID42) {
		t.Fatal(confirmed.Revision, view.Binding.Revision)
	}
}

func TestMarketSubmissionListedMenu(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := v.cards.Peek()
	cards[firstIndex].RepositoryID = sampleID42
	v.cards.Set(cards)
	setMarket := func(id int64) {
		repo := catalog.Repository{ID: fmt.Sprint(id), Name: testMotrix}
		v.market.view.Set(&app.CatalogView{Items: []app.CatalogItem{{Package: catalog.Package{Repository: repo}}}})
		tt.Frame()
	}
	check := func(visible bool) {
		t.Helper()
		if !tt.HasExactText(v.tr(keyMoveToCategory)()) || !tt.HasExactText(v.tr(keyRemoveApp)()) ||
			tt.HasExactText(v.tr(keyMarketSubmit)()) != visible {
			t.Fatal(visible, tt.Texts())
		}
	}
	// Same name, different GitHub repository. No icon or display metadata is required.
	setMarket(sampleID1)
	tt.RightClickAt(categoryPoint(t, tt, testMotrix))
	tt.Frame()
	check(true)
	setMarket(sampleID42)
	check(false)
	menuPreview(t, tt, submitListedPreview)
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix))
	check(false)
	setMarket(sampleID1)
	check(true)
}

func TestMarketSubmissionMenu(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := categoryFixture(t, lang == languageEnglish)
		v.language.Set(lang)
		tt.Frame()
		click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix))
		label := v.tr(keyMarketSubmit)()
		if !tt.HasExactText(label) {
			t.Fatal(lang, tt.Texts())
		}
		menuPreview(t, tt, submitMenuPreview+lang)
		click(t, tt, label)
		tt.Advance(time.Second)
		if !tt.HasText(v.tr(keySubmitLogin)()) || v.categories.submitting.Peek() {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyQuotaSettings)())
		if v.page.Peek() != pageSettings || v.settingsTab.Peek() != accountTab {
			t.Fatal(v.page.Peek(), v.settingsTab.Peek())
		}
	}
}

func TestMarketSubmissionDisabled(t *testing.T) {
	tt, v := categoryFixture(t, false)
	prefs := v.prefs.Peek()
	prefs.Recommendations = false
	v.prefs.Set(prefs)
	tt.Frame()
	tt.RightClickAt(categoryPoint(t, tt, testMotrix))
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMoveToCategory)()) || tt.HasExactText(v.tr(keyMarketSubmit)()) {
		t.Fatal(tt.Texts())
	}
}

func TestMarketSubmissionOnlyOneCheck(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a, err := app.Open(t.Context(), t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	cards := v.cards.Peek()
	cards[firstIndex].RepositoryID = sampleID42
	v.cards.Set(cards)
	tt.Frame()
	tt.RightClickAt(categoryPoint(t, tt, testMotrix))
	tt.Frame()
	v.app = a
	v.account.state.Set(auth.Snapshot{Status: auth.Connected, Active: true, ID: sampleID1, Generation: sampleID1})
	var pending func()
	v.background = func(job func()) {
		if pending != nil {
			t.Fatal(keyMarketSubmit)
		}
		pending = job
	}
	v.post = func(job func()) { job() }
	click(t, tt, v.tr(keyMarketSubmit)())
	v.categories.submitToMarket(cards[firstIndex])
	tt.Frame()
	if pending == nil || !v.categories.submitting.Peek() || !tt.HasText(v.tr(keySubmitChecking)()) {
		t.Fatal(tt.Texts())
	}
	// The actual account is disconnected even though the UI snapshot was active.
	pending()
	tt.Frame()
	tt.Advance(time.Second)
	if v.categories.submitting.Peek() || !tt.HasText(v.tr(keySubmitLogin)()) || tt.HasText(v.tr(keySubmitChecking)()) {
		t.Fatal(tt.Texts())
	}
}
