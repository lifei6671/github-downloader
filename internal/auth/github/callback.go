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
	ErrBrowser  = errors.New(errMsgOpenBrowser)
	ErrDenied   = errors.New(errMsgDenied)
	ErrCallback = errors.New(errMsgCallback)
)

const callbackPath = "/oauth/callback"

func randomValue() string {
	var b [nonceBytes]byte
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
	h.Set(headerCacheControl, noStore)
	h.Set(headerReferrerPolicy, noReferrer)
	h.Set(headerCSP, callbackCSP)
	h.Set(headerContentOptions, noSniff)
	h.Set(headerContentType, htmlMediaType)
	reply := func(status int, key string) {
		w.WriteHeader(status)
		io.WriteString(w, pageStart+html.EscapeString(locales.T(c.language, key))+pageEnd)
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || r.Method != http.MethodGet || r.Host != c.host || r.URL.IsAbs() ||
		r.URL.EscapedPath() != callbackPath || len(r.URL.RawQuery) > maxCallbackQueryBytes {
		reply(http.StatusBadRequest, keyInvalid)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	for _, values := range q {
		if len(values) != singleItem {
			reply(http.StatusBadRequest, keyInvalid)
			return
		}
	}
	if err != nil || subtle.ConstantTimeCompare([]byte(q.Get(paramState)), []byte(c.state)) != validState ||
		(q.Has(paramIssuer) && q.Get(paramIssuer) != oauthIssuer) ||
		q.Has(paramCode) == q.Has(paramError) || (q.Get(paramCode) == emptyString && q.Get(paramError) == emptyString) {
		reply(http.StatusBadRequest, keyInvalid)
		return
	}
	if !c.consumed.CompareAndSwap(false, true) {
		reply(http.StatusConflict, keyInvalid)
		return
	}
	if q.Has(paramError) {
		err = ErrDenied
	} else {
		err = c.exchange(q.Get(paramCode))
	}
	if errors.Is(err, ErrClient) {
		reply(http.StatusBadRequest, keyClientRejected)
	} else if errors.Is(err, ErrSwitch) || errors.Is(err, ErrStorage) || errors.Is(err, ErrCleanup) {
		reply(http.StatusAccepted, keyPending)
	} else if err != nil {
		reply(http.StatusBadRequest, keyFailed)
	} else {
		reply(http.StatusOK, keyCompleted)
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
	ctx, cancel := context.WithTimeout(ctx, authorizationMinutes*time.Minute)
	defer cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	listener, err := net.Listen(loopbackNetwork, loopbackAddress)
	if err != nil {
		return ErrCallback
	}
	c := &callback{host: listener.Addr().String(), state: randomValue(), language: language, done: make(chan error, signalBuffer)}
	redirect := httpPrefix + c.host + callbackPath
	verifier := randomValue()
	c.exchange = func(code string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return complete(ctx, url.Values{paramClientID: {cfg.ID}, paramClientSecret: {cfg.Secret}, paramCode: {code}, paramRedirectURI: {redirect}, paramVerifier: {verifier}})
	}
	query := url.Values{paramClientID: {cfg.ID}, paramRedirectURI: {redirect}, paramState: {c.state}, paramScope: {offlineScope}, paramChallenge: {challenge(verifier)}, paramChallengeMethod: {challengeMethod}}
	srv := &http.Server{Handler: c, ReadHeaderTimeout: headerReadSeconds * time.Second, ReadTimeout: callbackReadSeconds * time.Second, WriteTimeout: callbackWriteSeconds * time.Second,
		IdleTimeout: callbackIdleSeconds * time.Second, MaxHeaderBytes: callbackHeaderKiB << kibShift, ErrorLog: log.New(io.Discard, emptyString, noLogFlags),
		BaseContext: func(net.Listener) context.Context { return ctx }}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			cancel()
		}
	}()
	if open(authorizeURL+query.Encode()) != nil {
		err = ErrBrowser
	} else {
		select {
		case err = <-c.done:
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), shutdownSeconds*time.Second)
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

const (
	authorizationMinutes  = 5
	authorizeURL          = "https://github.com/login/oauth/authorize?"
	callbackCSP           = "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
	callbackHeaderKiB     = 16
	callbackIdleSeconds   = 5
	callbackReadSeconds   = 5
	callbackWriteSeconds  = 40
	challengeMethod       = "S256"
	emptyString           = ""
	errMsgCallback        = "authorization callback unavailable"
	errMsgDenied          = "authorization denied"
	errMsgOpenBrowser     = "cannot open authorization browser"
	headerCSP             = "Content-Security-Policy"
	headerCacheControl    = "Cache-Control"
	headerContentOptions  = "X-Content-Type-Options"
	headerContentType     = "Content-Type"
	headerReadSeconds     = 3
	headerReferrerPolicy  = "Referrer-Policy"
	htmlMediaType         = "text/html; charset=utf-8"
	httpPrefix            = "http://"
	keyClientRejected     = "oauth_client_rejected"
	keyCompleted          = "oauth_completed"
	keyFailed             = "oauth_failed"
	keyInvalid            = "oauth_invalid"
	keyPending            = "oauth_pending"
	loopbackAddress       = "127.0.0.1:0"
	loopbackNetwork       = "tcp4"
	maxCallbackQueryBytes = 8192
	noLogFlags            = 0
	noReferrer            = "no-referrer"
	noSniff               = "nosniff"
	noStore               = "no-store"
	nonceBytes            = 32
	oauthIssuer           = "https://github.com/login/oauth"
	offlineScope          = "offline_access"
	pageEnd               = "</p>"
	pageStart             = "<!doctype html><meta charset=utf-8><p>"
	paramChallenge        = "code_challenge"
	paramChallengeMethod  = "code_challenge_method"
	paramClientID         = "client_id"
	paramClientSecret     = "client_secret"
	paramCode             = "code"
	paramError            = "error"
	paramIssuer           = "iss"
	paramRedirectURI      = "redirect_uri"
	paramScope            = "scope"
	paramState            = "state"
	paramVerifier         = "code_verifier"
	shutdownSeconds       = 2
	validState            = 1
)
