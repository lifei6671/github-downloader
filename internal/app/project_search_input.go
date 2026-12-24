package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type SearchKind uint8

const (
	SearchEmpty SearchKind = iota
	SearchExact
	SearchKeyword
	SearchInvalid
)

type SearchIssue uint8

const (
	SearchNoIssue SearchIssue = iota
	SearchMalformed
	SearchUnsupported
	SearchTooLong
)

type SearchInput struct {
	Kind           SearchKind
	Issue          SearchIssue
	Query          github.Query
	Original, Term string
	Literal        bool
}

const (
	searchSpace         = " "
	searchSeparator     = ' '
	searchHyphen        = '-'
	searchUnderscore    = '_'
	searchPathSigns     = "/\\@?&="
	searchAddressPrefix = "www."
	searchAuthHeader    = "authorization"
	searchLineBreaks    = "\u2028\u2029"
)

// ClassifySearch runs only at the desktop input boundary. Never normalize
// an explicit repository URL, tag or asset before the strict parser sees it.
func ClassifySearch(text string) SearchInput {
	text = strings.TrimSpace(text)
	if text == emptyString {
		return SearchInput{Kind: SearchEmpty}
	}
	if q, err := github.Parse(text); err == nil {
		return SearchInput{Kind: SearchExact, Query: q}
	}
	invalid := SearchInput{Kind: SearchInvalid, Issue: SearchMalformed}
	if strings.ContainsAny(text, searchPathSigns) {
		return invalid
	}
	invalid.Issue = SearchUnsupported
	if strings.IndexFunc(text, unicode.IsControl) >= firstIndex || strings.ContainsAny(text, searchLineBreaks) {
		return invalid
	}
	words := strings.Fields(text)
	for _, w := range words {
		lower := strings.ToLower(w)
		if lower == githubHost || strings.HasPrefix(lower, searchAddressPrefix) || lower == searchAuthHeader {
			invalid.Issue = SearchMalformed
			return invalid
		}
	}
	original := strings.Join(words, searchSpace)
	if utf8.RuneCountInString(original) > network.SearchTermLimit {
		invalid.Issue = SearchTooLong
		return invalid
	}
	if !network.ValidSearchTerm(original) {
		return invalid
	}
	term := splitSearchName(original)
	if utf8.RuneCountInString(term) > network.SearchTermLimit {
		invalid.Issue = SearchTooLong
		return invalid
	}
	if !network.ValidSearchTerm(term) {
		return invalid
	}
	return SearchInput{Kind: SearchKeyword, Term: term, Original: original}
}

// Split before folding case, keeping punctuation in C++, mpv.net and 7-zip.
func splitSearchName(name string) string {
	chars := []rune(name)
	var b strings.Builder
	b.Grow(len(name))
	for i, c := range chars {
		if i > firstIndex {
			prev := chars[i-lastIndexOffset]
			if unicode.IsLower(prev) && unicode.IsUpper(c) {
				b.WriteRune(searchSeparator)
			}
			if (c == searchHyphen || c == searchUnderscore) && i+indexStep < len(chars) && unicode.IsLetter(prev) && unicode.IsLetter(chars[i+indexStep]) {
				c = searchSeparator
			}
		}
		b.WriteRune(c)
	}
	return b.String()
}

func compactSearchName(split string) string {
	chars := []rune(split)
	compact := chars[:firstIndex]
	for i, c := range chars {
		if c == searchSeparator && i > firstIndex && i+indexStep < len(chars) && unicode.IsLetter(chars[i-lastIndexOffset]) && unicode.IsLetter(chars[i+indexStep]) {
			continue
		}
		compact = append(compact, c)
	}
	return string(compact)
}
