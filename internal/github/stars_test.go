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
	if link != emptyString {
		h.Set(previewLinkHeader, link)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(body))}
}
func TestStarUserAndPage(t *testing.T) {
	for _, bad := range []string{emptyString, sampleX, sampleAB, sampleAAbc, urlGithubComUX, urlGithubComEvilTestZ, urlGithubComUXStars, urlGithubComU, strings.Repeat(anchorTag, sampleCount40)} {
		if _, err := StarUser(bad); err == nil {
			t.Fatal(bad)
		}
	}
	m := &mockAccount{}
	var link string
	body := openBracket + sampleStar + linkSeparator + strings.Replace(sampleStar, sampleFalse, sampleTrue, sampleCount1) + linkSeparator + strings.Replace(sampleStar, samplePrivateFalse, emptyString, sampleCount1) + linkSeparator + strings.Replace(sampleStar, samplePublic, sampleInternal, sampleCount1) + closeBracket
	c := Client{Account: m, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get(sampleAuthorization) != emptyString {
			t.Fatal(msgNamedImportUsedCredentials)
		}
		if r.URL.Path == pathUsersAbc {
			return starResponse(jsonStarUserAndPageId100Login, emptyString), nil
		}
		if r.URL.Path != pathUsersAbcStarred || r.Header.Get(headerAccept) != starMediaType {
			t.Fatal(msgWrongRoute)
		}
		return starResponse(body, link), nil
	})}
	s, err := c.StarSource(urlGithubComAbc, false)
	if err != nil {
		t.Fatal(err)
	}
	link = htmlStarUserAndPageHttpsApiGithub + starQuery(sampleCount2) + sampleRelNext
	rows, more, err := s.Page(t.Context(), sampleCount1)
	if err != nil || !more || len(rows) != singleItem || rows[firstIndex].ETag != emptyString || !rows[firstIndex].Archived || !rows[firstIndex].Fork {
		t.Fatal(msgBadProjection, err)
	}
	for _, bad := range []string{urlEvilTestUsersAbcStarred, urlApiGithubComUser101Starred, urlApiGithubComUsersAbcStarred, urlApiGithubComUsersOtherStarred} {
		link = linkStart + bad + starQuery(sampleCount2) + sampleRelNext
		if _, _, e := s.Page(t.Context(), sampleCount1); !errors.Is(e, ErrStarPage) {
			t.Error(msgAcceptedBadNextLink, bad)
		}
	}
	link = emptyString
	for _, invalid := range []string{sampleNull, sampleEmptyObjectStars, jsonStarUserAndPage, jsonStarUserAndPageNull, jsonStarUserAndPageId1} {
		body = invalid
		if _, _, err = s.Page(t.Context(), sampleCount1); err == nil {
			t.Error(msgAcceptedInvalidResponse)
		}
	}
	mine, _ := c.StarSource(emptyString, true)
	m.generation.Add(singleIncrement)
	if mine.Valid() {
		t.Fatal(msgStaleAccountPreview)
	}
	ctx, stop := mine.Bind(context.Background())
	stop()
	<-ctx.Done()
}

const (
	htmlStarUserAndPageHttpsApiGithub = `<https://api.github.com/user/100/starred?`
	jsonStarUserAndPage               = "[{}]"
	jsonStarUserAndPageId1            = "[{\"id\":1}]"
	jsonStarUserAndPageId100Login     = `{"id":100,"login":"abc"}`
	jsonStarUserAndPageNull           = "[null]"
	msgAcceptedBadNextLink            = "accepted bad next link"
	msgAcceptedInvalidResponse        = "accepted invalid response"
	msgBadProjection                  = "bad projection"
	msgNamedImportUsedCredentials     = "named import used credentials"
	msgStaleAccountPreview            = "stale account preview"
	msgWrongRoute                     = "wrong route"
	pathUsersAbc                      = "/users/abc"
	pathUsersAbcStarred               = "/users/abc/starred"
	sampleAAbc                        = "a/abc"
	sampleAB                          = "a--b"
	sampleAuthorization               = "Authorization"
	sampleEmptyObjectStars            = "{}"
	sampleFalse                       = "false"
	sampleInternal                    = "internal"
	samplePrivateFalse                = `"private":false,`
	samplePublic                      = "public"
	sampleTrue                        = "true"
	sampleX                           = "-x"
	urlApiGithubComUser101Starred     = "https://api.github.com/user/101/starred?"
	urlApiGithubComUsersAbcStarred    = "https://api.github.com/users/abc/starred?page=3&"
	urlApiGithubComUsersOtherStarred  = "https://api.github.com/users/other/starred?"
	urlEvilTestUsersAbcStarred        = "https://evil.test/users/abc/starred?"
	urlGithubComAbc                   = " https://github.com/abc/ "
	urlGithubComEvilTestZ             = "https://github.com@evil.test/z"
	urlGithubComU                     = "https://github.com/u//"
	urlGithubComUX                    = "https://github.com/u?x"
	urlGithubComUXStars               = "https://github.com/u#x"
)
