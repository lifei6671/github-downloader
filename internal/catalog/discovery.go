package catalog

import (
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/github"
)

type DiscoveryMode string
type Decision string

const (
	InspectMode             DiscoveryMode = "inspect"
	SearchMode              DiscoveryMode = "search"
	ReplayMode              DiscoveryMode = "replay"
	VerifyMode              DiscoveryMode = "verify"
	Eligible                Decision      = "ready"
	Deferred                Decision      = "deferred"
	Manual                  Decision      = "manual"
	Existing                Decision      = "existing"
	Rejected                Decision      = "invalid"
	DiscoveryVersion                      = 1
	MaxDiscovery                          = 100
	discoveryPages                        = 2
	discoveryBatch                        = 25
	repoLink                              = "https://github.com/"
	discoveryUploaded                     = "uploaded"
	discoveryNone                         = "NOASSERTION"
	discoveryUnknown                      = "Other"
	discoveryNoLicense                    = "NONE"
	discoveryLine                         = "\n"
	discoveryArray                        = "["
	discoveryObject                       = "{"
	discoveryMaxDescription               = 120
	discoveryMissing                      = "missing samples"
	discoveryInvalid                      = "invalid repository"
	discoveryExcluded                     = "archived, fork or license not confirmed"
	discoveryUnavailable                  = "official response incomplete"
	discoveryDuplicate                    = "duplicate"
	discoveryKnown                        = "already registered"
	discoveryIdentity                     = "identity changed"
	discoveryCategory                     = "category or verified template missing"
	discoveryMismatch                     = "candidate differs"
	discoveryOversize                     = "package or catalog limit"
	discoveryOnly                         = "current release only"
)

const tagPattern = "^[a-z0-9]+(-[a-z0-9]+)*$"

var discoveryTag = regexp.MustCompile(tagPattern)

type DiscoveryInput struct {
	Tags         []string           `json:"tags,omitempty"`
	Quality      bool               `json:"quality,omitempty"`
	Version      int                `json:"version"`
	Mode         DiscoveryMode      `json:"mode"`
	Repositories []string           `json:"repositories,omitempty"`
	Samples      []RepositorySample `json:"samples,omitempty"`
	Category     string             `json:"category_id,omitempty"`
	Description  string             `json:"description,omitempty"`
	Topic        string             `json:"topic,omitempty"`
	Order        string             `json:"order,omitempty"`
	Page         int                `json:"page,omitempty"`
	Since        string             `json:"since,omitempty"`
	Candidate    *Package           `json:"candidate,omitempty"`
	Graph        bool               `json:"graphql,omitempty"`
	Materials    bool               `json:"materials,omitempty"`
	Assets       []string           `json:"asset_ids,omitempty"`
	Browse       bool               `json:"browse,omitempty"`
	Budget       int                `json:"budget,omitempty"`
}
type RepositorySample struct {
	created     string             // Observation only, excluded from replay and evidence.
	Repository  Repository         `json:"repository"`
	Description string             `json:"description,omitempty"`
	License     string             `json:"license,omitempty"`
	LicenseSHA  string             `json:"license_sha256,omitempty"`
	Topics      []string           `json:"topics,omitempty"`
	Archive     bool               `json:"archived,omitempty"`
	Fork        bool               `json:"fork,omitempty"`
	Observed    string             `json:"observed_at"`
	Partial     bool               `json:"partial,omitempty"`
	Releases    []DiscoveryRelease `json:"releases,omitempty"`
}
type DiscoveryRelease struct {
	ID        string           `json:"release_id"`
	Tag       string           `json:"tag"`
	Published string           `json:"published_at,omitempty"`
	Complete  bool             `json:"complete"`
	Assets    []DiscoveryAsset `json:"assets,omitempty"`
}
type DiscoveryAsset struct {
	ID      string `json:"asset_id"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	State   string `json:"state"`
	Updated string `json:"updated_at"`
	SHA     string `json:"sha256,omitempty"`
}
type DiscoveryReport struct {
	Quality    []QualityObservation `json:"-"`
	Version    int                  `json:"version"`
	Rows       []DiscoveryRow       `json:"rows"`
	Search     []SearchEntry        `json:"search,omitempty"`
	Partial    bool                 `json:"partial,omitempty"`
	Cooldown   int64                `json:"cooldown,omitempty"`
	Requests   int                  `json:"requests"`
	Searches   int                  `json:"searches"`
	Points     int                  `json:"points"`
	Prefetched int                  `json:"prefetched"`
}
type DiscoveryRow struct {
	Line     int             `json:"line"`
	Name     string          `json:"name"`
	ID       string          `json:"id,omitempty"`
	Status   Decision        `json:"status"`
	Reason   string          `json:"reason,omitempty"`
	Evidence string          `json:"evidence,omitempty"`
	Hash     string          `json:"definition,omitempty"`
	Path     string          `json:"path,omitempty"`
	Warning  bool            `json:"warning,omitempty"`
	Reviews  []ProfileReview `json:"reviews,omitempty"`
	Skipped  []string        `json:"uncovered,omitempty"`
	Media    []string        `json:"media,omitempty"`
	Excerpt  string          `json:"excerpt,omitempty"`
	Diff     []string        `json:"differences,omitempty"`
	Body     []byte          `json:"-"`
}

func ReadDiscovery(r io.Reader) (DiscoveryInput, error) {
	in := DiscoveryInput{Version: DiscoveryVersion, Mode: InspectMode}
	b, e := limited(r, MaxBytes)
	if e != nil || !utf8.Valid(b) {
		return in, ErrInvalid
	}
	data := strings.TrimSpace(string(b))
	if strings.HasPrefix(data, discoveryObject) {
		var radar struct {
			Items   json.RawMessage `json:"items"`
			Version json.RawMessage `json:"version"`
			Mode    json.RawMessage `json:"mode"`
		}
		if json.Unmarshal(b, &radar) == nil && radar.Items != nil && radar.Version == nil && radar.Mode == nil {
			b = radar.Items
			data = string(b)
			if !strings.HasPrefix(data, discoveryArray) {
				return in, ErrInvalid
			}
		}
	}
	switch {
	case strings.HasPrefix(data, discoveryObject):
		if e = decode(b, &in); e != nil {
			return in, e
		}
	case strings.HasPrefix(data, discoveryArray):
		var items []json.RawMessage
		if json.Unmarshal(b, &items) != nil {
			return in, ErrInvalid
		}
		for _, v := range items {
			var name string
			if json.Unmarshal(v, &name) != nil {
				var row struct {
					Radar    string `json:"fullName"`
					RadarURL string `json:"htmlUrl"`
					Full     string `json:"full_name"`
					URL      string `json:"html_url"`
					Link     string `json:"url"`
				}
				if json.Unmarshal(v, &row) != nil {
					return in, ErrInvalid
				}
				name = row.Full
				if name == empty {
					name = row.Radar
				}
				if name == empty {
					name = row.RadarURL
				}
				if name == empty {
					name = row.URL
				}
				if name == empty {
					name = row.Link
				}
				if name == empty {
					return in, ErrInvalid
				}
			}
			in.Repositories = append(in.Repositories, name)
		}
	default:
		in.Repositories = strings.Split(data, discoveryLine)
		if !slices.ContainsFunc(in.Repositories, func(s string) bool { _, valid := location(s); return valid }) {
			return in, ErrInvalid
		}
	}
	return in, in.validate()
}
func (in DiscoveryInput) validate() error {
	size := len(in.Repositories)
	if in.Tags != nil {
		if in.Mode != ReplayMode && in.Mode != VerifyMode || len(in.Tags) == zero || len(in.Tags) > MaxTags {
			return ErrInvalid
		}
		for _, tag := range in.Tags {
			normalized := strings.ToLower(strings.TrimSpace(tag))
			if !label(normalized) || !discoveryTag.MatchString(normalized) {
				return ErrInvalid
			}
		}
	}
	if in.Quality && (in.Mode != InspectMode && in.Mode != VerifyMode || in.Browse) {
		return ErrInvalid
	}
	if (in.Assets != nil || in.Browse || in.Description != empty || in.Category != empty) && in.Mode == SearchMode {
		return ErrInvalid
	}
	if in.Assets != nil && (len(in.Assets) == zero || max(size, len(in.Samples)) != one) {
		return ErrInvalid
	}
	if in.Version != DiscoveryVersion || in.Budget < zero || in.Budget > MaxRequests || size > MaxDiscovery || len(in.Samples) > MaxDiscovery ||
		(in.Candidate != nil) != (in.Mode == VerifyMode) || in.Browse && len(in.Assets) > zero ||
		(in.Mode != ReplayMode && in.Samples != nil) || (in.Mode != SearchMode && (in.Topic != empty || in.Since != empty || in.Order != empty || in.Page != zero)) ||
		utf8.RuneCountInString(in.Description) > discoveryMaxDescription || strings.IndexFunc(in.Description, unicode.IsControl) >= zero {
		return ErrInvalid
	}
	switch in.Mode {
	case SearchMode:
		if size != zero || in.Page < one || in.Page > discoveryPages || in.Topic == empty || in.Browse || in.Assets != nil || in.Graph {
			return ErrInvalid
		}
	case InspectMode:
		if size == zero {
			return ErrInvalid
		}
	case ReplayMode:
		if size != zero || in.Graph || in.Materials || len(in.Samples) == zero {
			return ErrInvalid
		}
	case VerifyMode:
		if size != one || in.Browse || in.Assets != nil {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}
func location(raw string) (string, bool) {
	v := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), repoLink), slash)
	o, n, _ := strings.Cut(v, slash)
	return v, owner.MatchString(o) && repo.MatchString(n) && n != current && n != parent
}
func (s RepositorySample) allowed() bool {
	if s.License == mitncID && s.LicenseSHA == empty {
		return false
	}
	return !s.Fork && !s.Archive && s.License != empty && s.License != discoveryNone && s.License != discoveryUnknown && s.License != discoveryNoLicense
}
func (s RepositorySample) definition() Package {
	return Package{ID: Prefix + s.Repository.ID, Repository: s.Repository, Name: s.Repository.Name, Description: s.Description, Policy: Policy{Mode: Latest, Channel: Stable}}
}
func (s RepositorySample) history() (Samples, error) {
	samples := Samples{Partial: s.Partial}
	ids := map[string]bool{}
	for _, v := range s.Releases {
		r := github.Release{Tag: v.Tag, ID: number(v.ID)}
		if r.ID <= zero || ids[v.ID] || !v.Complete || !raw(v.Tag) {
			return samples, ErrIncomplete
		}
		ids[v.ID] = true
		seen := map[string]bool{}
		for _, a := range v.Assets {
			if seen[a.ID] || !validAsset(a.ID, a.Name, a.Size) || a.State != discoveryUploaded || a.SHA != empty && checkAssets([]Asset{{a.ID, a.Name, a.Size, a.SHA}}) != nil {
				return samples, ErrIncomplete
			}
			seen[a.ID] = true
			r.Assets = append(r.Assets, github.Asset{ID: number(a.ID), Name: a.Name, Size: a.Size, State: a.State, UpdatedAt: a.Updated})
		}
		samples.Releases = append(samples.Releases, r)
	}
	return samples, nil
}
func (d *DiscoveryRow) evaluate(t Tree, in DiscoveryInput, s RepositorySample) {
	d.ID = s.Repository.ID
	d.Name = s.Repository.Owner + slash + s.Repository.Name
	d.Status, d.Reason = Rejected, discoveryInvalid
	p := s.definition()
	if !utc(s.Observed) || p.validate(t.Source) != nil {
		return
	}
	for _, v := range t.Packages {
		if v.ID == p.ID {
			d.Status, d.Reason = Existing, discoveryKnown
			if v.Repository != p.Repository {
				d.Diff = append(d.Diff, discoveryIdentity)
			}
			if v.Description != p.Description {
				d.Diff = append(d.Diff, discoveryDescription)
			}
			if v.Name != p.Name {
				d.Diff = append(d.Diff, discoveryName)
			}
			return
		}
		if v.Repository.path() == p.Repository.path() {
			d.Reason = discoveryIdentity
			return
		}
	}
	d.Status, d.Reason = Manual, discoveryExcluded
	if !s.allowed() {
		return
	}
	p.Category = in.Category
	p.Tags = normalizedTags(in.Tags)
	if in.Description != empty {
		p.Description = in.Description
	}
	samples, err := s.history()
	if err != nil || s.Partial {
		d.Status, d.Reason = Deferred, discoveryUnavailable
		return
	}
	if !in.Browse {
		if len(samples.Releases) == zero {
			d.Reason = discoveryMissing
			return
		}
		p.Profiles = d.profiles(samples, in.Assets)
		if len(samples.Releases) < historyExamples+one {
			d.Reason = discoveryOnly
			return
		}
		if len(p.Profiles) == zero {
			d.Reason = discoveryCategory
			return
		}
	}
	body, e := p.Submission(t)
	if e != nil {
		d.Status, d.Reason = Rejected, discoveryOversize
		return
	}
	d.Evidence = hash(s.Releases)
	if s.License == mitncID {
		d.Evidence = hash([]string{d.Evidence, s.License, s.LicenseSHA})
	}
	if in.Candidate != nil && in.Candidate.Hash() != p.Hash() {
		d.Status, d.Reason = Rejected, discoveryMismatch
		return
	}
	size, _ := t.CheckSize()
	d.Warning = (size+len(body))*percent >= MaxBytes*warningPercent || (len(t.Packages)+one)*percent >= MaxPackages*warningPercent
	d.Body, d.Path, d.Hash = body, p.SubmissionPath(), Digest(body)
	if in.Browse || in.Assets != nil || p.Category == empty {
		d.Reason = discoveryCategory
		return
	}
	d.Status, d.Reason = Eligible, empty
}

const (
	discoveryName        = "name"
	discoveryDescription = "description"
)

func (t Tree) Discover(ctx context.Context, in DiscoveryInput, online *DiscoveryClient) (DiscoveryReport, DiscoveryInput, error) {
	report := DiscoveryReport{Version: DiscoveryVersion, Rows: []DiscoveryRow{}}
	replay := DiscoveryInput{Version: DiscoveryVersion, Mode: ReplayMode, Tags: normalizedTags(in.Tags), Category: in.Category, Description: in.Description, Assets: in.Assets, Browse: in.Browse}
	if in.validate() != nil {
		return report, replay, ErrInvalid
	}
	if in.Mode != ReplayMode {
		if online == nil {
			return report, replay, ErrInvalid
		}
		online.report = &report
		online.poll.Budget = zero
		if in.Budget != zero {
			online.poll.Budget = online.poll.Requests + in.Budget
		}
		if in.Mode == SearchMode {
			e := online.search(ctx, in)
			return report, replay, e
		}
		if in.Graph {
			online.prefetch(ctx, in.Repositories)
		}
	}
	seen := map[string]bool{}
	names := map[string]bool{}
	for i := range max(len(in.Samples), len(in.Repositories)) {
		if e := ctx.Err(); e != nil {
			return report, replay, e
		}
		row := DiscoveryRow{Line: i + one, Status: Rejected, Reason: discoveryInvalid}
		var sample RepositorySample
		if in.Mode == ReplayMode {
			sample = in.Samples[i]
		} else {
			path, ok := location(in.Repositories[i])
			if !ok {
				report.Rows = append(report.Rows, row)
				continue
			}
			row.Name = path
			lower := strings.ToLower(path)
			if names[lower] {
				row.Reason = discoveryDuplicate
				report.Rows = append(report.Rows, row)
				continue
			}
			names[lower] = true
			var e error
			sample, e = online.metadata(ctx, path)
			if e != nil {
				row.Status, row.Reason = Deferred, discoveryUnavailable
				report.Rows = append(report.Rows, row)
				continue
			}
			if !seen[sample.Repository.ID] && sample.allowed() && !in.Browse && !slices.ContainsFunc(t.Packages, func(p Package) bool { return p.Repository.ID == sample.Repository.ID }) {
				observation := online.collect(ctx, &sample)
				if in.Quality && !sample.Partial {
					report.Quality = append(report.Quality, observation)
				}
				if in.Materials && !sample.Partial {
					online.materials(ctx, path, &row)
				}
			}
		}
		if seen[sample.Repository.ID] {
			row.Reason = discoveryDuplicate
		} else {
			seen[sample.Repository.ID] = true
			for j := range sample.Releases {
				slices.SortFunc(sample.Releases[j].Assets, byAssetID)
			}
			row.evaluate(t, in, sample)
			replay.Samples = append(replay.Samples, sample)
		}
		report.Rows = append(report.Rows, row)
	}
	for _, obj := range []any{report, replay} {
		b, e := json.Marshal(obj)
		if e != nil || len(b) > MaxBytes {
			return report, replay, ErrInvalid
		}
	}
	return report, replay, ctx.Err()
}
func byAssetID(a, b DiscoveryAsset) int { return strings.Compare(a.ID, b.ID) }

func normalizedTags(tags []string) []string {
	result := slices.Clone(tags)
	for n, t := range result {
		result[n] = strings.ToLower(strings.TrimSpace(t))
	}
	slices.Sort(result)
	return slices.Compact(result)
}
