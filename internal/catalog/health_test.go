package catalog

import (
	"bytes"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	maintenanceFixture = "testdata/maintenance.json"
	healthCheckerTest  = "test-check"
	portableTag        = "portable"
	testEditor         = "editor"
	testWindows        = "windows"
	testInstaller      = "msi"
	testExact          = "exception"
	editorProfile      = "editor-x64"
	testAt             = 1800000000
	checkHundred       = 100
)

func checkInput(c Catalog) CheckInput {
	return CheckInput{Version: HealthVersion, Mode: DueCheck, Source: sampleID, Owner: sampleID, CatalogID: c.ID, Commit: commitSHA, Revision: c.Revision, Snapshot: hash(c)}
}

func TestHealthBinding(t *testing.T) {
	c, _, facts := example(t)
	in := checkInput(c)
	in.Mode = ReplayCheck
	in.Facts = &facts
	if err := in.Validate(c, hash(c), false); err != nil {
		t.Fatal(err)
	}
	for _, alter := range []func(*CheckInput){
		func(v *CheckInput) { v.IDs = []string{url} },
		func(v *CheckInput) { v.CatalogID = empty },
		func(v *CheckInput) { v.Revision++ },
		func(v *CheckInput) { v.Commit = sampleID },
		func(v *CheckInput) { v.Owner = empty },
		func(v *CheckInput) { v.Snapshot = wrongBody },
		func(v *CheckInput) { v.Mode = SelectCheck },
		func(v *CheckInput) { v.Budget = MaxRequests + one },
	} {
		bad := in
		alter(&bad)
		if bad.Validate(c, hash(c), false) == nil {
			t.Fatal(bad)
		}
	}
	p, _ := fakePoll(http.StatusOK)
	state, r, e := c.Check(t.Context(), in, healthCheckerTest, CheckState{}, Rotation{}, p)
	if e != nil || r.Requests != zero || r.Complete != one || !state.Replay {
		t.Fatal(e, r)
	}
	raw, e := state.Bytes()
	if e != nil {
		t.Fatal(e)
	}
	next, e := ReadHealth(bytes.NewReader(raw))
	if e != nil || next.usable(checkInput(c), healthCheckerTest, p.Now()) {
		t.Fatal(e, next)
	}
}

func TestHealthBudget(t *testing.T) {
	for _, n := range []int{zero, one, checkHundred, checkHundred + one, MaxBatch, MaxBatch + one, MaxPackages} {
		c, _, facts := example(t)
		template := c.Packages[zero]
		c.Packages = nil
		in := checkInput(c)
		in.Mode = ReplayCheck
		in.Facts = &Facts{ID: c.ID}
		for i := range n {
			p := template
			p.Repository.ID = digits(int64(i + one))
			p.ID = Prefix + p.Repository.ID
			c.Packages = append(c.Packages, p)
			o := facts.Observations[zero]
			o.ID = p.ID
			o.Repository = p.Repository
			in.Facts.Observations = append(in.Facts.Observations, o)
		}
		poll, _ := fakePoll(http.StatusOK)
		state, r, e := c.Check(t.Context(), in, healthCheckerTest, CheckState{}, Rotation{}, poll)
		if e != nil || r.Checked != min(n, MaxBatch) || r.Checked+r.Counts[Delayed] != n || len(state.Entries) != n {
			t.Fatal(n, r.Checked, e)
		}
		if n > MaxBatch {
			first := state.Entries[MaxBatch].ID
			next, _, e := c.Check(t.Context(), in, healthCheckerTest, state, Rotation{}, poll)
			if e != nil || next.Entries[zero].ID != first {
				t.Fatal(n, e)
			}
		}
		if _, e = r.Bytes(); e != nil {
			t.Fatal(e)
		}
	}
	c, _, _ := example(t)
	in := checkInput(c)
	p, _ := fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
	p.Budget = one
	state, r, e := c.Check(t.Context(), in, healthCheckerTest, CheckState{}, Rotation{}, p)
	if e != nil || r.Requests != one || r.Counts[Unknown] != one || state.Entries[zero].Retry <= state.Started {
		t.Fatal(r, e)
	}
}
func TestHealthPublished(t *testing.T) {
	c, tree, _ := example(t)
	in := checkInput(c)
	p, _ := fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
	_, rot, e := tree.Rotate(t.Context(), p, c, Batch{SourceID: sampleID, Commit: commitSHA})
	if e != nil || rot.Bind(c) != nil {
		t.Fatal(e)
	}
	p.Requests = zero
	state, r, e := c.Check(t.Context(), in, healthCheckerTest, CheckState{}, rot, p)
	if e != nil || !r.Items[zero].Reused || r.Requests != zero || r.Complete != one {
		t.Fatal(e, r)
	}
	_, again, e := c.Check(t.Context(), in, healthCheckerTest, state, rot, p)
	if e != nil || again.Checked != zero || again.Counts[NotDue] != one {
		t.Fatal(e, again)
	}
}
func TestHealthChecks(t *testing.T) {
	c, _, _ := example(t)
	in := checkInput(c)
	for _, sample := range []struct {
		code   int
		bodies []string
		status HealthStatus
	}{
		{http.StatusOK, []string{parentBody, latestBody, firstBody}, Abnormal},
		{http.StatusOK, []string{parentBody, latestBody}, Unknown},
		{http.StatusOK, []string{wrongBody}, Unknown},
		{http.StatusOK, []string{parentBody, latestBody, strings.ReplaceAll(firstBody, discoveryUploaded, empty)}, Unknown},
		{http.StatusTooManyRequests, []string{empty}, Unknown},
		{http.StatusForbidden, []string{empty}, Unknown},
		{http.StatusNotFound, []string{empty}, Unknown},
		{http.StatusBadGateway, []string{empty}, Unknown},
		{http.StatusNotModified, []string{empty}, Unknown},
	} {
		p, _ := fakePoll(sample.code, sample.bodies...)
		_, r, e := c.Check(t.Context(), in, healthCheckerTest, CheckState{}, Rotation{}, p)
		if e != nil || r.Items[zero].Status != sample.status {
			t.Fatal(e, r, sample.code)
		}
	}
}
func editorSamples(t *testing.T) (Source, Package, Samples) {
	t.Helper()
	c, _, _ := example(t)
	input, e := ReadDiscovery(bytes.NewReader(file(t, maintenanceFixture)))
	if e != nil {
		t.Fatal(e)
	}
	sample := input.Samples[zero]
	history, e := sample.history()
	if e != nil {
		t.Fatal(e)
	}
	rule := assetmatch.Rule{ID: discoveryRule, Enabled: true, Policy: assetmatch.Unique, Extension: testInstaller, Include: []string{testEditor, testWindows}}
	p := sample.definition()
	p.Profiles = []Profile{{ID: editorProfile, Name: testEditor, OS: Windows, Arch: X64, Rules: []assetmatch.Rule{rule}, Groups: []Group{{ID: testExact, Selector: Selector{Tag: portableTag}, Rules: []assetmatch.Rule{rule}}}}}
	if e = p.validate(c.Source); e != nil {
		t.Fatal(e)
	}
	return c.Source, p, history
}
func healthFact(p Package, r github.Release) Observation {
	o := Observation{ID: p.ID, Repository: p.Repository, Policy: p.Policy, Complete: true, Status: Ready, Observed: newTime, Release: &Release{digits(r.ID), r.Tag, r.Prerelease, newTime}, Fingerprint: assetFingerprint(r)}
	for _, a := range r.Assets {
		o.Assets = append(o.Assets, Asset{ID: digits(a.ID), Name: a.Name, Size: a.Size})
	}
	return o
}
func TestHealthRepair(t *testing.T) {
	source, p, s := editorSamples(t)
	var state HealthEntry
	at := int64(testAt)
	observe := func(index int, elapsed time.Duration) Track {
		at += int64(elapsed / time.Second)
		var f Finding
		state.evaluate(p, healthFact(p, s.Releases[index]), empty, at, true, &f)
		return state.track(editorProfile)
	}
	if observe(one, zero).Target == empty {
		t.Fatal(state)
	}
	initial := observe(zero, Interval)
	early := observe(zero, time.Hour)
	confirmed := observe(zero, Interval-time.Hour)
	if initial.eligible() || early.eligible() || !confirmed.eligible() {
		t.Fatal(initial, early, confirmed)
	}
	out := RepairReport{Track: confirmed}
	out.propose(source, p, s, nil)
	if out.Candidate == nil || out.Proof == empty || len(out.Before[zero].Extra) != one || len(out.After[zero].Extra) != zero {
		t.Fatal(out)
	}
	wrong := *out.Candidate
	wrong.Name = newName
	verify := RepairReport{Track: confirmed}
	verify.propose(source, p, s, &wrong)
	if verify.Candidate != nil || verify.Reason != repairDiff {
		t.Fatal(verify)
	}
	missing := RepairReport{Track: confirmed}
	missing.propose(source, p, Samples{Releases: s.Releases[:total]}, nil)
	if missing.Candidate != nil {
		t.Fatal(missing)
	}
	if observe(one, Interval).Recovered == zero || observe(zero, Interval).eligible() {
		t.Fatal(state)
	}
}

func TestHealthLimitsAndExceptions(t *testing.T) {
	c, _, facts := example(t)
	in := checkInput(c)
	p := c.Packages[zero]
	o := facts.Observations[zero]
	var state HealthEntry
	evaluate := func(want HealthStatus, issue Problem) {
		var f Finding
		state.evaluate(p, o, empty, testAt, true, &f)
		if f.Status != want || f.Problem != issue {
			t.Fatal(f)
		}
	}
	p.Policy = Policy{Mode: Pinned, ID: o.Release.ID, Tag: o.Release.Tag, Locked: []Asset{o.Assets[zero]}}
	o.Assets[zero].ID = updatedAsset
	evaluate(Abnormal, LockChange)
	p.Profiles = nil
	p.Policy = o.Policy
	o.Release = nil
	o.Status = NoRelease
	o.Assets = nil
	evaluate(Healthy, NotPublished)
	p = c.Packages[zero]
	a, _ := fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
	prior, r, e := c.Check(t.Context(), in, healthCheckerTest, CheckState{}, Rotation{}, a)
	if e != nil || r.Complete != one {
		t.Fatal(e, r)
	}
	later := time.Unix(prior.Entries[zero].Due, zero)
	b, api := fakePoll(http.StatusNotModified, empty, empty, empty)
	b.Now = func() time.Time { later = later.Add(time.Second); return later }
	next, r, e := c.Check(t.Context(), in, healthCheckerTest, prior, Rotation{}, b)
	if e != nil || !api.condition || r.Complete != one || next.Entries[zero].Assets != prior.Entries[zero].Assets {
		t.Fatal(e, r)
	}
	rot := Rotation{SourceID: in.Source, CatalogID: c.ID, Schema: c.Schema, Match: c.Match, Checked: later.Unix(), Entries: []Progress{{ID: p.ID, Definition: p.Hash(), Poll: later.Add(time.Hour).Unix()}}}
	if e = rot.Bind(c); e != nil {
		t.Fatal(e)
	}
	in.Mode = SelectCheck
	in.IDs = []string{p.ID, p.ID}
	b.Requests = zero
	_, r, e = c.Check(t.Context(), in, healthCheckerTest, prior, rot, b)
	if e != nil || r.Counts[Delayed] != one || r.Requests != zero {
		t.Fatal(r, e)
	}
}
func TestRepairConstraints(t *testing.T) {
	source, p, s := editorSamples(t)
	var state HealthEntry
	var f Finding
	state.evaluate(p, healthFact(p, s.Releases[one]), empty, testAt, true, &f)
	state.evaluate(p, healthFact(p, s.Releases[zero]), empty, testAt+one, true, &f)
	state.evaluate(p, healthFact(p, s.Releases[zero]), empty, testAt+one+int64(Interval/time.Second), false, &f)
	track := state.track(editorProfile)
	if track.eligible() {
		t.Fatal(track)
	}
	p.Profiles[zero].OS = Linux
	out := RepairReport{Track: track}
	out.propose(source, p, s, nil)
	if out.Candidate != nil {
		t.Fatal(out)
	}
	p.Profiles[zero].OS = Windows
	p.Profiles[zero].Rules[zero].Policy = assetmatch.All
	out.propose(source, p, s, nil)
	if out.Candidate != nil {
		t.Fatal(out)
	}
}
func TestHealthBounds(t *testing.T) {
	big := strings.Repeat(longText, MaxStateBytes+one)
	state := CheckState{Entries: []HealthEntry{{ID: sampleID, Checked: testAt, Cache: []Page{{Data: big}}}}}
	b, e := state.Bytes()
	if e != nil || len(b) > MaxStateBytes {
		t.Fatal(e)
	}
	restored, e := ReadHealth(bytes.NewReader(b))
	if e != nil || restored.Entries[zero].Checked != testAt || len(restored.Entries[zero].Cache) > zero {
		t.Fatal(e)
	}
	report := CheckReport{Items: []Finding{{ID: sampleID, Profiles: []Diagnostic{{Matches: []string{big}}}}}}
	if b, e = report.Bytes(); e != nil || len(b) > HealthReportBytes || !report.Truncated {
		t.Fatal(e)
	}
}

func TestRepairDriftAndMissing(t *testing.T) {
	const (
		previousName    = "editor-2.0-win-x64.msi"
		previousVersion = "2.0"
		currentLegacy   = "viewer-2.1-win-x64.msi"
		oldKeyword      = "win-x64"
	)
	for _, drift := range []bool{false, true} {
		source, p, s := editorSamples(t)
		p.Profiles[zero].Rules[zero].Include = []string{oldKeyword}
		for i := one; i < total; i++ {
			a := &s.Releases[i].Assets[zero]
			a.Name = strings.Replace(previousName, previousVersion, strings.TrimPrefix(s.Releases[i].Tag, semverPrefix), one)
		}
		if drift {
			s.Releases[zero].Assets[one].Name = currentLegacy
		}
		var v HealthEntry
		var f Finding
		v.evaluate(p, healthFact(p, s.Releases[one]), empty, testAt, true, &f)
		for i := one; i <= one+one; i++ {
			f = Finding{}
			v.evaluate(p, healthFact(p, s.Releases[zero]), empty, testAt+int64(i)*int64(Interval/time.Second), true, &f)
		}
		track := v.track(editorProfile)
		if !track.eligible() || drift != (track.Problem == Drift) {
			t.Fatal(drift, track)
		}
		out := RepairReport{Track: track}
		out.propose(source, p, s, nil)
		if out.Candidate == nil {
			t.Fatal(out)
		}
	}
}
