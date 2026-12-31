package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	testProxyURL  = "http://127.0.0.1:7890"
	testSystemDNS = "--" + flagSystemDNS
)

func TestProxyConflict(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	ep, _ := network.ParseProxy(testProxyURL)
	if err = a.SaveProxy(t.Context(), app.ProxySettings{Endpoint: ep, Enabled: true}, network.ProxyLogin{}); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if err = run([]string{testDataDir, dir, testSystemDNS, commandHosts}, &out, &diagnostics); err == nil || err.Error() != locales.T(languageChinese, keyProxyConflict) {
		t.Fatal(err)
	}
	if err = run([]string{testDataDir, dir, commandTasks}, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
}

func TestLocalCommandsAndCandidateValidation(t *testing.T) {
	var out, diagnostics bytes.Buffer
	dir := t.TempDir()
	if err := run([]string{testDataDir, dir, commandTasks}, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{testDataDir, dir, commandCandidate, githubHost, test8888}, &out, &diagnostics); err != nil || !strings.Contains(out.String(), candidateLifetime) {
		t.Fatalf(msgCandidate, out.String(), err)
	}
	if err := run([]string{testDataDir, dir, commandCandidate, githubHost, test1981801}, &out, &diagnostics); err == nil {
		t.Fatal(msgFakeIPAccepted)
	}
	if err := run(nil, &out, &diagnostics); err == nil {
		t.Fatal(msgMissingCommandAccepted)
	}
}

func TestFallbackPreferencePersistsAndInvalidChoiceIsRejected(t *testing.T) {
	dir := t.TempDir()
	var out, diagnostics bytes.Buffer
	for _, step := range []struct {
		args    []string
		enabled string
	}{
		{[]string{commandFallback}, testEnabledTrue},
		{[]string{commandFallback, optionOff}, testEnabledFalse},
		{[]string{commandFallback}, testEnabledFalse},
		{[]string{commandFallback, optionOn}, testEnabledTrue},
		{[]string{commandFallback}, testEnabledTrue},
		{[]string{commandFallback, optionOff}, testEnabledFalse},
	} {
		out.Reset()
		args := append([]string{testDataDir, dir}, step.args...)
		if err := run(args, &out, &diagnostics); err != nil || !strings.Contains(out.String(), step.enabled) {
			t.Fatalf(msgFallbackOptInPersistsAndInvalidChoiceIsRejected, step.args, out.String(), err)
		}
	}
	out.Reset()
	if err := run([]string{testDataDir, dir, commandFallback, optionOn}, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{testDataDir, dir, testSystemDns, commandFallback}, &out, &diagnostics); err != nil || !strings.Contains(out.String(), testEnabledFalse) {
		t.Fatalf(msgBaselineInheritedRelayOptIn, out.String(), err)
	}
	if err := run([]string{testDataDir, dir, commandFallback, testAnything}, &out, &diagnostics); err == nil {
		t.Fatal(msgUnknownSettingAccepted)
	}
}

func TestCustomRelayCLI(t *testing.T) {
	const mirrorURL = "https://mirror.example.org/gh/"
	const mirrorTarget = "mirror.example.org:443"
	const mirrorName = "Mirror"
	var called atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Store(r.Method == http.MethodConnect && r.Host == mirrorTarget)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer proxy.Close()
	dir := t.TempDir()
	a, err := app.Open(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	p := a.Preferences()
	endpoint, _ := network.ParseRelayEndpoint(mirrorURL, network.RelayURL)
	choice := (network.RelayChoice{}).Edit(mirrorName, endpoint, false)
	p.Relays = append([]network.RelayChoice{choice}, p.Relays...)
	if err = a.Save(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	ep, _ := network.ParseProxy(proxy.URL)
	if err = a.SaveProxy(t.Context(), app.ProxySettings{Endpoint: ep, Enabled: true}, network.ProxyLogin{}); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if err = run([]string{testDataDir, dir, commandFallback}, &out, &diagnostics); err != nil || !strings.Contains(out.String(), choice.ID) || called.Load() {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err = run([]string{testDataDir, dir, commandRelayTest, choice.ID}, &out, &diagnostics); err == nil || !called.Load() || !strings.Contains(out.String(), choice.ID) {
		t.Fatal(err, out.String())
	}
}

func TestRelayInventoryAndExplicitCheckArguments(t *testing.T) {
	dir := t.TempDir()
	var out, diagnostics bytes.Buffer
	if err := run([]string{testDataDir, dir, commandFallback}, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	var data struct {
		Enabled bool `json:"enabled"`
		Sources []struct {
			ID   string `json:"id"`
			Host string `json:"host"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(out.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if !data.Enabled || len(data.Sources) != singleItem || data.Sources[commandIndex].ID != network.BuiltinRelayID || data.Sources[commandIndex].Host != emptyString || strings.Contains(out.String(), network.RelayID) {
		t.Fatal(data)
	}
	for _, args := range [][]string{{commandRelayTest}, {commandRelayTest, testUnknown}, {commandRelayTest, testGhproxyNet}, {commandRelayTest, testGhproxyNet, testExtra}} {
		out.Reset()
		if err := run(append([]string{testDataDir, dir}, args...), &out, &diagnostics); err == nil {
			t.Fatal(msgInvalidCheckAccepted, args)
		}
	}
}
