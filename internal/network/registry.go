package network

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

type registryValidators struct{}

const registryPollHeader = "X-Poll-Interval"

const (
	ProjectCatalog       = "lifei6671/github-downloader-registry"
	CatalogRefPath       = "/git/ref/heads/catalog"
	CatalogFilePath      = "/contents/catalog.json?ref="
	CatalogMedia         = "application/vnd.github.raw+json"
	CatalogMetadataLimit = 1 << 20
	CatalogLimit         = 8 << 20
	catalogRepositoryURL = discoveryHost + reposPath + ProjectCatalog
	catalogCommitPattern = "^[a-f0-9]{40}([a-f0-9]{24})?$"
)

var catalogCommit = regexp.MustCompile(catalogCommitPattern)

func ValidCatalogCommit(sha string) bool { return catalogCommit.MatchString(sha) }

// RegistryReader is a process-local, read-only API session. A runner token
// has its own scopes and is never bound to a desktop OAuth account.
type RegistryReader struct {
	transport *AccountTransport
	token     string
}

const registryPrincipal = 1

func (s *Service) NewRegistryReader(token string) *RegistryReader {
	p := s.NewAccountTransport()
	p.registryOnly = true
	return &RegistryReader{p, token}
}

// RegistryCatalogReader only verifies the published project catalog. Keep
// these URLs out of the desktop account and upstream subscription allowlists.
type RegistryCatalogReader struct{ Reader *RegistryReader }

func (c RegistryCatalogReader) Do(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.URL == nil {
		return nil, ErrAccountEndpoint
	}
	endpoint := req.URL.String()
	accept, limit := accountJSON, APIResponseLimit(CatalogMetadataLimit)
	switch endpoint {
	case catalogRepositoryURL, catalogRepositoryURL + CatalogRefPath:
	default:
		sha, ok := strings.CutPrefix(endpoint, catalogRepositoryURL+CatalogFilePath)
		if !ok || !ValidCatalogCommit(sha) {
			return nil, ErrAccountEndpoint
		}
		accept, limit = CatalogMedia, CatalogLimit
	}
	r := c.Reader
	if r.token == emptyString {
		ctx := context.WithValue(req.Context(), registryValidators{}, http.Header{})
		return r.transport.service.Do(req.WithContext(FirstHop(ctx)))
	}
	return r.transport.readAPI(req.Context(), registryPrincipal, endpoint, r.token, accept, limit)
}

func (r *RegistryReader) Do(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	parent, ok := ctx.Value(subscriptionRequest{}).(string)
	if !ok || req.Method != http.MethodGet || req.URL == nil {
		return nil, ErrAccountEndpoint
	}
	path := req.URL.EscapedPath()
	if !allowedSubscriptionURL(ctx, req.URL) && path != parent && path != parent+releasesPath+slash+latestSegment {
		return nil, ErrAccountEndpoint
	}
	if r.token == emptyString {
		if !allowedAccountURL(req.URL) && !allowedSubscriptionURL(ctx, req.URL) {
			return nil, ErrAccountEndpoint
		}
		return r.transport.service.Do(req.WithContext(FirstHop(context.WithValue(ctx, registryValidators{}, http.Header{}))))
	}
	conditional := make(http.Header)
	for _, key := range []string{headerIfNoneMatch, headerIfModifiedSince} {
		if value := req.Header.Get(key); value != emptyString {
			conditional.Set(key, value)
		}
	}
	ctx = context.WithValue(ctx, registryValidators{}, conditional)
	return r.transport.API(ctx, registryPrincipal, req.URL.String(), r.token)
}
