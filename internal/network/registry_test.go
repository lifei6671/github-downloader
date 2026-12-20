package network

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	registryOwner     = "sample"
	registryRepo      = "release"
	registryElsewhere = "https://api.github.com/repos/other/release"
	registrySecret    = "dummy"
	registryUser      = "https://api.github.com/user"
	registryURL       = "https://api.github.com/repos/sample/release"
	registryCommit    = "0123456789abcdef0123456789abcdef01234567"
	registryRefURL    = catalogRepositoryURL + CatalogRefPath
	registryFileURL   = catalogRepositoryURL + CatalogFilePath
	registryQuota     = "801"
	registryBranch    = "master"
	registryQuery     = "&ref=master"
	registryWrongHost = "https://api.github.com.evil.test/repos/" + ProjectCatalog
)

func TestRegistryCatalogCredentials(t *testing.T) {
	svc := New(nil, true)
	defer svc.Close()
	reader := svc.NewRegistryReader(registrySecret)
	catalog := RegistryCatalogReader{Reader: reader}
	svc.client.Transport = diagnosticTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal(ErrAccountEndpoint)
		return nil, ErrAccountEndpoint
	})
	status := http.StatusOK
	calls := emptyCount
	reader.transport.transport.RegisterProtocol(httpsScheme, diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get(headerAuthorization) != bearerPrefix+registrySecret || principal(r.Context()) != registryPrincipal ||
			r.Header.Get(headerCookie) != emptyString || r.Header.Get(headerProxyAuthorization) != emptyString {
			t.Fatal(ErrAccountEndpoint)
		}
		accept := string(accountJSON)
		res := budgetResponse(r, status)
		if strings.HasPrefix(r.URL.String(), registryFileURL) {
			accept = CatalogMedia
			res.Body = io.NopCloser(strings.NewReader(strings.Repeat(testListPadding, testListBodySize)))
		}
		if r.Header.Get(headerAccept) != accept || r.Header.Get(headerAPIVersion) != githubAPIVersion {
			t.Fatal(r.URL)
		}
		res.Header.Set(headerXRateLimitRemaining, registryQuota)
		res.Header.Set(headerSelectedVersion, githubAPIVersion)
		return res, nil
	}))
	for _, endpoint := range []string{catalogRepositoryURL, registryRefURL, registryFileURL + registryCommit, registryFileURL + testSHA} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(headerCookie, testTest)
		req.Header.Set(headerProxyAuthorization, testTest)
		req.Header.Set(headerAuthorization, testTest)
		res, err := catalog.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.Header.Get(headerXRateLimitRemaining) != registryQuota {
			t.Fatal(endpoint)
		}
		if _, err := reader.Do(req); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(endpoint, err)
		}
	}
	for _, code := range []int{http.StatusFound, http.StatusUnauthorized, http.StatusTooManyRequests} {
		status = code
		before := calls
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, registryRefURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := catalog.Do(req)
		if res != nil {
			res.Body.Close()
		}
		if calls != before+wantCount1 || code == http.StatusFound && !errors.Is(err, ErrAccountEndpoint) ||
			code != http.StatusFound && (err != nil || res.StatusCode != code) {
			t.Fatal(code, calls, err)
		}
	}
}

func TestRegistryCatalogBoundary(t *testing.T) {
	svc := New(nil, true)
	defer svc.Close()
	reader := svc.NewRegistryReader(registrySecret)
	reader.transport.transport.RegisterProtocol(httpsScheme, diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal(r.URL)
		return nil, ErrAccountEndpoint
	}))
	for _, endpoint := range []string{registryElsewhere, registryWrongHost, registryURL + CatalogRefPath, registryFileURL + registryBranch,
		registryFileURL + registryCommit + registryQuery, registryUser, registryRefURL} {
		method := http.MethodGet
		if endpoint == registryRefURL {
			method = http.MethodPost
		}
		req, err := http.NewRequestWithContext(t.Context(), method, endpoint, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = (RegistryCatalogReader{Reader: reader}).Do(req); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(endpoint, err)
		}
	}
}

func TestRegistryCatalogWithoutToken(t *testing.T) {
	svc := New(nil, false)
	defer svc.Close()
	calls := emptyCount
	svc.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString ||
			r.Header.Get(headerAccept) != CatalogMedia {
			t.Fatal(ErrAccountEndpoint)
		}
		return budgetResponse(r, http.StatusServiceUnavailable), nil
	})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, registryFileURL+testSHA, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(headerAccept, CatalogMedia)
	req.Header.Set(headerAuthorization, testTest)
	req.Header.Set(headerCookie, testTest)
	reader := RegistryCatalogReader{Reader: svc.NewRegistryReader(emptyString)}
	res, err := reader.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if calls != wantCount1 || res.StatusCode != http.StatusServiceUnavailable {
		t.Fatal(calls, res.StatusCode)
	}
}

func TestRegistryReadBoundary(t *testing.T) {
	svc := New(&Hosts{}, true)
	defer svc.Close()
	reader := svc.NewRegistryReader(registrySecret)
	for _, endpoint := range []string{registryElsewhere, registryUser, registryURL} {
		method := http.MethodGet
		if endpoint == registryURL {
			method = http.MethodPost
		}
		req, e := http.NewRequestWithContext(SubscriptionRequest(t.Context(), registryOwner, registryRepo), method, endpoint, nil)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = reader.Do(req); !errors.Is(e, ErrAccountEndpoint) {
			t.Fatal(e)
		}
	}
	if svc.NewAccountTransport().registryOnly {
		t.Fatal(ErrAccountEndpoint)
	}
}
