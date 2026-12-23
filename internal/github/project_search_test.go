package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	searchFixtureTerm        = "sample"
	searchFixtureValid       = `{"id":9007199254740993,"name":"sample","owner":{"login":"Owner"},"full_name":"owner/sample","private":false,"visibility":"public","description":"one\ntwo","fork":true}`
	searchFixturePrivate     = `{"id":2,"name":"sample","owner":{"login":"other"},"full_name":"other/sample","private":true}`
	searchFixtureUnknown     = `{"id":2,"name":"sample","owner":{"login":"other"},"full_name":"other/sample"}`
	searchFixtureMismatch    = `{"id":2,"name":"sample","owner":{"login":"other"},"full_name":"owner/sample","private":false}`
	searchFixtureHidden      = `{"id":2,"name":"sample","owner":{"login":"other"},"full_name":"other/sample","private":false,"visibility":"private"}`
	searchFixturePage        = `{"total_count":55,"incomplete_results":false,"items":[%s]}`
	searchFixturePartial     = `{"total_count":0,"incomplete_results":true,"items":[]}`
	searchFixtureMissing     = `{"total_count":2,"items":[]}`
	searchFixtureID          = 9007199254740993
	searchFixtureDescription = "one two"
	searchFixtureNext        = `<https://api.github.com/search/repositories?q=sample%20in%3Aname,description%20is%3Apublic&per_page=20&page=2>; rel="next", <https://api.github.com/>; rel="last"`
	searchFixtureBadNext     = `<https://example.com/>; rel="next"`
	searchFixtureToken       = "sensitive"
)

func TestRepositorySearchPage(t *testing.T) {
	records := []string{searchFixtureValid, searchFixtureValid, searchFixtureHidden, searchFixtureMismatch, searchFixtureUnknown, searchFixturePrivate}
	body := fmt.Sprintf(searchFixturePage, strings.Join(records, linkSeparator))
	link := searchFixtureNext
	calls := emptyCount
	client := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		endpoint, err := network.RepositorySearchURL(searchFixtureTerm, firstPage)
		if err != nil || endpoint != req.URL.String() || req.Header.Get(headerXGitHubApiVersion) != githubAPIVersion || req.Method != http.MethodGet {
			t.Fatal(req.URL, err)
		}
		header := make(http.Header)
		if link != emptyString {
			header.Set(previewLinkHeader, link)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	fetch := func() (SearchPage, error) {
		return client.SearchRepositories(t.Context(), searchFixtureTerm, firstPage)
	}
	page, err := fetch()
	if err != nil || calls != sampleCount1 || !page.More || !page.Partial || len(page.Items) != sampleCount1 {
		t.Fatal(err, calls, page)
	}
	item := page.Items[firstIndex]
	if item.ID != searchFixtureID || item.Description != searchFixtureDescription || !item.Fork || item.Stars != SearchStarsUnknown {
		t.Fatal(item)
	}
	link = searchFixtureBadNext
	body = fmt.Sprintf(searchFixturePage, searchFixtureValid)
	if page, err = fetch(); err != nil || page.More || page.Partial {
		t.Fatal(page, err)
	}
	link = emptyString
	body = fmt.Sprintf(searchFixturePage, strings.Repeat(searchFixtureValid+linkSeparator, SearchPageSize-pageStep)+searchFixtureValid)
	if page, err = fetch(); err != nil || !page.More || page.Partial || len(page.Items) != sampleCount1 {
		t.Fatal(page, err)
	}
	body = searchFixturePartial
	if page, err = fetch(); err != nil || !page.Partial || len(page.Items) != emptyCount {
		t.Fatal(page, err)
	}
	for _, invalid := range []string{searchFixtureMissing, fmt.Sprintf(searchFixturePage, searchFixturePrivate),
		fmt.Sprintf(searchFixturePage, strings.Repeat(searchFixtureValid+linkSeparator, SearchPageSize)+searchFixtureValid),
		strings.Repeat(linkSeparator, int(network.MetadataResponseLimit)+responseOverflowByte)} {
		body = invalid
		if _, err = fetch(); !errors.Is(err, ErrSearchResponse) {
			t.Fatal(err)
		}
	}
}

type searchFixtureAccount struct {
	mockAccount
	reject bool
}

func (a *searchFixtureAccount) Get(_ context.Context, _ uint64, _ string) (*http.Response, error) {
	if a.reject {
		return nil, auth.ErrRefreshNotSent
	}
	a.generation.Add(singleIncrement)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(searchFixturePartial))}, nil
}

func TestRepositorySearchAccountGenerationAndPrivacy(t *testing.T) {
	account := &searchFixtureAccount{}
	calls := emptyCount
	client := Client{Account: account, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return nil, &url.Error{URL: req.URL.String(), Err: context.DeadlineExceeded}
	})}
	fetch := func() error {
		_, err := client.SearchRepositories(t.Context(), searchFixtureToken, firstPage)
		return err
	}
	if _, err := client.SearchRepositoriesFor(t.Context(), searchFixtureToken, firstPage, auth.Snapshot{}); !errors.Is(err, auth.ErrChanged) || calls != emptyCount {
		t.Fatal(err, calls)
	}
	if err := fetch(); !errors.Is(err, auth.ErrChanged) {
		t.Fatal(err)
	}
	account.reject = true
	if err := fetch(); !errors.Is(err, auth.ErrRefreshNotSent) || calls != emptyCount {
		t.Fatal(err, calls)
	}
	client.Account = nil
	if err := fetch(); !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), searchFixtureToken) {
		t.Fatal(err)
	}
}
