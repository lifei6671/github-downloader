package downloader

import (
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestSelectionReservationsAndIdentity(t *testing.T) {
	e, server, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(testTest)); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	item := Selection{Resource: Resource{URL: server.URL, AssetID: 1, Size: 4, UpdatedAt: "v1"}, Name: "app.zip"}
	other := item
	other.Resource.AssetID = 2
	bad := item
	bad.Name = testEscape
	bad.Resource.AssetID = 3
	huge := item
	huge.Resource.Size = math.MaxInt64
	if _, err := e.EnqueueSelection(t.Context(), dir, []Selection{item, huge}); !errors.Is(err, ErrDiskSpace) || len(e.Tasks()) != 0 {
		t.Fatal(err, e.Tasks())
	}
	added, err := e.EnqueueSelection(t.Context(), dir, []Selection{item, bad, item, other})
	if err == nil || len(added) != 2 || added[0].Path == added[1].Path || added[1].Resource.AssetID != 2 {
		t.Fatal(added, err)
	}
	if err := e.RunQueued(t.Context(), added[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item, other}); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if err := os.Remove(added[0].Path); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 2)
	for range 2 {
		go func() {
			got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item})
			if err != nil {
				t.Error(err)
			}
			done <- len(got)
		}()
	}
	if count := <-done + <-done; count != 1 {
		t.Fatal(count)
	}
	item.Resource.UpdatedAt = "v2"
	if got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item}); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
}

func TestAutomaticDestinations(t *testing.T) {
	e, server, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(testTest)); err != nil {
			t.Error(err)
		}
	})
	r := Resource{URL: server.URL, Size: 4}
	dir := filepath.Join(t.TempDir(), applicationName)
	for _, bad := range []string{emptyString, parentDir, testEscape, testAB, testAB2, testAB3, testTrailing, testA} {
		if _, err := e.EnqueueIn(t.Context(), r, dir, bad); err == nil {
			t.Fatalf(msgAccepted, bad)
		}
	}
	const name = "example.tar.gz"
	first, err := e.EnqueueIn(t.Context(), r, dir, name)
	if err != nil {
		t.Fatal(err)
	}
	if first.Path != filepath.Join(dir, name) {
		t.Fatal(first.Path)
	}
	if err := e.RunQueued(t.Context(), first.ID, nil); err != nil {
		t.Fatal(err)
	}
	results := make(chan string, 2)
	for range 2 {
		go func() {
			task, err := e.EnqueueIn(t.Context(), r, dir, name)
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
