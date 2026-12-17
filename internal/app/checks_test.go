package app

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

func TestLastChecksSurviveRestartAndClear(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	open := func() *App {
		a, err := Open(ctx, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	closeApp := func(a *App) {
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
	a := open()
	if got, err := a.LastChecks(ctx); err != nil || len(got) != emptyCount {
		t.Fatal(got, err)
	}
	at := time.Now()
	items := []network.Check{
		{Host: githubHost, Route: sourceOfficialMapping, IP: test192021, Status: http.StatusOK, At: at, Duration: time.Second, TLS: time.Millisecond, Issuer: testExampleCA, Baseline: &network.Check{Host: githubHost, SyntheticDNS: true, Route: sourceSystemDNS, Error: testContextDeadlineExceededAtExampleInvalid}},
		{Host: network.ArchiveHost, At: at, Error: testConnectionFailedAtExampleInvalid},
	}
	if err := a.SaveChecks(ctx, items); err != nil {
		t.Fatal(err)
	}
	if items[firstIndex].Baseline.Error == codeTimeout || items[secondIndex].Error == codeConnectionFailed {
		t.Fatal(msgLiveChecksMutated)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := a.SaveChecks(canceled, items[:sampleCount1]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	closeApp(a)

	a = open()
	got, err := a.LastChecks(ctx)
	if err != nil || len(got) != wantCount2 {
		t.Fatal(got, err)
	}
	c := got[firstIndex]
	if !c.At.Equal(at) || c.Status != http.StatusOK || c.Route != sourceOfficialMapping || c.IP != test192021 || c.Duration != time.Second || c.TLS != time.Millisecond || c.Issuer != testExampleCA || c.Baseline == nil || !c.Baseline.SyntheticDNS || c.Baseline.Error != codeTimeout || got[secondIndex].Host != network.ArchiveHost || got[secondIndex].Error != codeConnectionFailed {
		t.Fatalf(msgUnexpectedReport, got)
	}
	if err := a.SaveChecks(ctx, nil); err != nil {
		t.Fatal(err)
	}
	closeApp(a)
	a = open()
	defer closeApp(a)
	if got, err := a.LastChecks(ctx); err != nil || len(got) != emptyCount {
		t.Fatal(got, err)
	}
}
