package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	testRemovedID     = "reviewed-removed"
	testRemovedHost   = "removed.invalid"
	testCustomRelayID = "custom-example"
	testCustomHost    = "custom.invalid"
	testWrappedError  = "%s %s %w"
	msgPrivateDetails = "private relay details in command output"
	msgRelayToggle    = "wrong relay selection"
)

func TestRelayVisibleOutputAndHistory(t *testing.T) {
	task := downloader.Task{Source: network.StoredRelayID(testRemovedID), PrefixSource: testRemovedID, Validator: testRemovedHost}
	task.RelayRound.Groups[commandIndex] = network.RelayID
	items := []downloader.Task{task}
	projected := visibleTasks(items)
	if items[commandIndex] != task || projected[commandIndex].Source != network.BuiltinRelayID {
		t.Fatal(msgPrivateDetails, items, projected)
	}
	data, err := json.Marshal(projected)
	if err != nil || bytes.Contains(data, []byte(network.RelayID)) || bytes.Contains(data, []byte(testRemovedHost)) || bytes.Contains(data, []byte(testRemovedID)) {
		t.Fatal(msgPrivateDetails, string(data), err)
	}
	diagnostics := visibleDiagnostics([]network.Observation{
		{Host: network.RelayHost, IP: test8888, RelayID: network.RelayID},
		{Host: testRemovedHost, IP: test8888, RelayID: testRemovedID},
		{Host: testCustomHost, IP: test8888, RelayID: testCustomRelayID},
	})
	if len(diagnostics) != singleArgCount || diagnostics[commandIndex].Route != network.BuiltinRelayID || diagnostics[commandIndex].Host != emptyString || diagnostics[commandIndex].IP != emptyString || diagnostics[firstArgIndex].Host != testCustomHost {
		t.Fatal(msgPrivateDetails, diagnostics)
	}
	cause := errors.Join(errors.New(network.RelayHost), &net.DNSError{Name: testRemovedHost})
	if reason := downloader.PublicTaskReason(fmt.Errorf(testWrappedError, testRemovedID, test8888, cause)); reason != downloader.ReasonDNS {
		t.Fatal(msgPrivateDetails, reason)
	}
}

func TestRelayGroupCommandsAndLegacyTest(t *testing.T) {
	dir := t.TempDir()
	var out, diagnostics bytes.Buffer
	call := func(args ...string) error {
		out.Reset()
		diagnostics.Reset()
		return run(append([]string{testDataDir, dir}, args...), &out, &diagnostics)
	}
	for _, id := range []string{network.RelayID, testRemovedID, network.StoredRelayID(testRemovedID)} {
		if err := call(commandRelayTest, id); err == nil || err.Error() != locales.T(languageChinese, keyCliRelayMigrated) || out.Len() != emptyCount || diagnostics.Len() != emptyCount {
			t.Fatal(msgPrivateDetails, err, out.String())
		}
	}
	for _, step := range []struct {
		args          []string
		master, group bool
	}{
		{[]string{commandRelayBuiltin}, true, true},
		{[]string{commandRelayBuiltin, optionOff}, true, false},
		{[]string{commandFallback, optionOff}, false, false},
		{[]string{commandRelayBuiltin, optionOn}, false, true},
		{[]string{commandFallback, optionOn}, true, true},
	} {
		if err := call(step.args...); err != nil {
			t.Fatal(err)
		}
		var view struct {
			Enabled, Updates bool
			Sources          []network.RelayStatus
		}
		if err := json.Unmarshal(out.Bytes(), &view); err != nil || view.Enabled != step.master || view.Updates != (step.master && step.group) || len(view.Sources) != singleItem || view.Sources[commandIndex].Enabled != step.group || strings.Contains(out.String(), network.RelayID) {
			t.Fatal(msgRelayToggle, err, step.args, out.String())
		}
	}
}
