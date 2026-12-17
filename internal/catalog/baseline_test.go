package catalog_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	baseOwner  = "demo"
	baseRepo   = "editor"
	baseLatest = "/releases/latest"
	baseStable = `{"id":7,"tag_name":"v2.0","published_at":"2026-01-01T00:00:00Z","prerelease":false}`
	baseList   = `[{"id":9,"tag_name":"v3.0-beta","published_at":"2026-03-01T00:00:00Z","prerelease":true},{"id":8,"tag_name":"v2.5","published_at":"2026-02-01T00:00:00Z"},` + baseStable + `]`
	baseRules  = `[{"rule_id":"archive","enabled":true,"extension":"zip","match_policy":"unique"},{"rule_id":"win","enabled":true,"os":"windows","match_policy":"all"},{"rule_id":"mac","enabled":true,"extension":"dmg","match_policy":"unique"}]`
	baseFiles  = `[{"id":21,"name":"editor-v2.0-win-x64.zip","size":123,"state":"uploaded"},{"id":22,"name":"editor-v2.0-darwin-x64.zip","size":456,"state":"uploaded"}]`
	latestID   = 7
	mixedID    = 9
	selectedID = 21
	replacedID = 23
	fileBytes  = 123
	oneHit     = 1
	twoHits    = 2
	first      = 0
	second     = 1
)

type baseHTTP struct{}

func (baseHTTP) Do(req *http.Request) (*http.Response, error) {
	body := baseList
	if strings.HasSuffix(req.URL.Path, baseLatest) {
		body = baseStable
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}
func TestClientBaseline(t *testing.T) {
	c := github.Client{HTTP: baseHTTP{}}
	for mixed, id := range map[bool]int64{false: latestID, true: mixedID} {
		release, err := c.Latest(t.Context(), baseOwner, baseRepo, mixed)
		if err != nil || release.ID != id {
			t.Fatal(release, err)
		}
	}
	var files []github.Asset
	var rules []assetmatch.Rule
	if err := json.Unmarshal([]byte(baseFiles), &files); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(baseRules), &rules); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{selectedID, replacedID} {
		files[first].ID = id
		p, e := assetmatch.MatchSubscription(github.Release{Assets: files}, rules, true)
		if e != nil || !p.Complete || p.Count != oneHit || p.Bytes != fileBytes || len(p.Matches) != twoHits || len(p.Matches[first].Conflicts) != oneHit || len(p.Matches[second].Conflicts) != oneHit || p.Matches[second].Asset.ID != id || len(p.Matches[second].Rules) != oneHit || p.Matches[second].Rules[first] != rules[second].ID || len(p.Unmatched) != oneHit {
			t.Fatal(p, e)
		}
	}
}
