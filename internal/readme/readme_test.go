package readme

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	fixtureRepo        = "org/app"
	fixtureRef         = "main"
	fixtureID          = 42
	fixtureParent      = `{"id":42,"full_name":"org/app","default_branch":"main","private":false}`
	fixturePrivate     = `{"id":42,"full_name":"org/app","default_branch":"main","private":true}`
	fixtureParentURL   = "/repos/org/app"
	fixtureDefault     = "/org/app/main/README.md"
	fixtureReadmeURL   = "/repos/org/app/readme"
	fixtureListURL     = "/repos/org/app/contents"
	fixtureCN          = "/org/app/main/README_CN.md"
	fixtureFile        = "README_CN.md"
	fixtureAPI         = `{"type":"file","path":"docs/README.md","encoding":"base64","content":"SGVsbG8="}`
	fixtureList        = `[{"type":"file","name":"README_CN.md","path":"README_CN.md"}]`
	fixtureTitle       = "Hello"
	fixtureTranslation = "你好"
	fixtureCNPath      = "docs/README.md"
	retryHeader        = "Retry-After"
	noWait             = "0"
	waitTime           = "90"
	fixtureSource      = "greeting"
	fixtureBad         = "unexpected request"
)

type fakeHTTP func(*http.Request) (*http.Response, error)

func (f fakeHTTP) Do(r *http.Request) (*http.Response, error) { return f(r) }
func result(status int, text string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(text))}
}

func inspect(text string) ([]Link, string) { return nil, text }
func target() Request                      { return Request{Target: Target{ID: fixtureID, Repo: fixtureRepo}} }
func TestReadmeBudget(t *testing.T) {
	for _, delay := range []string{empty, noWait, waitTime} {
		calls := map[string]int{}
		svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(req *http.Request) (*http.Response, error) {
			calls[req.URL.Path]++
			switch req.URL.Path {
			case fixtureParentURL:
				return result(http.StatusOK, fixtureParent), nil
			case fixtureDefault:
				res := result(http.StatusServiceUnavailable, empty)
				if delay != empty {
					res.Header.Set(retryHeader, delay)
				}
				return res, nil
			case fixtureReadmeURL:
				return result(http.StatusOK, fixtureAPI), nil
			}
			return nil, errors.New(fixtureBad)
		})}, nil)
		b, e := svc.Load(t.Context(), target(), inspect)
		if delay == waitTime {
			if !errors.Is(e, network.ErrBudget) || calls[fixtureReadmeURL] != first {
				t.Fatal(calls, e)
			}
		} else if e != nil || b.Text != fixtureTitle || b.Path != fixtureCNPath || calls[fixtureReadmeURL] != one {
			t.Fatal(calls, b, e)
		}
		if calls[fixtureParentURL] != one || calls[fixtureDefault] != one {
			t.Fatal(calls)
		}
	}
}

func TestReadmeRememberLanguage(t *testing.T) {
	req := target()
	ctx := t.Context()
	calls := map[string]int{}
	parent := fixtureParent
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		calls[r.URL.Path]++
		switch r.URL.Path {
		case fixtureParentURL:
			return result(http.StatusOK, parent), nil
		case fixtureDefault:
			return result(http.StatusOK, fixtureTitle), nil
		case fixtureCN:
			return result(http.StatusOK, fixtureTranslation), nil
		case fixtureListURL:
			return result(http.StatusOK, fixtureList), nil
		}
		return nil, errors.New(fixtureBad)
	})}, nil)
	b, err := svc.Load(ctx, req, inspect)
	if err != nil || b.Text != fixtureTitle || calls[fixtureListURL] != first {
		t.Fatal(b, err, calls)
	}
	req.Refresh = true
	b, err = svc.Load(ctx, req, inspect)
	if err != nil || b.Text != fixtureTranslation || calls[fixtureListURL] != one {
		t.Fatal(b, err, calls)
	}
	req.Refresh = false
	cached, e := svc.Cached(ctx, req)
	if e != nil || cached.Stale || cached.Text != b.Text {
		t.Fatal(cached, e)
	}
	file := svc.file(b.ID, pageKey, b.Repo, b.Ref, b.Path)
	var p page
	if !readCache(file, &p) {
		t.Fatal(file)
	}
	p.Checked = time.Now().Add(-fresh)
	svc.put(ctx, b.ID, b.stamp, file, p)
	b, err = svc.Load(ctx, req, inspect)
	if err != nil || b.Text != fixtureTranslation || calls[fixtureListURL] != one || calls[fixtureCN] != pair {
		t.Fatal(b, err, calls)
	}
	parent = fixturePrivate
	_, err = svc.Load(ctx, req, inspect)
	if !errors.Is(err, ErrRevoked) || svc.Valid(b) || svc.Usage() != first {
		t.Fatal(err, svc.Usage())
	}
}

func TestReadmePaths(t *testing.T) {
	b := Book{Target: target().Target, Ref: fixtureRef, Path: fixtureCNPath}
	for _, bad := range []string{"//evil.org/a.md", "https://github.com/org/app/blob/other/README.md", "../../a", "../a%2fb", "a?token=secret", "file:///tmp/a", "\\host\\secret"} {
		if b.Resolve(bad) != empty {
			t.Fatal(bad)
		}
	}
	for _, good := range []string{"../README_CN.md", "/README_CN.md", "https://github.com/org/app/blob/main/README_CN.md"} {
		if b.Resolve(good) != fixtureFile {
			t.Fatal(good)
		}
	}
}

func TestReadmeTranslation(t *testing.T) {
	for engine, raw := range map[network.Translator]string{
		network.Google:    `[["你好","en"],"你好"]`,
		network.Microsoft: `[{"translations":[{"text":"你好","to":"zh-Hans"}]},{"translations":[{"text":"你好","to":"zh-Hans"}]}]`,
	} {
		got, e := decode(engine, []byte(raw), pair)
		if e != nil || len(got) != pair || got[first] != fixtureTranslation || got[one] != got[first] {
			t.Fatal(got, e)
		}
		if _, e = decode(engine, []byte(raw), one); e == nil {
			t.Fatal(raw)
		}
	}
	groups, e := batches([]string{fixtureTitle, fixtureSource, fixtureTitle})
	if e != nil || len(groups) != one || len(groups[first]) != pair {
		t.Fatal(groups, e)
	}
	svc := New(t.TempDir(), &github.Client{}, nil)
	b := Book{Target: target().Target, Ref: fixtureRef, Path: rootFile, Checked: time.Now(), Digest: key(fixtureTitle), Stale: true}
	file := svc.file(b.ID, translationKey, b.Repo, b.Ref, b.Path, b.Digest, targetCode, string(network.Google))
	svc.put(t.Context(), b.ID, b.stamp, file, Translation{fixtureTitle: fixtureTranslation})
	tr := func(ctx context.Context, engine network.Translator) (Translation, error) {
		return svc.Translate(ctx, b, engine, []string{fixtureTitle}, nil)
	}
	if got, e := tr(t.Context(), network.Google); e != nil || got[fixtureTitle] != fixtureTranslation {
		t.Fatal(got, e)
	}
	if _, e := tr(t.Context(), network.Microsoft); !errors.Is(e, ErrStale) {
		t.Fatal(e)
	}
	if err := svc.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, e := tr(t.Context(), network.Google); !errors.Is(e, ErrRevoked) {
		t.Fatal(e)
	}
}
