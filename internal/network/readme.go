package network

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"syscall"
	"time"
)

type readmeScope struct{}
type ReadmeSource uint8

const (
	ReadmeRaw ReadmeSource = iota
	ReadmeDefault
	ReadmeDirectory
	ReadmeFile
)
const (
	readmeAPI   = "/readme"
	contentsAPI = "/contents"
	refQuery    = "ref"
	readmeExt   = ".md"
	markdownExt = ".markdown"
)

// ReadmeAttempt gives the caller sole ownership of status retries.
func ReadmeAttempt(ctx context.Context) context.Context {
	return context.WithValue(FirstHop(ctx), readmeScope{}, emptyString)
}

func readmeAttempt(ctx context.Context) bool { return ctx.Value(readmeScope{}) != nil }
func allowedReadme(ctx context.Context, u *url.URL) bool {
	expected, _ := ctx.Value(readmeScope{}).(string)
	return expected != emptyString && u != nil && u.Host == apiHost && u.String() == expected
}

// ReadmeRequest binds exactly one endpoint to the verified public repository.
// Raw requests cannot carry account headers or redirect to a different origin.
func ReadmeRequest(ctx context.Context, repo, ref, file string, src ReadmeSource) (*http.Request, error) {
	owner, name, ok := strings.Cut(repo, slash)
	valid := func(s string) bool {
		return s != emptyString && s != dot && s != parentDir && !path.IsAbs(s) && path.Clean(s) == s && !strings.HasPrefix(s, parentDir+slash) && !strings.Contains(s, backslash)
	}
	if !ok || !accountName.MatchString(owner) || !accountName.MatchString(name) || !valid(owner) || !valid(name) || !valid(ref) || file != emptyString && !valid(file) {
		return nil, ErrAccountEndpoint
	}
	u := url.URL{Scheme: httpsScheme, Host: apiHost, Path: reposPath + repo, RawQuery: url.Values{refQuery: {ref}}.Encode()}
	switch src {
	case ReadmeRaw:
		if file == emptyString {
			return nil, ErrAccountEndpoint
		}
		u.Host = iconHost
		u.Path = slash + repo + slash + ref + slash + file
		u.RawQuery = emptyString
	case ReadmeDefault:
		u.Path += readmeAPI
	case ReadmeFile, ReadmeDirectory:
		if src == ReadmeFile && !strings.EqualFold(path.Ext(file), readmeExt) && !strings.EqualFold(path.Ext(file), markdownExt) {
			return nil, ErrAccountEndpoint
		}
		u.Path += contentsAPI
		if file != emptyString {
			u.Path += slash + file
		}
	default:
		return nil, ErrAccountEndpoint
	}
	ctx = context.WithValue(FirstHop(ctx), readmeScope{}, u.String())
	return http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
}

func (s *Service) readmeRaw(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Body != nil || req.URL.String() != req.Context().Value(readmeScope{}) || req.Host != iconHost {
		return nil, ErrAccountEndpoint
	}
	r := req.Clone(FirstHop(req.Context()))
	r.Header = make(http.Header)
	for _, k := range []string{headerIfModifiedSince, headerIfNoneMatch} {
		if v := req.Header.Get(k); v != emptyString {
			r.Header.Set(k, v)
		}
	}
	return s.do(r, nil)
}

type Translator string

const (
	Google             Translator = "google"
	Microsoft          Translator = "microsoft"
	googleEndpoint                = "https://translate.googleapis.com/translate_a/t?client=gtx&sl=auto&tl=zh-CN&dt=t"
	microsoftEndpoint             = "https://edge.microsoft.com/translate/translatetext?from=&to=zh-Hans&isEnterpriseClient=false"
	googleForm                    = "application/x-www-form-urlencoded;charset=UTF-8"
	translationTimeout            = 15 * time.Second
	translationLimit              = 1 << 20
)

var ErrTranslation = errors.New("translation unavailable")

// Translate only accepts a fixed provider. The transport is independent of
// GitHub routing, validators, account credentials and third-party relays.
func (s *Service) Translate(ctx context.Context, engine Translator, body []byte) ([]byte, time.Time, error) {
	var endpoint, media string
	switch engine {
	case Google:
		endpoint, media = googleEndpoint, googleForm
	case Microsoft:
		endpoint, media = microsoftEndpoint, string(jsonMediaType)
	default:
		return nil, time.Time{}, ErrTranslation
	}
	ctx, cancel := context.WithTimeout(ctx, translationTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, time.Time{}, ErrTranslation
	}
	req.Header.Set(headerContentType, media)
	req.GetBody = nil
	transport := &http.Transport{ForceAttemptHTTP2: true, DisableKeepAlives: true, ResponseHeaderTimeout: translationTimeout, MaxResponseHeaderBytes: headerLimitKiB << kibShift}
	dialer := net.Dialer{ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
		ip, e := netip.ParseAddrPort(address)
		if e != nil || !publicIP(ip.Addr()) {
			return ErrTranslation
		}
		return nil
	}}
	transport.DialContext = dialer.DialContext
	send := func(r *http.Request) (*http.Response, error) {
		return s.openRoute(r, nil, false, func(h *http.Request, exit *proxyExit, _ uint64) (*http.Response, error) {
			if exit != nil {
				return exit.transport(s, transport).RoundTrip(h)
			}
			return transport.RoundTrip(h)
		})
	}
	res, err := (budgetTransport{&s.budget, roundTripFunc(send)}).RoundTrip(req)
	if err != nil {
		return nil, RetryAt(err), ErrTranslation
	}
	defer res.Body.Close()
	until := limitUntil(res, time.Now())
	if res.StatusCode == http.StatusTooManyRequests && until.IsZero() {
		until = time.Now().Add(time.Minute)
	}
	if res.StatusCode != http.StatusOK || !until.IsZero() {
		return nil, until, ErrTranslation
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, translationLimit+overflowByte))
	if err != nil || len(data) > translationLimit {
		return nil, time.Time{}, ErrTranslation
	}
	return data, time.Time{}, nil
}
