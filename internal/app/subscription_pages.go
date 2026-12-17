package app

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type releasePages struct {
	Probe                int
	Size, Next, Attempts int
	Rows                 []github.Release
	Anchors              [][]int64
	Complete             bool
	Verify               int
	Drift                bool
	Repair               int
	RepairTurn           bool
}

const (
	releaseListPageSize          = github.ReleasesPageSize
	releaseFirstPage             = 1
	releaseNoProbe               = 0
	maintenancePagesPerDirection = 2
)

func smallerPage(page int) int {
	switch page {
	case network.SubscriptionAssetPageSize:
		return releaseListPageSize
	case releaseListPageSize:
		return halfReleasePageSize
	case halfReleasePageSize:
		return smallReleasePageSize
	}
	return singleReleasePageSize
}

func (p *releasePages) restartIfOversized(err error) bool {
	if !errors.Is(err, network.ErrSubscriptionPageSize) || p.Size <= minPageSize {
		return false
	}
	*p = releasePages{Size: smallerPage(p.Size), Next: releaseFirstPage}
	return true
}

func releaseIDs(rows []github.Release) []int64 {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

func (p *releasePages) merge(rows []github.Release) {
	byID := map[int64]int{}
	for i, r := range p.Rows {
		byID[r.ID] = i
	}
	for _, r := range rows {
		if i, ok := byID[r.ID]; ok {
			p.Rows[i] = r
		} else {
			byID[r.ID] = len(p.Rows)
			p.Rows = append(p.Rows, r)
		}
	}
}

// A changed anchor starts a fresh prefix without discarding the deep scan.
// Alternate directions even when only one request succeeds per pass. A page
// matching in both directions cannot validate a tail read before the drift.
func (p *releasePages) reconcile(page int, ids []int64, more, repairing bool) {
	i := page - pageStep
	if !repairing && p.Repair == releaseNoProbe && slices.Equal(p.Anchors[i], ids) && more == (page < p.Next-pageStep) {
		p.Verify--
		p.Complete = p.Verify == releaseNoProbe
		return
	}
	p.Drift = true
	if i == len(p.Anchors) {
		p.Anchors = append(p.Anchors, ids)
	} else {
		p.Anchors[i] = ids
	}
	if !more {
		p.Anchors = p.Anchors[:page]
	}
	p.Next = len(p.Anchors) + pageStep
	if !repairing {
		p.Verify--
		if p.Repair == releaseNoProbe {
			p.Repair = releaseFirstPage
		}
		p.RepairTurn = true
		if page != releaseFirstPage {
			return
		}
		// A change during the final head check invalidates the boundary
		// with page two. Do not compare page one against itself.
		p.Repair = page + pageStep
		p.Complete = !more
		return
	}
	p.RepairTurn = false
	if !more {
		p.Repair = releaseNoProbe
		p.Verify = releaseFirstPage
		return
	}
	p.Repair++
}

// Keep all discoveries during repair, but only return IDs still present in
// the reconciled pages, in GitHub order (including for StartCurrent).
func (p *releasePages) orderByAnchors() {
	byID := make(map[int64]github.Release, len(p.Rows))
	for _, r := range p.Rows {
		byID[r.ID] = r
	}
	p.Rows = p.Rows[:emptyCount]
	for _, ids := range p.Anchors {
		for _, id := range ids {
			if r, ok := byID[id]; ok {
				p.Rows = append(p.Rows, r)
				delete(byID, id)
			}
		}
	}
}

// A page and its resume point are saved together. Verify in reverse so the
// head is checked last. No request budget is lost rechecking a completed page.
func (p *releasePages) advance(ctx context.Context, src *github.SubscriptionSource, checkpoint func([]github.Release) error) (bool, error) {
	return p.advanceBounded(ctx, src, maintenancePagesPerDirection, nil, checkpoint)
}

// Recent previews and mixed-channel latest checks can stop at a prefix.
// Check saved rows before continuing and never mark a prefix as full history.
func (p *releasePages) advanceBounded(ctx context.Context, src *github.SubscriptionSource, pageLimit int, enough func([]github.Release) bool, checkpoint func([]github.Release) error) (bool, error) {
	done := func() bool {
		return p.Probe == releaseNoProbe && (p.Complete || enough != nil && enough(p.Rows))
	}
	if done() {
		return false, nil
	}
	if p.Size == unsetPageSize {
		p.Size = releaseListPageSize
		if enough != nil {
			p.Size = src.ReleasePageSize()
		}
		p.Next = releaseFirstPage
	}
	for forward, verify := emptyCount, emptyCount; ; {
		if p.Probe > releaseNoProbe {
			if verify >= pageLimit {
				return true, nil
			}
			anchor, _, err := src.FreshReleasePage(ctx, p.Size, p.Probe)
			if err != nil {
				return true, err
			}
			verify++
			if slices.Equal(releaseIDs(anchor), p.Anchors[p.Probe-pageStep]) {
				// The previous anchor is stable. Discard the duplicate page
				// and retry it uncached, including after a process restart.
				p.Anchors = p.Anchors[:len(p.Anchors)-pageStep]
				p.Next--
				p.Probe, p.Verify = releaseNoProbe, releaseNoProbe
				p.Complete, p.Drift = false, true
				if err := checkpoint(nil); err != nil {
					return true, err
				}
				return true, github.ErrSubscriptionPage
			}
			p.Probe = releaseNoProbe
			p.Drift = true
			if err = checkpoint(nil); err != nil {
				return true, err
			}
			if done() {
				return false, nil
			}
		}
		repairing := p.Repair != releaseNoProbe && (p.RepairTurn || p.Repair > p.Verify)
		checking := !repairing && p.Verify != releaseNoProbe
		if checking && verify >= pageLimit || !checking && forward >= pageLimit {
			return true, nil
		}
		page := p.Next
		if checking {
			page = p.Verify
			verify++
		} else {
			if repairing {
				page = p.Repair
			}
			forward++
		}
		read := src.ReleasePage
		if checking || p.Drift {
			read = src.FreshReleasePage
		}
		rows, more, err := read(ctx, p.Size, page)
		if p.restartIfOversized(err) {
			if err = checkpoint(nil); err != nil || enough == nil {
				return true, err
			}
			continue
		}
		if err != nil {
			return true, err
		}
		ids := releaseIDs(rows)
		if checking || repairing {
			p.reconcile(page, ids, more, repairing)
		} else {
			if len(ids) > emptyCount {
				for i, prev := range p.Anchors {
					if slices.Equal(prev, ids) {
						p.Probe = i + indexStep
						break
					}
				}
			}
			p.Anchors = append(p.Anchors, ids)
			p.Next++
			if !more {
				if page == releaseFirstPage || enough != nil {
					p.Complete = true
				} else {
					p.Verify = page
				}
			}
		}
		p.merge(rows)
		if p.Complete && p.Drift && enough == nil {
			p.orderByAnchors()
		}
		p.Attempts++
		boundary := p.Attempts == releaseAttemptLimit
		if boundary {
			p.Attempts = emptyCount
		}
		if err := checkpoint(rows); err != nil {
			return true, err
		}
		if done() {
			return false, nil
		}
		if boundary {
			return true, nil
		}
	}
}

func (a *App) saveReleasePage(ctx context.Context, j store.ScanJob, rows []github.Release) error {
	records := make([]store.DiscoveredRelease, len(rows))
	for i, r := range rows {
		records[i] = store.DiscoveredRelease{ID: r.ID, Tag: r.Tag, PublishedAt: r.PublishedAt, Prerelease: r.Prerelease}
	}
	return a.Store.SaveScanPage(ctx, j, records)
}

// An anchor sets a time boundary even when its channel is not downloaded.
func anchorTime(rows []github.Release, id int64) time.Time {
	for _, r := range rows {
		if r.ID == id {
			return r.PublishedAt
		}
	}
	return time.Time{}
}

// A page of drafts can acquire a published release between maintenance
// passes. Check the skipped prefix in reverse, ending at the first page.
func (p *releasePages) mixedLatest(ctx context.Context, src *github.SubscriptionSource, eligible func(github.Release) bool, checkpoint func([]github.Release) error) (bool, error) {
	if r, ok := src.CheckedMixedLatest(ctx); ok {
		*p = releasePages{Rows: []github.Release{r}}
		return false, nil
	}
	resuming := p.Verify != releaseNoProbe
	if !resuming {
		skipped, size := len(p.Anchors), p.Size
		enough := func(rows []github.Release) bool { return slices.ContainsFunc(rows, eligible) }
		more, err := p.advanceBounded(ctx, src, maintenancePagesPerDirection, enough, checkpoint)
		if err != nil || more || skipped == emptyCount || size != p.Size {
			// Reducing the page size already restarted the search at page one.
			return more, err
		}
		p.Verify = skipped
	}
	readError := func(err error) error {
		if p.restartIfOversized(err) {
			return checkpoint(nil)
		}
		return err
	}
	for range maintenancePagesPerDirection {
		page := p.Verify
		rows, more, err := src.FreshReleasePage(ctx, p.Size, page)
		if err != nil {
			return true, readError(err)
		}
		if !more || slices.ContainsFunc(rows, eligible) {
			// A nearer match or a shorter list invalidates the old suffix.
			p.Rows, p.Next, p.Complete = rows, page+pageStep, !more
			resuming = false
		}
		p.Verify--
		if err := checkpoint(rows); err != nil {
			return true, err
		}
		if p.Verify == releaseNoProbe {
			break
		}
	}
	if p.Verify != releaseNoProbe {
		return true, nil
	}
	if resuming {
		// The winning page came from a previous pass. A saved summary
		// alone cannot authorize a download.
		rows, more, err := src.FreshReleasePage(ctx, p.Size, p.Next-pageStep)
		if err != nil {
			return true, readError(err)
		}
		if more && !slices.ContainsFunc(rows, eligible) {
			*p = releasePages{}
			return true, checkpoint(nil)
		}
		p.Rows, p.Complete = rows, !more
		return false, checkpoint(rows)
	}
	return false, nil
}

func (c *scanCursor) discover(ctx context.Context, src *github.SubscriptionSource, cfg Subscription, budget *int, checkpoint func([]github.Release) error) (bool, error) {
	latest := cfg.Mode == ModeLatest
	eligible := func(r github.Release) bool { return cfg.accepts(r, c.Preview) }
	if latest && c.Preview && c.Page.Verify == releaseNoProbe && (len(c.Selected) != emptyCount || c.Page.Complete || slices.ContainsFunc(c.Page.Rows, eligible)) {
		// The page checkpoint can precede selection. Reconfirm a saved
		// result, but keep a deep search that has not found a release yet.
		c.Selected = nil
		c.Page = releasePages{}
	}
	if !c.Preview && (latest || cfg.Start == StartCurrent && c.InitialID == unsetID) {
		*budget--
		r, err := src.Release(ctx, latestReleaseID)
		if err != nil {
			var status *network.StatusError
			if errors.As(err, &status) && status.Status == http.StatusNotFound {
				c.resetPages()
				return false, nil
			}
			return false, err
		}
		if latest {
			if len(c.Selected) == singleItem && baseline(c.Selected[firstIndex]) == baseline(r) {
				return false, nil
			}
			c.resetPages()
			r.Body = emptyString
			c.Page.Rows = []github.Release{r}
		} else {
			// Pin the official stable head before checkpointing archive pages.
			c.InitialID = r.ID
		}
	}
	if len(c.Selected) != emptyCount {
		return false, nil
	}
	if latest && c.Preview {
		if more, err := c.Page.mixedLatest(ctx, src, eligible, checkpoint); more || err != nil {
			return more, err
		}
	} else if !latest {
		more, err := c.Page.advance(ctx, src, checkpoint)
		if more || err != nil {
			return more, err
		}
	}
	for _, r := range c.Page.Rows {
		if eligible(r) {
			c.Selected = append(c.Selected, r)
			if latest {
				break
			}
		}
	}
	if cfg.Start == StartHistory {
		if at := anchorTime(c.Page.Rows, cfg.InitialReleaseID); !at.IsZero() {
			c.StartAt = at
		}
		if c.StartAt.IsZero() {
			c.resetPages()
			return false, github.ErrSubscriptionPage
		}
		cfg.StartAt = c.StartAt
	}
	if len(c.Selected) == emptyCount {
		return false, nil
	}
	if cfg.Start == StartCurrent && c.InitialID == unsetID {
		// Mixed-channel releases are still in GitHub order at this point.
		c.InitialID = c.Selected[firstIndex].ID
	}
	c.Page.Rows = nil
	if latest {
		// The caller needs the confirmed head to retire old directory
		// claims even when this release predates activation.
		return false, nil
	}
	cfg.InitialReleaseID = c.InitialID
	c.Selected = slices.DeleteFunc(c.Selected, func(r github.Release) bool { return !cfg.inRange(r) })
	slices.SortFunc(c.Selected, func(a, b github.Release) int {
		return cmp.Or(a.PublishedAt.Compare(b.PublishedAt), cmp.Compare(a.ID, b.ID))
	})
	return false, nil
}

func (c *scanCursor) frozenRelease(r github.Release) bool {
	return c.Frozen && !r.PublishedAt.After(c.FrozenThrough)
}

// Discovery sorts releases by publication time. An earlier over-limit batch
// keeps its approvals, while later releases share a separate allowance.
func (c *scanCursor) checkRecoveryLimit() {
	last := c.Selected[len(c.Selected)-lastIndexOffset].PublishedAt
	if c.Frozen && c.FrozenThrough.IsZero() {
		// Older cursors only recorded the flag. An unfinished first pass
		// still has its original selection and no completed check.
		c.FrozenThrough = c.LastCheck
		if c.FrozenThrough.IsZero() {
			c.FrozenThrough = last
		}
	}
	start := firstIndex
	for start < len(c.Selected) && c.frozenRelease(c.Selected[start]) {
		start++
	}
	if !exceedsRecovery(c.Plans[start:]) {
		return
	}
	c.Frozen = true
	c.FrozenThrough = last
}

func exceedsRecovery(plans []subscriptionPlan) bool {
	var n int
	var total int64
	for _, p := range plans {
		n += p.newFiles()
		if n > recoveryFileLimit || p.Bytes > math.MaxInt64-total {
			return true
		}
		total += p.Bytes
		if total > recoveryGiB<<gibShift {
			return true
		}
	}
	return false
}

const (
	halfReleasePageSize   = 10
	latestReleaseID       = 0
	pageStep              = 1
	recoveryFileLimit     = 30
	recoveryGiB           = 10
	releaseAttemptLimit   = 100
	singleReleasePageSize = 1
	smallReleasePageSize  = 5
	unsetPageSize         = 0
)
