package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Config struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
}

var (
	ErrConfig     = errors.New("missing or invalid test OAuth configuration")
	ErrClient     = errors.New("GitHub rejected the OAuth client (incorrect_client_credentials)")
	ErrToken      = errors.New("invalid OAuth token response")
	ErrScope      = errors.New("unexpected OAuth scope")
	ErrRefresh    = errors.New("refresh token rejected")
	ErrIdentity   = errors.New("invalid GitHub identity")
	clientPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
	loginPattern  = regexp.MustCompile("^[a-zA-Z0-9]([a-zA-Z0-9-]{0,37}[a-zA-Z0-9])?$")
)

func (c Config) Valid() bool {
	return clientPattern.MatchString(c.ID) && c.Secret != "" && strings.TrimSpace(c.Secret) == c.Secret
}

type Protocol interface {
	Token(context.Context, url.Values) ([]byte, int, error)
	User(context.Context, string) ([]byte, int, error)
}

type Pair struct {
	Version                     int
	ClientID                    string
	AccountID                   int64
	Login                       string
	Access, Refresh, Scope      string
	ExpiresAt, RefreshExpiresAt time.Time
}

func (c Config) Rotate(ctx context.Context, p Protocol, old Pair) (Pair, error) {
	if old.ClientID != c.ID || old.AccountID <= 0 || old.Refresh == "" || !old.RefreshExpiresAt.After(time.Now()) {
		return Pair{}, ErrRefresh
	}
	next, err := c.Exchange(ctx, p, url.Values{"client_id": {c.ID}, "client_secret": {c.Secret}, "grant_type": {"refresh_token"}, "refresh_token": {old.Refresh}})
	if err != nil {
		return Pair{}, err
	}
	if next.AccountID != old.AccountID {
		return Pair{}, ErrIdentity
	}
	if next.Access == old.Access || next.Refresh == old.Refresh {
		return Pair{}, ErrToken
	}
	return next, nil
}

func (c Config) Exchange(ctx context.Context, p Protocol, form url.Values) (Pair, error) {
	data, status, err := p.Token(ctx, form)
	if err != nil {
		return Pair{}, err
	}
	var v struct {
		Access     string  `json:"access_token"`
		Refresh    string  `json:"refresh_token"`
		Type       string  `json:"token_type"`
		Scope      *string `json:"scope"`
		TTL        int64   `json:"expires_in"`
		RefreshTTL int64   `json:"refresh_token_expires_in"`
		Error      string  `json:"error"`
	}
	if json.Unmarshal(data, &v) != nil {
		return Pair{}, ErrToken
	}
	switch v.Error {
	case "bad_refresh_token":
		return Pair{}, ErrRefresh
	case "incorrect_client_credentials":
		return Pair{}, ErrClient
	case "redirect_uri_mismatch":
		return Pair{}, ErrCallback
	}
	if status != 200 || v.Error != "" {
		return Pair{}, fmt.Errorf("%w (HTTP %d)", ErrToken, status)
	}
	if v.Scope == nil || (*v.Scope != "" && *v.Scope != "offline_access") {
		return Pair{}, ErrScope
	}
	if !strings.EqualFold(v.Type, "bearer") || v.Access == "" || v.Refresh == "" || v.Access == v.Refresh ||
		strings.ContainsAny(v.Access+v.Refresh, " \t\r\n") || v.TTL <= 120 || v.TTL > 86400 || v.RefreshTTL <= v.TTL || v.RefreshTTL > 366*86400 {
		return Pair{}, ErrToken
	}
	now := time.Now()
	data, status, err = p.User(ctx, v.Access)
	if err != nil {
		// The POST already completed. Even a local budget rejection of
		// /user cannot make the previous refresh token safe to replay.
		if form.Get("grant_type") == "refresh_token" {
			return Pair{}, ErrIdentity
		}
		return Pair{}, err
	}
	var user struct {
		ID    int64
		Login string
	}
	if status != 200 || json.Unmarshal(data, &user) != nil || user.ID <= 0 || !loginPattern.MatchString(user.Login) || strings.Contains(user.Login, "--") {
		return Pair{}, ErrIdentity
	}
	return Pair{Version: 1, ClientID: c.ID, AccountID: user.ID, Login: user.Login, Access: v.Access, Refresh: v.Refresh, Scope: *v.Scope,
		ExpiresAt: now.Add(time.Duration(v.TTL) * time.Second), RefreshExpiresAt: now.Add(time.Duration(v.RefreshTTL) * time.Second)}, nil
}
