package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

func mobileReaderFixture(t *testing.T, body string) (*ui.Tester, *MobileReader, *introMock, *ReaderTools, *ui.Signal[bool]) {
	t.Helper()
	mock := &introMock{}
	_, v := introBeforeOpen(t, body, mock)
	target := readme.Target{ID: sampleID42, Repo: introSampleRepo}
	reader := NewMobileReader(t.Context(), v.app.Introductions, target, ReaderOptions{Text: func(key string) string { return key }})
	run := func(fn func()) { fn() }
	reader.page.host.background, reader.page.host.post = run, run
	notes := ui.NewSignal(false)
	tools := &ReaderTools{}
	capture := func(current ReaderTools) { *tools = current }
	tt := ui.NewTester(func() {
		scrollView().TrackScroll(reader.ReadingPosition()).Style(pageFill).Children(func() {
			ui.Show(notes.Get, func() {
				reader.ReleaseNotes(github.Release{Tag: testV1, Body: notesTestBody, FetchedAt: time.Now()}, v.app.GitHub.AccountGeneration, capture)
			}, func() { reader.Introduction(capture) })
		})
	}, testDIP340, testDIP720)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt, reader, mock, tools, notes
}

func TestMobileReaderLanguages(t *testing.T) {
	tt, _, mock, tools, _ := mobileReaderFixture(t, introSampleMain)
	if !tt.HasText(introSampleTitle) || len(tools.Languages) != sampleCount2 || len(tools.Engines) != emptyCount {
		t.Fatal(tt.Texts(), tools.Languages)
	}
	for _, lang := range tools.Languages {
		if lang.Label == keyIntroEN {
			lang.Click()
			break
		}
	}
	tt.Frame()
	if !tt.HasText(introSampleEnglish) || mock.calls != emptyCount {
		t.Fatal(tt.Texts(), mock.calls)
	}
}

func TestMobileReaderTranslation(t *testing.T) {
	tt, reader, mock, tools, notes := mobileReaderFixture(t, introSampleEnglish)
	if len(tools.Engines) != sampleCount2 || tools.Action.Label != keyIntroTranslate || mock.calls != emptyCount {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	tools.Engines[singleItem].Click()
	tt.Frame()
	if reader.page.engine.Peek() != network.Google || mock.calls != emptyCount {
		t.Fatal(mock.calls)
	}
	tools.Action.Click()
	tt.Frame()
	if !tt.HasText(introTranslated) || tools.Action.Label != keyIntroOriginal {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	tools.Action.Click()
	tt.Frame()
	if !tt.HasText(introSampleEnglish) || mock.calls != singleItem {
		t.Fatal(tt.Texts(), mock.calls)
	}
	notes.Set(true)
	tt.Frame()
	if tools.Action.Label != keyIntroTranslate || !tt.HasText(notesTestCode) {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	tools.Action.Click()
	tt.Frame()
	if !tt.HasText(introTranslated) || !tt.HasText(notesTestCode) || mock.calls != sampleCount2 {
		t.Fatal(tt.Texts(), mock.calls)
	}
	notes.Set(false)
	tt.Frame()
	if !tt.HasText(introSampleEnglish) || tools.Action.Label != keyIntroTranslation {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	notes.Set(true)
	tt.Frame()
	if !tt.HasText(introTranslated) || mock.calls != sampleCount2 {
		t.Fatal(tt.Texts(), mock.calls)
	}
}

func TestMobileReaderTranslationScroll(t *testing.T) {
	var body strings.Builder
	for n := range introBatchSegments * sampleCount6 {
		fmt.Fprintf(&body, introBatchParagraph, n)
		body.WriteString(strings.Repeat(singleSpace+introSampleEnglish, sampleCount6))
		body.WriteString(introParagraph)
	}
	tt, reader, mock, tools, _ := mobileReaderFixture(t, body.String())
	scroll := reader.ReadingPosition()
	check := func(want float32) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		delta := scroll.Y() - want*scroll.MaxY()
		if scroll.MaxY() <= dip0 || delta < -dip1 || delta > dip1 {
			t.Fatal(want, scroll.Y(), scroll.MaxY())
		}
	}
	check(dip0)
	scroll.ScrollTo(dip0, ratio0p4*scroll.MaxY())
	check(ratio0p4)
	var firstLimit, secondLimit float32
	mock.onBatch = func(n int) {
		switch n {
		case sampleCount2:
			check(ratio0p4)
			if !tools.Translating || tools.Toggle.Label != keyIntroOriginal {
				t.Fatal(*tools)
			}
			firstLimit = scroll.MaxY()
			scroll.ScrollTo(dip0, ratio0p5*scroll.MaxY())
			check(ratio0p5)
			// Preview coalescing uses wall time, not the tester's frame clock.
			time.Sleep(introPreviewInterval)
		case sampleCount3:
			check(ratio0p5)
			secondLimit = scroll.MaxY()
			if !tools.Translating || secondLimit >= firstLimit {
				t.Fatal(firstLimit, secondLimit, *tools)
			}
			scroll.ScrollTo(dip0, ratio0p4*scroll.MaxY())
			check(ratio0p4)
		}
	}
	tools.Action.Click()
	check(ratio0p4)
	if scroll.MaxY() >= secondLimit || !tools.ShowingTranslation || tools.Resume.Click != nil {
		t.Fatal(secondLimit, scroll.MaxY(), *tools)
	}
	tools.Action.Click()
	check(ratio0p4)
	if tools.ShowingTranslation {
		t.Fatal(*tools)
	}
}

func TestMobileReaderPartialCancelAndResume(t *testing.T) {
	tt, _, mock, tools, _ := mobileReaderFixture(t, multiBatchReadme())
	mock.onBatch = func(n int) {
		if n != sampleCount2 {
			return
		}
		tt.Frame()
		if !tools.Translating || tools.Toggle.Label != keyIntroOriginal || tools.Action.Label != keyCancel || !tt.HasText(introTranslated) {
			t.Fatal(*tools, tt.Texts())
		}
		tools.Toggle.Click()
		tt.Frame()
		if tt.HasText(introTranslated) || tools.Toggle.Label != keyIntroTranslation {
			t.Fatal(*tools, tt.Texts())
		}
		tools.Action.Click()
	}
	tools.Action.Click()
	tt.Frame()
	if tools.Resume.Label != keyIntroResume || tools.ShowingTranslation || tools.Translating {
		t.Fatal(*tools)
	}
	tools.Resume.Click()
	tt.Frame()
	if tools.ShowingTranslation || tt.HasText(introTranslated) || tools.Action.Label != keyIntroTranslation {
		t.Fatal(*tools, tt.Texts())
	}
	tools.Action.Click()
	tt.Frame()
	if tools.Resume.Click != nil || !tools.ShowingTranslation || !tt.HasText(introTranslated) || tt.HasText(introSampleEnglish) || mock.calls != sampleCount3 {
		t.Fatal(mock.calls, *tools, tt.Texts())
	}
}

func TestMobileReaderManualFailureAndCancel(t *testing.T) {
	tt, reader, mock, tools, notes := mobileReaderFixture(t, introSampleEnglish)
	var failures []string
	reader.page.host.failure = func(_ error, key string) { failures = append(failures, key) }
	mock.err = readme.ErrTranslation
	tools.Action.Click()
	tt.Frame()
	if len(failures) != singleItem || failures[firstIndex] != keyIntroFailed || tools.Notice != emptyString || !tt.HasText(introSampleEnglish) {
		t.Fatal(failures, tools.Notice, tt.Texts())
	}
	notes.Set(true)
	tt.Frame()
	var work func()
	reader.page.host.background = func(fn func()) { work = fn }
	tools.Action.Click()
	tt.Frame()
	if work == nil || tools.Action.Label != keyCancel {
		t.Fatal(tools.Action.Label)
	}
	tools.Action.Click()
	work()
	tt.Frame()
	if len(failures) != singleItem || tools.Action.Label != keyIntroTranslate {
		t.Fatal(failures, tools.Action.Label)
	}
}

func TestMobileReaderRestoredTranslationDoesNotStartAnotherProvider(t *testing.T) {
	tt, _, mock, tools, _ := mobileReaderFixture(t, introSampleEnglish)
	tools.Action.Click()
	tt.Frame()
	tools.Action.Click()
	tt.Frame()
	tools.Engines[singleItem].Click()
	tt.Frame()
	if mock.calls != singleItem || tools.HasTranslation {
		t.Fatal(mock.calls, tools.Action.Label)
	}
	tools.Engines[firstIndex].Click()
	tt.Frame()
	if !tools.HasTranslation || tools.ShowingTranslation || mock.calls != singleItem {
		t.Fatal(mock.calls, tools.Action.Label)
	}
	tools.Engines[singleItem].Click()
	tt.Frame()
	if mock.calls != singleItem || tools.HasTranslation {
		t.Fatal(mock.calls, tools.Action.Label)
	}
}

func TestMobileReaderChangeProviderRetranslatesOnlyAfterFirstTranslation(t *testing.T) {
	for _, release := range []bool{false, true} {
		tt, _, mock, tools, notes := mobileReaderFixture(t, introSampleEnglish)
		notes.Set(release)
		tt.Frame()
		tools.Engines[singleItem].Click()
		tt.Frame()
		if mock.calls != emptyCount || tools.HasTranslation {
			t.Fatal(release, mock.calls)
		}
		tools.Action.Click()
		tt.Frame()
		if !tools.HasTranslation || !tools.ShowingTranslation {
			t.Fatal(release, tools.Action.Label)
		}
		tools.Engines[firstIndex].Click()
		tt.Frame()
		if !tools.ShowingTranslation || !tools.Engines[firstIndex].Selected || mock.calls != sampleCount2 {
			t.Fatal(release, mock.calls, tools.Action.Label)
		}
	}
}
