package ui

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/library"
)

const (
	legacyProjectTimeoutCode = "ERR_CONNECTION_TIMED_OUT"
	projectStartPreview      = "search-start-"
	projectErrorPreview      = "search-error-"
	projectNoHitsPreview     = "search-no-hits-"
	projectNoHitsKeyword     = "搜索示例"
	projectEmptyResponse     = `{"total_count":0,"incomplete_results":false,"items":[]}`
)

func TestProjectStartAndRecovery(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
			}
			settle := func() {
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
			}
			v.input.Set(emptyString)
			v.recent.Set([]string{testOtherRepo})
			settle()
			if !tt.HasText(v.tr(keyQueryEmpty)()) || !tt.HasText(v.tr(keyProjectExamples)()) ||
				!tt.HasText(v.tr(keyProjectFocus)()) || tt.HasText(v.tr(keyRefreshPage)()) ||
				tt.HasText(testOtherRepo) || tt.HasText(v.tr(keyProjectHeading)()) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, projectStartPreview+lang)
			var queried string
			v.query = func(input string) { queried = input }
			click(t, tt, projectExamplePowerToys)
			if queried != projectExamplePowerToys {
				t.Fatal(queried, tt.Texts())
			}
			calls := emptyCount
			v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == singleItem {
					return nil, context.DeadlineExceeded
				}
				return projectResponse(http.StatusOK, fixtureProjectResults), nil
			})
			v.queryRelease(testTool)
			settle()
			detail := v.tr(keyProjectConnectionHint)()
			if !tt.HasText(v.tr(keyProjectUnavailable)()) || !tt.HasText(detail) || !tt.HasText(v.tr(keyDismiss)()) || tt.HasText(legacyProjectTimeoutCode) || tt.HasText(apiHost) || tt.HasExactText(v.tr(keyProjectHeading)()) ||
				tt.HasText(v.tr(keyProjectEmpty)()) || !tt.HasText(v.tr(keyProjectSearchRetry)()) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, projectErrorPreview+lang)
			click(t, tt, v.tr(keyProjectDiagnostics)())
			if v.page.Peek() != pageDiagnostics || v.input.Peek() != testTool {
				t.Fatal(v.page.Peek(), v.input.Peek())
			}
			v.page.Set(pageRelease)
			settle()
			click(t, tt, v.tr(keyProjectSearchRetry)())
			settle()
			if calls != wantCount2 || tt.HasText(detail) || !tt.HasText(fixtureProjectPath) || v.input.Peek() != testTool {
				t.Fatal(calls, tt.Texts())
			}
			click(t, tt, v.tr(keyReleaseClear)())
			settle()
			if !tt.HasText(v.tr(keyQueryEmpty)()) || tt.HasText(fixtureProjectPath) {
				t.Fatal(tt.Texts())
			}
		})
	}
}

func TestProjectNoMatchesAndLocalFallback(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return projectResponse(http.StatusOK, projectEmptyResponse), nil
	})
	v.queryRelease(testProjectOwner)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	suggest := v.tr(keyProjectLiteral)()
	if !tt.HasText(v.tr(keyProjectEmpty)()) || !tt.HasText(v.tr(keyProjectEmptyHint)()) || !tt.HasText(suggest) ||
		tt.HasExactText(v.tr(keyProjectHeading)()) || tt.HasText(v.tr(keyProjectSearchRetry)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, projectNoHitsPreview+languageChinese)
	click(t, tt, v.tr(keyProjectEditQuery)())
	if !v.projects.field.Focused() || v.input.Peek() != testProjectOwner {
		t.Fatal(v.input.Peek(), tt.Texts())
	}
	click(t, tt, suggest)
	tt.Frame()
	if !v.projects.input.Literal || tt.HasText(suggest) || !tt.HasText(v.tr(keyProjectEmpty)()) {
		t.Fatal(v.projects.input, tt.Texts())
	}
	v.cards.Set([]library.Card{{ID: sampleID1, RepositoryID: sampleID42, Repo: fixtureProjectPath}})
	tt.Frame()
	v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return nil, context.DeadlineExceeded
	})
	v.queryRelease(testTool)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(fixtureProjectPath) || !tt.HasText(v.tr(keyAssetRetry)()) || tt.HasText(v.tr(keyProjectUnavailable)()) || tt.HasText(v.tr(keyProjectEmpty)()) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectNoMatchesWithoutSuggestion(t *testing.T) {
	tt, v := projectFixture(t, languageEnglish)
	tt.Resize(testDIP820, testDIP600)
	v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return projectResponse(http.StatusOK, projectEmptyResponse), nil
	})
	v.queryRelease(projectNoHitsKeyword)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(v.tr(keyProjectEmpty)()) || !tt.HasText(v.tr(keyProjectSplit)()) ||
		!tt.HasText(v.tr(keyProjectEditQuery)()) || tt.HasExactText(v.tr(keyProjectHeading)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, projectNoHitsPreview+languageEnglish)
	click(t, tt, v.tr(keyProjectEditQuery)())
	tt.Type(testTool)
	tt.Frame()
	if v.input.Peek() != testTool {
		t.Fatal(v.input.Peek(), tt.Texts())
	}
}
