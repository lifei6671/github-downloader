package catalog

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestQualityIsolation(t *testing.T) {
	tree, in := discoveryExample(t)
	report, replay, err := tree.Discover(t.Context(), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := marshal(t, report)
	original := marshal(t, replay)
	s := replay.Samples[zero]
	q := QualityObservation{ID: s.Repository.ID, Observed: s.Observed}
	count := int64(zero)
	for _, release := range s.Releases {
		rel := QualityRelease{ID: release.ID}
		for _, a := range release.Assets {
			rel.Assets = append(rel.Assets, QualityAsset{a.ID, &count})
		}
		q.Releases = append(q.Releases, rel)
	}
	report.Quality = []QualityObservation{q}
	a, err := report.QualityInput(replay)
	if err != nil {
		t.Fatal(err)
	}
	count++
	b, err := report.QualityInput(replay)
	if err != nil || bytes.Equal(a, b) || !bytes.Equal(before, marshal(t, report)) || !bytes.Equal(original, marshal(t, replay)) {
		t.Fatal(err)
	}
	count = -one
	if _, err = report.QualityInput(replay); err == nil {
		t.Fatal(count)
	}
	count = zero
	q.Releases[zero].Assets[zero].ID = empty
	if _, err = report.QualityInput(replay); err == nil {
		t.Fatal(q)
	}
}

const (
	tagMixed   = "  Code-Editor "
	tagEditor  = "code-editor"
	tagForm    = "cli"
	tagInvalid = "bad tag"
)

func TestDiscoveryTags(t *testing.T) {
	tree, in := discoveryExample(t)
	before := decision(t, tree, in, Eligible)
	in.Tags = []string{tagMixed, tagForm, tagEditor}
	row := decision(t, tree, in, Eligible)
	p, err := ParsePackage(row.Body)
	if err != nil || !slices.Equal(p.Tags, []string{tagForm, tagEditor}) || before.Hash == row.Hash || before.Evidence != row.Evidence {
		t.Fatal(p.Tags, err)
	}
	in.Mode = VerifyMode
	in.Candidate = &p
	in.Tags = []string{tagForm, tagEditor}
	var verified DiscoveryRow
	verified.evaluate(tree, in, in.Samples[zero])
	if verified.Status != Eligible || verified.Hash != row.Hash {
		t.Fatal(verified)
	}
	for _, tags := range [][]string{{tagInvalid}, {}, make([]string, MaxTags+one)} {
		in.Tags = tags
		in.Repositories = []string{discoveryPath}
		in.Samples = nil
		if in.validate() == nil {
			t.Fatal(tags)
		}
	}
}

const (
	upstreamLine  = "Editor for multiple platforms. "
	manualText    = "人工审核的编辑工具简介"
	upstreamLines = "  Editor  \n for multiple platforms. "
)

func TestDiscoveryOriginalText(t *testing.T) {
	tree, in := discoveryExample(t)
	for _, text := range []string{strings.Repeat(upstreamLine, MaxTags), manualText, empty, upstreamLines} {
		client := DiscoveryClient{Now: time.Now, prefetched: map[string]upstream{}}
		meta := upstream{ID: one, Full: discoveryPath, Private: new(bool), Description: text}
		client.prefetched[strings.ToLower(discoveryPath)] = meta
		sample, err := client.metadata(t.Context(), discoveryPath)
		want := strings.Join(strings.Fields(text), spaceDiscovery)
		if err != nil || sample.Description != want {
			t.Fatal(err, sample.Description)
		}
		in.Samples[zero].Description = sample.Description
		row := decision(t, tree, in, Eligible)
		p, err := ParsePackage(row.Body)
		if err != nil || p.Description != want {
			t.Fatal(err, p.Description)
		}
		tree.Packages = []Package{p}
		sampleRelease := in.Samples[zero].Releases[zero]
		observed := in.Samples[zero].Observed
		fact := Observation{ID: p.ID, Policy: p.Policy, Repository: p.Repository, Observed: observed, Complete: true, Status: Ready, Release: &Release{ID: sampleRelease.ID, Tag: sampleRelease.Tag, Published: observed}}
		for _, file := range sampleRelease.Assets {
			fact.Assets = append(fact.Assets, Asset{ID: file.ID, Name: file.Name, Size: file.Size})
		}
		rows, e := tree.Resolve(Facts{ID: tree.ID, Observations: []Observation{fact}}, Catalog{})
		if e != nil {
			t.Fatal(e)
		}
		built, _, e := tree.Build(rows, Catalog{}, observed)
		if e != nil || built.Packages[zero].Description != want {
			t.Fatal(e)
		}
		tree.Packages = nil
		in.Candidate = &p
		var verified DiscoveryRow
		verified.evaluate(tree, in, in.Samples[zero])
		if verified.Status != Eligible || verified.Hash != row.Hash {
			t.Fatal(verified)
		}
		in.Candidate = nil
		in.Description = manualText
		manual, err := ParsePackage(decision(t, tree, in, Eligible).Body)
		if err != nil || manual.Description != manualText {
			t.Fatal(err, manual)
		}
		in.Description = empty
	}
}

func TestAmbiguousSample(t *testing.T) {
	tree, in := discoveryExample(t)
	latest := &in.Samples[zero].Releases[zero]
	dupe := latest.Assets[zero]
	dupe.ID = digits(discoveryExtraID)
	latest.Assets = append(latest.Assets, dupe)
	r, _, err := tree.Discover(t.Context(), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, review := range r.Rows[zero].Reviews {
		if review.TargetID == dupe.ID || review.TargetID == latest.Assets[zero].ID {
			t.Fatal(review)
		}
	}
	latest.Complete = false
	decision(t, tree, in, Deferred)
}
