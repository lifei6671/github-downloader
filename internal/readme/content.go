package readme

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/network"
)

type Language uint8

const (
	Simplified Language = iota
	Chinese
	Traditional
	Default
)

type Option struct {
	Path      string
	Lang      Language
	Directory bool
}
type Link struct{ Href, Label string }
type Inspect func(string) ([]Link, string)

const (
	rootFile     = "README.md"
	rawHost      = "raw.githubusercontent.com"
	webHost      = "github.com"
	blob         = "/blob/"
	raw          = "/raw/"
	https        = "https"
	rawQuery     = "raw=true"
	backslash    = "\\"
	reserved     = "\x00\r\n"
	encodedSlash = "%2f"
	md           = ".md"
	markdown     = ".markdown"
	apiFile      = "file"
	encoding64   = "base64"
	etag         = "ETag"
	modified     = "Last-Modified"
	match        = "If-None-Match"
	since        = "If-Modified-Since"
	minimumHan   = 24
	majority     = 2
	maxCandidate = 2
)

func safePath(p string) bool {
	return p != empty && p != dot && p != up && !path.IsAbs(p) && path.Clean(p) == p && !strings.HasPrefix(p, up+slash) && !strings.ContainsAny(p, backslash+reserved)
}

func Markdown(p string) bool {
	return strings.EqualFold(path.Ext(p), md) || strings.EqualFold(path.Ext(p), markdown)
}

// Resolve never forwards a document URL. Only a normalized same-ref path
// can be used to construct a new, credential-free request.
func (b Book) Resolve(href string) string {
	u, e := url.Parse(strings.TrimSpace(href))
	if e != nil || u.User != nil || u.Opaque != empty || u.RawQuery != empty && u.RawQuery != rawQuery || strings.Contains(strings.ToLower(u.EscapedPath()), encodedSlash) || strings.Contains(u.Path, backslash) {
		return empty
	}
	p := u.Path
	switch {
	case u.IsAbs() || u.Host != empty:
		if u.Scheme != https {
			return empty
		}
		prefix := slash + b.Repo
		switch strings.ToLower(u.Host) {
		case rawHost:
			prefix += slash
		case webHost:
			if strings.HasPrefix(p, prefix+blob) {
				prefix += blob
			} else {
				prefix += raw
			}
		default:
			return empty
		}
		prefix += b.Ref + slash
		if !strings.HasPrefix(p, prefix) {
			return empty
		}
		p = strings.TrimPrefix(p, prefix)
	case strings.HasPrefix(p, slash):
		p = strings.TrimPrefix(p, slash)
	case p != empty:
		p = path.Join(path.Dir(b.Path), p)
	}
	if !safePath(p) {
		return empty
	}
	return p
}

const (
	languagePunctuation = "-_. ()（）[]【】"
	simplifications     = "zhcn zhhans cn 简体中文 中文简体 简体 simplifiedchinese chinesesimplified"
	genericChinese      = "zh 中文 chinese"
	traditions          = "zhtw zhhk zhhant 繁體中文 繁体中文 中文繁體 中文繁体 繁體 traditionalchinese chinesetraditional"
	readmeStem          = "readme"
	dropRune            = -1
)

var languageCodes = map[Language][]string{
	Simplified: strings.Fields(simplifications), Chinese: strings.Fields(genericChinese), Traditional: strings.Fields(traditions),
}

func language(label string) Language {
	l := strings.Map(func(r rune) rune {
		if strings.ContainsRune(languagePunctuation, r) {
			return dropRune
		}
		return unicode.ToLower(r)
	}, strings.TrimSpace(label))
	for lang, codes := range languageCodes {
		if slices.Contains(codes, l) {
			return lang
		}
	}
	return Default
}

func languageFile(file string) Language {
	base := strings.ToLower(path.Base(file))
	if !Markdown(base) {
		return Default
	}
	stem, ok := strings.CutPrefix(strings.TrimSuffix(base, path.Ext(base)), readmeStem)
	if !ok {
		return Default
	}
	return language(stem)
}

func mostlyChinese(text string) bool {
	han, letters := first, first
	for _, c := range text {
		if unicode.Is(unicode.Han, c) {
			han++
		}
		if unicode.IsLetter(c) {
			letters++
		}
		if unicode.In(c, unicode.Hiragana, unicode.Katakana) {
			return false
		}
	}
	return han >= minimumHan && han*majority > letters
}

func discover(b Book, inspect Inspect, known []Option) []Option {
	lang := languageFile(b.Path)
	links, text := inspect(b.Text)
	extra := make([]Option, first, len(links))
	for _, l := range links {
		file := b.Resolve(l.Href)
		if !Markdown(file) {
			continue
		}
		tag := languageFile(file)
		if tag == Default {
			tag = language(l.Label)
		}
		if file == b.Path {
			if lang == Default {
				lang = tag
			}
			continue
		}
		if tag != Default {
			extra = append(extra, Option{Path: file, Lang: tag})
		}
	}
	if lang == Default && mostlyChinese(text) {
		lang = Chinese
	}
	list := []Option{{Path: b.Path, Lang: lang}}
	list = append(list, extra...)
	for _, k := range known {
		if k.Directory && k.Path != b.Path && safePath(k.Path) && languageFile(k.Path) != Default {
			list = append(list, k)
		}
	}
	return ordered(list, b.Path)
}

func ordered(list []Option, base string) []Option {
	rank := func(o Option) int {
		if !o.Directory {
			return first
		}
		if path.Dir(o.Path) == path.Dir(base) {
			return one
		}
		return pair
	}
	slices.SortStableFunc(list, func(a, b Option) int {
		if a.Lang != b.Lang {
			return int(a.Lang) - int(b.Lang)
		}
		if diff := rank(a) - rank(b); diff != first {
			return diff
		}
		return strings.Compare(a.Path, b.Path)
	})
	seen := map[string]bool{}
	return slices.DeleteFunc(list, func(o Option) bool {
		if seen[o.Path] {
			return true
		}
		seen[o.Path] = true
		return false
	})
}

type validator struct{ etag, modified, digest string }
type page struct {
	Path, SHA string
	Data      []byte
	Digest    string
	Checked   time.Time
}

func (p page) ok() bool { return safePath(p.Path) && len(p.Data) > first && hash(p.Data) == p.Digest }

type fileResponse struct {
	Name, Path, Type, Encoding, Content, SHA string
}

func missing(err error) bool {
	var status *network.StatusError
	return errors.Is(err, ErrMissing) || errors.As(err, &status) && status.Status == http.StatusNotFound
}

func fallback(err error) bool {
	if err == nil || errors.Is(err, network.ErrBudget) || errors.Is(err, context.Canceled) || errors.Is(err, ErrLarge) || errors.Is(err, ErrInvalid) || errors.Is(err, network.ErrAccountEndpoint) || errors.Is(err, network.ErrProxyTargetTLS) || errors.Is(err, network.ErrProxyAuth) {
		return false
	}
	var cert *tls.CertificateVerificationError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var ca x509.UnknownAuthorityError
	if errors.As(err, &cert) || errors.As(err, &invalid) || errors.As(err, &host) || errors.As(err, &ca) {
		return false
	}
	var status *network.StatusError
	return !errors.As(err, &status) || missing(err) || status.Retryable()
}

type round struct {
	s          *Service
	b          Book
	api        bool
	candidates int
}

func (r *round) fetch(ctx context.Context, src network.ReadmeSource, file string, old page, limit int64) (page, error) {
	b, s := r.b, r.s
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := network.ReadmeRequest(ctx, b.Repo, b.Ref, file, src)
	if err != nil {
		return page{}, err
	}
	k := key(b.stamp.key(), number(b.ID), req.URL.String())
	s.mu.Lock()
	v := s.validators[k]
	s.mu.Unlock()
	conditional := old.ok() && old.Digest == v.digest && (src == network.ReadmeRaw || !s.git.Authenticated())
	if conditional {
		if v.etag != empty {
			req.Header.Set(match, v.etag)
		}
		if v.modified != empty {
			req.Header.Set(since, v.modified)
		}
	}
	res, err := s.git.ReadmeContent(req, src, b.stamp.Account)
	if err != nil {
		return page{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && conditional && (v.etag != empty || v.modified != empty) {
		old.Checked = time.Now()
		return old, nil
	}
	if err = network.CheckStatus(res); err != nil {
		return page{}, err
	}
	if res.StatusCode != http.StatusOK {
		return page{}, ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+one))
	if err != nil {
		return page{}, err
	}
	if int64(len(data)) > limit {
		return page{}, ErrLarge
	}
	if len(bytes.TrimSpace(data)) == first {
		return page{}, ErrMissing
	}
	sha := empty
	if src == network.ReadmeDefault || src == network.ReadmeFile {
		var f fileResponse
		if json.Unmarshal(data, &f) != nil || f.Type != apiFile || f.Encoding != encoding64 || !safePath(f.Path) || src == network.ReadmeFile && f.Path != file {
			return page{}, ErrInvalid
		}
		file = f.Path
		sha = f.SHA
		data, err = base64.StdEncoding.DecodeString(f.Content)
		if err != nil {
			return page{}, ErrInvalid
		}
	}
	p := page{Path: file, Data: data, Digest: hash(data), Checked: time.Now(), SHA: sha}
	if src != network.ReadmeDirectory {
		s.mu.Lock()
		if ctx.Err() == nil && b.stamp == s.ticket(b.ID) {
			s.validators[k] = validator{res.Header.Get(etag), res.Header.Get(modified), p.Digest}
		}
		s.mu.Unlock()
	}
	return p, nil
}

func (r *round) text(ctx context.Context, file string, primary, refresh bool) (page, error) {
	b, s := r.b, r.s
	var old page
	if readCache(s.file(b.ID, pageKey, b.Repo, b.Ref, file), &old) && old.ok() && old.Path == file && utf8Text(old.Data) && !refresh && time.Since(old.Checked) < fresh {
		return old, nil
	}
	if !primary {
		if r.candidates >= maxCandidate {
			return page{}, ErrStale
		}
		r.candidates++
	}
	p, err := r.fetch(ctx, network.ReadmeRaw, file, old, maxText)
	if err != nil && fallback(err) && !r.api && ctx.Err() == nil {
		r.api = true
		src := network.ReadmeFile
		if primary {
			src = network.ReadmeDefault
		}
		p, err = r.fetch(ctx, src, file, old, maxJSON)
	}
	if err != nil {
		return page{}, err
	}
	if len(p.Data) > maxText {
		return page{}, ErrLarge
	}
	if len(bytes.TrimSpace(p.Data)) == first {
		return page{}, ErrMissing
	}
	if !utf8.Valid(p.Data) || bytes.IndexByte(p.Data, first) >= first {
		return page{}, ErrInvalid
	}
	s.put(ctx, b.ID, b.stamp, s.file(b.ID, pageKey, b.Repo, b.Ref, p.Path), p)
	return p, nil
}

func (r *round) directories(ctx context.Context, list []Option) ([]Option, error) {
	dir := path.Dir(r.b.Path)
	dirs := []string{empty}
	if dir != dot {
		dirs = append(dirs, dir)
	}
	for _, d := range dirs {
		p, err := r.fetch(ctx, network.ReadmeDirectory, d, page{}, maxJSON)
		if err != nil {
			return list, err
		}
		var entries []fileResponse
		if json.Unmarshal(p.Data, &entries) != nil {
			return list, ErrInvalid
		}
		for _, e := range entries {
			if e.Type != apiFile || !safePath(e.Path) || path.Base(e.Name) != e.Name || e.Path != path.Join(d, e.Name) {
				continue
			}
			if l := languageFile(e.Path); l != Default {
				list = append(list, Option{e.Path, l, true})
			}
		}
	}
	return ordered(list, r.b.Path), nil
}
