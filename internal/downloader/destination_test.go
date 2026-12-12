package downloader

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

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
