package ui

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
)

func TestProjectInterruptedStreamingBatchRetriesBeyondLimit(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{app.SearchDisplaySize - singleItem, app.SearchDisplaySize, app.SearchDisplaySize}}
	attempts := emptyCount
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fmt.Sprintf(fillReleasePath, fillCachedID) {
			attempts++
			if attempts == singleItem {
				return projectResponse(http.StatusServiceUnavailable, emptyString), nil
			}
		}
		return f.respond(req)
	})
	post := v.post
	var queue []func()
	v.post = func(fn func()) { queue = append(queue, fn) }
	v.queryRelease(testTool)
	tt.Frame()
	// The first hit from batch two fills the page before its final callback.
	for len(p.displayedItems()) < app.SearchDisplaySize {
		if len(queue) == emptyCount {
			t.Fatal(f, tt.Texts())
		}
		next := queue[firstIndex]
		queue = queue[indexStep:]
		next()
		tt.Frame()
	}
	if !p.filter.busy.Peek() || attempts != singleItem {
		t.Fatal(f, attempts)
	}
	v.page.Set(pageDownloads)
	tt.Frame()
	v.post = post
	for _, late := range queue {
		late()
	}
	v.page.Set(pageRelease)
	tt.Advance(time.Second)
	tt.Frame()
	if attempts != singleItem || len(p.displayedItems()) != app.SearchDisplaySize ||
		p.hasMoreProjects() || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, attempts, tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if attempts != wantCount2 || f.checks != wantCount2*app.SearchDisplaySize || f.searches != singleItem ||
		len(p.displayedItems()) != app.SearchDisplaySize || !p.hasMoreProjects() || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, attempts, p.hasMoreProjects())
	}
}

func TestProjectFilterKeepsChoiceUntilExcluded(t *testing.T) {
	for _, matches := range []bool{true, false} {
		tt, v := projectFixture(t, languageChinese)
		p := v.projects
		v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case fixtureSearchEndpoint:
				return projectResponse(http.StatusOK, fixtureProjectResults), nil
			case fixtureProjectParent:
				return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
			case fixtureProjectLatest:
				return projectResponse(http.StatusOK, fixtureProjectStable), nil
			case fixtureProjectReleases:
				if matches {
					return projectResponse(http.StatusOK, filterStableList), nil
				}
				return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
			case filterSecondReleases:
				return projectResponse(http.StatusOK, fixtureProjectVersions), nil
			}
			return nil, github.ErrSearchResponse
		})
		v.queryRelease(testTool)
		tt.Frame()
		background := v.background
		var pending func()
		v.background = func(fn func()) { pending = fn }
		tt.ClickAt(p.list.buttons[sampleID42].LayoutBounds().Center())
		tt.Frame()
		lookup := pending
		pending = nil
		click(t, tt, v.tr(keyFilterReleases)())
		tt.Frame()
		if lookup == nil || pending == nil || p.choosing.Peek() != sampleID42 {
			t.Fatal(matches, p.choosing.Peek(), tt.Texts())
		}
		v.background = background
		pending()
		tt.Frame()
		if (p.choosing.Peek() == sampleID42) != matches {
			t.Fatal(matches, p.choosing.Peek())
		}
		lookup()
		tt.Frame()
		if (p.detail.Peek() != nil) != matches {
			t.Fatal(matches, tt.Texts())
		}
	}
}

func TestProjectReleaseWaitingIsNotEmpty(t *testing.T) {
	for _, matches := range []bool{true, false} {
		tt, v := projectFixture(t, languageChinese)
		p := v.projects
		f := fillFixture{counts: make([]int, fillMaxPages)}
		v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == fixtureSearchEndpoint || matches {
				return f.respond(req)
			}
			return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
		})
		v.queryRelease(testTool)
		tt.Frame()
		background := v.background
		var pending func()
		v.background = func(fn func()) { pending = fn }
		click(t, tt, v.tr(keyFilterReleases)())
		tt.Advance(searchDelay / wantCount2)
		tt.Frame()
		zero := fmt.Sprintf(v.tr(keyProjectOnline)(), emptyCount)
		if pending == nil || !p.filter.busy.Peek() || p.showResultsMotion() || p.resultCount() != emptyString ||
			tt.HasText(zero) || tt.HasText(v.tr(keyProjectMore)()) || tt.HasText(v.tr(keyFilterEmpty)()) {
			t.Fatal(matches, p.resultCount(), tt.Texts())
		}
		v.background = background
		pending()
		tt.Frame()
		if p.filter.busy.Peek() || !p.hasMoreProjects() || tt.HasText(v.tr(keyFilterEmpty)()) == matches {
			t.Fatal(matches, tt.Texts())
		}
		if matches {
			if len(p.displayedItems()) != app.SearchDisplaySize {
				t.Fatal(tt.Texts())
			}
		} else if p.resultCount() != zero || !tt.HasText(v.tr(keyProjectMore)()) {
			t.Fatal(tt.Texts())
		}
	}
}
