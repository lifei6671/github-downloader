package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type CheckMode string
type HealthStatus string
type Problem string

const (
	DueCheck          CheckMode    = "due"
	SelectCheck       CheckMode    = "select"
	ReplayCheck       CheckMode    = "replay"
	ProposeCheck      CheckMode    = "propose"
	VerifyCheck       CheckMode    = "verify"
	Healthy           HealthStatus = "healthy"
	Abnormal          HealthStatus = "abnormal"
	Unknown           HealthStatus = "unknown"
	Delayed           HealthStatus = "deferred"
	NotDue            HealthStatus = "not_due"
	Outside           HealthStatus = "outside"
	Drift             Problem      = "target_drift"
	EmptyRelease      Problem      = "no_assets"
	LockChange        Problem      = "locked_asset_changed"
	IdentityProblem   Problem      = "identity_changed"
	IncompleteCheck   Problem      = "incomplete"
	NetworkProblem    Problem      = "network"
	ForbiddenCheck    Problem      = "forbidden"
	MissingCheck      Problem      = "not_found"
	ServerProblem     Problem      = "server"
	LimitedCheck      Problem      = "limited"
	MovedCheck        Problem      = "moved"
	HealthVersion                  = 1
	HealthReportBytes              = 1 << 20
	checkPath                      = "packages/"
	checkExt                       = ".json"
)

type CheckInput struct {
	Version     int       `json:"version"`
	Mode        CheckMode `json:"mode"`
	Source      string    `json:"source_repo_id"`
	Owner       string    `json:"owner_id"`
	CatalogID   string    `json:"catalog_id"`
	Commit      string    `json:"catalog_commit"`
	Revision    int32     `json:"revision"`
	Snapshot    string    `json:"snapshot_hash"`
	IDs         []string  `json:"package_ids,omitempty"`
	Budget      int       `json:"budget,omitempty"`
	Cooldown    int64     `json:"cooldown,omitempty"`
	Facts       *Facts    `json:"facts,omitempty"`
	Profile     string    `json:"profile_id,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Candidate   *Package  `json:"candidate,omitempty"`
}

func ReadCheck(r io.Reader) (CheckInput, error) {
	var v CheckInput
	b, e := limited(r, MaxBytes)
	if e == nil {
		e = decode(b, &v)
	}
	return v, e
}

func (in CheckInput) Validate(c Catalog, digest string, repair bool) error {
	if in.Version != HealthVersion || number(in.Source) == zero || number(in.Owner) == zero || !github.ValidCommit(in.Commit) || in.CatalogID != c.ID || in.Revision != c.Revision || in.Snapshot != digest || in.Budget < zero || in.Budget > MaxRequests || in.Cooldown < zero || len(in.IDs) > MaxBatch {
		return ErrInvalid
	}
	if repair {
		if (in.Mode != ProposeCheck && in.Mode != VerifyCheck) || (in.Mode == VerifyCheck) != (in.Candidate != nil) || in.Profile == empty || len(in.Fingerprint) != maxDigest || len(in.IDs) != one || in.Facts != nil {
			return ErrInvalid
		}
	} else if in.Profile != empty || in.Fingerprint != empty || in.Candidate != nil || (in.Mode == ReplayCheck) != (in.Facts != nil) || !(in.Mode == ReplayCheck || in.Mode == DueCheck && len(in.IDs) == zero || in.Mode == SelectCheck && len(in.IDs) > zero) {
		return ErrInvalid
	}
	defs, _ := c.index()
	for _, id := range in.IDs {
		if defs[id] == empty {
			return ErrInvalid
		}
	}
	if in.Facts != nil {
		var selected []Package
		for _, p := range c.Packages {
			if len(in.IDs) == zero || slices.Contains(in.IDs, p.ID) {
				selected = append(selected, p)
			}
		}
		if _, err := (Tree{Source: c.Source, Packages: selected}).Resolve(*in.Facts, c); err != nil {
			return err
		}
	}
	return nil
}

type CheckState struct {
	Version  int           `json:"state_version"`
	Checker  string        `json:"checker_version"`
	Replay   bool          `json:"replay"`
	Source   string        `json:"source_repo_id"`
	Owner    string        `json:"owner_id"`
	ID       string        `json:"catalog_id"`
	Schema   int           `json:"schema_version"`
	Match    int           `json:"match_version"`
	Revision int32         `json:"revision"`
	Snapshot string        `json:"snapshot_hash"`
	Commit   string        `json:"catalog_commit"`
	Started  int64         `json:"run_started_at"`
	Finished int64         `json:"run_completed_at"`
	Cooldown int64         `json:"global_cooldown_until"`
	Entries  []HealthEntry `json:"entries"`
}
type HealthEntry struct {
	ID         string       `json:"package_id"`
	Definition string       `json:"package_hash"`
	Due        int64        `json:"next_due_at"`
	Retry      int64        `json:"retry_at"`
	Poll       int64        `json:"poll_at"`
	Failures   int          `json:"failure_count"`
	Checked    int64        `json:"last_checked_at"`
	Success    int64        `json:"last_success_at"`
	Result     HealthStatus `json:"result,omitempty"`
	Assets     string       `json:"assets_fingerprint,omitempty"`
	Release    *Release     `json:"release,omitempty"`
	Tracks     []Track      `json:"profiles,omitempty"`
	Cache      []Page       `json:"endpoint_cache,omitempty"`
}
type Track struct {
	ID          string  `json:"profile_id"`
	Target      string  `json:"last_target,omitempty"`
	Tag         string  `json:"last_tag,omitempty"`
	TargetAt    int64   `json:"target_at,omitempty"`
	Fingerprint string  `json:"fingerprint,omitempty"`
	Problem     Problem `json:"problem,omitempty"`
	First       int64   `json:"first_seen_at,omitempty"`
	Last        int64   `json:"last_seen_at,omitempty"`
	Recovered   int64   `json:"recovered_at,omitempty"`
	Confirmed   bool    `json:"confirmed,omitempty"`
}
type Finding struct {
	Canonical string       `json:"canonical,omitempty"`
	ID        string       `json:"package_id"`
	Path      string       `json:"path"`
	Link      string       `json:"link"`
	Status    HealthStatus `json:"status"`
	Problem   Problem      `json:"problem,omitempty"`
	Reused    bool         `json:"reused,omitempty"`
	Checked   int64        `json:"last_checked_at"`
	Success   int64        `json:"last_success_at"`
	Due       int64        `json:"next_due_at"`
	Release   *Release     `json:"release,omitempty"`
	Profiles  []Diagnostic `json:"profiles,omitempty"`
}
type Diagnostic struct {
	Track
	Group   string   `json:"group_id,omitempty"`
	Rule    string   `json:"rule_hash"`
	Matches []string `json:"matches,omitempty"`
}
type CheckReport struct {
	Source    string               `json:"source_repo_id"`
	Revision  int32                `json:"revision"`
	Snapshot  string               `json:"snapshot_hash"`
	Commit    string               `json:"catalog_commit"`
	Checker   string               `json:"checker_version"`
	Started   int64                `json:"run_started_at"`
	Finished  int64                `json:"run_completed_at"`
	Requests  int                  `json:"requests"`
	Cooldown  int64                `json:"cooldown"`
	Checked   int                  `json:"checked"`
	Complete  int                  `json:"complete"`
	Total     int                  `json:"total"`
	Counts    map[HealthStatus]int `json:"counts"`
	Truncated bool                 `json:"truncated,omitempty"`
	Items     []Finding            `json:"items"`
}

func ReadHealth(r io.Reader) (CheckState, error) {
	var v CheckState
	b, e := limited(r, MaxStateBytes)
	if e == nil {
		e = decode(b, &v)
	}
	return v, e
}
func (s CheckState) usable(in CheckInput, checker string, now time.Time) bool {
	return s.Version == HealthVersion && s.Checker == checker && s.Replay == (in.Mode == ReplayCheck) && s.Source == in.Source && s.Owner == in.Owner && s.ID == in.CatalogID && s.Schema == SchemaVersion && s.Match == MatchVersion && s.Started <= s.Finished && s.Finished <= now.Unix() && s.Started >= now.Add(-maxStateAge).Unix() && s.Revision <= in.Revision && (s.Revision != in.Revision || s.Snapshot == in.Snapshot) && len(s.Entries) <= MaxPackages
}
func (s CheckState) Bytes() ([]byte, error) {
	b, e := json.Marshal(s)
	if len(b) > MaxStateBytes {
		for i := range s.Entries {
			s.Entries[i].Cache = nil
		}
		b, e = json.Marshal(s)
	}
	if len(b) > MaxStateBytes {
		return nil, ErrLimit
	}
	return b, e
}
func (r *CheckReport) Bytes() ([]byte, error) {
	b, e := json.Marshal(r)
	if len(b) > HealthReportBytes {
		r.Truncated = true
		for i := range r.Items {
			r.Items[i].Profiles = nil
		}
		b, e = json.Marshal(r)
	}
	if len(b) > HealthReportBytes {
		return nil, ErrLimit
	}
	return b, e
}

func assetFingerprint(r github.Release) string {
	a := make([]DiscoveryAsset, zero, len(r.Assets))
	for _, v := range r.Assets {
		a = append(a, DiscoveryAsset{digits(v.ID), v.Name, v.Size, v.State, v.UpdatedAt, v.SHA256()})
	}
	slices.SortFunc(a, byAssetID)
	return hash(a)
}

func fault(err error, pinned bool) Problem {
	var status *network.StatusError
	switch {
	case errors.Is(err, network.ErrAccountEndpoint):
		return MovedCheck
	case errors.Is(err, ErrLimit):
		return LimitedCheck
	case errors.Is(err, github.ErrSubscriptionIdentity):
		return IdentityProblem
	case errors.Is(err, ErrChanged) && pinned:
		return LockChange
	case errors.Is(err, ErrChanged):
		return IdentityProblem
	case errors.Is(err, github.ErrSubscriptionPage), errors.Is(err, ErrIncomplete):
		return IncompleteCheck
	case errors.As(err, &status):
		switch status.Status {
		case http.StatusForbidden:
			return ForbiddenCheck
		case http.StatusNotFound:
			return MissingCheck
		case http.StatusTooManyRequests:
			return LimitedCheck
		case http.StatusMovedPermanently:
			return MovedCheck
		}
		if status.Status >= http.StatusInternalServerError {
			return ServerProblem
		}
	}
	return NetworkProblem
}
func observePackage(ctx context.Context, p Package, poll *Poller) (Observation, Problem) {
	o := Observation{ID: p.ID, Repository: p.Repository, Policy: p.Policy, Assets: []Asset{}}
	src, _, e := (&github.Client{HTTP: poll}).CatalogSource(ctx, p.Repository.Owner, p.Repository.Name, number(p.Repository.ID))
	if e == nil {
		e = o.collect(ctx, src)
	}
	if e != nil {
		return o, fault(e, p.Policy.Mode == Pinned)
	}
	o.Observed = poll.Now().UTC().Format(time.RFC3339)
	return o, empty
}

type checkWork struct {
	p     Package
	state HealthEntry
}

func (c Catalog) Check(ctx context.Context, in CheckInput, checker string, prev CheckState, rotation Rotation, poll *Poller) (CheckState, CheckReport, error) {
	now := poll.Now()
	state := CheckState{Version: HealthVersion, Checker: checker, Replay: in.Mode == ReplayCheck, Source: in.Source, Owner: in.Owner, ID: c.ID, Schema: c.Schema, Match: c.Match, Revision: c.Revision, Snapshot: in.Snapshot, Commit: in.Commit, Started: now.Unix(), Entries: []HealthEntry{}}
	report := CheckReport{Source: in.Source, Revision: c.Revision, Snapshot: in.Snapshot, Commit: in.Commit, Checker: checker, Started: state.Started, Counts: map[HealthStatus]int{Healthy: zero, Abnormal: zero, Unknown: zero, Delayed: zero, NotDue: zero, Outside: zero}, Total: len(c.Packages), Items: []Finding{}}
	entries := map[string]HealthEntry{}
	published, cool := rotation.restore(in.Source, c, now)
	poll.Cooldown = max(poll.Cooldown, cool, in.Cooldown)
	if prev.usable(in, checker, now) {
		poll.Cooldown = max(poll.Cooldown, prev.Cooldown)
		for _, v := range prev.Entries {
			if v.Checked <= prev.Finished && v.Due <= now.Add(maxStateAge).Unix() && v.Failures >= zero && v.Failures <= maxFailures {
				entries[v.ID] = v
			}
		}
	}
	queue := make([]checkWork, zero, len(c.Packages))
	for _, p := range c.Packages {
		v := entries[p.ID]
		if v.Definition != p.Hash() {
			v = HealthEntry{ID: p.ID, Definition: p.Hash()}
		}
		queue = append(queue, checkWork{p, v})
	}
	slices.SortFunc(queue, func(a, b checkWork) int {
		return cmp.Or(cmp.Compare(a.state.Due, b.state.Due), cmp.Compare(a.p.ID, b.p.ID))
	})
	replay := map[string]Observation{}
	if in.Facts != nil {
		for _, o := range in.Facts.Observations {
			replay[o.ID] = o
		}
	}
	for _, w := range queue {
		if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return state, report, ctx.Err()
		}
		v, p := w.state, w.p
		path := p.Repository.Owner + slash + p.Repository.Name
		f := Finding{ID: p.ID, Link: repoLink + path, Path: checkPath + p.Repository.path() + checkExt}
		switch {
		case len(in.IDs) > zero && !slices.Contains(in.IDs, p.ID):
			f.Status = Outside
		case in.Mode == DueCheck && v.Due > state.Started:
			f.Status = NotDue
		case report.Checked >= MaxBatch || ctx.Err() != nil || v.Poll > state.Started || v.Retry > state.Started:
			f.Status = Delayed
		default:
			progress := published[p.ID]
			o := replay[p.ID]
			var problem Problem
			at := poll.Now().Unix()
			if in.Mode == DueCheck && progress.Fact != nil && progress.Definition == v.Definition && progress.Failures == zero && progress.Due > at {
				fact := *progress.Fact
				t, err := time.Parse(time.RFC3339, fact.Observed)
				if err == nil && t.Unix() >= v.Due && t.Unix() > v.Checked && t.Unix() <= at && t.Add(Interval).Unix() > at && fact.Complete && fact.ID == p.ID && fact.Repository == p.Repository && hash(fact.Policy) == hash(p.Policy) {
					f.Reused = true
					o, at = fact, t.Unix()
					v.Cache = progress.Cache
					v.Poll = progress.Poll
				}
			}
			if !f.Reused && !state.Replay {
				v.Poll = max(v.Poll, progress.Poll)
				if poll.Reader == nil || v.Poll > at || poll.Cooldown > at || poll.Requests >= MaxRequests || poll.Budget > zero && poll.Requests >= poll.Budget {
					f.Status = Delayed
					break
				}
				poll.previous, poll.pages, poll.cached, poll.poll = v.Cache, nil, zero, zero
				o, problem = observePackage(ctx, p, poll)
				if problem == MovedCheck && poll.Public != nil {
					_, parent, e := (&github.Client{HTTP: &catalogMeter{poll: poll, source: poll.Public}}).MovedCatalogSource(ctx, number(p.Repository.ID))
					if e == nil && !strings.EqualFold(parent.FullName, path) {
						f.Canonical = parent.FullName
					} else {
						problem = IdentityProblem
					}
				}
				at = poll.Now().Unix()
				v.Poll = poll.poll
				if problem == empty {
					v.Cache = poll.pages
				}
			}
			report.Checked++
			oldDue := v.Due
			v.evaluate(p, o, problem, at, state.Started >= oldDue, &f)
			if f.Status == Unknown {
				v.Failures = min(maxFailures, v.Failures+one)
				v.Retry = max(poll.Cooldown, v.Poll, at+int64(time.Minute/time.Second)<<v.Failures)
				v.Due = v.Retry
			} else {
				report.Complete++
				v.Failures, v.Retry = zero, zero
				v.Due = max(v.Poll, at+int64(Interval/time.Second))
				if oldDue > state.Started {
					v.Due = max(v.Poll, oldDue)
				}
				if f.Reused {
					v.Due = max(v.Due, progress.Due)
				}
			}
		}
		f.Checked, f.Success, f.Due, f.Release = v.Checked, v.Success, v.Due, v.Release
		state.Entries = append(state.Entries, v)
		report.Counts[f.Status]++
		report.Items = append(report.Items, f)
	}
	state.Finished, state.Cooldown = poll.Now().Unix(), poll.Cooldown
	report.Finished, report.Requests, report.Cooldown = state.Finished, poll.Requests, poll.Cooldown
	slices.SortFunc(report.Items, func(a, b Finding) int { return cmp.Or(cmp.Compare(a.Problem, b.Problem), cmp.Compare(a.ID, b.ID)) })
	return state, report, nil
}

type catalogMeter struct {
	poll   *Poller
	source github.HTTPDoer
	last   *http.Response
}

func (m *catalogMeter) Do(r *http.Request) (*http.Response, error) {
	if err := m.poll.wait(r.Context()); err != nil {
		return nil, err
	}
	res, err := m.source.Do(r)
	m.last = res
	if err == nil {
		m.poll.observe(res)
	}
	return res, err
}

const (
	publishedFailure  = "verify published catalog (authenticated=%t requests=%d%s): %w"
	publishedCooldown = " status=%d cooldown_until=%d"
	publishedQuota    = " remaining=%d/%d"
)

// VerifyPublished uses the desktop's fixed root, public identity and branch checks.
func (in CheckInput) VerifyPublished(ctx context.Context, reader github.HTTPDoer, poll *Poller) error {
	binding := github.CatalogBinding{RepoID: number(in.Source), OwnerID: number(in.Owner)}
	meter := &catalogMeter{poll: poll, source: reader}
	src, err := (github.CatalogReader{HTTP: meter}).Fetch(ctx, github.ProjectCatalog, binding)
	if err != nil {
		detail := empty
		if res := meter.last; res != nil && poll.Cooldown > zero {
			detail = fmt.Sprintf(publishedCooldown, res.StatusCode, poll.Cooldown)
			if limit := integer(res.Header.Get(hdrLimit)); limit > zero && res.Header.Get(hdrRemaining) != empty {
				detail += fmt.Sprintf(publishedQuota, integer(res.Header.Get(hdrRemaining)), limit)
			}
		}
		return fmt.Errorf(publishedFailure, poll.Authenticated, poll.Requests, detail, err)
	}
	if src.Commit != in.Commit || src.Name != github.ProjectCatalog || Digest(src.Data) != in.Snapshot {
		return ErrChanged
	}
	return nil
}
