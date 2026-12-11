// Package github resolves public Release links and official asset metadata.
package github

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type Query struct {
	Owner    string
	Repo     string
	Tag      string
	AssetURL string
}

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Parse accepts owner/repo, repository pages, release tags and opaque asset URLs.
func Parse(input string) (Query, error) {
	input = strings.TrimSpace(input)
	var u *url.URL
	if strings.Contains(input, "://") {
		var err error
		u, err = url.Parse(input)
		if err != nil {
			return Query{}, errors.New("invalid GitHub URL")
		}
		if u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return Query{}, errors.New("expected a public github.com HTTPS link")
		}
		input = strings.Trim(u.Path, "/")
	}
	parts := strings.Split(input, "/")
	if len(parts) < 2 || !namePattern.MatchString(parts[0]) || !namePattern.MatchString(parts[1]) {
		return Query{}, errors.New("expected owner/repo or a GitHub Release link")
	}
	q := Query{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git")}
	if q.Repo == "" || q.Repo == "." || q.Repo == ".." {
		return Query{}, errors.New("invalid repository")
	}
	if len(parts) == 2 {
		return q, nil
	}
	if parts[2] != "releases" {
		return Query{}, errors.New("unsupported repository path")
	}
	if len(parts) == 3 || (len(parts) == 4 && parts[3] == "latest") {
		return q, nil
	}
	if len(parts) >= 5 && parts[3] == "tag" {
		q.Tag = strings.Join(parts[4:], "/")
		return q, nil
	}
	if len(parts) >= 6 && parts[3] == "download" && u != nil {
		q.AssetURL = u.String()
		return q, nil
	}
	return Query{}, errors.New("unsupported Release link")
}

type Asset struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	URL       string `json:"browser_download_url"`
	Digest    string `json:"digest"`
	UpdatedAt string `json:"updated_at"`
}

func (a Asset) SHA256() string {
	value := strings.TrimPrefix(a.Digest, "sha256:")
	if !strings.HasPrefix(a.Digest, "sha256:") || len(value) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(value); err != nil {
		return ""
	}
	return strings.ToLower(value)
}

type Release struct {
	Tag          string    `json:"tag_name"`
	Name         string    `json:"name"`
	Assets       []Asset   `json:"assets"`
	URL          string    `json:"html_url"`
	FetchedAt    time.Time `json:"fetched_at"`
	Cached       bool      `json:"cached"`
	Provider     string    `json:"provider,omitempty"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
}

type Client struct {
	HTTP    HTTPDoer
	Store   *store.Store
	timeout time.Duration
}

// Fetch tries official API, official HTML, then a source-labelled local cache.
func (c *Client) Fetch(ctx context.Context, q Query) (Release, error) {
	callerCtx := ctx
	budget := c.timeout
	if budget == 0 {
		budget = 24 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	endpoint := apiEndpoint(q)
	key := "release/" + endpoint
	apiCtx, stopAPI := context.WithTimeout(ctx, 8*time.Second)
	release, err := c.fetchAPI(apiCtx, endpoint)
	stopAPI()
	if err != nil {
		var transport *metadataTransportError
		var status *network.StatusError
		allowed := errors.As(err, &transport) || (errors.As(err, &status) && status.Retryable())
		if !allowed || callerCtx.Err() != nil {
			return Release{}, err
		}
		if ctx.Err() == nil {
			release, err = c.fetchPage(ctx, q)
		}
		if err != nil {
			return c.cached(callerCtx, key, err)
		}
	}
	release.FetchedAt = time.Now()
	if c.Store != nil {
		if release.Provider == "official-web" {
			key += "/web"
		}
		if err := c.Store.Put(callerCtx, key, release); err != nil {
			return Release{}, err
		}
	}
	return release, nil
}

func apiEndpoint(q Query) string {
	path := "latest"
	if q.Tag != "" {
		path = "tags/" + url.PathEscape(q.Tag)
	}
	return "https://api.github.com/repos/" + url.PathEscape(q.Owner) + "/" + url.PathEscape(q.Repo) + "/releases/" + path
}

type metadataTransportError struct{ error }

func (e *metadataTransportError) Unwrap() error { return e.error }

func (c *Client) fetchAPI(ctx context.Context, endpoint string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	var previous Release
	if c.Store != nil && c.Store.Get(ctx, "release/"+endpoint, &previous) == nil {
		if previous.ETag != "" {
			req.Header.Set("If-None-Match", previous.ETag)
		}
		if previous.LastModified != "" {
			req.Header.Set("If-Modified-Since", previous.LastModified)
		}
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return Release{}, &metadataTransportError{err}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && previous.Tag != "" {
		previous.Cached = false
		previous.Provider = "official-api"
		return previous, nil
	}
	if err := network.CheckStatus(res); err != nil {
		return Release{}, err
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil {
		return Release{}, &metadataTransportError{err}
	}
	if len(data) > 2<<20 {
		return Release{}, errors.New("Release response exceeds 2 MiB")
	}
	var release Release
	if err := json.Unmarshal(data, &release); err != nil {
		return Release{}, fmt.Errorf("decode Release: %w", err)
	}
	if release.Tag == "" || len(release.Assets) > 1000 {
		return Release{}, errors.New("invalid Release response")
	}
	for _, a := range release.Assets {
		u, err := url.Parse(a.URL)
		if err != nil || network.ValidateURL(u) != nil || u.Hostname() != "github.com" || a.Size < 0 {
			return Release{}, errors.New("invalid asset metadata")
		}
	}
	release.Provider = "official-api"
	release.ETag = res.Header.Get("ETag")
	release.LastModified = res.Header.Get("Last-Modified")
	return release, nil
}

func (c *Client) cached(ctx context.Context, key string, cause error) (Release, error) {
	var status *network.StatusError
	if ctx.Err() == nil && c.Store != nil && (!errors.As(cause, &status) || status.Retryable()) {
		var newest Release
		found := false
		for _, candidateKey := range []string{key, key + "/web"} {
			var cached Release
			if err := c.Store.Get(ctx, candidateKey, &cached); err == nil && (!found || cached.FetchedAt.After(newest.FetchedAt)) {
				newest = cached
				found = true
			}
		}
		if found {
			newest.Cached = true
			return newest, nil
		}
	}
	return Release{}, cause
}
