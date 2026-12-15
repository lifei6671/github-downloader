package github

import (
	"context"
	"errors"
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
	return []byte(f.response), 200, nil
}
func (f *fixture) User(context.Context, string) ([]byte, int, error) {
	f.userCalls++
	return []byte(f.identity), 200, nil
}

func TestTokenContract(t *testing.T) {
	cfg := Config{"test", "local-fixture"}
	for _, test := range []struct {
		body string
		want error
	}{
		{"{", ErrToken},
		{`{"error":"bad_refresh_token"}`, ErrRefresh},
		{`{"error":"incorrect_client_credentials","error_description":"sensitive"}`, ErrClient},
		{`{"error":"invalid_grant","error_description":"sensitive"}`, ErrToken},
		{strings.Replace(tokenResponse, `"scope":""`, `"scope":"repo"`, 1), ErrScope},
		{strings.Replace(tokenResponse, `"scope":""`, `"scope":null`, 1), ErrScope},
		{strings.Replace(tokenResponse, `"refresh_token":"refresh",`, "", 1), ErrToken},
		{strings.Replace(tokenResponse, `"refresh_token_expires_in":15897600`, `"unused":0`, 1), ErrToken},
		{strings.Replace(tokenResponse, "28800", "0", 1), ErrToken},
		{strings.Replace(tokenResponse, "28800", "999999999999", 1), ErrToken},
		{strings.Replace(tokenResponse, "bearer", "basic", 1), ErrToken},
	} {
		f := &fixture{response: test.body}
		_, err := cfg.Exchange(t.Context(), f, nil)
		if !errors.Is(err, test.want) || strings.Contains(err.Error(), "sensitive") || f.userCalls != 0 {
			t.Errorf("got %v, want %v without identity request", err, test.want)
		}
	}
	for _, bad := range []string{`{"id":0,"login":"test"}`, `{"id":5,"login":"a/b"}`, `{"id":5}`} {
		_, err := cfg.Exchange(t.Context(), &fixture{response: tokenResponse, identity: bad}, nil)
		if !errors.Is(err, ErrIdentity) {
			t.Fatal(err)
		}
	}
}

func TestRotationChecksSubjectAndPair(t *testing.T) {
	cfg := Config{"test", "local-fixture"}
	f := &fixture{response: tokenResponse, identity: `{"id":5,"login":"example"}`}
	old := Pair{ClientID: cfg.ID, AccountID: 5, Access: "old", Refresh: "previous", RefreshExpiresAt: time.Now().Add(time.Hour)}
	start := time.Now()
	next, err := cfg.Rotate(t.Context(), f, old)
	if err != nil || next.AccountID != 5 || next.Access != "access" || next.Refresh != "refresh" ||
		next.ExpiresAt.Before(start.Add(8*time.Hour)) || next.RefreshExpiresAt.Before(start.Add(15897600*time.Second)) || f.form.Get("grant_type") != "refresh_token" || f.form.Get("refresh_token") != old.Refresh || f.form.Get("client_secret") != cfg.Secret {
		t.Fatal("rotation failed", err)
	}
	if _, err = cfg.Rotate(t.Context(), f, next); !errors.Is(err, ErrToken) {
		t.Fatal("accepted unrotated pair")
	}
	old.AccountID = 6
	if _, err = cfg.Rotate(t.Context(), f, old); !errors.Is(err, ErrIdentity) {
		t.Fatal("subject switched")
	}
	old.RefreshExpiresAt = start
	f.form = nil
	if _, err = cfg.Rotate(t.Context(), f, old); !errors.Is(err, ErrRefresh) || f.form != nil {
		t.Fatal("expired refresh sent")
	}
}
