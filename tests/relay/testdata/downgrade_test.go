// The same harness is compiled against the working tree and the unmodified
// release sources. Only the HTTP boundary is substituted.
package downloader

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	compatibilityDir   = "RELAY_TEST_DIR"
	compatibilityPhase = "RELAY_TEST_PHASE"
	prepareDB          = "prepare"
	recoverDB          = "recover"
	verifyDB           = "verify"
	testReviewed       = "reviewed-compat"
	testStored         = "custom-" + testReviewed
	badRangeCase       = "range"
	oversizeCase       = "oversize"
	digestCase         = "digest"
	resumeCase         = "resume"
)

type compatibilityHTTP struct {
	*http.Client
	phase, scenario, requested string
	official                   bool
	calls                      int
}

func (c *compatibilityHTTP) AssetOrder() network.AssetOrder {
	return network.AssetOrder{network.ThirdParty, network.SystemDNS, network.PreferredIP}
}

func (c *compatibilityHTTP) DoAsset(req *http.Request, p network.AssetPolicy) (*http.Response, string, error) {
	c.calls++
	c.requested, c.official = req.Header.Get(headerRange), p.OfficialOnly
	data, source := testAbcdefghij, sourceOfficial
	res := &http.Response{Request: req, Header: make(http.Header), StatusCode: http.StatusOK}
	if c.phase == prepareDB {
		source = testReviewed
		switch c.scenario {
		case badRangeCase:
			res.StatusCode = http.StatusPartialContent
			res.Header.Set(headerContentRange, testBytes4910)
		case oversizeCase:
			data += testOops
		case digestCase:
			data = testOops + data[fifthIndex:]
		}
	} else if c.scenario == resumeCase {
		res.StatusCode = http.StatusPartialContent
		res.Header.Set(headerContentRange, testBytes4910)
		data = data[fifthIndex:]
	}
	res.ContentLength = int64(len(data))
	res.Body = io.NopCloser(strings.NewReader(data))
	return res, source, nil
}

func TestRelayDowngrade(t *testing.T) {
	for _, scenario := range []string{badRangeCase, oversizeCase, digestCase, resumeCase} {
		t.Run(scenario, func(t *testing.T) {
			ctx, phase := t.Context(), os.Getenv(compatibilityPhase)
			dir := filepath.Join(os.Getenv(compatibilityDir), scenario)
			if os.Getenv(compatibilityDir) == emptyString || !filepath.IsAbs(dir) {
				t.Fatal(dir)
			}
			if err := os.MkdirAll(dir, directoryMode); err != nil {
				t.Fatal(err)
			}
			db, err := store.Open(filepath.Join(dir, databaseFilename))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			client := &compatibilityHTTP{Client: http.DefaultClient, phase: phase, scenario: scenario}
			e, err := New(ctx, db, client)
			if err != nil {
				t.Fatal(err)
			}
			defer e.Shutdown()
			path := filepath.Join(dir, testAssetBin)
			if phase == prepareDB {
				task, err := e.Enqueue(ctx, Resource{URL: urlGithubComORReleasesDownloadV1Data, Size: sampleBytes10, SHA256: digest(testAbcdefghij), DigestSource: sourceOfficialAPI}, path)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == resumeCase {
					task.State, task.Source, task.Committed = StatePaused, testStored, sampleBytes4
					task.PrefixSHA256 = digest(testAbcdefghij[:sampleCount4])
					if err = os.WriteFile(task.TempPath, []byte(testAbcdefghij[:sampleCount4]+testUncommittedGarbage), privateFileMode); err != nil {
						t.Fatal(err)
					}
					if err = e.save(ctx, task); err != nil {
						t.Fatal(err)
					}
					return
				}
				err = e.RunQueued(ctx, task.ID, nil)
				failed := e.Tasks()[firstIndex]
				if err == nil || !failed.OfficialOnly || failed.Source != testStored || failed.Generation != sampleRevision1 {
					t.Fatal(err, failed)
				}
				return
			}
			if len(e.Tasks()) != wantCount1 {
				t.Fatal(e.Tasks())
			}
			task := e.Tasks()[firstIndex]
			resume := scenario == resumeCase
			if phase == recoverDB {
				if task.Source != testStored || task.OfficialOnly == resume || !network.IsRelay(task.Source) {
					t.Fatal(task)
				}
				if err = e.RunQueued(ctx, task.ID, nil); err != nil {
					t.Fatal(err)
				}
				if client.calls != wantCount1 || client.official == resume || resume && client.requested != testBytes4 || !resume && client.requested != emptyString {
					t.Fatal(client)
				}
			} else if phase != verifyDB {
				t.Fatal(phase)
			}
			got := e.Tasks()[firstIndex]
			data, err := os.ReadFile(path)
			if err != nil || string(data) != testAbcdefghij || got.State != StateCompleted || !got.Verified() || got.Source != sourceOfficial || got.FinalSHA256 != digest(testAbcdefghij) || resume && got.Generation != sampleRevision1 || !resume && got.Generation != sampleRevision2 {
				t.Fatal(err, got)
			}
		})
	}
}
