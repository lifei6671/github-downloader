package catalog

import (
	"bytes"
	"context"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	discoveryFixture   = "testdata/discovery.json"
	discoveryRadar     = `{"items":[{"fullName":"Example/Editor","id":100,"htmlUrl":"https://invalid.invalid"}],"nextCursor":null}`
	discoveryPath      = "Example/Editor"
	discoveryExtra     = "editor_2.2_windows_amd64.msi"
	discoveryAlternate = "editor-1.9-windows-amd64.msi"
	discoveryRenamed   = "editor_1.9_windows_amd64.msi"
	discoveryWrong     = "https://me:bad@github.com/example/name"
	discoveryBadInput  = `{"version":1,"mode":"inspect","mode":"replay"}`
	firstLicense       = "MIT"
	shortList          = "[" + latestBody + "]"
	discoveryGraphData = `{"data":{"rateLimit":{"cost":2,"remaining":300},"r0":{"nameWithOwner":"Example/Editor","databaseId":123,"isPrivate":false,"licenseInfo":{"spdxId":"MIT"}},"r1":null},"errors":[{"path":["r1"]}]}`
	discoveryBackup    = "Other/Tool"
	discoveryMeta      = `{"created_at":"2025-11-01T00:00:00Z","id":456,"full_name":"Other/Tool","private":false,"license":{"spdx_id":"MIT"}}`
	discoveryDenied    = "123"
	discoveryNull      = "null"
	discoveryLimit     = 61
	discoveryExtraID   = 60000
	discoveryDelay     = "120"
	unsafeReadme       = "../outside.png"
)

func discoveryExample(t *testing.T) (Tree, DiscoveryInput) {
	_, tree, _ := example(t)
	in, e := ReadDiscovery(bytes.NewReader(file(t, discoveryFixture)))
	if e != nil {
		t.Fatal(e)
	}
	tree.Categories = []Category{{ID: in.Category, Name: in.Category}}
	tree.Packages = nil
	return tree, in
}
func decision(t *testing.T, tree Tree, in DiscoveryInput, want Decision) DiscoveryRow {
	t.Helper()
	r, _, e := tree.Discover(t.Context(), in, nil)
	if e != nil || len(r.Rows) != one || r.Rows[zero].Status != want || r.Requests != zero {
		t.Fatal(e, r)
	}
	return r.Rows[zero]
}
func TestDiscoveryInterrupted(t *testing.T) {
	_, tree, _ := example(t)
	for _, interrupted := range []bool{true, false} {
		queue := []string{parentBody, latestBody, firstBody}
		if !interrupted {
			queue = append(queue, shortList)
		}
		api := &fixtureAPI{queue: queue, code: http.StatusOK}
		samples, err := tree.Packages[zero].Samples(t.Context(), &github.Client{HTTP: api})
		if err != nil || samples.Interrupted != interrupted || !samples.Partial || len(samples.Releases) != one {
			t.Fatal(err, samples)
		}
	}
	if safeMedia(repoLink) || safeMedia(unsafeReadme) {
		t.Fatal(unsafeReadme)
	}
}
func TestDiscoveryProof(t *testing.T) {
	tree, in := discoveryExample(t)
	row := decision(t, tree, in, Eligible)
	p, e := ParsePackage(row.Body)
	if e != nil || len(p.Profiles) != discoveryPages || len(row.Reviews) != total*len(p.Profiles) {
		t.Fatal(e, row.Reviews)
	}
	for _, q := range row.Reviews {
		if len(q.Missing)+len(q.Extra) != zero || !slices.Equal(q.Target, q.Hits) || q.HitIDs[zero] != q.TargetID {
			t.Fatal(q)
		}
	}
	for _, v := range in.Samples[zero].Releases {
		slices.Reverse(v.Assets)
	}
	again := decision(t, tree, in, Eligible)
	if row.Hash != again.Hash || row.Evidence != again.Evidence {
		t.Fatal(again)
	}
	old := in.Samples[zero].Releases[historyExamples]
	for i := range old.Assets {
		if old.Assets[i].Name == discoveryAlternate {
			old.Assets[i].Name = discoveryRenamed
		}
	}
	split := decision(t, tree, in, Eligible)
	if !slices.ContainsFunc(split.Reviews, func(v ProfileReview) bool { return v.Group == discoveryHistoric }) {
		t.Fatal(split.Reviews)
	}
	tree.Packages = []Package{p}
	if decision(t, tree, in, Existing).Body != nil {
		t.Fatal(p)
	}
}
func TestDiscoveryBoundary(t *testing.T) {
	tree, in := discoveryExample(t)
	s := &in.Samples[zero]
	latest := &s.Releases[zero]
	extra := latest.Assets[zero]
	for len(latest.Assets) < discoveryLimit {
		extra.ID = digits(int64(discoveryExtraID + len(latest.Assets)))
		extra.Name = extra.ID
		latest.Assets = append(latest.Assets, extra)
	}
	latest.Assets[discoveryLimit-one].Name = discoveryExtra
	row := decision(t, tree, in, Eligible)
	p, e := ParsePackage(row.Body)
	if e != nil || len(p.Profiles) != one || p.Profiles[zero].Product == s.Repository.Name {
		t.Fatal(e, p)
	}
	latest.Complete = false
	decision(t, tree, in, Deferred)
	latest.Complete = true
	s.Releases = s.Releases[:one]
	decision(t, tree, in, Manual)
	s.License = discoveryNone
	decision(t, tree, in, Manual)
	s.License = firstLicense
	s.Releases = nil
	decision(t, tree, in, Manual)
	in.Browse = true
	if decision(t, tree, in, Manual).Body == nil {
		t.Fatal(in)
	}
	s.Repository.ID = discoveryNull
	decision(t, tree, in, Rejected)
}

type discoveryHTTP struct {
	calls   int
	blocked bool
	license string
}

func (f *discoveryHTTP) Do(*http.Request) (*http.Response, error) { return nil, ErrInvalid }
func (f *discoveryHTTP) Discover(_ context.Context, k network.DiscoveryResource, _ []string) (*http.Response, error) {
	f.calls++
	data := discoveryMeta
	if f.license != empty {
		data = strings.ReplaceAll(data, firstLicense, f.license)
	}
	if k == network.DiscoveryBatch {
		data = discoveryGraphData
	}
	r := &http.Response{Header: http.Header{}, StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(data))}
	if f.blocked {
		r.StatusCode = http.StatusTooManyRequests
		r.Header.Set(hdrRetry, discoveryDelay)
	}
	return r, nil
}

const (
	mitncTestNotice    = "Copyright (c) 2025 Example contributors"
	mitncTestTerms     = "Example license terms"
	mitncTestAmendment = "Extra condition"
)

func TestMITNCRequiresFullText(t *testing.T) {
	want := Digest([]byte(mitncCopyright + discoveryLine + mitncTestTerms))
	if got := licenseFingerprint([]byte(mitncTestNotice + licenseCRLF + mitncTestTerms + licenseCRLF)); got != want {
		t.Fatal(got)
	}
	if got := licenseFingerprint([]byte(mitncTestNotice + discoveryLine + mitncTestTerms + discoveryLine + mitncTestAmendment)); got == want {
		t.Fatal(got)
	}
	tree, in := discoveryExample(t)
	s := &in.Samples[zero]
	s.License = mitncID
	decision(t, tree, in, Manual)
	s.LicenseSHA = want
	row := decision(t, tree, in, Eligible)
	s.LicenseSHA = Digest([]byte(mitncTestAmendment))
	if decision(t, tree, in, Eligible).Evidence == row.Evidence {
		t.Fatal(row.Evidence)
	}
	for _, id := range []string{discoveryNone, mitncID, mitncVersion} {
		fake := &discoveryHTTP{license: id}
		now := time.Now()
		client := &DiscoveryClient{Reader: fake, Now: func() time.Time { now = now.Add(time.Second); return now }}
		req := DiscoveryInput{Version: DiscoveryVersion, Mode: InspectMode, Repositories: []string{discoveryBackup}}
		report, replay, err := tree.Discover(t.Context(), req, client)
		if err != nil || report.Requests != one+one || report.Rows[zero].Status != Manual || replay.Samples[zero].License != discoveryNone {
			t.Fatal(id, err, report)
		}
	}
}

func TestDiscoveryInputs(t *testing.T) {
	tree, _ := discoveryExample(t)
	for _, v := range []string{discoveryRadar, discoveryPath, repoLink + discoveryPath} {
		in, e := ReadDiscovery(strings.NewReader(v))
		if e != nil {
			t.Fatal(e)
		}
		if n, ok := location(in.Repositories[zero]); !ok || n != discoveryPath {
			t.Fatal(n)
		}
	}
	for _, v := range []string{discoveryWrong, discoveryBadInput, strings.Repeat(discoveryPath+discoveryLine, MaxDiscovery+one)} {
		if _, e := ReadDiscovery(strings.NewReader(v)); e == nil {
			t.Fatal(v)
		}
	}
	now := time.Now()
	fake := &discoveryHTTP{}
	client := &DiscoveryClient{Reader: fake, Now: func() time.Time { now = now.Add(time.Second); return now }}
	in := DiscoveryInput{Version: DiscoveryVersion, Mode: InspectMode, Graph: true, Browse: true, Repositories: []string{discoveryPath, discoveryBackup, discoveryPath, discoveryWrong}}
	report, replay, e := tree.Discover(t.Context(), in, client)
	if e != nil || report.Prefetched != one || report.Points != discoveryPages || fake.calls != discoveryPages || report.Rows[zero].ID != discoveryDenied || report.Rows[one].Status != Manual || report.Rows[discoveryPages].Reason != discoveryDuplicate {
		t.Fatal(e, report)
	}
	if !utc(replay.Samples[one].created) || bytes.Contains(marshal(t, replay), []byte(replay.Samples[one].created)) {
		t.Fatal(replay)
	}
	fake.blocked = true
	in.Graph = false
	report, _, e = tree.Discover(t.Context(), in, client)
	if e != nil || report.Cooldown <= now.Unix() || report.Requests != one {
		t.Fatal(e, report)
	}
}
