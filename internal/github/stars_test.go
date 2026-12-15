package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const sampleStar = `{"starred_at":"2026-12-01T00:00:00Z","repo":{"id":3,"full_name":"a/b","private":false,"visibility":"public","archived":true,"fork":true,"permissions":{"push":true},"etag":"secret"}}`

func starResponse(body, link string) *http.Response {
	h := http.Header{}
	if link != "" {
		h.Set("Link", link)
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}
func TestStarUserAndPage(t *testing.T) {
	for _, bad := range []string{"", "-x", "a--b", "a/abc", "https://github.com/u?x", "https://github.com@evil.test/z", "https://github.com/u#x", "https://github.com/u//", strings.Repeat("a", 40)} {
		if _, err := StarUser(bad); err == nil {
			t.Fatal(bad)
		}
	}
	m := &mockAccount{}
	var link string
	body := "[" + sampleStar + "," + strings.Replace(sampleStar, "false", "true", 1) + "," + strings.Replace(sampleStar, `"private":false,`, "", 1) + "," + strings.Replace(sampleStar, "public", "internal", 1) + "]"
	c := Client{Account: m, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" {
			t.Fatal("named import used credentials")
		}
		if r.URL.Path == "/users/abc" {
			return starResponse(`{"id":100,"login":"abc"}`, ""), nil
		}
		if r.URL.Path != "/users/abc/starred" || r.Header.Get("Accept") != "application/vnd.github.star+json" {
			t.Fatal("wrong route")
		}
		return starResponse(body, link), nil
	})}
	s, err := c.StarSource(" https://github.com/abc/ ", false)
	if err != nil {
		t.Fatal(err)
	}
	link = `<https://api.github.com/user/100/starred?` + starQuery(2) + `>; rel="next"`
	rows, more, err := s.Page(t.Context(), 1)
	if err != nil || !more || len(rows) != 1 || rows[0].ETag != "" || !rows[0].Archived || !rows[0].Fork {
		t.Fatal("bad projection", err)
	}
	for _, bad := range []string{"https://evil.test/users/abc/starred?", "https://api.github.com/user/101/starred?", "https://api.github.com/users/abc/starred?page=3&", "https://api.github.com/users/other/starred?"} {
		link = "<" + bad + starQuery(2) + `>; rel="next"`
		if _, _, e := s.Page(t.Context(), 1); !errors.Is(e, ErrStarPage) {
			t.Error("accepted bad next link", bad)
		}
	}
	link = ""
	for _, invalid := range []string{"null", "{}", "[{}]", "[null]", "[{\"id\":1}]"} {
		body = invalid
		if _, _, err = s.Page(t.Context(), 1); err == nil {
			t.Error("accepted invalid response")
		}
	}
	mine, _ := c.StarSource("", true)
	m.generation.Add(1)
	if mine.Valid() {
		t.Fatal("stale account preview")
	}
	ctx, stop := mine.Bind(context.Background())
	stop()
	<-ctx.Done()
}
