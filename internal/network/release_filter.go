package network

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	releaseFilterEndpoint = discoveryHost + discoveryGraph
	ReleaseFilterAlias    = "r%d"
	releaseFilterNode     = ReleaseFilterAlias + ":repository(owner:%q,name:%q){databaseId nameWithOwner visibility releases(first:20%s){nodes{isDraft releaseAssets(first:1){totalCount}} pageInfo{hasNextPage endCursor}}} "
	filterAfter           = ",after:"
	maxFilterCursor       = 512
)

// ReleaseFilterTarget only selects a repository and a position in its release list.
type ReleaseFilterTarget struct {
	Path, After string
}

type filterDocument struct{}
type graphRequest struct{}

// ReleaseFilterRequest authorizes a single fixed read. Neither the account
// caller nor an opaque pagination cursor can supply GraphQL syntax.
func ReleaseFilterRequest(ctx context.Context, targets []ReleaseFilterTarget) (context.Context, string, error) {
	if len(targets) == emptyCount || len(targets) > SearchPageSize {
		return ctx, emptyString, ErrAccountEndpoint
	}
	var doc strings.Builder
	doc.WriteString(discoveryQuery)
	for i, t := range targets {
		owner, repo, _ := strings.Cut(t.Path, slash)
		if !discoveryRepoRE.MatchString(t.Path) || repo == dot || repo == parentDir || len(t.After) > maxFilterCursor {
			return ctx, emptyString, ErrAccountEndpoint
		}
		var after string
		if t.After != emptyString {
			cursor, err := json.Marshal(t.After)
			if err != nil {
				return ctx, emptyString, err
			}
			after = filterAfter + string(cursor)
		}
		fmt.Fprintf(&doc, releaseFilterNode, i, owner, repo, after)
	}
	data, err := json.Marshal(struct {
		Query string `json:"query"`
	}{doc.String() + discoveryEnd})
	if err != nil {
		return ctx, emptyString, err
	}
	return context.WithValue(ctx, filterDocument{}, string(data)), releaseFilterEndpoint, nil
}
