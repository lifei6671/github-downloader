package downloader

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const sampleCatalogOrigin = "github:10"

func TestCatalogDigests(t *testing.T) {
	for _, tc := range []struct {
		official, expected string
		accept             bool
	}{
		{emptyString, emptyString, true}, {digest(testData), emptyString, true}, {emptyString, digest(testData), true}, {digest(testData), digest(testData), true}, {digest(testData), digest(testEvil), false}, {emptyString, digest(testEvil), false}, {digest(testEvil), digest(testEvil), false},
	} {
		e, s, path := fixture(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(testData)) })
		ctx := t.Context()
		choice := Selection{CatalogOrigin: sampleCatalogOrigin, ExpectedSHA256: tc.expected, Name: filepath.Base(path), Resource: Resource{URL: s.URL, Size: sampleBytes4, SHA256: tc.official, AssetID: sampleID1, DigestSource: sourceOfficialAPI}}
		result, err := e.EnqueueBatch(ctx, filepath.Dir(path), []Selection{choice, choice})
		if tc.official != emptyString && tc.expected != emptyString && tc.official != tc.expected {
			if err == nil || len(result.Added) != emptyCount {
				t.Fatal(result, err)
			}
			continue
		}
		if err != nil || len(result.Added) != singleItem {
			t.Fatal(result, err)
		}
		task := result.Added[firstIndex]
		if tc.expected != emptyString {
			other := choice
			other.ExpectedSHA256 = digest(testEvil)
			if tc.expected != other.ExpectedSHA256 {
				if _, err = e.EnqueueBatch(ctx, filepath.Dir(path), []Selection{other}); err == nil {
					t.Fatal(other)
				}
			}
		}
		if err = e.RunQueued(ctx, task.ID, nil); (err == nil) != tc.accept {
			t.Fatal(tc, err)
		}
		if !tc.accept {
			if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			continue
		}
		loaded, err := New(ctx, e.db, s.Client())
		if err != nil {
			t.Fatal(err)
		}
		got := loaded.Tasks()[firstIndex]
		loaded.Shutdown()
		if got.CatalogOrigin != sampleCatalogOrigin || got.ExpectedSHA256 != tc.expected || got.Verified() != (tc.official != emptyString) || got.CatalogVerified() != (tc.expected != emptyString) {
			t.Fatal(got)
		}
		if tc.expected != emptyString {
			if err = os.WriteFile(path, []byte(testEvil), privateFileMode); err != nil {
				t.Fatal(err)
			}
			if _, err = e.EnqueueBatch(ctx, filepath.Dir(path), []Selection{choice}); err == nil {
				t.Fatal(choice)
			}
		}
	}
}
func TestCatalogRecoverLock(t *testing.T) {
	e, s, path := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error(msgRecoveryShouldNotAccessNetwork) })
	ctx := t.Context()
	task, err := e.Enqueue(ctx, Resource{URL: s.URL, Size: sampleBytes4}, path)
	if err != nil {
		t.Fatal(err)
	}
	task.CatalogOrigin = sampleCatalogOrigin
	task.ExpectedSHA256 = digest(testEvil)
	task.State = StateFinalizing
	task.FinalSHA256 = digest(testData)
	task.Committed = sampleBytes4
	if err = os.WriteFile(task.TempPath, []byte(testData), privateFileMode); err != nil {
		t.Fatal(err)
	}
	if err = e.save(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err = e.Run(ctx, task.ID, nil); err == nil {
		t.Fatal(task)
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
