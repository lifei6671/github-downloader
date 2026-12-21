package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	proxyHostSample = "127.0.0.2"
	proxyPortSample = "1080"
	msgProxyOrder   = "proxy changed direct order or showed the wrong route"
	msgProxyDraft   = "opening proxy settings changed the active exit"
)

func TestProxyPasteAndSave(t *testing.T) {
	const sampleProxyURL = "socks5://" + proxyHostSample + ":" + proxyPortSample
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.app, v.ctx = a, t.Context()
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	v.report = func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	v.openSettings(keyNetwork)
	tt.Frame()
	click(t, tt, v.tr(keyProxyConfigure)())
	click(t, tt, v.tr(keyProxyHost)())
	tt.SetClipboard(sampleProxyURL)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	click(t, tt, v.tr(keyProxyEnable)())
	click(t, tt, v.tr(keyProxySave)())
	saved, bad := a.ProxySettings()
	if bad || !saved.Enabled || !a.Network.ProxyEnabled() || saved.Endpoint.Scheme != network.ProxySOCKS5 || saved.Endpoint.Port != proxyPortSample || saved.Endpoint.Host != proxyHostSample || v.mapping.Peek() {
		t.Fatal(msgProxyDraft, saved)
	}
	click(t, tt, v.tr(keyProxyConfigure)())
	click(t, tt, v.tr(keyProxyScheme)())
	click(t, tt, strings.ToUpper(string(network.ProxyHTTPS)))
	click(t, tt, v.tr(keyProxySave)())
	saved, bad = a.ProxySettings()
	if bad || saved.Endpoint != (network.ProxyEndpoint{Scheme: network.ProxyHTTPS, Host: proxyHostSample, Port: proxyPortSample}) {
		t.Fatal(msgProxyDraft, saved)
	}
	click(t, tt, v.tr(keyProxyConfigure)())
	click(t, tt, v.tr(keyProxyClear)())
	if v.proxyActive() || !v.mapping.Peek() || a.Network.ProxyEnabled() {
		t.Fatal(msgProxyOrder)
	}
}

func TestProxyDefaults(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.openSettings(keyNetwork)
	tt.Frame()
	click(t, tt, v.tr(keyProxyConfigure)())
	readField := func(key string) string {
		click(t, tt, v.tr(key)())
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		return tt.Clipboard()
	}
	if readField(keyProxyHost) != defaultProxyHost || readField(keyProxyPort) != defaultProxyPort || !tt.HasText(v.tr(keyProxyHTTPHint)()) {
		t.Fatal(msgProxyDraft)
	}
	tt.Key(noModifiers, ui.KeyBackspace)
	tt.Frame()
	click(t, tt, v.tr(keyProxyScheme)())
	click(t, tt, strings.ToUpper(string(network.ProxySOCKS5)))
	if readField(keyProxyPort) != defaultProxyPort || !tt.HasText(v.tr(keyProxySOCKSHint)()) || v.proxyActive() {
		t.Fatal(msgProxyDraft)
	}
	click(t, tt, v.tr(keyCancel)())
	if v.proxy.Peek() != (app.ProxySettings{}) {
		t.Fatal(msgProxyDraft)
	}
}

func TestProxySettings(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
		}
		v.page.Set(pageSettings)
		v.settingsTab.Set(keyNetwork)
		tt.Frame()
		tt.Frame()
		click(t, tt, v.tr(keyProxyConfigure)())
		if dark {
			click(t, tt, v.tr(keyProxyLogin)())
		}
		tt.Frame()
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			savePreview(t, filepath.Join(dir, keyProxy+hyphen+v.language.Peek()+extPng), tt.Image())
		}
		if v.proxyActive() {
			t.Fatal(msgProxyDraft)
		}
		click(t, tt, v.tr(keyCancel)())
		order := v.prefs.Peek().AssetOrder
		v.proxy.Set(app.ProxySettings{Enabled: true, Endpoint: network.ProxyEndpoint{Scheme: network.ProxyHTTP, Host: proxyHostSample, Port: proxyPortSample}})
		v.mapping.Set(false)
		v.fallback.Set(false)
		if v.downloadPath() != v.tr(keyProxyOfficial)() {
			t.Fatal(msgProxyOrder)
		}
		for _, tab := range []string{pageIPs, pageChannels} {
			v.settingsTab.Set(tab)
			tt.Frame()
		}
		v.page.Set(pageOverview)
		tt.Frame()
		v.proxy.Set(app.ProxySettings{})
		v.mapping.Set(true)
		tt.Frame()
		if v.prefs.Peek().AssetOrder != order {
			t.Fatal(msgProxyOrder)
		}
	}
}
