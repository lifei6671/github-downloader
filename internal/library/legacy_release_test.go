package library

import (
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	legacyCardIndex      = 0
	legacyFailedAttempts = 1
	legacyCardCount      = 1
	legacyExpectedChecks = 2
	legacyAllCards       = 0
)

func TestLegacyMixedRefresh(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	policy := schedule
	policy.IncludePrereleases = true
	check := func(manual bool) {
		t.Helper()
		if err := l.Check(ctx, policy, manual, legacyAllCards, nil); err != nil {
			t.Fatal(err)
		}
	}
	card := func() Card {
		t.Helper()
		cards, err := l.Cards(ctx, policy)
		if err != nil || len(cards) != legacyCardCount {
			t.Fatal(cards, err)
		}
		return cards[legacyCardIndex]
	}
	check(false)
	// Simulate the old version having checked only moments before upgrading.
	f.preview = github.Release{Tag: testV300Beta1, Prerelease: true, FetchedAt: time.Now(), LegacyOrder: true}
	if c := card(); c.Latest.Tag != testV300Beta1 || c.State != keyUnknownVersion {
		t.Fatal(c)
	}
	f.tag = testV200
	check(false)
	check(false)
	if c := card(); f.full != legacyExpectedChecks || c.Latest.LegacyOrder || c.Latest.Tag != testV200 || c.State != keyUpdateAvailable {
		t.Fatal(c, f.full)
	}
}

func TestLegacyMixedFailureRetainsVersionAndCooldown(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	policy := schedule
	policy.IncludePrereleases = true
	f.preview = github.Release{Tag: testV300Beta1, Prerelease: true, FetchedAt: time.Now(), LegacyOrder: true}
	f.err = network.ErrBudget
	for range legacyExpectedChecks {
		if err := l.Check(ctx, policy, false, legacyAllCards, nil); err != nil {
			t.Fatal(err)
		}
	}
	cards, err := l.Cards(ctx, policy)
	if err != nil || len(cards) != legacyCardCount || cards[legacyCardIndex].Latest.Tag != testV300Beta1 || f.full != legacyFailedAttempts {
		t.Fatal(cards, err, f.full)
	}
}
