package app

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestDiagnosticLogRotationAndPrivacy(t *testing.T) {
	a, err := Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	p := a.Preferences()
	p.Directory = a.dataDir
	if err = a.Save(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(a.DiagnosticSummary(test010), p.Directory) {
		t.Fatal(msgUserPathInDiagnostics)
	}
	a.RecordEvent(testCheckUpdate, errors.Join(&network.StatusError{Status: http.StatusNotFound}, errors.New(urlExampleOrgSecretPrivate)))
	path := filepath.Join(a.LogDirectory(), pathDesktopLog)
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), testSecret) || !strings.Contains(string(data), testHttp404) {
		t.Fatal(err, string(data))
	}
	for i := firstIndex; i < wantCount2; i++ {
		if err := os.Truncate(path, logLimit); err != nil {
			t.Fatal(err)
		}
		a.RecordEvent(testStartup, nil)
		if info, err := os.Stat(path + ext1); err != nil || info.Size() != logLimit {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || info.Size() >= logLimit {
			t.Fatal(msgNotRotated, err)
		}
	}
}

func TestLocalUsageCountsOnlyExistingDistinctFiles(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	path := filepath.Join(dir, testAsset)
	if err = os.WriteFile(path, []byte(testDisk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	for id, p := range map[string]string{testA: path, testB: path, testC: path + testMissing} {
		if err := a.Store.RecordDownload(t.Context(), testORepo, sampleCount1, store.History{TaskID: id, Path: p, Size: sampleBytes1234, Tag: testV1, CompletedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	u, err := a.LocalUsage(t.Context())
	if err != nil || u.Files != wantCount4 || u.Missing != wantCount1 {
		t.Fatal(u, err)
	}
}
