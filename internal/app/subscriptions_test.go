package app

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	ruleFixtureMultiSelectionRevision = 3
	ruleFixtureAlternativeBuild       = "portable"
	ruleFixtureAlternativeOS          = "linux"
	ruleFixtureAlternativeArch        = "amd64"
)

func TestSubscriptionRuleOptions(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	cfg := f.s
	cfg.MaxBytes = sampleBytes512 << mibShift
	rules := append([]assetmatch.Rule(nil), cfg.Rules()...)
	rules[firstIndex].AnyKeyword = true
	for i := firstIndex; i <= ruleFixtureMultiSelectionRevision; i++ {
		if i == ruleFixtureMultiSelectionRevision {
			rules[firstIndex].OtherOS = []string{ruleFixtureAlternativeOS}
			rules[firstIndex].OtherArch = []string{ruleFixtureAlternativeArch}
			rules[firstIndex].OtherBuild = []string{ruleFixtureAlternativeBuild}
		}
		if i == wantCount2 {
			rules[firstIndex].Conditions = assetmatch.Conditions{OS: sampleAndroid, Arch: sampleArm64, Build: sampleRelease}
		}
		if i == wantCount1 {
			rules[firstIndex].OtherExtensions = []string{testZip}
		}
		if _, err := f.a.SaveSubscription(f.ctx, cfg, rules, nil); err != nil {
			t.Fatal(err)
		}
		var err error
		cfg, err = f.a.Subscription(f.ctx, cfg.EntryID, cfg.RepositoryID)
		if err != nil || len(cfg.Versions) != i+sampleCount2 || cfg.MaxBytes != sampleBytes512<<mibShift || !reflect.DeepEqual(cfg.Rules(), rules) {
			t.Fatal(cfg, err)
		}
	}
	if cfg.Versions[firstIndex].Rules[firstIndex].AnyKeyword || len(cfg.Versions[secondIndex].Rules[firstIndex].OtherExtensions) > emptyCount {
		t.Fatal(msgPreviousVersionWasChanged)
	}
}

func TestRuleTimeline(t *testing.T) {
	path := filepath.Join(t.TempDir(), sampleTestDb)
	ctx := t.Context()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Store: db}
	id, err := db.AddRepository(ctx, testORepo, sampleID42, sampleCount0, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.Subscription(ctx, id, sampleID42)
	if err != nil || s.Enabled {
		t.Fatal(s, err)
	}
	s.Enabled = true
	start := time.Now().UTC()
	rules := []assetmatch.Rule{{ID: testR, Enabled: true, Extension: guardFormat, Policy: assetmatch.All}}
	s, err = a.saveSubscription(ctx, s, rules, nil, start)
	if err != nil {
		t.Fatal(err)
	}
	stale := s
	rules[firstIndex].Extension = sampleDmg
	s, err = a.saveSubscription(ctx, s, rules, []int64{sampleCount3}, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.SaveSubscription(ctx, stale, rules, nil); !errors.Is(err, store.ErrStaleSubscription) {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a.Store = db
	s, err = a.Subscription(ctx, id, sampleID42)
	if err != nil || len(s.Versions) != wantCount2 || !s.Enabled {
		t.Fatal(s, err)
	}
	for _, tc := range []struct {
		id    int64
		after time.Duration
		ext   string
	}{{sampleCount1, time.Minute, guardFormat}, {sampleCount2, time.Hour, sampleDmg}, {sampleCount3, time.Minute, sampleDmg}} {
		r := github.Release{ID: tc.id, PublishedAt: start.Add(tc.after), Assets: []github.Asset{{ID: sampleID1, Name: fileTestApk, Size: sampleBytes2}, {ID: sampleID2, Name: fileTestDmg, Size: sampleBytes3}}}
		v, err := s.RulesAt(r)
		if err != nil || v.Rules[firstIndex].Extension != tc.ext {
			t.Fatal(v, err)
		}
		p, err := assetmatch.MatchSubscription(r, v.Rules, true)
		if err != nil || p.Count != wantCount1 {
			t.Fatal(p, err)
		}
		preview, err := assetmatch.MatchSubscription(r, []assetmatch.Rule{{ID: testR, Enabled: true, Policy: assetmatch.All, Extension: tc.ext}}, true)
		if err != nil || !reflect.DeepEqual(p, preview) {
			t.Fatal(preview, p, err)
		}
	}
	if err = db.RemoveEntry(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err = db.AddRepository(ctx, testORepo, sampleID42, sampleCount0, nil); err != nil {
		t.Fatal(err)
	}
	if s, err = a.Subscription(ctx, id, sampleID42); err != nil || s.Enabled {
		t.Fatal(s, err)
	}
}

const (
	fileTestApk                  = "test.apk"
	fileTestDmg                  = "test.dmg"
	msgPreviousVersionWasChanged = "previous version was changed"
	sampleAndroid                = "android"
	sampleRelease                = "release"
	sampleTestDb                 = "test.db"
)
