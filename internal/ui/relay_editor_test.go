package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	sampleMirrorAddress = "https://mirror.example.org/gh/{path}"
	sampleMirrorName    = "Example mirror"
	sampleQueryTemplate = "https://mirror.example.org/fetch?target={url}"
	sampleQueryKey      = "link"
	sampleInvalidKey    = "bad&name"
	sampleMirrorHost    = "mirror.example.org"
	sampleHTTPSPrefix   = "https://"
	sampleMirrorPrefix  = sampleHTTPSPrefix + sampleMirrorHost + "/gh/"
	msgRelayPreview     = "missing live example or incorrect mirror validation"

	msgRelayNotSaved = "custom relay was not saved independently"
	msgRemovedRelay  = "removed relay lost its history"
)

func TestCustomRelayPrefixOnly(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.openSettings(pageChannels)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyRelayAdd)())
	example, _ := network.ParseRelayEndpoint(relayExample, network.RelayURL)
	if !tt.HasText(example.Preview()) {
		t.Fatal(msgRelayPreview)
	}
	click(t, tt, v.tr(keyRelayAddress)())
	tt.Type(sampleMirrorPrefix)
	tt.Frame()
	ep, _ := network.ParseRelayEndpoint(sampleMirrorPrefix, network.RelayURL)
	if !tt.HasText(ep.Preview()) {
		t.Fatal(msgRelayPreview)
	}
	click(t, tt, v.tr(keyRelayPath)())
	ep.Format = network.RelayPath
	if !tt.HasText(ep.Preview()) {
		t.Fatal(msgRelayPreview)
	}
	click(t, tt, v.tr(keyRelaySave)())
	items := v.prefs.Peek().Relays
	got := items[len(items)-indexStep]
	if got.Name != sampleMirrorHost || got.Endpoint != ep || got.Enabled {
		t.Fatal(msgRelayNotSaved, got)
	}
	click(t, tt, v.tr(keyRelayAdd)())
	click(t, tt, v.tr(keyRelayAddress)())
	tt.Type(githubBaseURL)
	tt.Frame()
	if !tt.HasText(v.tr(keyRelayWrongURL)()) {
		t.Fatal(msgRelayPreview)
	}
}

func TestCustomRelayDuplicateBuiltin(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.openSettings(pageChannels)
	tt.Frame()
	click(t, tt, v.tr(keyRelayAdd)())
	click(t, tt, v.tr(keyRelayAddress)())
	tt.Type(sampleHTTPSPrefix + network.RelayHost)
	tt.Frame()
	if !tt.HasText(v.tr(keyBuiltinDuplicate)()) || tt.HasText(network.RelayName(network.RelayID)) {
		t.Fatal(msgRelayPreview, tt.Texts())
	}
	click(t, tt, v.tr(keyRelayPath)())
	tt.Frame()
	if tt.HasText(v.tr(keyBuiltinDuplicate)()) {
		t.Fatal(msgRelayPreview)
	}
}

func TestCustomRelayQueryParameter(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.openSettings(pageChannels)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyRelayAdd)())
	click(t, tt, v.tr(keyRelayAddress)())
	tt.SetClipboard(sampleQueryTemplate)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	ep, _ := network.ParseRelayEndpoint(sampleQueryTemplate, network.RelayURL)
	if !tt.HasText(ep.Preview()) || !tt.HasText(v.tr(keyRelayQueryKey)()) {
		t.Fatal(msgRelayPreview)
	}
	click(t, tt, v.tr(keyRelayQueryKey)())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(sampleInvalidKey)
	tt.Frame()
	if !tt.HasText(v.tr(keyRelayQueryInvalid)()) {
		t.Fatal(msgRelayPreview)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(sampleQueryKey)
	tt.Frame()
	click(t, tt, v.tr(keyRelayFull)())
	click(t, tt, v.tr(keyRelayQuery)())
	ep.Query = sampleQueryKey
	if !tt.HasText(ep.Preview()) {
		t.Fatal(msgRelayPreview)
	}
	click(t, tt, v.tr(keyRelaySave)())
	items := v.prefs.Peek().Relays
	got := items[len(items)-indexStep]
	if got.Endpoint != ep {
		t.Fatal(msgRelayNotSaved, got)
	}
	click(t, tt, v.tr(keyRelayModify)()+singleSpace+got.Name)
	if !tt.HasText(ep.Preview()) {
		t.Fatal(msgRelayPreview)
	}
}

func TestCustomRelayEditor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			p := v.prefs.Peek()
			p.Language = languageEnglish
			v.prefs.Set(p)
			tt.Resize(testDIP820, testDIP600)
		}
		v.openSettings(pageChannels)
		tt.Frame()
		tt.Advance(time.Second)
		capture := func(key string) {
			if dir := os.Getenv(testStitchPreview); dir != emptyString {
				tt.Frame()
				savePreview(t, filepath.Join(dir, key+hyphen+v.language.Peek()+extPng), tt.Image())
			}
		}
		before := v.prefs.Peek().Relays
		click(t, tt, v.tr(keyRelayAdd)())
		tt.Frame()
		capture(keyRelayAddress)
		click(t, tt, v.tr(keyRelayLabel)())
		tt.Type(sampleMirrorName)
		click(t, tt, v.tr(keyRelayAddress)())
		tt.Type(sampleMirrorAddress)
		tt.Frame()
		capture(keyRelayAdd)
		click(t, tt, v.tr(keyRelayQuery)())
		ep, _ := network.ParseRelayEndpoint(sampleMirrorPrefix, network.RelayQuery)
		if !tt.HasText(ep.Preview()) {
			t.Fatal(msgRelayPreview)
		}
		tt.Advance(time.Second)
		capture(keyRelayQuery)
		click(t, tt, v.tr(keyRelayPath)())
		click(t, tt, v.tr(keyRelaySave)())
		tt.Frame()
		after := v.prefs.Peek().Relays
		if len(after) != len(before)+indexStep {
			t.Fatal(msgRelayNotSaved, after)
		}
		custom := after[len(before)]
		if custom.Enabled || custom.Endpoint.Format != network.RelayPath || !network.IsCustomRelay(custom.ID) || !tt.HasText(sampleMirrorName) {
			t.Fatal(msgRelayNotSaved, custom)
		}
		capture(keyRelayTitle)
		if dark {
			continue
		}
		click(t, tt, sampleMirrorName)
		tt.Frame()
		if c := v.prefs.Peek().Relays[len(before)]; !c.Enabled || c.ID != custom.ID {
			t.Fatal(msgRelayNotSaved, c)
		}
		click(t, tt, v.tr(keyRelayModify)()+singleSpace+sampleMirrorName)
		tt.Frame()
		click(t, tt, v.tr(keyRelayDelete)())
		click(t, tt, v.tr(keyRelayDeleteNow)())
		tt.Frame()
		if len(v.prefs.Peek().Relays) != len(before) || v.taskSource(custom.ID) == emptyString || v.taskSource(custom.ID) == v.taskSource(sourceOfficial) {
			t.Fatal(msgRemovedRelay)
		}
	}
}
