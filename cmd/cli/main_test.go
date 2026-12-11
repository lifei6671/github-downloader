package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestLocalCommandsAndCandidateValidation(t *testing.T) {
	var out, diagnostics bytes.Buffer
	dir := t.TempDir()
	if err := run([]string{"--data-dir", dir, "tasks"}, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"--data-dir", dir, "candidate", "github.com", "8.8.8.8"}, &out, &diagnostics); err != nil || !strings.Contains(out.String(), "1h") {
		t.Fatalf("candidate: %s %v", out.String(), err)
	}
	if err := run([]string{"--data-dir", dir, "candidate", "github.com", "198.18.0.1"}, &out, &diagnostics); err == nil {
		t.Fatal("fake IP accepted")
	}
	if err := run(nil, &out, &diagnostics); err == nil {
		t.Fatal("missing command accepted")
	}
}

func TestFallbackOptInPersistsAndInvalidChoiceIsRejected(t *testing.T) {
	dir := t.TempDir()
	var out, diagnostics bytes.Buffer
	for _, step := range []struct {
		args    []string
		enabled string
	}{
		{[]string{"fallback"}, `"enabled": false`},
		{[]string{"fallback", "on"}, `"enabled": true`},
		{[]string{"fallback"}, `"enabled": true`},
		{[]string{"fallback", "off"}, `"enabled": false`},
	} {
		out.Reset()
		args := append([]string{"--data-dir", dir}, step.args...)
		if err := run(args, &out, &diagnostics); err != nil || !strings.Contains(out.String(), step.enabled) {
			t.Fatalf("%v: %s %v", step.args, out.String(), err)
		}
	}
	out.Reset()
	if err := run([]string{"--data-dir", dir, "fallback", "on"}, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"--data-dir", dir, "--system-dns", "fallback"}, &out, &diagnostics); err != nil || !strings.Contains(out.String(), `"enabled": false`) {
		t.Fatalf("baseline inherited relay opt-in: %s %v", out.String(), err)
	}
	if err := run([]string{"--data-dir", dir, "fallback", "anything"}, &out, &diagnostics); err == nil {
		t.Fatal("unknown setting accepted")
	}
}

func TestRelayInventoryAndExplicitCheckArguments(t *testing.T) {
	dir := t.TempDir()
	var out, diagnostics bytes.Buffer
	if err := run([]string{"--data-dir", dir, "fallback"}, &out, &diagnostics); err != nil {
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
	if data.Enabled || len(data.Sources) != 4 || data.Sources[3].ID != "ghproxy-net" {
		t.Fatal(data)
	}
	for _, args := range [][]string{{"relay-test"}, {"relay-test", "unknown"}, {"relay-test", "ghproxy-net", "extra"}} {
		out.Reset()
		if err := run(append([]string{"--data-dir", dir}, args...), &out, &diagnostics); err == nil {
			t.Fatal("invalid check accepted", args)
		}
	}
}
