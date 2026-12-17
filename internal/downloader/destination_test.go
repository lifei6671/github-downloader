package downloader

import (
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const automaticFilename = "example.tar.gz"

func TestSameAssetMetadataEditRequiresOfficialEvidence(t *testing.T) {
	original := Resource{URL: fileAppZip, RepositoryID: sampleID1, ReleaseID: sampleID2, AssetID: sampleID3,
		Size: emptyBytes, SHA256: emptyHash(), DigestSource: sourceOfficialAPI, UpdatedAt: sampleV1}
	edited := original
	edited.UpdatedAt = testV2
	if !original.SameAsset(edited) || !edited.SameAsset(original) {
		t.Fatal(edited)
	}
	for _, change := range []func(*Resource){
		func(r *Resource) { r.RepositoryID++ },
		func(r *Resource) { r.ReleaseID = unsetID },
		func(r *Resource) { r.AssetID = unsetID },
		func(r *Resource) { r.Size++ },
		func(r *Resource) { r.Size = unknownSize },
		func(r *Resource) { r.DigestSource = emptyString },
		func(r *Resource) { r.SHA256 = emptyString },
		func(r *Resource) { r.SHA256 = testDigest },
	} {
		other := edited
		change(&other)
		if original.SameAsset(other) || other.SameAsset(original) {
			t.Fatal(other)
		}
	}
}

func TestSelectionReservationsAndIdentity(t *testing.T) {
	e, server, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(testTest)); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4, UpdatedAt: sampleV1}, Name: fileAppZip}
	other := item
	other.Resource.AssetID = sampleID2
	bad := item
	bad.Name = testEscape
	bad.Resource.AssetID = sampleID3
	huge := item
	huge.Resource.Size = math.MaxInt64
	if _, err := e.EnqueueSelection(t.Context(), dir, []Selection{item, huge}); !errors.Is(err, ErrDiskSpace) || len(e.Tasks()) != emptyCount {
		t.Fatal(err, e.Tasks())
	}
	result, err := e.EnqueueBatch(t.Context(), dir, []Selection{item, bad, item, other})
	added := result.Added
	if result.Skipped != wantCount1 || len(result.Failed) != singleItem || result.Failed[firstIndex].Resource.AssetID != sampleID3 {
		t.Fatal(result)
	}
	if retry, err := e.EnqueueBatch(t.Context(), dir, result.Failed); err == nil || len(retry.Added) != emptyCount || len(e.Tasks()) != wantCount2 {
		t.Fatal(retry, err)
	}
	if err == nil || len(added) != wantCount2 || added[firstIndex].Path == added[secondIndex].Path || added[secondIndex].Resource.AssetID != sampleID2 {
		t.Fatal(added, err)
	}
	if err := e.RunQueued(t.Context(), added[firstIndex].ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item, other}); err != nil || len(got) != emptyCount {
		t.Fatal(got, err)
	}
	if err := os.Remove(added[firstIndex].Path); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, sampleCount2)
	for range sampleCount2 {
		go func() {
			got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item})
			if err != nil {
				t.Error(err)
			}
			done <- len(got)
		}()
	}
	if count := <-done + <-done; count != wantCount1 {
		t.Fatal(count)
	}
	item.Resource.UpdatedAt = testV2
	if got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item}); err != nil || len(got) != singleItem {
		t.Fatal(got, err)
	}
}

func TestCancelSnapshot(t *testing.T) {
	e, server, _ := fixture(t, http.NotFound)
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4, UpdatedAt: sampleV1}, Name: fileAppZip}
	added, err := e.EnqueueSelection(t.Context(), t.TempDir(), []Selection{item})
	if err != nil {
		t.Fatal(err)
	}
	shown := added[firstIndex]
	stale := shown
	stale.Generation++
	if err := e.CancelSnapshot(t.Context(), stale); err != nil || e.Tasks()[firstIndex].State != shown.State {
		t.Fatal(err, e.Tasks())
	}
	stale = shown
	stale.State = StatePaused
	if err := e.CancelSnapshot(t.Context(), stale); err != nil || e.Tasks()[firstIndex].State != shown.State {
		t.Fatal(err, e.Tasks())
	}
	shown.State = StateDownloading
	live := shown
	live.Transferred = sampleCount1
	if err := e.save(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(shown.TempPath, sampleOccupied), directoryMode); err != nil {
		t.Fatal(err)
	}
	if err := e.CancelSnapshot(t.Context(), shown); !errors.Is(err, ErrCancelCleanup) || e.Tasks()[firstIndex].State != StateCanceled {
		t.Fatal(err, e.Tasks())
	}
	if err := e.CancelSnapshot(t.Context(), shown); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(shown.TempPath, sampleOccupied)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(shown.TempPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shown.TempPath, []byte(testX), privateFileMode); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(t.Context(), e.db, e.http)
	if err != nil || reopened.Tasks()[firstIndex].Error != emptyString {
		t.Fatal(err)
	}
	if _, err := os.Stat(shown.TempPath); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestAutomaticDestinations(t *testing.T) {
	e, server, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(testTest)); err != nil {
			t.Error(err)
		}
	})
	r := Resource{URL: server.URL, Size: sampleBytes4}
	dir := filepath.Join(t.TempDir(), applicationName)
	for _, bad := range []string{emptyString, parentDir, testEscape, testAB, testAB2, testAB3, testTrailing, testA} {
		if _, err := e.EnqueueIn(t.Context(), r, dir, bad); err == nil {
			t.Fatalf(msgAccepted, bad)
		}
	}
	first, err := e.EnqueueIn(t.Context(), r, dir, automaticFilename)
	if err != nil {
		t.Fatal(err)
	}
	if first.Path != filepath.Join(dir, automaticFilename) {
		t.Fatal(first.Path)
	}
	if err := e.RunQueued(t.Context(), first.ID, nil); err != nil {
		t.Fatal(err)
	}
	results := make(chan string, sampleCount2)
	for range sampleCount2 {
		go func() {
			task, err := e.EnqueueIn(t.Context(), r, dir, automaticFilename)
			if err != nil {
				t.Error(err)
			}
			results <- filepath.Base(task.Path)
		}()
	}
	names := map[string]bool{<-results: true, <-results: true}
	if !names[testExample1TarGz] || !names[testExample2TarGz] {
		t.Fatal(names)
	}
	if data, err := os.ReadFile(first.Path); err != nil || string(data) != testTest {
		t.Fatalf(msgExistingFileChanged, data, err)
	}
}

const (
	fileAppZip     = "app.zip"
	sampleOccupied = "occupied"
	sampleV1       = "v1"
)
