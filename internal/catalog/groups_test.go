package catalog

import (
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"strings"
	"testing"
)

const (
	lower            = "2.0.0"
	upper            = "3.0.0"
	tagged           = "v2.0.0"
	releaseCandidate = "2.1.0-rc.1"
	buildTag         = "v2.0.0+build"
	otherTag         = "nightly"
	exact            = "exact"
	interval         = "interval"
	zip              = "zip"
	digestPrefix     = "sha256:"
	hashA            = "a"
	hashB            = "b"
	hashSize         = 64
)

func TestSelectGroup(t *testing.T) {
	rules := []assetmatch.Rule{{ID: zip, Enabled: true, Extension: zip, Policy: assetmatch.Unique}}
	p := Profile{Rules: rules, Groups: []Group{{interval, Selector{Min: lower, Max: upper}, rules}, {exact, Selector{Tag: tagged}, rules}}}
	if e := p.validateGroups(); e != nil {
		t.Fatal(e)
	}
	for tag, want := range map[string]string{testTag: interval, olderTag: interval, lower: interval, buildTag: interval, tagged: exact, upper: DefaultGroup, otherTag: DefaultGroup, releaseCandidate: DefaultGroup} {
		if id, _ := p.SelectGroup(tag, false); id != want {
			t.Fatal(tag, id)
		}
	}
	if id, _ := p.SelectGroup(testTag, true); id != DefaultGroup {
		t.Fatal(id)
	}
	for _, s := range []Selector{{Min: lower}, {Tag: tagged}, {Min: upper, Max: lower}, {Min: tagged}, {}} {
		bad := p
		bad.Groups = append(bad.Groups, Group{otherTag, s, rules})
		if bad.validateGroups() == nil {
			t.Fatal(s)
		}
	}
	p.Rules = []assetmatch.Rule{{ID: archive, Enabled: true, Extension: archive, Policy: assetmatch.All}}
	id, selected := p.SelectGroup(tagged, false)
	r := github.Release{Tag: tagged, Assets: []github.Asset{{ID: testID, Name: archive + dot + archive}}}
	row, _, err := MatchProfile(p.ID, id, selected, r, true)
	if err != nil || row.Status != NoMatch || row.Group != exact {
		t.Fatal(row, err)
	}
}

const dot = "."

func TestLock(t *testing.T) {
	a := github.Asset{ID: testID, Name: zip, Size: testID}
	lock := Asset{sampleID, zip, testID, strings.Repeat(hashA, hashSize)}
	p := Policy{Mode: Pinned, Tag: testTag, ID: sampleID, Locked: []Asset{lock}}
	r := github.Release{ID: testID, Tag: testTag, Assets: []github.Asset{a, {ID: one, Name: archive}}}
	if v, e := p.Restrict(r); e != nil || len(v.Assets) != one || v.Assets[zero] != a {
		t.Fatal(v, e)
	}
	for _, bad := range []github.Asset{{ID: one, Name: zip, Size: testID}, {ID: testID, Name: archive, Size: testID}, {ID: testID, Name: zip}, {ID: testID, Name: zip, Size: testID, Digest: digestPrefix + strings.Repeat(hashB, hashSize)}} {
		r.Assets = []github.Asset{bad}
		if _, e := p.Restrict(r); e == nil {
			t.Fatal(bad)
		}
	}
	r.Assets = nil
	if _, e := p.Restrict(r); e == nil {
		t.Fatal(ErrChanged)
	}
}
