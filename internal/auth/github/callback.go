// Package github implements the GitHub OAuth authorization code protocol.
package github

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/lifei6671/github-downloader/locales"
)

var (
	ErrBrowser  = errors.New("cannot open authorization browser")
	ErrDenied   = errors.New("authorization denied")
	ErrCallback = errors.New("authorization callback unavailable")
)

const callbackPath = "/oauth/callback"

func randomValue() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type callback struct {
	host, state, language string
	consumed              atomic.Bool
	exchange              func(string) error
	done                  chan error
}

func (c *callback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", "text/html; charset=utf-8")
	reply := func(status int, key string) {
		w.WriteHeader(status)
		io.WriteString(w, "<!doctype html><meta charset=utf-8><p>"+html.EscapeString(locales.T(c.language, key))+"</p>")
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || r.Method != http.MethodGet || r.Host != c.host || r.URL.IsAbs() ||
		r.URL.EscapedPath() != callbackPath || len(r.URL.RawQuery) > 8192 {
		reply(400, "oauth_invalid")
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	for _, values := range q {
		if len(values) != 1 {
			reply(400, "oauth_invalid")
			return
		}
	}
	if err != nil || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(c.state)) != 1 ||
		(q.Has("iss") && q.Get("iss") != "https://github.com/login/oauth") ||
		q.Has("code") == q.Has("error") || (q.Get("code") == "" && q.Get("error") == "") {
		reply(400, "oauth_invalid")
		return
	}
	if !c.consumed.CompareAndSwap(false, true) {
		reply(409, "oauth_invalid")
		return
	}
	if q.Has("error") {
		err = ErrDenied
	} else {
		err = c.exchange(q.Get("code"))
	}
	if errors.Is(err, ErrClient) {
		reply(400, "oauth_client_rejected")
	} else if errors.Is(err, ErrSwitch) || errors.Is(err, ErrStorage) || errors.Is(err, ErrCleanup) {
		reply(http.StatusAccepted, "oauth_pending")
	} else if err != nil {
		reply(400, "oauth_failed")
	} else {
		reply(200, "oauth_completed")
	}
	c.done <- err
	close(c.done)
}

// Authorize owns one loopback listener. The browser result is successful only
// after complete has verified the identity and committed the selected storage.
func (cfg Config) Authorize(ctx context.Context, language string, open func(string) error, complete func(context.Context, url.Values) error) error {
	if !cfg.Valid() {
		return ErrConfig
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return ErrCallback
	}
	c := &callback{host: listener.Addr().String(), state: randomValue(), language: language, done: make(chan error, 1)}
	redirect := "http://" + c.host + callbackPath
	verifier := randomValue()
	c.exchange = func(code string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return complete(ctx, url.Values{"client_id": {cfg.ID}, "client_secret": {cfg.Secret}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}})
	}
	query := url.Values{"client_id": {cfg.ID}, "redirect_uri": {redirect}, "state": {c.state}, "scope": {"offline_access"}, "code_challenge": {challenge(verifier)}, "code_challenge_method": {"S256"}}
	srv := &http.Server{Handler: c, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 40 * time.Second,
		IdleTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0),
		BaseContext: func(net.Listener) context.Context { return ctx }}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			cancel()
		}
	}()
	if open("https://github.com/login/oauth/authorize?"+query.Encode()) != nil {
		err = ErrBrowser
	} else {
		select {
		case err = <-c.done:
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	if srv.Shutdown(shutdown) != nil {
		_ = srv.Close()
	}
	<-stopped
	if !c.consumed.CompareAndSwap(false, true) {
		// Join a canceled exchange even if Shutdown had to close its socket.
		<-c.done
	}
	return err
}
