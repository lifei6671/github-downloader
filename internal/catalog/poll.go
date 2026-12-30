package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	// Reserve part of the workflow budget for restoring and publishing state.
	workflowRequests = 500
	controlRequests  = 30
	MaxRequests      = workflowRequests - controlRequests
	MaxBatch         = 150
	MaxRun           = 13 * time.Minute
	Interval         = 24 * time.Hour
	MaxStateBytes    = 5 << 20
	maxStateAge      = 14 * Interval
	maxCachedAssets  = 256
	reserveDivisor   = 5
	hdrRemaining     = "X-RateLimit-Remaining"
	hdrLimit         = "X-RateLimit-Limit"
	hdrReset         = "X-RateLimit-Reset"
	hdrRetry         = "Retry-After"
	retryNow         = "0"
	hdrPoll          = "X-Poll-Interval"
	hdrETag          = "ETag"
	hdrModified      = "Last-Modified"
	hdrCondition     = "If-None-Match"
	hdrSince         = "If-Modified-Since"
	hdrLink          = "Link"
	assetSuffix      = "/assets"
	listSuffix       = "/releases"
	reposPrefix      = "/repos/"
	metaKeys         = "id full_name private visibility stargazers_count language topics"
	releaseKeys      = "id tag_name published_at draft prerelease"
	assetKeys        = "id name size state digest updated_at browser_download_url"
	limitMessage     = "official request budget exhausted"
	acceptHeader     = "Accept"
	apiVersionHeader = "X-GitHub-Api-Version"
	draftKey         = "draft"
	draftValue       = "true"
)

var ErrLimit = errors.New(limitMessage)

type Page struct {
	Scope    string   `json:"scope"`
	Path     string   `json:"path"`
	Tag      string   `json:"etag,omitempty"`
	Modified string   `json:"modified,omitempty"`
	Links    []string `json:"links,omitempty"`
	Data     string   `json:"data"`
}
type Poller struct {
	Diagnostics   io.Writer
	Public        github.HTTPDoer
	Budget        int
	Scope         string
	Authenticated bool
	Reader        github.HTTPDoer
	Now           func() time.Time
	Requests      int
	Cooldown      int64
	last          time.Time
	previous      []Page
	pages         []Page
	cached        int
	poll          int64
}

func (p *Poller) budgetExhausted() bool {
	return p.Requests >= MaxRequests || p.Budget > zero && p.Requests >= p.Budget
}

func (p *Poller) wait(ctx context.Context, retryAt time.Time) error {
	if p.budgetExhausted() || p.Cooldown > p.Now().Unix() {
		return ErrLimit
	}
	next := p.last.Add(time.Second)
	if retryAt.After(next) {
		next = retryAt
	}
	if delay := next.Sub(p.Now()); delay > zero {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.Requests++
	p.last = p.Now()
	return nil
}

func integer(s string) int64 { v, _ := strconv.ParseInt(s, decimal, idBits); return v }
func (p *Poller) observe(r *http.Response) {
	h := r.Header
	now := p.Now()
	limit := integer(h.Get(hdrLimit))
	if h.Get(hdrRemaining) != empty && integer(h.Get(hdrRemaining)) <= limit/reserveDivisor {
		p.Cooldown = max(p.Cooldown, integer(h.Get(hdrReset)), now.Add(time.Minute).Unix())
	}
	retry := h.Get(hdrRetry)
	if r.StatusCode == http.StatusTooManyRequests || r.StatusCode == http.StatusForbidden || retry != empty && retry != retryNow {
		when, _ := http.ParseTime(retry)
		p.Cooldown = max(p.Cooldown, when.Unix(), now.Unix()+integer(retry), now.Add(time.Minute).Unix())
	}
	p.poll = max(p.poll, now.Unix()+integer(h.Get(hdrPoll)))
}

const (
	registryAttempts   = 2
	dnsSecondDelay     = 3 * time.Second
	dnsThirdDelay      = 8 * time.Second
	registryDiagnostic = "registry GET attempt=%d elapsed_ms=%d %s\n"
)

var dnsRetryDelays = [...]time.Duration{time.Second, dnsSecondDelay, dnsThirdDelay}

// Each attempt shares the original deadline, pacing and request ceiling.
// Record failed attempts even if a later read succeeds or a package is deferred.
func (p *Poller) request(ctx context.Context, method string, call func() (*http.Response, error)) (*http.Response, error) {
	var last error
	var retryAt time.Time
	for attempt := one; ; attempt++ {
		if err := p.wait(ctx, retryAt); err != nil {
			if last != nil {
				return nil, errors.Join(last, err)
			}
			return nil, err
		}
		start := time.Now()
		res, err := call()
		if err == nil {
			p.observe(res)
			return res, nil
		}
		if until := network.RetryAt(err); !until.IsZero() {
			p.Cooldown = max(p.Cooldown, until.Unix())
		}
		var failure *network.RegistryFailure
		if method != http.MethodGet || !errors.As(err, &failure) {
			return nil, err
		}
		if p.Diagnostics != nil {
			fmt.Fprintf(p.Diagnostics, registryDiagnostic, attempt, time.Since(start).Milliseconds(), failure)
		}
		if failure.Status != zero {
			p.observe(&http.Response{StatusCode: failure.Status, Header: failure.Quota})
			if integer(failure.Quota.Get(hdrPoll)) > zero {
				p.Cooldown = max(p.Cooldown, p.poll)
			}
		}
		if !failure.Retryable() || p.Cooldown > p.Now().Unix() {
			return nil, err
		}
		if failure.Stage == network.DialDNS && failure.Status == zero {
			if attempt > len(dnsRetryDelays) {
				return nil, err
			}
			retryAt = p.Now().Add(dnsRetryDelays[attempt-one])
		} else if attempt >= registryAttempts {
			return nil, err
		}
		last = err
	}
}

// Reduce successful responses to fields consumed by SubscriptionSource.
// Never persist a response body, release notes or uploader information.
func project(data []byte, keys string) (map[string]json.RawMessage, error) {
	var row map[string]json.RawMessage
	if e := json.Unmarshal(data, &row); e != nil {
		return nil, e
	}
	out := map[string]json.RawMessage{}
	for _, k := range strings.Fields(keys) {
		if v, ok := row[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

// Interpret only the suffix after /repos/{owner}/{name}. An owner or
// repository may itself be named "releases" or "assets".
func repositoryEndpoint(path string) string {
	if rest, ok := strings.CutPrefix(path, reposPrefix); ok {
		_, rest, _ = strings.Cut(rest, slash)
		_, tail, _ := strings.Cut(rest, slash)
		return slash + tail
	}
	return path
}

func (p *Poller) compact(path string, b []byte) ([]byte, error) {
	path = repositoryEndpoint(path)
	if strings.HasSuffix(path, listSuffix) || strings.HasSuffix(path, assetSuffix) {
		var items []json.RawMessage
		if e := json.Unmarshal(b, &items); e != nil {
			return nil, e
		}
		keys := releaseKeys
		// A full page can gain a successor without its body changing.
		// Fetch it unconditionally so we always get current pagination.
		if len(items) >= github.ReleasesPageSize && !strings.HasSuffix(path, assetSuffix) || len(items) >= network.SubscriptionAssetPageSize {
			return nil, ErrLimit
		}
		if strings.HasSuffix(path, assetSuffix) {
			p.cached += len(items)
			if p.cached > maxCachedAssets {
				return nil, ErrLimit
			}
			keys = assetKeys
		}
		out := make([]map[string]json.RawMessage, zero, len(items))
		for _, item := range items {
			row, e := project(item, keys)
			if string(row[draftKey]) == draftValue {
				return nil, ErrInvalid
			}
			if e != nil {
				return nil, e
			}
			out = append(out, row)
		}
		return json.Marshal(out)
	}
	keys := metaKeys
	if strings.Contains(path, listSuffix+slash) {
		keys = releaseKeys
	}
	row, e := project(b, keys)
	if e != nil {
		return nil, e
	}
	return json.Marshal(row)
}

func (p *Poller) Do(req *http.Request) (*http.Response, error) {
	path := req.URL.RequestURI()
	scopeFields := []string{req.Header.Get(acceptHeader), req.Header.Get(apiVersionHeader), strconv.FormatBool(p.Authenticated), p.Scope}
	// Validators must never replay a parent projection missing a new field.
	if repositoryEndpoint(req.URL.Path) == slash {
		scopeFields = append(scopeFields, metaKeys)
	}
	scope := hash(scopeFields)
	var cache Page
	for _, v := range p.previous {
		if v.Path == path && v.Scope == scope && v.Data != empty {
			cache = v
			break
		}
	}
	if cache.Tag != empty {
		req.Header.Set(hdrCondition, cache.Tag)
	} else if cache.Modified != empty {
		req.Header.Set(hdrSince, cache.Modified)
	}
	res, e := p.request(req.Context(), req.Method, func() (*http.Response, error) { return p.Reader.Do(req) })
	if e != nil {
		return nil, e
	}
	if res.StatusCode == http.StatusNotModified {
		res.Body.Close()
		if cache.Tag == empty && cache.Modified == empty {
			return nil, ErrIncomplete
		}
		res.StatusCode = http.StatusOK
		if links := res.Header.Values(hdrLink); len(links) > zero {
			cache.Links = links
		}
		res.Header.Del(hdrLink)
		for _, link := range cache.Links {
			res.Header.Add(hdrLink, link)
		}
		res.Body = io.NopCloser(strings.NewReader(cache.Data))
		p.pages = append(p.pages, cache)
		return res, nil
	}
	if res.StatusCode != http.StatusOK {
		return res, nil
	}
	page := Page{Path: path, Tag: res.Header.Get(hdrETag), Modified: res.Header.Get(hdrModified), Links: res.Header.Values(hdrLink)}
	if page.Tag == empty && page.Modified == empty {
		return res, nil
	}
	b, err := limited(res.Body, int64(network.RepositoryResponseLimit(req.URL)))
	err = errors.Join(err, res.Body.Close())
	if err != nil {
		return nil, err
	}
	res.Body = io.NopCloser(bytes.NewReader(b))
	if data, err := p.compact(req.URL.Path, b); err == nil {
		page.Scope = scope
		page.Data = string(data)
		p.pages = append(p.pages, page)
	}
	return res, nil
}
