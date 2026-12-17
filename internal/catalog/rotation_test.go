package catalog

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	commitSHA    = "1234567890abcdef1234567890abcdef12345678"
	validator    = `"version"`
	retryDelay   = "120"
	assetNumber  = "345678"
	updatedAsset = "345687"
	sizeOne      = `"size":1`
	sizeZero     = `"size":0`
	newName      = "Changed"
)

type fixtureAPI struct {
	queue     []string
	code      int
	condition bool
}

func (a *fixtureAPI) Do(r *http.Request) (*http.Response, error) {
	if len(a.queue) == zero {
		return nil, context.DeadlineExceeded
	}
	b := a.queue[zero]
	a.queue = a.queue[one:]
	h := make(http.Header)
	h.Set(hdrETag, validator)
	if a.code == http.StatusNotModified && r.Header.Get(hdrCondition) == validator {
		a.condition = true
	}
	if a.code == http.StatusTooManyRequests || a.code == http.StatusForbidden {
		h.Set(hdrRetry, retryDelay)
	}
	return &http.Response{StatusCode: a.code, Header: h, Body: io.NopCloser(strings.NewReader(b))}, nil
}
func fakePoll(code int, queue ...string) (*Poller, *fixtureAPI) {
	api := &fixtureAPI{queue: queue, code: code}
	now := time.Now().UTC()
	return &Poller{Reader: api, Now: func() time.Time { now = now.Add(time.Second); return now }}, api
}
func TestRotate(t *testing.T) {
	_, tree, _ := example(t)
	b := Batch{SourceID: sampleID, Commit: commitSHA}
	p, _ := fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
	v, s, e := tree.Rotate(t.Context(), p, Catalog{}, b)
	if e != nil {
		t.Fatal(e)
	}
	old, data, e := tree.Build(v, Catalog{}, newTime)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Bind(old); e != nil {
		t.Fatal(e)
	}
	b.Previous = s
	p, _ = fakePoll(http.StatusOK)
	p.Now = func() time.Time { return time.Unix(s.Checked, zero) }
	v, _, e = tree.Rotate(t.Context(), p, old, b)
	if e != nil || p.Requests != zero {
		t.Fatal(e, p.Requests)
	}
	s.Entries[zero].Due = zero
	p, api := fakePoll(http.StatusNotModified, empty, empty, empty)
	v, _, e = tree.Rotate(t.Context(), p, old, b)
	if e != nil || !api.condition || v.Rows[zero].Issue != empty {
		t.Fatal(e, api, v)
	}
	_, same, e := tree.Build(v, old, newTime)
	if e != nil || !bytes.Equal(data, same) {
		t.Fatal(e)
	}
	for _, status := range []int{http.StatusTooManyRequests, http.StatusForbidden, http.StatusNotModified} {
		p, _ = fakePoll(status, empty)
		v, next, e := tree.Rotate(t.Context(), p, old, Batch{SourceID: sampleID, Commit: commitSHA})
		if e != nil || v.Rows[zero].Issue != Retry || v.Rows[zero].Display.Observed != old.Display[zero].Observed || status != http.StatusNotModified && next.Cooldown <= next.Checked {
			t.Fatal(e, next, v)
		}
	}
	p, _ = fakePoll(http.StatusOK, parentBody, latestBody, strings.ReplaceAll(strings.ReplaceAll(firstBody, assetNumber, updatedAsset), sizeOne, sizeZero))
	v, _, e = tree.Rotate(t.Context(), p, old, b)
	if e != nil {
		t.Fatal(e)
	}
	c, _, e := tree.Build(v, old, newTime)
	if e != nil || c.Revision != secondPage || v.Rows[zero].Selected[zero] != updatedAsset || v.Rows[zero].Bytes != zero {
		t.Fatal(e, c)
	}
	p, _ = fakePoll(http.StatusOK, wrongBody)
	v, _, e = tree.Rotate(t.Context(), p, old, b)
	if e != nil || v.Rows[zero].Issue != Changed || v.Rows[zero].Display.Status != Unavailable {
		t.Fatal(e, v)
	}
	tree.Packages[zero].Name = newName
	p, _ = fakePoll(http.StatusOK, wrongBody)
	if _, _, e = tree.Rotate(t.Context(), p, old, b); e == nil {
		t.Fatal(ErrChanged)
	}
	p, _ = fakePoll(http.StatusOK, parentBody)
	v, _, e = tree.Rotate(t.Context(), p, old, b)
	if e != nil || v.Rows[zero].Display.Status != Unavailable || v.Rows[zero].Issue != Retry {
		t.Fatal(e, v)
	}
	changed, _, e := tree.Build(v, old, newTime)
	if e != nil || changed.Revision != secondPage {
		t.Fatal(e)
	}
	tree.Packages = nil
	v, _, e = tree.Rotate(t.Context(), p, changed, b)
	if e != nil {
		t.Fatal(e)
	}
	blank, _, e := tree.Build(v, changed, newTime)
	if e != nil || len(blank.Packages) != zero || blank.Revision != changed.Revision+one {
		t.Fatal(e)
	}
	_, tree, _ = example(t)
	p, _ = fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
	v, _, e = tree.Rotate(t.Context(), p, blank, b)
	if e != nil {
		t.Fatal(e)
	}
	back, _, e := tree.Build(v, blank, newTime)
	if e != nil || back.Revision != blank.Revision+one {
		t.Fatal(e)
	}
	if _, _, e = tree.Build(Resolution{}, back, newTime); e == nil {
		t.Fatal(ErrInvalid)
	}
}
func TestPollBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p, _ := fakePoll(http.StatusOK)
	if !errors.Is(p.wait(ctx), context.Canceled) {
		t.Fatal(ErrIncomplete)
	}
	p.Requests = MaxRequests
	if !errors.Is(p.wait(t.Context()), ErrLimit) {
		t.Fatal(ErrLimit)
	}
}
