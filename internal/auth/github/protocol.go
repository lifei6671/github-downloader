package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
	ErrConfig     = errors.New(errMsgInvalidConfig)
	ErrClient     = errors.New(errMsgClientRejected)
	ErrToken      = errors.New(errMsgToken)
	ErrScope      = errors.New(errMsgScope)
	ErrRefresh    = errors.New(errMsgRefresh)
	ErrIdentity   = errors.New(errMsgIdentity)
	clientPattern = regexp.MustCompile(clientIDPattern)
	loginPattern  = regexp.MustCompile(loginNamePattern)
)

func (c Config) Valid() bool {
	return clientPattern.MatchString(c.ID) && c.Secret != emptyString && strings.TrimSpace(c.Secret) == c.Secret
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
	if old.ClientID != c.ID || old.AccountID <= unsetID || old.Refresh == emptyString || !old.RefreshExpiresAt.After(time.Now()) {
		return Pair{}, ErrRefresh
	}
	next, err := c.Exchange(ctx, p, url.Values{paramClientID: {c.ID}, paramClientSecret: {c.Secret}, paramGrantType: {paramRefreshToken}, paramRefreshToken: {old.Refresh}})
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
	case codeBadRefresh:
		return Pair{}, ErrRefresh
	case codeIncorrectCredentials:
		return Pair{}, ErrClient
	case codeRedirectMismatch:
		return Pair{}, ErrCallback
	}
	if status != http.StatusOK || v.Error != emptyString {
		return Pair{}, fmt.Errorf(httpErrorFormat, ErrToken, status)
	}
	if v.Scope == nil || (*v.Scope != emptyString && *v.Scope != offlineScope) {
		return Pair{}, ErrScope
	}
	if !strings.EqualFold(v.Type, bearerType) || v.Access == emptyString || v.Refresh == emptyString || v.Access == v.Refresh ||
		strings.ContainsAny(v.Access+v.Refresh, tokenWhitespace) || v.TTL <= minAccessTTLSeconds || v.TTL > secondsPerDay || v.RefreshTTL <= v.TTL || v.RefreshTTL > maxRefreshDays*secondsPerDay {
		return Pair{}, ErrToken
	}
	now := time.Now()
	data, status, err = p.User(ctx, v.Access)
	if err != nil {
		// The POST already completed. Even a local budget rejection of
		// /user cannot make the previous refresh token safe to replay.
		if form.Get(paramGrantType) == paramRefreshToken {
			return Pair{}, ErrIdentity
		}
		return Pair{}, err
	}
	var user struct {
		ID    int64
		Login string
	}
	if status != http.StatusOK || json.Unmarshal(data, &user) != nil || user.ID <= unsetID || !loginPattern.MatchString(user.Login) || strings.Contains(user.Login, consecutiveHyphens) {
		return Pair{}, ErrIdentity
	}
	return Pair{Version: credentialVersion, ClientID: c.ID, AccountID: user.ID, Login: user.Login, Access: v.Access, Refresh: v.Refresh, Scope: *v.Scope,
		ExpiresAt: now.Add(time.Duration(v.TTL) * time.Second), RefreshExpiresAt: now.Add(time.Duration(v.RefreshTTL) * time.Second)}, nil
}

const (
	bearerType               = "bearer"
	clientIDPattern          = "^[a-zA-Z0-9_-]{1,128}$"
	codeBadRefresh           = "bad_refresh_token"
	codeIncorrectCredentials = "incorrect_client_credentials"
	codeRedirectMismatch     = "redirect_uri_mismatch"
	consecutiveHyphens       = "--"
	errMsgClientRejected     = "GitHub rejected the OAuth client (incorrect_client_credentials)"
	errMsgIdentity           = "invalid GitHub identity"
	errMsgInvalidConfig      = "missing or invalid test OAuth configuration"
	errMsgRefresh            = "refresh token rejected"
	errMsgScope              = "unexpected OAuth scope"
	errMsgToken              = "invalid OAuth token response"
	httpErrorFormat          = "%w (HTTP %d)"
	loginNamePattern         = "^[a-zA-Z0-9]([a-zA-Z0-9-]{0,37}[a-zA-Z0-9])?$"
	maxRefreshDays           = 366
	minAccessTTLSeconds      = 120
	paramGrantType           = "grant_type"
	paramRefreshToken        = "refresh_token"
	secondsPerDay            = 86400
	tokenWhitespace          = " \t\r\n"
)
