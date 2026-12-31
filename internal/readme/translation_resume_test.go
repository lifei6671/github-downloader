package readme

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type batchTranslator struct {
	calls  [][]string
	failAt int
	until  time.Time
	after  func()
}

func (tr *batchTranslator) Translate(_ context.Context, engine network.Translator, body []byte) ([]byte, time.Time, error) {
	var items []string
	if engine == network.Google {
		form, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, time.Time{}, err
		}
		items = form[queryField]
	} else if err := json.Unmarshal(body, &items); err != nil {
		return nil, time.Time{}, err
	}
	tr.calls = append(tr.calls, slices.Clone(items))
	if tr.after != nil {
		tr.after()
	}
	if len(tr.calls) == tr.failAt {
		if !tr.until.IsZero() {
			return nil, tr.until, ErrTranslation
		}
		return []byte(fixtureEmptyList), time.Time{}, nil
	}
	if engine == network.Microsoft {
		var row []json.RawMessage
		if err := json.Unmarshal([]byte(fixtureNotesMicrosoft), &row); err != nil {
			return nil, time.Time{}, err
		}
		raw, err := json.Marshal(slices.Repeat(row, len(items)))
		return raw, time.Time{}, err
	}
	for i, item := range items {
		items[i] = fixtureTranslation + item
	}
	raw, err := json.Marshal(items)
	return raw, time.Time{}, err
}

func TestCachedTranslationScope(t *testing.T) {
	book, words := translationFixture(pair)
	svc := New(t.TempDir(), &github.Client{}, nil)
	book.stamp = svc.start(book.ID)
	book.Stale = true
	svc.put(t.Context(), book.ID, book.stamp, svc.translationFile(book, network.Microsoft), Translation{words[first]: fixtureTranslation})
	if tr, complete := svc.CachedTranslation(book, network.Microsoft, words); complete || tr[words[first]] != fixtureTranslation {
		t.Fatal(tr, complete)
	}
	if tr, complete := svc.CachedTranslation(book, network.Microsoft, words[:one]); !complete || tr[words[first]] != fixtureTranslation {
		t.Fatal(tr, complete)
	}
	changed := book
	changed.Digest = key(fixtureTitle)
	for _, tc := range []struct {
		book   Book
		engine network.Translator
		text   []string
	}{{book, network.Google, words}, {changed, network.Microsoft, words}, {book, network.Microsoft, words[one:]}} {
		if tr, complete := svc.CachedTranslation(tc.book, tc.engine, tc.text); tr != nil || complete {
			t.Fatal(tr, complete)
		}
	}
	svc.revoke(book.ID, book.stamp)
	if tr, complete := svc.CachedTranslation(book, network.Microsoft, words); tr != nil || complete {
		t.Fatal(tr, complete)
	}
}

func translationFixture(n int) (Book, []string) {
	words := make([]string, n)
	for i := range words {
		words[i] = fixtureSource + strconv.Itoa(i)
	}
	return Book{Target: target().Target, Ref: fixtureRef, Path: rootFile, Checked: time.Now(), Digest: key(words...), verified: true}, words
}

const (
	expectedMicrosoftGap = time.Second / pair
	expectedRecoveryGap  = pair * time.Second
)

func TestMicrosoftPacingAcrossReaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		book, words := translationFixture(one)
		tr := &batchTranslator{}
		svc := New(t.TempDir(), &github.Client{}, tr)
		start := time.Now()
		var starts []time.Duration
		tr.after = func() { starts = append(starts, time.Since(start)) }
		translate := func(engine network.Translator) {
			t.Helper()
			if _, err := svc.Translate(t.Context(), book, engine, words, nil); err != nil {
				t.Fatal(err)
			}
		}
		translate(network.Microsoft)
		translate(network.Google)
		time.Sleep(expectedMicrosoftGap / pair)
		translate(network.Microsoft) // Cache hits neither wait nor move the next send.
		notes := func() {
			t.Helper()
			_, err := svc.translateReleaseGroups(t.Context(), network.Microsoft, [][]string{words}, func() error { return nil })
			if err != nil {
				t.Fatal(err)
			}
		}
		tr.after = func() {
			starts = append(starts, time.Since(start))
			time.Sleep(time.Second)
		}
		notes()
		notes()
		want := []time.Duration{first, first, expectedMicrosoftGap, expectedMicrosoftGap + time.Second}
		if !slices.Equal(starts, want) {
			t.Fatal(starts, want)
		}
	})
}

func TestMicrosoftCooldownResumePacing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const remainingBatches = 4
		book, words := translationFixture(batchCount * (one + remainingBatches))
		tr := &batchTranslator{failAt: pair, until: time.Now().Add(time.Minute)}
		svc := New(t.TempDir(), &github.Client{}, tr)
		translate := func() error {
			_, err := svc.Translate(t.Context(), book, network.Microsoft, words, nil)
			return err
		}
		for range pair {
			if err := translate(); !errors.Is(err, ErrLimited) || len(tr.calls) != pair {
				t.Fatal(err, len(tr.calls))
			}
		}
		if time.Until(tr.until) != time.Minute-expectedMicrosoftGap {
			t.Fatal(time.Until(tr.until))
		}
		time.Sleep(time.Until(tr.until))
		var starts []time.Duration
		tr.after = func() { starts = append(starts, time.Since(tr.until)) }
		if err := translate(); err != nil || !slices.Equal(slices.Concat(tr.calls[pair:]...), words[batchCount:]) {
			t.Fatal(err, tr.calls)
		}
		want := []time.Duration{first, expectedRecoveryGap, expectedRecoveryGap + time.Second, expectedRecoveryGap + time.Second + expectedMicrosoftGap}
		if !slices.Equal(starts, want) {
			t.Fatal(starts, want)
		}
	})
}

func TestMicrosoftPacingAcrossWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		book, words := translationFixture(batchCount*maxBatches + one)
		tr := &batchTranslator{}
		svc := New(t.TempDir(), &github.Client{}, tr)
		start := time.Now()
		tr.after = func() {
			want := time.Duration(len(tr.calls)-one) * expectedMicrosoftGap
			if time.Since(start) != want {
				t.Fatal(len(tr.calls), time.Since(start), want)
			}
		}
		result, err := svc.Translate(t.Context(), book, network.Microsoft, words, nil)
		if err != nil || len(result) != len(words) || len(tr.calls) != maxBatches+one {
			t.Fatal(err, len(result), len(tr.calls))
		}
	})
}

func TestMicrosoftPacingCancellationAndRevocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		book, words := translationFixture(batchCount + one)
		tr := &batchTranslator{}
		svc := New(t.TempDir(), &github.Client{}, tr)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		time.AfterFunc(expectedMicrosoftGap/pair, cancel)
		if _, err := svc.Translate(ctx, book, network.Microsoft, words, nil); !errors.Is(err, context.Canceled) || len(tr.calls) != one || time.Since(start) != expectedMicrosoftGap/pair {
			t.Fatal(err, len(tr.calls), time.Since(start))
		}
		if _, err := svc.Translate(t.Context(), book, network.Microsoft, words, nil); err != nil || len(tr.calls) != pair || !slices.Equal(tr.calls[one], words[batchCount:]) || time.Since(start) != expectedMicrosoftGap {
			t.Fatal(err, tr.calls, time.Since(start))
		}
		other, text := translationFixture(one)
		time.AfterFunc(expectedMicrosoftGap/pair, func() {
			if err := svc.Clear(); err != nil {
				t.Error(err)
			}
		})
		if _, err := svc.Translate(t.Context(), other, network.Microsoft, text, nil); !errors.Is(err, ErrRevoked) || len(tr.calls) != pair {
			t.Fatal(err, len(tr.calls))
		}
	})
}

func TestLongReadmeResumesAfterFailedBatch(t *testing.T) {
	const twinDeskSegments = 1641
	book, words := translationFixture(twinDeskSegments)
	dir := t.TempDir()
	tr := &batchTranslator{failAt: maxBatches + pair}
	open := func() *Service { return New(dir, &github.Client{}, tr) }
	svc := open()
	done := first
	confirmed := make(Translation)
	progress := func(n, total int, added Translation) {
		if n <= done || total != (len(words)+batchCount-one)/batchCount {
			t.Fatal(done, n, total)
		}
		for src, dst := range added {
			if confirmed[src] != empty || dst != fixtureTranslation+src {
				t.Fatal(src, dst)
			}
			confirmed[src] = dst
		}
		done = n
	}
	if _, err := svc.Translate(t.Context(), book, network.Google, append(words, words[first]), progress); !errors.Is(err, ErrTranslation) || len(tr.calls) != tr.failAt {
		t.Fatal(err, len(tr.calls))
	}
	if cachedTranslation(svc.translationFile(book, network.Google), words) != nil {
		t.Fatal(fixtureBad)
	}
	start := (tr.failAt - one) * batchCount
	if len(confirmed) != start || done != tr.failAt-one {
		t.Fatal(done, len(confirmed))
	}
	done = first
	clear(confirmed)
	tr.calls = nil
	tr.failAt = first
	result, err := open().Translate(t.Context(), book, network.Google, words, progress)
	if err != nil || len(result) != len(words) || len(confirmed) != len(words) || !slices.Equal(slices.Concat(tr.calls...), words[start:]) {
		t.Fatal(err, len(result), len(tr.calls))
	}
	for _, word := range words {
		if result[word] != fixtureTranslation+word {
			t.Fatal(word)
		}
	}
	tr.calls = nil
	book.Stale = true
	if cached, err := open().Translate(t.Context(), book, network.Google, words, nil); err != nil || len(cached) != len(words) || len(tr.calls) != first {
		t.Fatal(err, len(cached), tr.calls)
	}
	if _, err := svc.TranslateRelease(t.Context(), book.Target, github.Release{}, network.Google, words); !errors.Is(err, ErrLarge) {
		t.Fatal(err)
	}
}

func TestReadmeResumeCancellationAndRevocation(t *testing.T) {
	book, words := translationFixture(batchCount*pair + one)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tr := &batchTranslator{}
	svc := New(t.TempDir(), &github.Client{}, tr)
	tr.after = func() {
		if len(tr.calls) == pair {
			cancel()
		}
	}
	if _, err := svc.Translate(ctx, book, network.Google, words, nil); !errors.Is(err, context.Canceled) || len(tr.calls) != pair {
		t.Fatal(err, tr.calls)
	}
	tr.calls = nil
	tr.after = func() {
		if err := svc.Clear(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Translate(t.Context(), book, network.Google, words, nil); !errors.Is(err, ErrRevoked) || len(tr.calls) != one || !slices.Equal(tr.calls[first], words[batchCount:batchCount*pair]) {
		t.Fatal(err, tr.calls)
	}
	tr.calls = nil
	tr.after = nil
	book.stamp = svc.start(book.ID)
	if _, err := svc.Translate(t.Context(), book, network.Google, words, nil); err != nil || !slices.Equal(slices.Concat(tr.calls...), words) {
		t.Fatal(err, tr.calls)
	}
}

func TestReadmeResumeRespectsCooldownAndIdentity(t *testing.T) {
	book, words := translationFixture(batchCount + one)
	tr := &batchTranslator{failAt: pair, until: time.Now().Add(time.Hour)}
	svc := New(t.TempDir(), &github.Client{}, tr)
	for range pair {
		if _, err := svc.Translate(t.Context(), book, network.Google, words, nil); !errors.Is(err, ErrLimited) || len(tr.calls) != pair {
			t.Fatal(err, len(tr.calls))
		}
	}
	tr.calls = nil
	tr.failAt = first
	svc.cooldown[network.Google] = time.Time{}
	stale := book
	stale.Stale = true
	if _, err := svc.Translate(t.Context(), stale, network.Google, words, nil); !errors.Is(err, ErrStale) || len(tr.calls) != first {
		t.Fatal(err, tr.calls)
	}
	changed := book
	changed.Digest = key(fixtureTitle)
	if _, err := svc.Translate(t.Context(), changed, network.Google, words, nil); err != nil || !slices.Equal(slices.Concat(tr.calls...), words) {
		t.Fatal(err, tr.calls)
	}
	tr.calls = nil
	if _, err := svc.Translate(t.Context(), book, network.Google, words, nil); err != nil || !slices.Equal(slices.Concat(tr.calls...), words[batchCount:]) {
		t.Fatal(err, tr.calls)
	}
}
