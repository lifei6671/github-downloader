package readme

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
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
	fixtureContentsCN  = fixtureListURL + slash + fixtureFile
	fixtureTraditional = "README.zh-TW.md"
	fixtureAPI         = `{"type":"file","path":"docs/README.md","encoding":"base64","content":"SGVsbG8="}`
	fixtureRootAPI     = `{"type":"file","path":"README.md","encoding":"base64","content":"SGVsbG8="}`
	fixtureList        = `[{"type":"file","name":"README_CN.md","path":"README_CN.md"}]`
	fixtureTitle       = "Hello"
	fixtureTranslation = "你好"
	fixtureCNPath      = "docs/README.md"
	retryHeader        = "Retry-After"
	noWait             = "0"
	waitTime           = "90"
	fixtureSource      = "greeting"
	fixtureBad         = "unexpected request"
	fixtureImage       = "screenshot.png"
	fixtureImageURL    = "/org/app/main/" + fixtureImage
	fixtureEmptyList   = "[]"
)

type fakeHTTP func(*http.Request) (*http.Response, error)

type notesTranslator struct{ calls int }

const (
	fixtureNotesGoogle    = `["你好"]`
	fixtureNotesMicrosoft = `[{"translations":[{"text":"你好","to":"zh-Hans"}]}]`
)

func (tr *notesTranslator) Translate(_ context.Context, engine network.Translator, _ []byte) ([]byte, time.Time, error) {
	tr.calls++
	if engine == network.Google {
		return []byte(fixtureNotesGoogle), time.Time{}, nil
	}
	return []byte(fixtureNotesMicrosoft), time.Time{}, nil
}

func TestReleaseTranslationIdentityAndCache(t *testing.T) {
	release := github.Release{FetchedAt: time.Now()}
	body := fixtureParent
	tr := &notesTranslator{}
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != fixtureParentURL {
			t.Error(r.URL.Path)
		}
		return result(http.StatusOK, body), nil
	})}, tr)
	for _, test := range []struct {
		id     int64
		engine network.Translator
		source string
		calls  int
	}{
		{first, network.Google, fixtureTitle, one},
		{fixtureID, network.Google, fixtureTitle, one},
		{fixtureID, network.Google, fixtureSource, pair},
		{fixtureID, network.Microsoft, fixtureSource, pair + one},
	} {
		got, err := svc.TranslateRelease(t.Context(), Target{ID: test.id, Repo: fixtureRepo}, release, test.engine, []string{test.source})
		if err != nil || got[test.source] != fixtureTranslation || tr.calls != test.calls {
			t.Fatal(test, got, err, tr.calls)
		}
	}
	release.FetchedAt = time.Now().Add(-github.ReleaseCacheTTL)
	for _, stale := range []github.Release{
		release,
		{FetchedAt: time.Now(), Cached: true, Fallback: true},
	} {
		if _, err := svc.TranslateRelease(t.Context(), target().Target, stale, network.Google, []string{fixtureTitle}); err != nil || tr.calls != pair+one {
			t.Fatal(err, tr.calls)
		}
		if _, err := svc.TranslateRelease(t.Context(), target().Target, stale, network.Microsoft, []string{fixtureTitle}); !errors.Is(err, ErrStale) || tr.calls != pair+one {
			t.Fatal(err, tr.calls)
		}
	}
	body = fixturePrivate
	if _, err := svc.TranslateRelease(t.Context(), target().Target, release, network.Google, []string{fixtureTitle}); !errors.Is(err, ErrRevoked) || tr.calls != pair+one {
		t.Fatal(err, tr.calls)
	}
}

func (f fakeHTTP) Do(r *http.Request) (*http.Response, error) { return f(r) }
func result(status int, text string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(text))}
}

func inspect(text string) ([]Link, string) { return nil, text }
func target() Request                      { return Request{Target: Target{ID: fixtureID, Repo: fixtureRepo}} }
func TestReadmeQueuedBeforeClear(t *testing.T) {
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		t.Error(fixtureBad, r.URL.Path)
		return nil, errors.New(fixtureBad)
	})}, nil)
	read := svc.Prepare(target(), inspect)
	if err := svc.Clear(); err != nil {
		t.Fatal(err)
	}
	if err := read(t.Context(), func(b Book, _ bool) { t.Error(b.Path) }); !errors.Is(err, ErrRevoked) {
		t.Fatal(err)
	}
}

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

func TestReadmeCachedEnglishVariant(t *testing.T) {
	const (
		file    = "README_en.md"
		urlPath = "/org/app/main/README_en.md"
	)
	req := target()
	ctx := t.Context()
	calls := map[string]int{}
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		calls[r.URL.Path]++
		switch r.URL.Path {
		case fixtureParentURL:
			return result(http.StatusOK, fixtureParent), nil
		case fixtureDefault:
			return result(http.StatusOK, fixtureTranslation), nil
		case urlPath:
			return result(http.StatusOK, fixtureTitle), nil
		}
		return nil, errors.New(fixtureBad)
	})}, nil)
	scan := func(body string) ([]Link, string) { return []Link{{Href: file}}, body }
	b, err := svc.Load(ctx, req, scan)
	if err != nil || len(b.Options) != pair || b.Options[one].Lang != English || calls[urlPath] != first {
		t.Fatal(b, err, calls)
	}
	idx := svc.index(req.Target)
	idx.Options = idx.Options[:one]
	idx.EnglishScanned = false
	svc.put(ctx, b.ID, b.stamp, svc.file(b.ID, metaKey, b.Repo), idx)
	var cached Book
	if err := svc.Prepare(req, scan)(ctx, func(book Book, _ bool) { cached = book }); err != nil || len(cached.Options) != pair || cached.Options[one].Path != file || calls[fixtureDefault] != one || calls[urlPath] != first {
		t.Fatal(cached, err, calls)
	}
	req.Path = file
	b, err = svc.Load(ctx, req, scan)
	if err != nil || b.Text != fixtureTitle || calls[urlPath] != one {
		t.Fatal(b, err, calls)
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
	// Refreshing a hand-picked translation must preserve its directory origin.
	if _, err = svc.Load(ctx, Request{Target: req.Target, Path: fixtureFile, Refresh: true}, inspect); err != nil {
		t.Fatal(err)
	}
	before := calls[fixtureCN]
	file := svc.file(b.ID, pageKey, b.Repo, b.Ref, b.Path)
	var p page
	if !readCache(file, &p) {
		t.Fatal(file)
	}
	p.Checked = time.Now().Add(-fresh)
	svc.put(ctx, b.ID, b.stamp, file, p)
	b, err = svc.Load(ctx, req, inspect)
	if err != nil || b.Text != fixtureTranslation || calls[fixtureListURL] != one || calls[fixtureCN] != before+one {
		t.Fatal(b, err, calls)
	}
	parent = fixturePrivate
	_, err = svc.Load(ctx, req, inspect)
	if !errors.Is(err, ErrRevoked) || svc.Valid(b) || svc.Usage() != first {
		t.Fatal(err, svc.Usage())
	}
}

func TestReadmeRechecksPreviouslyLinkedLanguage(t *testing.T) {
	ctx, req := t.Context(), target()
	body := fixtureTitle
	var hits int
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureParentURL:
			return result(http.StatusOK, fixtureParent), nil
		case fixtureDefault:
			return result(http.StatusOK, body), nil
		case fixtureCN:
			hits++
			return result(http.StatusOK, fixtureTranslation), nil
		}
		t.Error(r.URL.Path)
		return nil, errors.New(fixtureBad)
	})}, nil)
	scan := func(text string) ([]Link, string) {
		if text == fixtureTitle {
			return []Link{{Href: fixtureFile}}, text
		}
		return nil, text
	}
	b, err := svc.Load(ctx, req, scan)
	if err != nil || b.Path != fixtureFile {
		t.Fatal(b, err)
	}
	// The project removed the link, but the Chinese file still exists.
	body = fixtureSource
	file := svc.file(b.ID, pageKey, b.Repo, b.Ref, b.Path)
	var p page
	if !readCache(file, &p) {
		t.Fatal(file)
	}
	p.Checked = time.Now().Add(-fresh)
	svc.put(ctx, b.ID, b.stamp, file, p)
	err = svc.Prepare(req, scan)(ctx, func(next Book, final bool) {
		if final && next.Path != fixtureFile {
			t.Error(next)
		}
	})
	cached, cacheErr := svc.Cached(ctx, req)
	if err != nil || cacheErr != nil || hits != pair || cached.Stale || cached.Path != fixtureFile {
		t.Fatal(err, cacheErr, hits, cached)
	}
	// A newly confirmed link must survive eviction of the text file even
	// when it is still explicit in the most recently saved index.
	body = fixtureTitle
	req.Refresh = true
	if _, err = svc.Load(ctx, req, scan); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	body = fixtureSource
	req.Refresh = false
	before := hits
	err = svc.Prepare(req, scan)(ctx, func(next Book, final bool) {
		if final && next.Path != fixtureFile {
			t.Error(next)
		}
	})
	if err != nil || hits != before+one {
		t.Fatal(err, hits)
	}
}

func TestReadmeLateDefaultRefresh(t *testing.T) {
	ctx, req := t.Context(), target()
	scan := func(text string) ([]Link, string) {
		if text == fixtureSource {
			return []Link{{Href: fixtureFile}}, text
		}
		return nil, text
	}
	entered, resume := make(chan struct{}), make(chan struct{})
	var hits atomic.Int32
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureParentURL:
			return result(http.StatusOK, fixtureParent), nil
		case fixtureDefault:
			switch hits.Add(one) {
			case one:
				return result(http.StatusOK, fixtureTitle), nil
			case pair:
				close(entered)
				select {
				case <-resume:
					return result(http.StatusOK, fixtureTitle), nil
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			}
			return result(http.StatusOK, fixtureSource), nil
		case fixtureListURL:
			return result(http.StatusOK, fixtureEmptyList), nil
		case fixtureCN:
			return result(http.StatusOK, fixtureTranslation), nil
		}
		return nil, errors.New(fixtureBad)
	})}, nil)
	if _, err := svc.Load(ctx, req, scan); err != nil {
		t.Fatal(err)
	}
	// A detached detail can still be refreshing an explicitly selected
	// default file while another detail refreshes its automatic selection.
	req.Refresh = true
	old := req
	old.Path = rootFile
	done := make(chan error, one)
	go func() {
		_, err := svc.Load(ctx, old, scan)
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal(err)
	}
	newer, err := svc.Load(ctx, req, scan)
	close(resume)
	if oldErr := <-done; err != nil || newer.Path != fixtureFile || !errors.Is(oldErr, ErrStale) {
		t.Fatal(newer, err, oldErr)
	}
	cached, err := svc.Cached(ctx, Request{Target: req.Target, Path: rootFile})
	if err != nil || cached.Text != fixtureSource || !slices.Equal(cached.Options, newer.Options) {
		t.Fatal(cached, err)
	}
}

func fixturePNG(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(first, first, one, one))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

const fixtureSecondImage = "second.png"

func TestReadmeSiblingPictures(t *testing.T) {
	const (
		base        = "https://raw.githubusercontent.com"
		other       = "/org/plugins/main/" + fixtureImage
		blobURL     = "https://github.com/org/plugins/blob/main/" + fixtureImage + "?raw=true"
		wrongOwner  = base + "/other/plugins/main/" + fixtureImage
		wrongRef    = base + "/org/plugins/dev/" + fixtureImage
		wrongHost   = base + ".example.org" + other
		signed      = base + other + "?token=example"
		credentials = "https://user@raw.githubusercontent.com" + other
		escaped     = base + "/org/plugins/main/dir%2F" + fixtureImage
		traversal   = base + "/org/plugins/main/../" + fixtureImage
		document    = base + "/org/plugins/main/" + rootFile
	)
	data := fixturePNG(t)
	var hits []string
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		hits = append(hits, r.URL.String())
		return result(http.StatusOK, string(data)), nil
	})}, nil)
	b := Book{Target: target().Target, Ref: fixtureRef, verified: true, stamp: svc.start(fixtureID)}
	budget := &ThumbnailBudget{}
	for _, blocked := range []string{wrongOwner, wrongRef, wrongHost, signed, credentials, escaped, traversal, document} {
		if b.ResolvePicture(blocked) != empty {
			t.Fatal(blocked)
		}
		if _, err := svc.AutoThumbnail(t.Context(), b, blocked, budget); !errors.Is(err, ErrInvalid) {
			t.Fatal(blocked, err)
		}
	}
	file := b.ResolvePicture(blobURL)
	if b.Resolve(document) != empty || file != base+other || file != b.ResolvePicture(base+other) {
		t.Fatal(file)
	}
	for _, source := range []string{fixtureImage, file, file} {
		if pic, err := svc.AutoThumbnail(t.Context(), b, source, budget); err != nil || pic.Image == nil {
			t.Fatal(source, err)
		}
	}
	if !slices.Equal(hits, []string{base + fixtureImageURL, base + other}) || budget.used != pair*len(data) || len(budget.files) != pair {
		t.Fatal(hits, budget.used)
	}
}

func TestReadmeThumbnailDownloadBudget(t *testing.T) {
	data := fixturePNG(t)
	hits := first
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(*http.Request) (*http.Response, error) {
		hits++
		return result(http.StatusOK, string(data)), nil
	})}, nil)
	b := Book{Target: target().Target, Ref: fixtureRef, verified: true, stamp: svc.start(fixtureID)}
	ctx := t.Context()
	file := svc.file(b.ID, imageKey, b.Repo, b.Ref, fixtureImage)
	expired := page{Path: fixtureImage, Data: data, Digest: hash(data), Checked: time.Now().Add(-pictureTTL)}
	svc.put(ctx, b.ID, b.stamp, file, expired)
	budget := &ThumbnailBudget{used: AutoBytes - len(data)}
	load := func(path string) (PictureData, error) { return svc.AutoThumbnail(ctx, b, path, budget) }
	if local, err := svc.CachedThumbnail(ctx, b, fixtureImage, maxFile); err != nil || !local.Stale || hits != first {
		t.Fatal(local, err, hits)
	}
	// Refresh consumes the last bytes once. Reopening a cached thumbnail
	// must still succeed, including after its in-memory bitmap was evicted.
	for range pair {
		if pic, err := load(fixtureImage); err != nil || pic.Stale || pic.Image == nil || hits != one || budget.used != AutoBytes || budget.reserved != first {
			t.Fatal(pic, err, hits, budget.used, budget.reserved)
		}
	}
	if _, err := load(fixtureSecondImage); !errors.Is(err, ErrLarge) || hits != one {
		t.Fatal(err, hits)
	}
	if _, err := svc.Image(ctx, b, fixtureSecondImage, false, maxFile); err != nil || hits != pair {
		t.Fatal(err, hits)
	}
	if _, err := load(fixtureSecondImage); err != nil || hits != pair || len(budget.files) != one {
		t.Fatal(err, hits, budget.files)
	}
	svc.put(ctx, b.ID, b.stamp, file, expired)
	if pic, err := load(fixtureImage); err != nil || !pic.Stale || hits != pair {
		t.Fatal(pic, err, hits)
	}
}

func TestReadmeThumbnailReservationWaitAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := &ThumbnailBudget{used: AutoBytes - maxFile}
		limit, err := budget.reserve(t.Context(), fixtureImage)
		if err != nil || limit != maxFile {
			t.Fatal(err, limit)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, one)
		go func() {
			_, err := budget.reserve(ctx, fixtureSecondImage)
			done <- err
		}()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || len(budget.files) != one {
			t.Fatal(err, budget.files)
		}
		go func() {
			next, err := budget.reserve(t.Context(), fixtureSecondImage)
			if err == nil {
				if next != maxFile-one {
					t.Error(next)
				}
				budget.finish(next, next)
			}
			done <- err
		}()
		synctest.Wait()
		budget.finish(limit, one)
		if err := <-done; err != nil || budget.used != AutoBytes || budget.reserved != first {
			t.Fatal(err, budget.used, budget.reserved)
		}
	})
}

func TestReadmeMissingImageBlocksLateThumbnail(t *testing.T) {
	ctx := t.Context()
	data := fixturePNG(t)
	entered, resume := make(chan struct{}), make(chan struct{})
	var hits atomic.Int32
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		if hits.Add(one) == one {
			close(entered)
			select {
			case <-resume:
				return result(http.StatusOK, string(data)), nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return result(http.StatusNotFound, empty), nil
	})}, nil)
	b := Book{Target: target().Target, Ref: fixtureRef, verified: true, stamp: svc.start(fixtureID)}
	done := make(chan error, one)
	var thumbnail PictureData
	go func() {
		var err error
		thumbnail, err = svc.Image(ctx, b, fixtureImage, false, maxFile)
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal(err)
	}
	_, err := svc.Image(ctx, b, fixtureImage, true, maxFile)
	close(resume)
	if oldErr := <-done; !missing(err) || !errors.Is(oldErr, ErrStale) || thumbnail.Image != nil {
		t.Fatal(err, oldErr, thumbnail)
	}
	if _, err := svc.CachedThumbnail(ctx, b, fixtureImage, maxFile); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
}

func TestReadmeMissingImageEvictsCache(t *testing.T) {
	ctx := t.Context()
	status := http.StatusServiceUnavailable
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != fixtureImageURL {
			t.Error(r.URL.Path)
		}
		return result(status, empty), nil
	})}, nil)
	b := Book{Target: target().Target, Ref: fixtureRef, verified: true, stamp: svc.start(fixtureID)}
	data := fixturePNG(t)
	p := page{Path: fixtureImage, Data: data, Digest: hash(data), Checked: time.Now().Add(-pictureTTL)}
	svc.put(ctx, b.ID, b.stamp, svc.file(b.ID, imageKey, b.Repo, b.Ref, p.Path), p)
	load := func() (PictureData, error) { return svc.Image(ctx, b, p.Path, false, maxFile) }
	if pic, err := load(); err != nil || !pic.Stale {
		t.Fatal(pic, err)
	}
	status = http.StatusNotFound
	if _, err := load(); !missing(err) {
		t.Fatal(err)
	}
	if _, err := svc.CachedThumbnail(ctx, b, p.Path, maxFile); !errors.Is(err, ErrMissing) {
		t.Error(err)
	}
	status = http.StatusServiceUnavailable
	if pic, err := load(); err == nil || pic.Image != nil {
		t.Fatal(pic, err)
	}
}

func TestReadmeMissingLanguageCannotReturnFromCache(t *testing.T) {
	ctx, req := t.Context(), target()
	primary, status := http.StatusOK, http.StatusOK
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureParentURL:
			return result(http.StatusOK, fixtureParent), nil
		case fixtureDefault:
			return result(primary, fixtureTitle), nil
		case fixtureReadmeURL:
			return result(http.StatusOK, fixtureRootAPI), nil
		case fixtureCN, fixtureContentsCN:
			return result(status, fixtureTranslation), nil
		}
		return nil, errors.New(fixtureBad)
	})}, nil)
	scan := func(text string) ([]Link, string) { return []Link{{Href: fixtureFile}}, text }
	b, err := svc.Load(ctx, req, scan)
	if err != nil || b.Path != fixtureFile {
		t.Fatal(b, err)
	}
	file := svc.file(b.ID, translationKey, b.Repo, b.Ref, b.Path, b.Digest, targetCode, string(network.Google))
	svc.put(ctx, b.ID, b.stamp, file, Translation{fixtureTitle: fixtureTranslation})
	req.Path, req.Refresh = fixtureFile, true
	status = http.StatusServiceUnavailable
	if _, err = svc.Load(ctx, req, scan); err == nil {
		t.Fatal(status)
	}
	var tr Translation
	if cached, e := svc.Cached(ctx, req); e != nil || cached.Text != b.Text || !readCache(file, &tr) {
		t.Fatal(cached, e, tr)
	}
	status = http.StatusNotFound
	// A Raw miss alone is inconclusive when the default used the only API call.
	primary = http.StatusServiceUnavailable
	if next, e := svc.Load(ctx, Request{Target: req.Target, Refresh: true}, scan); e != nil || !next.Stale || next.Text != b.Text || !readCache(file, &tr) {
		t.Fatal(next, e)
	}
	primary = http.StatusOK
	if _, err = svc.Load(ctx, req, scan); !missing(err) {
		t.Fatal(err)
	}
	if readCache(file, &tr) {
		t.Error(tr)
	}
	// The default document still advertises the removed file.
	if next, e := svc.Load(ctx, target(), scan); e != nil || next.Path != rootFile || len(next.Options) != one {
		t.Fatal(next, e)
	}
}

func TestReadmeRefreshSelectedDefaultDiscoversLanguages(t *testing.T) {
	ctx, req := t.Context(), target()
	body := fixtureTitle
	svc := New(t.TempDir(), &github.Client{HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureParentURL:
			return result(http.StatusOK, fixtureParent), nil
		case fixtureDefault:
			return result(http.StatusOK, body), nil
		case fixtureCN:
			return result(http.StatusOK, fixtureTranslation), nil
		}
		t.Error(r.URL.Path)
		return nil, errors.New(fixtureBad)
	})}, nil)
	scan := func(text string) ([]Link, string) {
		links := []Link{{Href: fixtureFile}}
		if text == fixtureSource {
			links = append(links, Link{Href: fixtureTraditional})
		}
		return links, text
	}
	if b, err := svc.Load(ctx, req, scan); err != nil || b.Path != fixtureFile {
		t.Fatal(b, err)
	}
	body = fixtureSource
	req.Path, req.Refresh = rootFile, true
	b, err := svc.Load(ctx, req, scan)
	want := Option{Path: fixtureTraditional, Lang: Traditional}
	if err != nil || b.Path != rootFile || b.Text != body || !slices.Contains(b.Options, want) {
		t.Fatal(b, err)
	}
	req.Refresh = false
	if cached, e := svc.Cached(ctx, req); e != nil || cached.Stale || !slices.Equal(cached.Options, b.Options) {
		t.Fatal(cached, e)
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

const translationCacheDB = "translation.db"

func TestReleaseTranslationAfterWithdrawal(t *testing.T) {
	for _, emptyList := range []bool{true, false} {
		db, err := store.Open(filepath.Join(t.TempDir(), translationCacheDB))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		client := &github.Client{Store: db, HTTP: fakeHTTP(func(r *http.Request) (*http.Response, error) { return result(http.StatusOK, fixtureParent), nil })}
		tr := &notesTranslator{}
		svc := New(t.TempDir(), client, tr)
		owner, name, _ := strings.Cut(fixtureRepo, slash)
		r := github.Release{Owner: owner, Repo: name, Tag: fixtureRef, FetchedAt: time.Now().Add(-time.Minute)}
		if emptyList {
			err = client.RecordEmptyReleases(t.Context(), owner, name, fixtureID, time.Now())
		} else {
			err = client.WithdrawRelease(t.Context(), owner, name, fixtureID, r.Tag)
		}
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.TranslateRelease(t.Context(), Target{Repo: fixtureRepo}, r, network.Google, []string{fixtureTitle})
		if !errors.Is(err, ErrStale) || tr.calls != first {
			t.Error(emptyList, err, tr.calls)
		}
	}
}
