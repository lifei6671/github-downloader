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
	commitSHA         = "1234567890abcdef1234567890abcdef12345678"
	validator         = `"version"`
	retryDelay        = "120"
	assetNumber       = "345678"
	updatedAsset      = "345687"
	sizeOne           = `"size":1`
	sizeZero          = `"size":0`
	newName           = "Changed"
	marketParentData  = `{"id":123456,"private":false,"full_name":"example-owner/example-app","language":"Go","stargazers_count":42,"topics":["desktop-app"]}`
	clearedParentData = `{"id":123456,"private":false,"full_name":"example-owner/example-app","language":null,"stargazers_count":0,"topics":[]}`
	marketTestTopic   = "desktop-app"
	marketTestStars   = 42
	marketTestLang    = "Go"
	secondRepoID      = "123457"
	secondRepoName    = "second-app"
	rotationBudget    = 3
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
	b := Batch{SourceID: sampleID, Commit: commitSHA, Market: make(map[string]MarketApp)}
	p, _ := fakePoll(http.StatusOK, marketParentData, latestBody, firstBody)
	v, s, e := tree.Rotate(t.Context(), p, Catalog{}, b)
	if e != nil {
		t.Fatal(e)
	}
	old, data, e := tree.Build(v, Catalog{}, newTime)
	if e != nil {
		t.Fatal(e)
	}
	info := b.Market[tree.Packages[zero].ID]
	if info.Stars == nil || *info.Stars != marketTestStars || info.Language != marketTestLang || !info.Matches(tree.Packages[zero], old.Display[zero]) || len(info.Assets) == zero {
		t.Fatal(info)
	}
	clear(b.Market)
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
	if e != nil || !api.condition || v.Rows[zero].Issue != empty || b.Market[info.ID].Language != marketTestLang {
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
func TestRotateRequestLimitKeepsCheckpoint(t *testing.T) {
	old, tree, facts := example(t)
	pkg := tree.Packages[zero]
	prior := Progress{ID: pkg.ID, Definition: pkg.Hash(), Fact: &facts.Observations[zero], Failures: one, Cache: []Page{{Tag: validator}}}
	prev := Rotation{SourceID: sampleID, CatalogID: old.ID, Schema: old.Schema, Match: old.Match,
		Snapshot: hash(old), Checked: time.Now().Unix(), Entries: []Progress{prior}}
	batch := Batch{SourceID: sampleID, Commit: commitSHA, Previous: prev, Market: make(map[string]MarketApp)}
	for _, spent := range []int{one, zero} {
		p, _ := fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
		p.Budget, p.Requests = one, spent
		v, next, err := tree.Rotate(t.Context(), p, old, batch)
		if err != nil || p.Requests != one || len(batch.Market) != zero || v.Rows[zero].Issue != empty ||
			v.Rows[zero].DisplayHash != old.Display[zero].Hash() || !bytes.Equal(marshal(t, next.Entries), marshal(t, prev.Entries)) {
			t.Fatal(spent, err, p.Requests, v, next)
		}
	}
	pkg.Name = newName
	tree.Packages = []Package{pkg}
	for _, spent := range []int{one, zero} {
		p, _ := fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
		p.Budget, p.Requests = one, spent
		if _, _, err := tree.Rotate(t.Context(), p, old, batch); !errors.Is(err, ErrLimit) || p.Requests != one {
			t.Fatal(spent, err, p.Requests)
		}
	}
}

func TestRotateOverBudgetHeadYieldsToNextPackage(t *testing.T) {
	old, tree, facts := example(t)
	head := tree.Packages[zero]
	next := head
	next.Repository.ID, next.Repository.Name = secondRepoID, secondRepoName
	next.ID = Prefix + secondRepoID
	display := old.Display[zero]
	display.ID = next.ID
	old.Packages = append(old.Packages, next)
	old.Display = append(old.Display, display)
	tree.Packages = old.Packages
	prior := Progress{ID: head.ID, Definition: head.Hash(), Fact: &facts.Observations[zero], Failures: one, Cache: []Page{{Tag: validator}}}
	state := Rotation{CatalogID: old.ID, SourceID: sampleID, Schema: old.Schema, Match: old.Match, Checked: time.Now().Unix(), Entries: []Progress{prior}}
	if err := state.Bind(old); err != nil {
		t.Fatal(err)
	}
	b := Batch{SourceID: sampleID, Commit: commitSHA, Previous: state, Market: make(map[string]MarketApp)}
	p, _ := fakePoll(http.StatusOK)
	p.Reader = &mockScan{replies: []string{parentBody, latestBody, firstBody, nextBody}}
	p.Budget = rotationBudget
	result, state, err := tree.Rotate(t.Context(), p, old, b)
	if err != nil || p.Requests != rotationBudget || result.Rows[zero].DisplayHash != old.Display[zero].Hash() || len(b.Market) != zero {
		t.Fatal(err, p.Requests, result)
	}
	saved := state.Entries[zero]
	if saved.Due <= prior.Due {
		t.Fatal(saved.Due)
	}
	saved.Due = prior.Due
	if !bytes.Equal(marshal(t, saved), marshal(t, prior)) {
		t.Fatal(saved)
	}
	if err = state.Bind(old); err != nil {
		t.Fatal(err)
	}
	b.Previous, err = ReadRotation(bytes.NewReader(marshal(t, state)))
	if err != nil {
		t.Fatal(err)
	}
	replace := strings.NewReplacer(head.Repository.ID, next.Repository.ID, head.Repository.Name, next.Repository.Name)
	p, _ = fakePoll(http.StatusOK, replace.Replace(parentBody), latestBody, replace.Replace(firstBody))
	clock := p.Now
	p.Now = func() time.Time { return clock().Add(Interval) }
	p.Budget = rotationBudget
	_, _, err = tree.Rotate(t.Context(), p, old, b)
	if err != nil || p.Requests != rotationBudget || b.Market[next.ID].ID != next.ID {
		t.Fatal(err, p.Requests, b.Market)
	}
}

func TestPollBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p, _ := fakePoll(http.StatusOK)
	if !errors.Is(p.wait(ctx, time.Time{}), context.Canceled) {
		t.Fatal(ErrIncomplete)
	}
	p.Requests = MaxRequests
	if !errors.Is(p.wait(t.Context(), time.Time{}), ErrLimit) {
		t.Fatal(ErrLimit)
	}
}

const (
	bulkCount = 245
	bulkBase  = 700000
)

func bulkRotation(t *testing.T, count int) (Catalog, Tree, Batch, []string) {
	t.Helper()
	old, tree, _ := example(t)
	base := tree.Packages[zero]
	tree.Packages = nil
	old.Packages = []Package{}
	old.Display = []Display{}
	var replies []string
	for i := range count {
		pkg := base
		pkg.Repository.ID = digits(int64(bulkBase + i))
		pkg.Repository.Name = base.Repository.Name + pkg.Repository.ID
		pkg.ID = Prefix + pkg.Repository.ID
		tree.Packages = append(tree.Packages, pkg)
		replace := strings.NewReplacer(base.Repository.ID, pkg.Repository.ID, base.Repository.Name, pkg.Repository.Name)
		replies = append(replies, replace.Replace(marketParentData), latestBody, replace.Replace(firstBody))
	}
	return old, tree, Batch{SourceID: sampleID, Commit: commitSHA, StageChanges: true, Market: make(map[string]MarketApp)}, replies
}

func TestPublishedStatsStayOutsideCatalog(t *testing.T) {
	_, tree, _ := example(t)
	b := Batch{SourceID: sampleID, Commit: commitSHA, Stats: make(map[string]MarketStats), Market: make(map[string]MarketApp)}
	id := tree.Packages[zero].ID
	poll, _ := fakePoll(http.StatusOK, marketParentData, latestBody, firstBody)
	rows, state, err := tree.Rotate(t.Context(), poll, Catalog{}, b)
	if err != nil || poll.Requests != rotationBudget {
		t.Fatal(err, poll.Requests)
	}
	old, data, err := tree.Build(rows, Catalog{}, newTime)
	if err != nil || old.Schema != SchemaVersion {
		t.Fatal(err, old.Schema)
	}
	s := b.Stats[id]
	if !s.valid() || s.Checked >= b.Market[id].Checked || s.Topics == nil || len(*s.Topics) != one || (*s.Topics)[zero] != marketTestTopic {
		t.Fatal(s)
	}
	if err = state.Bind(old); err != nil {
		t.Fatal(err)
	}
	state.Entries[zero].Due = zero
	b.Previous = state
	clear(b.Stats)
	recheck, api := fakePoll(http.StatusNotModified, empty, empty, empty)
	recheck.Now = poll.Now
	rows, _, err = tree.Rotate(t.Context(), recheck, old, b)
	if err != nil || !api.condition || recheck.Requests != rotationBudget || rows.Rows[zero].Issue != empty || b.Stats[id].Checked <= s.Checked ||
		b.Stats[id].Topics == nil || len(*b.Stats[id].Topics) != one || (*b.Stats[id].Topics)[zero] != marketTestTopic {
		t.Fatal(err, b.Stats)
	}
	// A subsequent 200 clears all fields even if the release request fails.
	clear(b.Stats)
	clear(b.Market)
	partial, _ := fakePoll(http.StatusOK, clearedParentData)
	partial.Now = poll.Now
	rows, _, err = tree.Rotate(t.Context(), partial, old, b)
	s = b.Stats[id]
	if err != nil || rows.Rows[zero].Issue != Retry || s.Stars == nil || *s.Stars != zero || s.Language != empty ||
		s.Topics == nil || len(*s.Topics) != zero || len(b.Market) != zero {
		t.Fatal(err, s, b.Market)
	}
	if _, same, err := tree.Build(rows, old, newTime); err != nil || !bytes.Equal(data, same) {
		t.Fatal(err, rows)
	}
	clear(b.Stats)
	unverified, _ := fakePoll(http.StatusOK, wrongBody)
	unverified.Now = poll.Now
	if _, _, err = tree.Rotate(t.Context(), unverified, old, b); err != nil || len(b.Stats) != zero {
		t.Fatal(err, b.Stats)
	}
}

func TestBulkRotationPublishesOnce(t *testing.T) {
	old, tree, b, replies := bulkRotation(t, bulkCount)
	checkBulkRotation(t, old, tree, b, replies)
}

func checkBulkRotation(t *testing.T, old Catalog, tree Tree, b Batch, replies []string) {
	t.Helper()
	b.Stats = make(map[string]MarketStats)
	poll, api := fakePoll(http.StatusOK, replies...)
	result, state, err := tree.Rotate(t.Context(), poll, old, b)
	if err != nil || state.Pending != bulkCount-MaxBatch || poll.Requests != MaxBatch*rotationBudget || len(result.Rows) != zero {
		t.Fatal(err, state.Pending, poll.Requests)
	}
	if _, _, err = tree.Build(result, old, newTime); err == nil {
		t.Fatal(ErrIncomplete)
	}
	if err = state.Bind(old); err != nil {
		t.Fatal(err)
	}
	b.Previous, err = ReadRotation(bytes.NewReader(marshal(t, state)))
	if err != nil {
		t.Fatal(err)
	}
	clear(b.Market)
	clear(b.Stats)
	next, _ := fakePoll(http.StatusOK, api.queue...)
	next.Now = poll.Now
	result, state, err = tree.Rotate(t.Context(), next, old, b)
	if err != nil || state.Pending != zero || next.Requests != (bulkCount-MaxBatch)*rotationBudget || len(b.Market) != bulkCount {
		t.Fatal(err, state.Pending, next.Requests, len(b.Market))
	}
	c, _, err := tree.Build(result, old, newTime)
	if err != nil || c.Revision != old.Revision+one || len(c.Display) != bulkCount {
		t.Fatal(err, c.Revision)
	}
	for i, pkg := range c.Packages {
		app := b.Market[pkg.ID]
		stats := b.Stats[pkg.ID]
		if !stats.valid() || stats.Topics == nil || len(*stats.Topics) != one || (*stats.Topics)[zero] != marketTestTopic || stats.Checked >= app.Checked {
			t.Fatal(pkg.ID, stats)
		}
		if c.Schema != tree.Schema {
			t.Fatal(pkg.ID, c.Schema)
		}
		if app.Language != marketTestLang || app.Stars == nil || *app.Stars != marketTestStars || !app.Matches(pkg, c.Display[i]) || state.Entries[i].Staged != nil {
			t.Fatal(pkg.ID)
		}
	}
}

func TestStagedRotationInterruptedPackage(t *testing.T) {
	old, tree, b, replies := bulkRotation(t, one+one)
	poll, _ := fakePoll(http.StatusOK, replies...)
	poll.Budget = rotationBudget + one
	_, state, err := tree.Rotate(t.Context(), poll, old, b)
	if err != nil || state.Pending != one || len(state.Entries) != one || poll.Requests != poll.Budget {
		t.Fatal(err, state.Pending, poll.Requests)
	}
	state.Entries[zero].Cache = []Page{{Tag: strings.Repeat(validator, MaxStateBytes/len(validator))}}
	if err = state.Bind(old); err != nil || state.Entries[zero].Fact == nil || len(state.Entries[zero].Cache) != zero {
		t.Fatal(err)
	}
	b.Previous = state
	for _, changesOnly := range []bool{true, false} {
		b.ChangesOnly = changesOnly
		if !changesOnly {
			tree.Packages[zero].Name = newName
		}
		next, _ := fakePoll(http.StatusOK, replies...)
		next.Now = poll.Now
		next.Budget = rotationBudget
		_, s, e := tree.Rotate(t.Context(), next, old, b)
		if changesOnly {
			if !errors.Is(e, ErrLimit) {
				t.Fatal(e)
			}
		} else if e != nil || s.Pending != one || s.Entries[zero].Definition != tree.Packages[zero].PublishedHash() {
			t.Fatal(e, s.Pending)
		}
	}
}
