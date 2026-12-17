package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const tokenResponse = `{"access_token":"access","refresh_token":"refresh","token_type":"bearer","scope":"","expires_in":28800,"refresh_token_expires_in":15897600}`

type fixture struct {
	response, identity string
	form               url.Values
	userCalls          int
}

func (f *fixture) Token(_ context.Context, form url.Values) ([]byte, int, error) {
	f.form = form
	return []byte(f.response), http.StatusOK, nil
}
func (f *fixture) User(context.Context, string) ([]byte, int, error) {
	f.userCalls++
	return []byte(f.identity), http.StatusOK, nil
}

func TestTokenContract(t *testing.T) {
	cfg := Config{sampleTest, sampleLocalFixture}
	for _, test := range []struct {
		body string
		want error
	}{
		{jsonTokenContract, ErrToken},
		{jsonTokenContractErrorBadRefresh, ErrRefresh},
		{jsonTokenContractErrorIncorrectClient, ErrClient},
		{jsonTokenContractErrorInvalidGrant, ErrToken},
		{strings.Replace(tokenResponse, sampleScope, sampleScopeRepo, sampleCount1), ErrScope},
		{strings.Replace(tokenResponse, sampleScope, sampleScopeNull, sampleCount1), ErrScope},
		{strings.Replace(tokenResponse, sampleRefreshTokenRefresh, emptyString, sampleCount1), ErrToken},
		{strings.Replace(tokenResponse, sampleRefreshTokenExpiresIn15897600, sampleUnused0, sampleCount1), ErrToken},
		{strings.Replace(tokenResponse, text28800, text0, sampleCount1), ErrToken},
		{strings.Replace(tokenResponse, text28800, text999999999999, sampleCount1), ErrToken},
		{strings.Replace(tokenResponse, bearerType, sampleBasic, sampleCount1), ErrToken},
	} {
		f := &fixture{response: test.body}
		_, err := cfg.Exchange(t.Context(), f, nil)
		if !errors.Is(err, test.want) || strings.Contains(err.Error(), sampleSensitive) || f.userCalls != wantCount0 {
			t.Errorf(msgGotVWantVWithoutIdentityRequest, err, test.want)
		}
	}
	for _, bad := range []string{jsonTokenContractId0Login, jsonTokenContractId5Login, jsonTokenContractId5} {
		_, err := cfg.Exchange(t.Context(), &fixture{response: tokenResponse, identity: bad}, nil)
		if !errors.Is(err, ErrIdentity) {
			t.Fatal(err)
		}
	}
}

func TestRotationChecksSubjectAndPair(t *testing.T) {
	cfg := Config{sampleTest, sampleLocalFixture}
	f := &fixture{response: tokenResponse, identity: jsonRotationChecksSubjectAndPairId5Login}
	old := Pair{ClientID: cfg.ID, AccountID: sampleID5, Access: sampleOld, Refresh: samplePrevious, RefreshExpiresAt: time.Now().Add(time.Hour)}
	start := time.Now()
	next, err := cfg.Rotate(t.Context(), f, old)
	if err != nil || next.AccountID != sampleID5 || next.Access != sampleAccess || next.Refresh != sampleRefresh ||
		next.ExpiresAt.Before(start.Add(testHours8*time.Hour)) || next.RefreshExpiresAt.Before(start.Add(testSeconds15897600*time.Second)) || f.form.Get(paramGrantType) != paramRefreshToken || f.form.Get(paramRefreshToken) != old.Refresh || f.form.Get(paramClientSecret) != cfg.Secret {
		t.Fatal(msgRotationFailed, err)
	}
	if _, err = cfg.Rotate(t.Context(), f, next); !errors.Is(err, ErrToken) {
		t.Fatal(msgAcceptedUnrotatedPair)
	}
	old.AccountID = sampleID6
	if _, err = cfg.Rotate(t.Context(), f, old); !errors.Is(err, ErrIdentity) {
		t.Fatal(msgSubjectSwitched)
	}
	old.RefreshExpiresAt = start
	f.form = nil
	if _, err = cfg.Rotate(t.Context(), f, old); !errors.Is(err, ErrRefresh) || f.form != nil {
		t.Fatal(msgExpiredRefreshSent)
	}
}

const (
	jsonTokenContract                     = "{"
	jsonTokenContractErrorBadRefresh      = `{"error":"bad_refresh_token"}`
	jsonTokenContractErrorIncorrectClient = `{"error":"incorrect_client_credentials","error_description":"sensitive"}`
	jsonTokenContractErrorInvalidGrant    = `{"error":"invalid_grant","error_description":"sensitive"}`
	jsonTokenContractId0Login             = `{"id":0,"login":"test"}`
	jsonTokenContractId5                  = `{"id":5}`
	jsonTokenContractId5Login             = `{"id":5,"login":"a/b"}`
	msgAcceptedUnrotatedPair              = "accepted unrotated pair"
	msgExpiredRefreshSent                 = "expired refresh sent"
	msgGotVWantVWithoutIdentityRequest    = "got %v, want %v without identity request"
	msgRotationFailed                     = "rotation failed"
	msgSubjectSwitched                    = "subject switched"
	sampleBasic                           = "basic"
	sampleLocalFixture                    = "local-fixture"
	sampleRefreshTokenExpiresIn15897600   = `"refresh_token_expires_in":15897600`
	sampleRefreshTokenRefresh             = `"refresh_token":"refresh",`
	sampleScope                           = `"scope":""`
	sampleScopeNull                       = `"scope":null`
	sampleScopeRepo                       = `"scope":"repo"`
	sampleSensitive                       = "sensitive"
	sampleTest                            = "test"
	sampleUnused0                         = `"unused":0`
	text0                                 = "0"
	text28800                             = "28800"
	text999999999999                      = "999999999999"
)
