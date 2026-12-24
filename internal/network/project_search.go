package network

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type searchRequest struct{}

const (
	SearchTermLimit = 128
	SearchPageSize  = 20
	SearchMaxPage   = 5
	searchRoot      = "/search/"
	searchPath      = searchRoot + "repositories"
	searchBase      = httpsPrefix + apiHost + searchPath + "?"
	searchScope     = " in:name,description is:public"
	searchTermKey   = "q"
	searchSpace     = " "
	searchSymbols   = "-_.+#"
	searchExclusion = "-"
	searchReserved  = `(?i)^(?:(?:and|or|not|bearer)$|gh[pousr]_|github_pat_)`
	errSearchSize   = "repository search response too large"
)

var (
	reservedSearchWord = regexp.MustCompile(searchReserved)
	ErrSearchSize      = errors.New(errSearchSize)
)

// ValidSearchTerm accepts normalized words, never caller-supplied qualifiers.
func ValidSearchTerm(term string) bool {
	if term == emptyString || utf8.RuneCountInString(term) > SearchTermLimit {
		return false
	}
	hasName := false
	for word := range strings.SplitSeq(term, searchSpace) {
		if word == emptyString || strings.HasPrefix(word, searchExclusion) || reservedSearchWord.MatchString(word) {
			return false
		}
		for _, r := range word {
			switch {
			case unicode.IsLetter(r), unicode.IsDigit(r):
				hasName = true
			case unicode.IsMark(r), strings.ContainsRune(searchSymbols, r):
			default:
				return false
			}
		}
	}
	return hasName
}

// RepositorySearchURL is shared by the anonymous and authenticated transports.
func RepositorySearchURL(term string, page int) (string, error) {
	if !ValidSearchTerm(term) || page < firstPage || page > SearchMaxPage {
		return emptyString, ErrAccountEndpoint
	}
	query := url.Values{
		searchTermKey: {term + searchScope},
		pageParam:     {strconv.Itoa(page)},
		pageSizeParam: {strconv.Itoa(SearchPageSize)},
	}
	return searchBase + query.Encode(), nil
}

// Reconstruct the endpoint to reject duplicate keys, other scopes and
// non-canonical paths, ports or encodings before credentials are attached.
func allowedSearchURL(u *url.URL) bool {
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	term, ok := strings.CutSuffix(query.Get(searchTermKey), searchScope)
	page, err := strconv.Atoi(query.Get(pageParam))
	if !ok || err != nil {
		return false
	}
	want, err := RepositorySearchURL(term, page)
	return err == nil && u.String() == want
}
