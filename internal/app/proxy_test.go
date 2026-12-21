package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/zalando/go-keyring"
)

const (
	testProxyAddress     = "http://127.0.0.1:7890"
	testOtherPort        = "8080"
	testLoginName        = "fake-proxy-user"
	testLoginPassword    = "fake-proxy-password"
	testGithubEndpoint   = "https://github.com/"
	msgProxyState        = "unexpected proxy state"
	msgStoredProxySecret = "proxy credentials in settings"
	msgProxyReuse        = "credentials reused for a different endpoint"
)

func TestUpdateAndSubscriptionUseSavedProxy(t *testing.T) {
	const (
		testProxyUpdate       = "https://github.com" + updateRoot + latestDownloadPath + "manifest.json"
		testProxySubscription = "https://api.github.com/repos/jqlang/jq/releases/latest"
		testProxyOwner        = "jqlang"
		testProxyRepo         = "jq"
		testProxyGithub       = "github.com:443"
		testProxyAPI          = "api.github.com:443"
	)
	var requests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != testProxyGithub && r.Host != testProxyAPI {
			t.Error(msgProxyState)
		}
		requests.Add(sampleCount1)
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ep, _ := network.ParseProxy(proxy.URL)
	if err = a.SaveProxy(ctx, ProxySettings{Endpoint: ep, Enabled: true}, network.ProxyLogin{}); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, testProxyUpdate, nil)
	if res, err := a.UpdateClient().Do(req); err == nil {
		res.Body.Close()
		t.Fatal(msgProxyState)
	}
	req, _ = http.NewRequestWithContext(network.SubscriptionRequest(ctx, testProxyOwner, testProxyRepo), http.MethodGet, testProxySubscription, nil)
	if res, err := a.Network.NewRegistryReader(emptyString).Do(req); err == nil {
		res.Body.Close()
		t.Fatal(msgProxyState)
	}
	if requests.Load() != sampleCount2 {
		t.Fatal(msgProxyState, requests.Load())
	}
}

func TestProxyPersistence(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	ctx := t.Context()
	a, err := Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if a != nil {
			a.Close()
		}
	}()
	ep, _ := network.ParseProxy(testProxyAddress)
	settings := ProxySettings{ep, true, true}
	login := network.ProxyLogin{Username: testLoginName, Password: testLoginPassword}
	if err = a.SaveProxy(ctx, settings, login); err != nil {
		t.Fatal(err)
	}
	key := a.proxy.saved.Key
	var data json.RawMessage
	if err = a.Store.Get(ctx, proxySettingsKey, &data); err != nil || strings.Contains(string(data), testLoginName) || strings.Contains(string(data), testLoginPassword) {
		t.Fatal(msgStoredProxySecret)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if p, bad := a.ProxySettings(); p != settings || bad || a.MappingDue() || a.Network.MappingEnabled() {
		t.Fatal(msgProxyState)
	}
	other := settings
	other.Endpoint.Port = testOtherPort
	if err = a.SaveProxy(ctx, other, network.ProxyLogin{}); !errors.Is(err, network.ErrProxyCredentials) {
		t.Fatal(msgProxyReuse)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err = a.SaveProxy(canceled, other, login); err == nil || a.proxy.saved.Key != key || !a.Network.ProxyEnabled() {
		t.Fatal(msgProxyState)
	}
	settings.Enabled = false
	if err = a.SaveProxy(ctx, settings, network.ProxyLogin{}); err != nil || a.Network.ProxyEnabled() || !a.Network.MappingEnabled() {
		t.Fatal(msgProxyState, err)
	}
	settings.Enabled = true
	if err = a.SaveProxy(ctx, settings, network.ProxyLogin{}); err != nil || a.proxy.saved.Key != key {
		t.Fatal(msgProxyState, err)
	}
	if err = keyring.Delete(proxyService, key); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodHead, testGithubEndpoint, nil)
	if _, err = a.Network.Do(req); !errors.Is(err, network.ErrProxyCredentials) {
		t.Fatal(msgProxyState, err)
	}
	if err = a.SaveProxy(ctx, settings, login); err != nil {
		t.Fatal(err)
	}
	key = a.proxy.saved.Key
	if err = a.SaveProxy(ctx, ProxySettings{}, network.ProxyLogin{}); err != nil || a.Network.ProxyEnabled() {
		t.Fatal(msgProxyState, err)
	}
	if _, err = keyring.Get(proxyService, key); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal(msgProxyState)
	}
}
