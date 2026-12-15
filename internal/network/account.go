package network

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Quota is the last reported core allowance. A zero reset means unknown.
type Quota struct {
	Limit, Remaining, Used int
	Reset                  time.Time
}

type principalKey struct{}

func principal(ctx context.Context) int64   { id, _ := ctx.Value(principalKey{}).(int64); return id }
func IsBackground(ctx context.Context) bool { return ctx.Value(backgroundKey{}) != nil }

// BackgroundAPIRetryAt consults the same reservations and shared cooldowns as
// a library request. It neither takes a connection slot nor sends a request.
func (s *Service) BackgroundAPIRetryAt(id int64) time.Time {
	ctx := context.WithValue(Background(context.Background()), principalKey{}, id)
	return RetryAt(s.budget.take(ctx, apiHost, time.Now()))
}

func (s *Service) Quota(id int64) Quota {
	s.budget.mu.Lock()
	defer s.budget.mu.Unlock()
	q := s.budget.primary[id]
	if !q.Reset.After(time.Now()) {
		return Quota{}
	}
	return q
}

var (
	ErrAccountEndpoint = errors.New("unsupported account endpoint")
	ErrNotSent         = errors.New("OAuth request not sent")
	accountName        = regexp.MustCompile("^[A-Za-z0-9_.-]+$")
)

const avatarHost = "avatars.githubusercontent.com"

// Avatar uses only the verified numeric identity, never a caller-supplied
// URL, request headers, redirect or authenticated transport.
func (s *Service) Avatar(ctx context.Context, id int64) ([]byte, error) {
	if id <= 0 {
		return nil, ErrAccountEndpoint
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	target := "https://" + avatarHost + "/u/" + strconv.FormatInt(id, 10) + "?s=96&v=4"
	req, err := http.NewRequestWithContext(FirstHop(Background(ctx)), http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerAccept, "image/png, image/jpeg")
	res, err := s.do(req, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &StatusError{Status: res.StatusCode}
	}
	const limit = 512 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if len(data) > limit {
		return nil, errors.New("GitHub avatar too large")
	}
	return data, err
}

func allowedAccountURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || (u.Host != apiHost && u.Host != apiHost+":443") || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.RawFragment != "" || u.ForceQuery {
		return false
	}
	path := u.EscapedPath()
	switch path {
	case "/user", "/rate_limit":
		return u.RawQuery == ""
	case "/user/starred":
		n, e := strconv.Atoi(u.Query().Get("page"))
		return e == nil && n >= 1 && n <= 100 && u.RawQuery == "per_page=100&page="+strconv.Itoa(n)+"&sort=created&direction=desc"
	}
	parts := strings.SplitN(path, "/", 7)
	if len(parts) < 4 || parts[0] != "" || parts[1] != "repos" {
		return false
	}
	for _, s := range parts[2:4] {
		if !accountName.MatchString(s) || s == "." || s == ".." {
			return false
		}
	}
	switch len(parts) {
	case 4:
		return u.RawQuery == ""
	case 5:
		n, e := strconv.Atoi(u.Query().Get("page"))
		return parts[4] == "releases" && e == nil && n >= 1 && n <= 100 && (u.RawQuery == "per_page=20&page="+strconv.Itoa(n) || u.RawQuery == "per_page=5&page=1")
	case 6:
		return u.RawQuery == "" && parts[4] == "releases" && parts[5] == "latest"
	case 7:
		tag, e := url.PathUnescape(parts[6])
		if e != nil || tag == "" || strings.ContainsAny(tag, "\\\r\n\x00") || url.PathEscape(tag) != parts[6] {
			return false
		}
		for _, segment := range strings.Split(tag, "/") {
			if segment == "." || segment == ".." || segment == "" {
				return false
			}
		}
		return u.RawQuery == "" && parts[4] == "releases" && parts[5] == "tags"
	}
	return false
}

// API accepts no caller headers. Neither credentials nor the original
// request are reachable from the returned response.
func (p *AccountTransport) API(ctx context.Context, id int64, endpoint, token string) (*http.Response, error) {
	u, err := url.Parse(endpoint)
	if err != nil || id <= 0 || token == "" || !allowedAccountURL(u) || strings.Contains(endpoint, "#") {
		return nil, ErrAccountEndpoint
	}
	accept, limit := "application/vnd.github+json", int64(2<<20)
	if u.Path == "/user/starred" {
		accept = "application/vnd.github.star+json"
		limit = 16 << 20
	}
	ctx = context.WithValue(ctx, principalKey{}, id)
	h := make(http.Header)
	data, status, err := p.send(ctx, endpoint, nil, token, accept, limit, h)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewReader(data))}, nil
}
