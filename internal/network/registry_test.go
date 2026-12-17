package network

import (
	"errors"
	"net/http"
	"testing"
)

const (
	registryOwner     = "sample"
	registryRepo      = "release"
	registryElsewhere = "https://api.github.com/repos/other/release"
	registrySecret    = "dummy"
	registryUser      = "https://api.github.com/user"
	registryURL       = "https://api.github.com/repos/sample/release"
)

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
