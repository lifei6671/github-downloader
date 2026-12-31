package downloader

import (
	"io"
	"regexp"
)

// A 200 response with HTML can itself be a legitimate release. Look for
// explicit gateway errors only after the trusted digest or length failed.
// Read the verified local prefix; never request a sample from the relay.
const (
	errorPagePrefixBytes = 8 << 10
	errorPagePattern     = "(?is)^\\s*(?:<!doctype\\s+html[^>]*>\\s*)?<html\\b[^>]*>.*?<(?:title|h1|body)\\b[^>]*>\\s*(?:(?:502\\s+)?bad gateway|(?:503\\s+)?service unavailable|(?:504\\s+)?gateway time-?out|proxy (?:error|failed)|(?:404\\s+)?not found|(?:403\\s+)?forbidden|(?:429\\s+)?too many requests|(?:500\\s+)?internal server error)\\s*</(?:title|h1|body)>"
)

var relayErrorPage = regexp.MustCompile(errorPagePattern)

func confirmsRelayErrorPage(f io.ReaderAt) bool {
	var prefix [errorPagePrefixBytes]byte
	n, err := f.ReadAt(prefix[:], fileStart)
	return (err == nil || err == io.EOF) && relayErrorPage.Match(prefix[:n])
}
