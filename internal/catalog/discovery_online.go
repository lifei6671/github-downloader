package catalog

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	neturl "net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	searchTopic      = "topic:"
	searchPublic     = " is:public"
	searchCreated    = " created:>="
	searchPage       = "page"
	searchSort       = "sort"
	searchQuery      = "q"
	orderStars       = "stars"
	orderRecent      = "created"
	orderActive      = "updated"
	graphLimit       = 100
	graphKey         = "r"
	graphRate        = "rateLimit"
	rateError        = "RATE_LIMITED"
	maxExcerpt       = 1800
	unsafeMediaChars = ":\\?#%\r\n"
	mediaPathIndex   = 2
	batchReduction   = 2
	maxMedia         = 10
	imageSyntax      = `!\[([^\]]*)\]\(([^ )]+)\)`
	iconSyntax       = `(?i)(logo|appicon|icon).*(png|ico|svg|icns)$`
	lowPriority      = `(?i)(test|example|nightly)`
	mediaLabel       = " — "
	blobType         = "blob"
)

type DiscoveryReader interface {
	github.HTTPDoer
	Discover(context.Context, network.DiscoveryResource, []string) (*http.Response, error)
}
type DiscoveryClient struct {
	Reader      DiscoveryReader
	Now         func() time.Time
	report      *DiscoveryReport
	Diagnostics io.Writer
	poll        Poller
	prefetched  map[string]upstream
}
type SearchEntry struct {
	Name    string   `json:"name"`
	ID      string   `json:"id"`
	License string   `json:"license"`
	Topics  []string `json:"topics,omitempty"`
	Stars   *int     `json:"stars,omitempty"`
	Updated string   `json:"updated"`
}
type upstream struct {
	Created        string `json:"created_at"`
	ID             int64
	Full           string `json:"full_name"`
	Private        *bool
	Archived, Fork bool
	Description    string
	Topics         []string
	License        struct {
		SPDX string `json:"spdx_id"`
	}
	Stars   *int   `json:"stargazers_count"`
	Updated string `json:"pushed_at"`
}

func (c *DiscoveryClient) request(ctx context.Context, method string, call func() (*http.Response, error)) (*http.Response, error) {
	c.poll.Now, c.poll.Diagnostics = c.Now, c.Diagnostics
	res, err := c.poll.request(ctx, method, func() (*http.Response, error) {
		c.report.Requests++
		return call()
	})
	if c.poll.poll > c.Now().Unix() {
		c.poll.Cooldown = max(c.poll.Cooldown, c.poll.poll)
	}
	c.report.Cooldown = max(c.report.Cooldown, c.poll.Cooldown)
	return res, err
}
func (c *DiscoveryClient) Do(req *http.Request) (*http.Response, error) {
	return c.request(req.Context(), req.Method, func() (*http.Response, error) { return c.Reader.Do(req) })
}
func (c *DiscoveryClient) get(ctx context.Context, kind network.DiscoveryResource, keys []string, out any) error {
	method := http.MethodGet
	if kind == network.DiscoveryBatch {
		method = http.MethodPost
	}
	res, err := c.request(ctx, method, func() (*http.Response, error) {
		if kind == network.DiscoverySearch {
			c.report.Searches++
		}
		return c.Reader.Discover(ctx, kind, keys)
	})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &network.StatusError{Status: res.StatusCode}
	}
	b, e := limited(res.Body, MaxBytes)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, out)
}
func (c *DiscoveryClient) search(ctx context.Context, in DiscoveryInput) error {
	term := searchTopic + in.Topic + searchPublic
	order := in.Order
	switch order {
	case orderRecent:
		if _, err := time.Parse(time.DateOnly, in.Since); err != nil {
			return ErrInvalid
		}
		term += searchCreated + in.Since
		order = orderStars
	case orderActive, orderStars:
	default:
		return ErrInvalid
	}
	q := neturl.Values{searchPage: {strconv.Itoa(in.Page)}, searchSort: {order}, searchQuery: {term}}
	var data struct {
		Items   []upstream
		Partial bool `json:"incomplete_results"`
	}
	if e := c.get(ctx, network.DiscoverySearch, []string{q.Encode()}, &data); e != nil {
		c.report.Partial = true
		return ctx.Err()
	}
	c.report.Partial = data.Partial || data.Items == nil
	for _, v := range data.Items {
		if v.Private == nil || *v.Private || v.Fork || v.Archived || v.ID <= zero {
			continue
		}
		if _, ok := location(v.Full); !ok {
			continue
		}
		c.report.Search = append(c.report.Search, SearchEntry{v.Full, digits(v.ID), v.License.SPDX, v.Topics, v.Stars, v.Updated})
	}
	return nil
}
func (c *DiscoveryClient) metadata(ctx context.Context, name string) (RepositorySample, error) {
	v, ok := c.prefetched[strings.ToLower(name)]
	var e error
	if !ok {
		e = c.get(ctx, network.DiscoveryRepo, []string{name}, &v)
	}
	if e != nil || v.Private == nil || *v.Private || v.ID <= zero || !strings.EqualFold(v.Full, name) {
		return RepositorySample{}, ErrInvalid
	}
	owner, repo, _ := strings.Cut(v.Full, slash)
	sample := RepositorySample{created: v.Created, Repository: Repository{digits(v.ID), owner, repo}, Description: strings.Join(strings.Fields(v.Description), spaceDiscovery), License: v.License.SPDX, Topics: v.Topics, Archive: v.Archived, Fork: v.Fork, Observed: c.Now().UTC().Format(time.RFC3339)}
	if !sample.Archive && !sample.Fork {
		switch sample.License {
		case discoveryNone, discoveryUnknown, mitncID, mitncVersion:
			sample.License = discoveryNone
			var file struct{ Encoding, Content string }
			if c.get(ctx, network.DiscoveryLicense, []string{name}, &file) == nil && file.Encoding == licenseEncoding {
				raw, err := base64.StdEncoding.Strict().DecodeString(file.Content)
				if err == nil && licenseFingerprint(raw) == mitncFingerprint {
					sample.License, sample.LicenseSHA = mitncID, Digest(raw)
				}
			}
		}
	}
	return sample, nil
}

const (
	mitncVersion       = "MITNC-1.0"
	mitncID            = "LicenseRef-" + mitncVersion
	licenseEncoding    = "base64"
	licenseCRLF        = "\r\n"
	mitncCopyright     = "Copyright (c) 2026 The Shop"
	mitncNoticePattern = `(?m)^Copyright \(c\) [0-9]{4} [^\r\n]{1,160}$`
	// the-shop/mitnc versions/MITNC-1.0/LICENSE, Git blob 52c7eee9b8e8f71d992f3824ba33809580a2261d.
	mitncFingerprint = "1b5f8e70a183cbd7065c32693f648c22a644a9cdfc5ae467ded99ab4e3972f67"
)

var mitncNotice = regexp.MustCompile(mitncNoticePattern)

// Match the frozen terms in full, allowing only attribution and line endings to vary.
func licenseFingerprint(raw []byte) string {
	text := strings.ReplaceAll(string(raw), licenseCRLF, discoveryLine)
	text = strings.TrimSuffix(text, discoveryLine)
	return Digest([]byte(mitncNotice.ReplaceAllString(text, mitncCopyright)))
}

const spaceDiscovery = " "

func (c *DiscoveryClient) collect(ctx context.Context, s *RepositorySample) QualityObservation {
	q := QualityObservation{ID: s.Repository.ID, Created: s.created, Observed: s.Observed}
	samples, e := s.definition().Samples(ctx, &github.Client{HTTP: c})
	s.Partial = e != nil || samples.Interrupted
	for _, r := range samples.Releases {
		qr := QualityRelease{ID: digits(r.ID)}
		v := DiscoveryRelease{ID: digits(r.ID), Tag: r.Tag, Published: r.PublishedAt.UTC().Format(time.RFC3339), Complete: true}
		for _, a := range r.Assets {
			qr.Assets = append(qr.Assets, QualityAsset{digits(a.ID), a.DownloadCount})
			v.Assets = append(v.Assets, DiscoveryAsset{digits(a.ID), a.Name, a.Size, a.State, a.UpdatedAt, a.SHA256()})
		}
		s.Releases = append(s.Releases, v)
		q.Releases = append(q.Releases, qr)
	}
	return q
}
func (c *DiscoveryClient) prefetch(ctx context.Context, names []string) {
	c.prefetched = map[string]upstream{}
	batch := discoveryBatch
	for len(names) > zero && c.report.Points < graphLimit {
		n := min(batch, len(names))
		var keys []string
		for _, v := range names[:n] {
			if name, ok := location(v); ok {
				keys = append(keys, name)
			}
		}
		if len(keys) == zero {
			names = names[n:]
			continue
		}
		var result struct {
			Data   map[string]json.RawMessage
			Errors []struct {
				Path []any
				Type string
			}
		}
		if c.get(ctx, network.DiscoveryBatch, keys, &result) != nil {
			if batch == one || c.report.Cooldown > zero {
				return
			}
			batch = max(one, batch/batchReduction)
			continue
		}
		var rate struct {
			Cost, Remaining int
			ResetAt         time.Time
		}
		invalid := map[string]bool{}
		for _, bad := range result.Errors {
			if bad.Type == rateError {
				c.poll.Cooldown = c.Now().Add(time.Minute).Unix()
				c.report.Cooldown = c.poll.Cooldown
				return
			}
			if len(bad.Path) > zero {
				if k, ok := bad.Path[zero].(string); ok {
					invalid[k] = true
				}
			}
		}
		if json.Unmarshal(result.Data[graphRate], &rate) != nil || rate.Cost <= zero {
			return
		}
		c.report.Points += rate.Cost
		for i, v := range keys {
			key := graphKey + strconv.Itoa(i)
			var item struct {
				DatabaseID         int64
				NameWithOwner      string
				CreatedAt          string
				IsPrivate          *bool
				IsArchived, IsFork bool
				Description        string
				LicenseInfo        struct{ SPDXID string }
				RepositoryTopics   struct {
					Nodes []struct{ Topic struct{ Name string } }
				}
			}
			if !invalid[key] && json.Unmarshal(result.Data[key], &item) == nil && item.DatabaseID > zero && item.IsPrivate != nil && !*item.IsPrivate && strings.EqualFold(v, item.NameWithOwner) {
				vMeta := upstream{Created: item.CreatedAt, ID: item.DatabaseID, Full: item.NameWithOwner, Private: item.IsPrivate, Archived: item.IsArchived, Fork: item.IsFork, Description: item.Description}
				vMeta.License.SPDX = item.LicenseInfo.SPDXID
				for _, topic := range item.RepositoryTopics.Nodes {
					vMeta.Topics = append(vMeta.Topics, topic.Topic.Name)
				}
				c.prefetched[strings.ToLower(v)] = vMeta
				c.report.Prefetched++
			}
		}
		if rate.Remaining <= rate.Cost {
			c.report.Cooldown = max(c.report.Cooldown, rate.ResetAt.Unix())
			c.report.Cooldown = max(c.report.Cooldown, c.poll.poll)
			c.poll.Cooldown = c.report.Cooldown
			return
		}
		names = names[n:]
	}
}

var imageRE = regexp.MustCompile(imageSyntax)
var iconRE = regexp.MustCompile(iconSyntax)
var lowRE = regexp.MustCompile(lowPriority)

func safeMedia(p string) bool {
	return len(p) <= MaxRaw && p != empty && !strings.HasPrefix(p, slash) && !strings.ContainsAny(p, unsafeMediaChars) && path.Clean(p) == p && !strings.HasPrefix(p, parent+slash) && p != parent
}
func (c *DiscoveryClient) materials(ctx context.Context, name string, d *DiscoveryRow) {
	keys := []string{name}
	var readme struct{ Content string }
	if c.get(ctx, network.DiscoveryReadme, keys, &readme) == nil {
		if data, e := base64.StdEncoding.DecodeString(readme.Content); e == nil {
			body := string(data)
			for _, m := range imageRE.FindAllStringSubmatch(body, maxMedia) {
				if safeMedia(m[mediaPathIndex]) {
					d.Media = append(d.Media, m[mediaPathIndex]+mediaLabel+m[one])
				}
			}
			text := []rune(strings.Join(strings.Fields(body), spaceDiscovery))
			d.Excerpt = string(text[:min(maxExcerpt, len(text))])
		}
	}
	var tree struct{ Tree []struct{ Path, Type string } }
	if c.get(ctx, network.DiscoveryTree, keys, &tree) == nil {
		var icons []string
		for _, node := range tree.Tree {
			if node.Type == blobType && safeMedia(node.Path) && iconRE.MatchString(node.Path) {
				icons = append(icons, node.Path)
			}
		}
		slices.SortStableFunc(icons, func(a, b string) int {
			if lowRE.MatchString(a) == lowRE.MatchString(b) {
				return strings.Count(a, slash) - strings.Count(b, slash)
			}
			if lowRE.MatchString(a) {
				return one
			}
			return -one
		})
		d.Media = append(d.Media, icons[:min(maxMedia, len(icons))]...)
	}
}
