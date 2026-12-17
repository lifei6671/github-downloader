package network

import (
	"context"
	"net/http"
)

type registryValidators struct{}

const registryPollHeader = "X-Poll-Interval"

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
