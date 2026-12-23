package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	SearchPageSize     = network.SearchPageSize
	SearchMaxPage      = network.SearchMaxPage
	SearchStarsUnknown = -1

	searchDescriptionLimit = 500
	searchLanguageLimit    = 64
	searchSpace            = ' '
	searchPageKey          = "page"
	errMsgSearchResponse   = "invalid GitHub repository search response"
)

var ErrSearchResponse = errors.New(errMsgSearchResponse)

// SearchResult contains display fields only. A release or an asset URL must
// come from a separate identity-checked lookup after the user chooses a row.
type SearchResult struct {
	ID                                 int64
	Owner, Repo, Description, Language string
	Stars                              int
	PushedAt                           time.Time
	Archived, Fork                     bool
}

// SearchPage.More describes the remote list, including at the local page cap.
type SearchPage struct {
	Items         []SearchResult
	Total         int
	More, Partial bool
}

// SearchRepositories fetches one page and never follows a link from the server.
func (c *Client) SearchRepositories(ctx context.Context, term string, page int) (SearchPage, error) {
	return c.SearchRepositoriesFor(ctx, term, page, c.account())
}

// SearchRepositoriesFor keeps the account used to create a queued search's
// cache key all the way through transport dispatch and result acceptance.
func (c *Client) SearchRepositoriesFor(ctx context.Context, term string, page int, account auth.Snapshot) (result SearchPage, err error) {
	endpoint, err := network.RepositorySearchURL(term, page)
	if err != nil {
		return SearchPage{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	current := func() bool {
		now := c.account()
		return now.Active == account.Active && now.Generation == account.Generation && now.ID == account.ID
	}
	if !current() {
		return SearchPage{}, auth.ErrChanged
	}
	if account.Active {
		bound, stop := c.Account.Bind(ctx, account.Generation)
		defer stop()
		ctx = bound
	}
	req, err := apiRequest(network.FirstHop(ctx), endpoint)
	if err != nil {
		return SearchPage{}, network.ErrAccountEndpoint
	}
	res, err := c.rest(req, account)
	if err != nil {
		if errors.Is(err, network.ErrSearchSize) {
			return SearchPage{}, ErrSearchResponse
		}
		// url.Error embeds the full query. Keep only its transport cause.
		var target *url.Error
		if errors.As(err, &target) {
			err = target.Err
		}
		return SearchPage{}, err
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if err = network.CheckSearchStatus(res); err != nil {
		return SearchPage{}, err
	}
	if res.StatusCode != http.StatusOK {
		return SearchPage{}, ErrSearchResponse
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(network.MetadataResponseLimit)+responseOverflowByte))
	if err != nil {
		return SearchPage{}, err
	}
	if len(data) > int(network.MetadataResponseLimit) {
		return SearchPage{}, ErrSearchResponse
	}
	result, err = decodeSearch(data, req.URL, res.Header.Values(previewLinkHeader), page)
	if !current() {
		return SearchPage{}, auth.ErrChanged
	}
	if ctx.Err() != nil {
		return SearchPage{}, ctx.Err()
	}
	return result, err
}

func decodeSearch(data []byte, endpoint *url.URL, links []string, page int) (SearchPage, error) {
	var list struct {
		Total      *int              `json:"total_count"`
		Incomplete *bool             `json:"incomplete_results"`
		Items      []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(data, &list) != nil || list.Total == nil || *list.Total < emptyCount ||
		list.Incomplete == nil || list.Items == nil || len(list.Items) > SearchPageSize {
		return SearchPage{}, ErrSearchResponse
	}
	result := SearchPage{Total: *list.Total, Partial: *list.Incomplete}
	seen := make(map[int64]bool)
	for _, raw := range list.Items {
		var row struct {
			publicRepository
			Owner    struct{ Login string }
			Name     string
			PushedAt time.Time `json:"pushed_at"`
			Fork     bool
		}
		if json.Unmarshal(raw, &row) != nil || !row.public() || row.ID <= unsetID ||
			!validRepo(row.Owner.Login, row.Name) || !strings.EqualFold(row.Owner.Login+slash+row.Name, row.FullName) ||
			row.Stars != nil && *row.Stars < emptyCount {
			result.Partial = true
			continue
		}
		if seen[row.ID] {
			continue
		}
		seen[row.ID] = true
		stars := SearchStarsUnknown
		if row.Stars != nil {
			stars = int(*row.Stars)
		}
		result.Items = append(result.Items, SearchResult{
			ID: row.ID, Owner: row.Owner.Login, Repo: row.Name, Stars: stars,
			Description: searchText(row.Description, searchDescriptionLimit),
			Language:    searchText(row.Language, searchLanguageLimit),
			PushedAt:    row.PushedAt, Archived: row.Archived, Fork: row.Fork,
		})
	}
	if len(list.Items) != emptyCount && len(result.Items) == emptyCount {
		return SearchPage{}, ErrSearchResponse
	}
	if len(links) == emptyCount {
		result.More = len(list.Items) == SearchPageSize && result.Total > page*SearchPageSize
	} else {
		result.More = searchNext(endpoint, links, page)
	}
	return result, nil
}

func searchText(s string, limit int) string {
	var out strings.Builder
	for _, r := range s {
		if limit == emptyCount {
			break
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			r = searchSpace
		}
		out.WriteRune(r)
		limit--
	}
	return strings.TrimSpace(out.String())
}

// Match the next page of this exact search. GitHub can reorder parameters
// and use a different percent encoding in its pagination headers.
func searchNext(endpoint *url.URL, links []string, page int) bool {
	next := *endpoint
	query := next.Query()
	query.Set(searchPageKey, strconv.Itoa(page+pageStep))
	next.RawQuery = query.Encode()
	for _, header := range links {
		for _, part := range strings.Split(header, linkStart) {
			raw, rel, ok := strings.Cut(part, linkDelimiter)
			if !ok || strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rel), linkSeparator)) != nextReleaseLink {
				continue
			}
			u, err := url.Parse(raw)
			if err != nil {
				continue
			}
			params, err := url.ParseQuery(u.RawQuery)
			if err == nil {
				u.RawQuery = params.Encode()
				if u.String() == next.String() {
					return true
				}
			}
		}
	}
	return false
}
