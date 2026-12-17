package app

import (
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
)

func TestSubscriptionScope(t *testing.T) {
	now := time.Now().UTC()
	cfg := Subscription{Start: StartFuture, Activated: now, Channel: ChannelGlobal}
	old := github.Release{ID: sampleID100, Tag: sampleV2, PublishedAt: now.Add(-time.Hour)}
	next := github.Release{ID: sampleID1, Tag: sampleV3, PublishedAt: now.Add(time.Minute)}
	if cfg.inRange(old) || !cfg.inRange(next) || cfg.accepts(github.Release{}, true) {
		t.Fatal(msgActivation)
	}
	cfg.Start = StartCurrent
	cfg.InitialReleaseID = old.ID
	if !cfg.inRange(old) {
		t.Fatal(msgExplicitCurrent)
	}
	next.Prerelease = true
	if cfg.accepts(next, false) || !cfg.accepts(next, true) {
		t.Fatal(msgChannel)
	}
	next.Prerelease = false
	if !cfg.accepts(next, false) || baseline(next).needsReview(next) {
		t.Fatal(msgPromotion)
	}
	if !baseline(next).needsReview(old) {
		t.Fatal(msgRollback)
	}
	next.Tag = old.Tag
	if !baseline(old).needsReview(next) {
		t.Fatal(msgSameTag)
	}
	cfg.Start = StartHistory
	cfg.StartAt = now
	if !cfg.inRange(github.Release{ID: sampleID1, PublishedAt: now}) || cfg.inRange(github.Release{ID: sampleID101, PublishedAt: now.Add(-time.Nanosecond)}) {
		t.Fatal(msgEqualPublicationTimestampMustBeInclusive)
	}
	if !cfg.inRange(next) {
		t.Fatal(StartHistory)
	}
}

func TestSubscriptionRematchScope(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	older := github.Release{ID: sampleID2, PublishedAt: f.now.Add(-time.Hour)}
	head := github.Release{ID: sampleID3, PublishedAt: f.now.Add(time.Hour)}
	if f.s.CanRematch(older, older, false, nil) || !f.s.CanRematch(head, head, false, nil) {
		t.Fatal(f.s)
	}
	f.s.Start = StartCurrent
	if f.s.CanRematch(older, head, false, nil) || !f.s.CanRematch(older, older, false, nil) {
		t.Fatal(f.s)
	}
	f.s.Mode = ModeAll
	f.s.Start, f.s.InitialReleaseID = StartHistory, older.ID
	var err error
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	result := f.check(t, true, f.now.Add(testHours4*time.Hour))
	status, err := f.a.SubscriptionStatus(f.ctx, f.s.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	for _, progress := range []*SubscriptionResult{&result, &status} {
		prior := github.Release{ID: sampleID1, PublishedAt: f.now}
		latest := github.Release{ID: sampleID4, PublishedAt: f.now.Add(testHours3 * time.Hour)}
		later := github.Release{ID: sampleID3, PublishedAt: f.now.Add(testHours2 * time.Hour)}
		if f.s.CanRematch(prior, latest, false, progress) || !f.s.CanRematch(later, latest, false, progress) {
			t.Fatal(progress)
		}
		later.Prerelease = true
		if f.s.CanRematch(later, latest, false, progress) {
			t.Fatal(later)
		}
	}
}

func TestSubscriptionSwitches(t *testing.T) {
	for bits := range sampleCount32 {
		p := Defaults()
		p.Library.Auto = bits&sampleCount1 != wantCount0
		p.PauseSubscriptions = bits&sampleCount2 != wantCount0
		cfg := Subscription{Enabled: bits&sampleCount4 != wantCount0}
		manual, tracking := bits&sampleCount8 != wantCount0, bits&sampleCount16 != wantCount0
		if cfg.checkEnabled(p, manual, tracking) != (bits&sampleCount22 == wantCount20 && bits&sampleCount9 != wantCount0) {
			t.Fatal(bits)
		}
	}
	now := time.Now()
	var c assetRecheck
	c.schedule(now, true)
	c.schedule(now.Add(time.Minute), true)
	if c.Due != now.Add(testMinutes30*time.Minute) {
		t.Fatal(c)
	}
	c.consume(now.Add(time.Hour))
	c.schedule(now.Add(testHours2*time.Hour), true)
	if !c.Used || !c.Due.IsZero() {
		t.Fatal(c)
	}
}

const (
	msgActivation                               = "activation"
	msgChannel                                  = "channel"
	msgEqualPublicationTimestampMustBeInclusive = "equal publication timestamp must be inclusive"
	msgExplicitCurrent                          = "explicit current"
	msgPromotion                                = "promotion"
	msgRollback                                 = "rollback"
	msgSameTag                                  = "same tag"
	sampleV2                                    = "v2"
	sampleV3                                    = "v3"
)
