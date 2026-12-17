package app

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

type RuleVersion struct {
	Revision int64
	From     time.Time
	Rules    []assetmatch.Rule
}

type Subscription struct {
	EntryID, RepositoryID, Revision int64 `json:"-"`
	Enabled                         bool  `json:"-"`
	Channel                         SubscriptionChannel
	Mode                            SubscriptionMode
	Start                           SubscriptionStart
	Layout                          SubscriptionLayout
	Directory                       string
	InitialReleaseID                int64
	Activated, StartAt              time.Time
	ArchiveFrom                     time.Time
	PreviewFrom                     time.Time `json:",omitzero"`
	Backfill                        bool
	Versions                        []RuleVersion
	Overrides                       map[int64]int64
	MaxFiles                        int
	MaxBytes                        int64
}

func (a *App) Subscription(ctx context.Context, entry, repo int64) (Subscription, error) {
	row, err := a.Store.Subscription(ctx, entry, repo)
	if err != nil {
		return Subscription{}, err
	}
	s := Subscription{EntryID: entry, RepositoryID: repo, Revision: row.Revision, Enabled: row.Enabled, Channel: ChannelGlobal, Mode: ModeLatest, Start: StartFuture, Layout: LayoutRepositoryRelease, MaxFiles: defaultSubscriptionFiles, MaxBytes: defaultSubscriptionGiB << gibShift}
	if row.Revision != initialRevision {
		err = json.Unmarshal(row.Config, &s)
	}
	return s, err
}

func (s Subscription) Rules() []assetmatch.Rule {
	if len(s.Versions) == emptyCount {
		return nil
	}
	return s.Versions[len(s.Versions)-lastIndexOffset].Rules
}

func (s Subscription) RulesAt(r github.Release) (RuleVersion, error) {
	if len(s.Versions) == emptyCount || r.PublishedAt.IsZero() {
		return RuleVersion{}, assetmatch.ErrInvalidRule
	}
	override := s.Overrides[r.ID]
	for i := len(s.Versions) - lastIndexOffset; i >= firstIndex; i-- {
		v := s.Versions[i]
		if override == v.Revision || override == initialRevision && (i == firstIndex || !r.PublishedAt.Before(v.From)) {
			return v, nil
		}
	}
	return RuleVersion{}, assetmatch.ErrInvalidRule
}

var ErrSubscriptionOptions = errors.New(errMsgSubscriptionOptions)

func (a *App) SaveSubscription(ctx context.Context, s Subscription, rules []assetmatch.Rule, rematch []int64) (Subscription, error) {
	return a.saveSubscription(ctx, s, rules, rematch, time.Now().UTC())
}

func (a *App) saveSubscription(ctx context.Context, s Subscription, rules []assetmatch.Rule, rematch []int64, now time.Time) (Subscription, error) {
	rules, err := assetmatch.NormalizeRules(rules)
	if err != nil {
		return s, err
	}
	if s.Enabled && !slices.ContainsFunc(rules, func(r assetmatch.Rule) bool { return r.Enabled }) {
		return s, assetmatch.ErrInvalidRule
	}
	if !slices.Contains([]SubscriptionChannel{ChannelGlobal, ChannelStable, ChannelAll}, s.Channel) ||
		!slices.Contains([]SubscriptionMode{ModeLatest, ModeAll}, s.Mode) ||
		!slices.Contains([]SubscriptionStart{StartFuture, StartCurrent, StartHistory}, s.Start) ||
		!slices.Contains([]SubscriptionLayout{LayoutFlat, LayoutRepository, LayoutRepositoryRelease}, s.Layout) ||
		s.Directory != emptyString && !filepath.IsAbs(s.Directory) ||
		s.MaxBytes <= emptyBytes ||
		s.MaxFiles <= emptyCount ||
		s.Start == StartHistory && s.Mode != ModeAll {
		return s, ErrSubscriptionOptions
	}
	old, err := a.Subscription(ctx, s.EntryID, s.RepositoryID)
	if err != nil {
		return s, err
	}
	if old.Revision != s.Revision {
		return s, store.ErrStaleSubscription
	}
	s.Versions = old.Versions
	s.Overrides = old.Overrides
	s.Activated = old.Activated
	prefs := a.subscriptionPreferences()
	global := prefs.Library.IncludePrereleases
	s.PreviewFrom = old.previewBoundary(prefs.PreviewEnabledAt)
	if !s.includesPreview(global) {
		s.PreviewFrom = time.Time{}
	} else if !old.includesPreview(global) && !old.Activated.IsZero() && now.After(old.Activated) {
		s.PreviewFrom = now
	}
	if s.Start == StartHistory && s.InitialReleaseID <= unsetID {
		return s, ErrSubscriptionOptions
	}
	if s.Start != StartHistory {
		s.InitialReleaseID = unsetID
	}
	s.ArchiveFrom = old.ArchiveFrom
	if old.Mode == ModeLatest && s.Mode == ModeAll && !old.Activated.IsZero() {
		s.ArchiveFrom = time.Time{}
		if !s.Backfill && s.Start != StartHistory {
			s.ArchiveFrom = now
		}
	}
	if s.Enabled && s.Activated.IsZero() {
		s.Activated = now
	}
	if !slices.EqualFunc(old.Rules(), rules, func(a, b assetmatch.Rule) bool {
		return a.ID == b.ID && a.Name == b.Name && a.Enabled == b.Enabled &&
			a.SameCriteria(b) && reflect.DeepEqual(a.Expected, b.Expected)
	}) {
		if old.Activated.IsZero() && len(rematch) == emptyCount {
			s.Versions = nil
			s.Overrides = nil
		}
		s.Versions = append(s.Versions, RuleVersion{Revision: s.Revision + revisionStep, From: now, Rules: rules})
	}
	for _, id := range rematch {
		if id <= unsetID {
			return s, ErrSubscriptionOptions
		}
		if s.Overrides == nil {
			s.Overrides = map[int64]int64{}
		}
		s.Overrides[id] = s.Versions[len(s.Versions)-lastIndexOffset].Revision
	}
	data, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	err = a.Store.SaveSubscription(ctx, store.Subscription{EntryID: s.EntryID, RepositoryID: s.RepositoryID, Revision: s.Revision, Enabled: s.Enabled, Config: data})
	if err == nil {
		s.Revision++
		if s.Enabled {
			a.Wake()
		}
	}
	return s, err
}

type SubscriptionChannel string

const (
	ChannelAll    SubscriptionChannel = "all"
	ChannelGlobal SubscriptionChannel = "global"
	ChannelStable SubscriptionChannel = "stable"
)

type SubscriptionMode string

const (
	ModeAll    SubscriptionMode = "all"
	ModeLatest SubscriptionMode = "latest"
)

type SubscriptionStart string

const (
	StartCurrent SubscriptionStart = "current"
	StartFuture  SubscriptionStart = "future"
	StartHistory SubscriptionStart = "history"
)

type SubscriptionLayout string

const (
	LayoutFlat              SubscriptionLayout = "flat"
	LayoutRepository        SubscriptionLayout = "repository"
	LayoutRepositoryRelease SubscriptionLayout = "repository_release"
)

const (
	defaultSubscriptionFiles  = 10
	defaultSubscriptionGiB    = 5
	emptyBytes                = 0
	errMsgSubscriptionOptions = "invalid subscription options"
	revisionStep              = 1
)
