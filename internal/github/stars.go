package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

var (
	ErrStarUser     = errors.New(errMsgUsername)
	ErrStarResponse = errors.New(errMsgStarResponse)
	ErrStarPage     = errors.New(errMsgStarPagination)
	ErrStarLimit    = errors.New(errMsgStarLimit)
	loginName       = regexp.MustCompile(usernamePattern)
)

func StarUser(input string) (string, error) {
	name := strings.TrimSpace(input)
	if strings.HasPrefix(name, githubBaseURL) {
		name = strings.TrimSuffix(strings.TrimPrefix(name, githubBaseURL), slash)
	}
	if !loginName.MatchString(name) || strings.Contains(name, consecutiveHyphens) {
		return emptyString, ErrStarUser
	}
	return name, nil
}

type Star struct {
	Repository
	StarredAt time.Time
	Fork      bool
}

// StarSource pins the account generation for a single sequential preview.
// A named public feed always uses the anonymous client.
type StarSource struct {
	client      *Client
	login, path string
	generation  uint64
	id          int64
}

func (c *Client) StarSource(input string, mine bool) (*StarSource, error) {
	if mine {
		a := c.account()
		if !a.Active {
			return nil, auth.ErrReconnect
		}
		return &StarSource{client: c, path: ownStarsPath, id: a.ID, generation: a.Generation}, nil
	}
	name, err := StarUser(input)
	if err != nil {
		return nil, err
	}
	return &StarSource{client: c, path: usersPath + name + starredSuffix, login: name}, nil
}

func (s *StarSource) Valid() bool {
	if s.login != emptyString {
		return true
	}
	a := s.client.account()
	return a.Active && a.Generation == s.generation && a.ID == s.id
}
func (s *StarSource) Bind(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.login != emptyString {
		return context.WithCancel(ctx)
	}
	return s.client.Account.Bind(ctx, s.generation)
}

func starQuery(page int) string {
	return fmt.Sprintf(starQueryFormat, page)
}

// Page may return validated rows alongside an invalid or truncated next link.
// Never use a URL from a Link header as a request target.
func (s *StarSource) Page(ctx context.Context, page int) ([]Star, bool, error) {
	if !s.Valid() {
		return nil, false, auth.ErrChanged
	}
	if page < firstPage || page > maxStarPages {
		return nil, false, ErrStarLimit
	}
	ctx, cancel := context.WithTimeout(ctx, starTimeoutSeconds*time.Second)
	defer cancel()
	endpoint := apiBaseURL + s.path + querySeparator + starQuery(page)
	var res *http.Response
	var err error
	if s.login == emptyString {
		res, err = s.client.Account.Get(ctx, s.generation, endpoint)
	} else {
		req, e := apiRequest(network.FirstHop(ctx), endpoint)
		if e != nil {
			return nil, false, ErrStarUser
		}
		req.Header.Set(headerAccept, starMediaType)
		res, err = s.client.HTTP.Do(req)
	}
	if err != nil {
		return nil, false, err
	}
	if err = network.CheckStatus(res); err != nil {
		res.Body.Close()
		return nil, false, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, false, ErrStarResponse
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (starLimitMiB<<mibShift)+responseOverflowByte))
	if res.Body.Close() != nil || err != nil || len(data) > starLimitMiB<<mibShift {
		return nil, false, ErrStarResponse
	}
	var list []struct {
		At   time.Time `json:"starred_at"`
		Repo *struct {
			ID                    int64
			FullName              string `json:"full_name"`
			Description, Language string
			Branch                string `json:"default_branch"`
			Stars                 *int64 `json:"stargazers_count"`
			Private               *bool
			Visibility            json.RawMessage
			Archived, Fork        bool
		}
	}
	if json.Unmarshal(data, &list) != nil || list == nil || len(list) > starsPerPage {
		return nil, false, ErrStarResponse
	}
	now := time.Now()
	rows := make([]Star, emptyCount, len(list))
	for _, item := range list {
		v := item.Repo
		if v == nil || item.At.IsZero() {
			return nil, false, ErrStarResponse
		}
		if v.Private == nil || *v.Private || (v.Visibility != nil && string(v.Visibility) != publicVisibilityJSON) {
			continue
		}
		owner, name, ok := strings.Cut(v.FullName, slash)
		if !ok || !validRepo(owner, name) || v.ID <= unsetID || v.Stars != nil && *v.Stars < emptyCount {
			return nil, false, ErrStarResponse
		}
		r := Repository{ID: v.ID, FullName: v.FullName, Description: v.Description, Language: v.Language, DefaultBranch: v.Branch, Stars: v.Stars, Archived: v.Archived, FetchedAt: now}
		rows = append(rows, Star{r, item.At, v.Fork})
	}
	more, err := s.next(ctx, res.Header.Values(previewLinkHeader), page)
	if !s.Valid() {
		return nil, false, auth.ErrChanged
	}
	if page == maxStarPages && more {
		return rows, false, ErrStarLimit
	}
	return rows, more, err
}

func (s *StarSource) next(ctx context.Context, links []string, page int) (bool, error) {
	found := false
	for _, header := range links {
		for _, link := range strings.Split(header, linkSeparator) {
			raw, attrs, ok := strings.Cut(strings.TrimSpace(link), linkDelimiter)
			if !ok || !strings.HasPrefix(raw, linkStart) {
				return false, ErrStarPage
			}
			rel := strings.TrimSpace(attrs)
			switch rel {
			case linkLast, linkPrevious, linkFirst:
				continue
			case nextReleaseLink:
			default:
				return false, ErrStarPage
			}
			u, e := url.Parse(raw[secondIndex:])
			if found || e != nil || u.Scheme != httpsScheme || u.Host != apiHost || u.User != nil || u.Fragment != emptyString || u.RawPath != emptyString {
				return false, ErrStarPage
			}
			q, e := url.ParseQuery(u.RawQuery)
			want, _ := url.ParseQuery(starQuery(page + pageStep))
			if e != nil || q.Encode() != want.Encode() {
				return false, ErrStarPage
			}
			if u.Path != s.path {
				// GitHub canonicalizes /users/{login}/starred to /user/{numericID}/starred.
				if !strings.HasPrefix(u.Path, userPath) || !strings.HasSuffix(u.Path, starredSuffix) {
					return false, ErrStarPage
				}
				if s.id == unsetID {
					if err := s.resolveID(ctx); err != nil {
						return false, err
					}
				}
				if u.Path != userPath+strconv.FormatInt(s.id, decimalBase)+starredSuffix {
					return false, ErrStarPage
				}
			}
			found = true
		}
	}
	return found, nil
}

func (s *StarSource) resolveID(ctx context.Context) error {
	req, err := apiRequest(network.FirstHop(ctx), apiUsersURL+s.login)
	if err != nil {
		return ErrStarUser
	}
	res, err := s.client.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var user struct {
		ID    int64
		Login string
	}
	if err = decodeAPI(res, &user); err != nil {
		return err
	}
	if user.ID <= unsetID || !strings.EqualFold(s.login, user.Login) {
		return ErrStarPage
	}
	s.id = user.ID
	return nil
}

const (
	apiBaseURL           = "https://api.github.com"
	apiUsersURL          = "https://api.github.com/users/"
	consecutiveHyphens   = "--"
	errMsgStarLimit      = "Star preview limit reached"
	errMsgStarPagination = "invalid Star pagination"
	errMsgStarResponse   = "invalid GitHub Star response"
	errMsgUsername       = "invalid GitHub username"
	linkDelimiter        = ">;"
	linkFirst            = `rel="first"`
	linkLast             = `rel="last"`
	linkPrevious         = `rel="prev"`
	linkSeparator        = ","
	linkStart            = "<"
	maxStarPages         = 100
	ownStarsPath         = "/user/starred"

	querySeparator     = "?"
	starLimitMiB       = 16
	starMediaType      = "application/vnd.github.star+json"
	starQueryFormat    = "per_page=100&page=%d&sort=created&direction=desc"
	starTimeoutSeconds = 15
	starredSuffix      = "/starred"
	starsPerPage       = 100
	userPath           = "/user/"
	usernamePattern    = "^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$"
	usersPath          = "/users/"
)
