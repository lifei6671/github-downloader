package network

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Discovery has no arbitrary endpoint or query-document input. Only the
// registry process can issue the fixed GraphQL read, never a desktop account.
type DiscoveryResource string

const (
	DiscoveryRepo         DiscoveryResource = "repo"
	DiscoveryRawLicense   DiscoveryResource = "raw-license"
	DiscoveryRawReadme    DiscoveryResource = "raw-readme"
	discoveryHead                           = "HEAD"
	discoveryLicenseFile                    = "LICENSE"
	DiscoveryLicense      DiscoveryResource = "license"
	DiscoverySearch       DiscoveryResource = "search"
	DiscoveryReadme       DiscoveryResource = "readme"
	DiscoveryTree         DiscoveryResource = "tree"
	DiscoveryBatch        DiscoveryResource = "batch"
	discoveryHost                           = "https://api.github.com"
	discoveryRepos                          = "/repos/"
	discoveryLicense                        = "/license"
	discoveryReadme                         = "/readme"
	discoveryTree                           = "/git/trees/HEAD?recursive=1"
	discoverySearch                         = "/search/repositories?per_page=100&order=desc&"
	discoveryGraph                          = "/graphql"
	discoveryJSON                           = "application/json"
	discoveryQuery                          = "query {rateLimit{cost remaining resetAt} "
	discoveryNode                           = "r%d:repository(owner:%q,name:%q){databaseId nameWithOwner createdAt isPrivate isArchived isFork description licenseInfo{spdxId} repositoryTopics(first:20){nodes{topic{name}}} latestRelease{tagName releaseAssets(first:60){totalCount nodes{name}}}} "
	discoveryEnd                            = "}"
	discoveryRepoPattern                    = `^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9._-]{1,100}$`
	discoveryQueryPattern                   = `^topic:[a-z0-9-]{1,50} is:public( created:>=\d{4}-\d{2}-\d{2})?$`
	discoveryPage                           = "page"
	discoveryTerm                           = "q"
	discoverySort                           = "sort"
	discoveryStars                          = "stars"
	discoveryUpdated                        = "updated"
	discoveryFirst                          = "1"
	discoverySecond                         = "2"
	discoveryOne                            = 1
	discoveryMaxBatch                       = 25
	discoveryParent                         = ".."
	discoveryDot                            = "."
)

var discoveryRepoRE = regexp.MustCompile(discoveryRepoPattern)
var discoveryQueryRE = regexp.MustCompile(discoveryQueryPattern)

func discoveryURL(kind DiscoveryResource, keys []string) (string, []byte, error) {
	if len(keys) < discoveryOne || len(keys) > discoveryMaxBatch {
		return emptyString, nil, ErrAccountEndpoint
	}
	key := keys[emptyCount]
	if kind == DiscoverySearch {
		q, err := url.ParseQuery(key)
		if err != nil || len(keys) != discoveryOne || !discoveryQueryRE.MatchString(q.Get(discoveryTerm)) ||
			(q.Get(discoveryPage) != discoveryFirst && q.Get(discoveryPage) != discoverySecond) ||
			(q.Get(discoverySort) != discoveryStars && q.Get(discoverySort) != discoveryUpdated) {
			return emptyString, nil, ErrAccountEndpoint
		}
		clean := url.Values{}
		for _, k := range []string{discoveryTerm, discoveryPage, discoverySort} {
			clean.Set(k, q.Get(k))
		}
		return discoveryHost + discoverySearch + clean.Encode(), nil, nil
	}
	var doc strings.Builder
	doc.WriteString(discoveryQuery)
	for i, name := range keys {
		owner, repo, _ := strings.Cut(name, slash)
		if !discoveryRepoRE.MatchString(name) || repo == discoveryParent || repo == discoveryDot {
			return emptyString, nil, ErrAccountEndpoint
		}
		fmt.Fprintf(&doc, discoveryNode, i, owner, repo)
	}
	if kind == DiscoveryBatch {
		b, e := json.Marshal(struct {
			Query string `json:"query"`
		}{doc.String() + discoveryEnd})
		return discoveryHost + discoveryGraph, b, e
	}
	if len(keys) != discoveryOne {
		return emptyString, nil, ErrAccountEndpoint
	}
	base := discoveryHost + discoveryRepos + key
	switch kind {
	case DiscoveryRepo:
		return base, nil, nil
	case DiscoveryLicense:
		return base + discoveryLicense, nil, nil
	case DiscoveryReadme:
		return base + discoveryReadme, nil, nil
	case DiscoveryTree:
		return base + discoveryTree, nil, nil
	}
	return emptyString, nil, ErrAccountEndpoint
}

func (r *RegistryReader) Discover(ctx context.Context, kind DiscoveryResource, keys []string) (*http.Response, error) {
	// The public default branch is resolved by Raw. Do not enter the
	// authenticated REST/GraphQL transport for these requests.
	if kind == DiscoveryRawReadme || kind == DiscoveryRawLicense {
		if len(keys) != discoveryOne {
			return nil, ErrAccountEndpoint
		}
		file := readmeFilename
		if kind == DiscoveryRawLicense {
			file = discoveryLicenseFile
		}
		return r.transport.service.rawFile(registryRawContext(ctx), keys[firstIndex], discoveryHead, file)
	}
	endpoint, payload, e := discoveryURL(kind, keys)
	if e != nil {
		return nil, e
	}
	method := http.MethodGet
	var body io.Reader
	if payload != nil {
		if r.token == emptyString {
			return nil, ErrAccountEndpoint
		}
		method, body = http.MethodPost, bytes.NewReader(payload)
	}
	ctx, cancel := context.WithTimeout(ctx, accountTimeoutSeconds*time.Second)
	if method == http.MethodGet {
		ctx = r.getContext(ctx)
	}
	if r.token != emptyString {
		ctx = context.WithValue(ctx, principalKey{}, int64(registryPrincipal))
	}
	req, e := http.NewRequestWithContext(ctx, method, endpoint, body)
	if e != nil {
		cancel()
		return nil, e
	}
	req.GetBody = nil
	req.Header.Set(headerAccept, string(accountJSON))
	req.Header.Set(headerUserAgent, userAgent)
	if payload != nil {
		req.Header.Set(headerContentType, discoveryJSON)
	} else {
		req.Header.Set(headerAPIVersion, githubAPIVersion)
	}
	if r.token != emptyString {
		req.Header.Set(headerAuthorization, bearerPrefix+r.token)
	}
	p := r.transport
	res, e := (budgetTransport{p.service.budget, roundTripFunc(p.outbound)}).RoundTrip(req)
	if e != nil {
		cancel()
		if method == http.MethodGet {
			return nil, registryFailure(registryExchange, e, nil)
		}
		return nil, e
	}
	res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
	if method == http.MethodGet {
		return registryResponse(res, CatalogLimit, false)
	}
	return res, nil
}
