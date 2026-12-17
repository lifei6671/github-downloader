package app

import (
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"golang.org/x/mod/semver"
)

type releaseBaseline struct {
	ID          int64
	Tag         string
	PublishedAt time.Time
}

func baseline(r github.Release) releaseBaseline { return releaseBaseline{r.ID, r.Tag, r.PublishedAt} }

func (s Subscription) effectiveDirectory(p Preferences) string {
	if s.Directory != emptyString {
		return s.Directory
	}
	return p.Directory
}

func (s Subscription) scanScope(p Preferences) string {
	return fingerprint([]any{s, s.includesPreview(p.Library.IncludePrereleases), s.effectiveDirectory(p)})
}

func (s Subscription) includesPreview(global bool) bool {
	return s.Channel == ChannelAll || s.Channel == ChannelGlobal && global
}

func (s Subscription) previewBoundary(globalSince time.Time) time.Time {
	if s.Channel == ChannelGlobal && !s.Activated.IsZero() && globalSince.After(s.Activated) && globalSince.After(s.PreviewFrom) {
		return globalSince
	}
	return s.PreviewFrom
}

func (s Subscription) accepts(r github.Release, global bool) bool {
	return !r.Draft && r.ID > unsetID && !r.PublishedAt.IsZero() && (!r.Prerelease || s.includesPreview(global))
}

func (s Subscription) inRange(r github.Release) bool {
	if r.ID == s.InitialReleaseID && s.Start != StartFuture {
		return true
	}
	if s.Start == StartHistory {
		return !s.StartAt.IsZero() && !r.PublishedAt.Before(s.StartAt)
	}
	if s.Mode == ModeAll && !s.ArchiveFrom.IsZero() {
		return !r.PublishedAt.Before(s.ArchiveFrom)
	}
	return !s.Activated.IsZero() && !r.PublishedAt.Before(s.Activated)
}

// CanRematch restricts rule overrides to releases covered by discovery.
// Only a card using the same channel can identify the current head.
func (s Subscription) CanRematch(r, latest github.Release, global bool, status *SubscriptionResult) bool {
	if !s.accepts(r, global) {
		return false
	}
	head := !latest.LegacyOrder && latest.ID == r.ID && s.includesPreview(global) == global
	if s.Mode == ModeLatest && !head {
		return false
	}
	switch s.Start {
	case StartCurrent:
		s.InitialReleaseID = unsetID
		if status != nil && status.startMode == StartCurrent {
			s.InitialReleaseID = status.initialID
		}
		if s.InitialReleaseID == unsetID && head {
			s.InitialReleaseID = r.ID
		}
	case StartHistory:
		if status != nil && status.startMode == StartHistory && status.initialID == s.InitialReleaseID {
			s.StartAt = status.startAt
		}
	}
	return s.inRange(r)
}

func (b releaseBaseline) needsReview(r github.Release) bool {
	if b.ID == unsetID || r.ID == b.ID {
		return false
	}
	if r.Tag == b.Tag || r.PublishedAt.Before(b.PublishedAt) {
		return true
	}
	old := versionPrefix + strings.TrimPrefix(b.Tag, versionPrefix)
	current := versionPrefix + strings.TrimPrefix(r.Tag, versionPrefix)
	return semver.IsValid(old) && semver.IsValid(current) && semver.Compare(current, old) < equalOrder
}

func (p Preferences) allowsSubscriptionCheck(manual bool) bool {
	return !p.PauseSubscriptions && (manual || p.Library.Auto)
}

func (s Subscription) checkEnabled(p Preferences, manual, tracking bool) bool {
	return s.Enabled && tracking && p.allowsSubscriptionCheck(manual)
}

type assetRecheck struct {
	Due  time.Time
	Used bool
}

func (c *assetRecheck) schedule(now time.Time, missing bool) {
	if !missing {
		c.Due = time.Time{}
		c.Used = true
		return
	}
	if !c.Used && c.Due.IsZero() {
		c.Due = now.Add(policyDelayMinutes * time.Minute)
	}
}

func (c *assetRecheck) consume(now time.Time) {
	if !c.Due.IsZero() && !now.Before(c.Due) {
		c.Due = time.Time{}
		c.Used = true
	}
}

const (
	equalOrder         = 0
	policyDelayMinutes = 30
	versionPrefix      = "v"
)
