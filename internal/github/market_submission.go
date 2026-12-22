package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	marketTreePath           = "/git/trees/master?recursive=1"
	marketIssuesPath         = "/issues?state=open&per_page=%d&page=%d"
	marketFilesPath          = "/pulls/%d/files?per_page=%d&page=%d"
	marketPageSize           = 10
	marketPageBudget         = 20
	marketIssuePage          = githubBaseURL + ProjectCatalog + "/issues/new?"
	marketFormKey            = "template"
	marketForm               = "submit-app.yml"
	marketRepositoryKey      = "repository"
	marketCategoryKey        = "category"
	marketDescriptionKey     = "description"
	marketIconKey            = "icon"
	marketFormMaxBytes       = 4096
	marketDescriptionLimit   = 120
	marketDescriptionPattern = `(?i)[@<>$\x60\[\]]|://|www\.|^#{1,6} |^([-+*]|[0-9]+[.)]) |` +
		`^~~~|^((- *){3,}|(_ *){3,}|(\* *){3,})$|` +
		`\*[^*]+\*|~[^~]+~|__.+__|(^|[^a-z0-9])_[^_]+_($|[^a-z0-9])`
	marketHostPattern    = `(?i)\b([a-z0-9-]+\.)+[a-z]{2,63}\b[/:?#]?`
	marketNodeJS         = "node.js"
	marketASPNET         = "asp.net"
	marketAllMatches     = -1
	marketTitleKey       = "title"
	marketTitlePrefix    = "[收录]"
	marketAddressHeading = "### GitHub 仓库地址"
	marketNextHeading    = "\n### "
	marketCRLF           = "\r\n"
	marketLF             = "\n"
	marketSpace          = " "
	errMarketListed      = "repository already in market"
	errMarketPending     = "market submission pending"
)

var (
	ErrMarketListed         = errors.New(errMarketListed)
	ErrMarketPending        = errors.New(errMarketPending)
	marketDescriptionMarkup = regexp.MustCompile(marketDescriptionPattern)
	marketDescriptionHost   = regexp.MustCompile(marketHostPattern)
)

type marketIssue struct {
	Number int64     `json:"number"`
	Title  string    `json:"title"`
	Body   string    `json:"body"`
	Pull   *struct{} `json:"pull_request"`
}

func (i marketIssue) requests(full string) bool {
	if !strings.HasPrefix(i.Title, marketTitlePrefix) {
		return false
	}
	body := strings.TrimSpace(strings.ReplaceAll(i.Body, marketCRLF, marketLF))
	heading, rest, ok := strings.Cut(body, marketLF)
	if !ok || heading != marketAddressHeading {
		return false
	}
	for line := range strings.SplitSeq(rest, marketLF) {
		if line == marketAddressHeading {
			return false
		}
	}
	address, _, _ := strings.Cut(rest, marketNextHeading)
	address = strings.TrimSuffix(strings.TrimSpace(address), slash)
	expected := githubBaseURL + full
	// GitHub repository addresses are ASCII. EqualFold alone also accepts
	// some non-ASCII characters as equivalent to ASCII letters.
	return len(address) == len(expected) && strings.EqualFold(address, expected)
}

// The public issues endpoint includes pull requests. Inspect their actual
// files, since a PR title or description need not identify the repository.
func (c CatalogReader) checkPending(ctx context.Context, full, path string) error {
	remaining := marketPageBudget
	page := func(tail string, rows any) (bool, error) {
		if remaining == emptyCount {
			return false, ErrCatalog
		}
		remaining--
		data, h, err := c.read(ctx, ProjectCatalog, tail, CatalogBinding{})
		if err != nil {
			return false, err
		}
		if json.Unmarshal(data, rows) != nil {
			return false, ErrCatalog
		}
		// Only use Link to detect another page. Construct every URL locally.
		for _, link := range h.Values(previewLinkHeader) {
			if strings.Contains(link, nextReleaseLink) {
				return true, nil
			}
		}
		return false, nil
	}
	for n := firstPage; ; n++ {
		var issues []marketIssue
		more, err := page(fmt.Sprintf(marketIssuesPath, marketPageSize, n), &issues)
		if err != nil {
			return err
		}
		if issues == nil {
			return ErrCatalog
		}
		for _, issue := range issues {
			if issue.Number <= unsetID || issue.Title == emptyString {
				return ErrCatalog
			}
			if issue.Pull == nil {
				if issue.requests(full) {
					return ErrMarketPending
				}
				continue
			}
			for k := firstPage; ; k++ {
				var files []struct {
					Name string `json:"filename"`
				}
				next, err := page(fmt.Sprintf(marketFilesPath, issue.Number, marketPageSize, k), &files)
				if err != nil {
					return err
				}
				if files == nil {
					return ErrCatalog
				}
				for _, file := range files {
					if file.Name == emptyString {
						return ErrCatalog
					}
					if strings.EqualFold(file.Name, path) {
						return ErrMarketPending
					}
				}
				if !next {
					break
				}
			}
		}
		if !more {
			return nil
		}
	}
}

type MarketSuggestions struct {
	Category, Description, Icon string
}

// The form is public before the bot reads it. Omit invalid suggestions here
// as well as checking them independently in automation/issue_submission.py.
func marketDescription(raw string) string {
	text := strings.Join(strings.Fields(raw), marketSpace)
	if utf8.RuneCountInString(text) > marketDescriptionLimit || strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}) || marketDescriptionMarkup.MatchString(text) {
		return emptyString
	}
	// Only bare framework names are prose. Keep paths and queries attached
	// to the match so that e.g. Node.js/docs is still considered a link.
	for _, host := range marketDescriptionHost.FindAllString(text, marketAllMatches) {
		switch strings.ToLower(host) {
		case marketNodeJS, marketASPNET:
			continue
		default:
			return emptyString
		}
	}
	return text
}

// MarketSubmission checks the gap between a package merging and the next
// published snapshot, then prepares a form without sending credentials.
func (c CatalogReader) MarketSubmission(ctx context.Context, full, path string, hints MarketSuggestions) (string, error) {
	data, _, err := c.read(ctx, ProjectCatalog, marketTreePath, CatalogBinding{})
	if err != nil {
		return emptyString, err
	}
	var tree struct {
		Truncated *bool `json:"truncated"`
		Entries   []struct {
			Path string `json:"path"`
		} `json:"tree"`
	}
	if json.Unmarshal(data, &tree) != nil || tree.Truncated == nil || *tree.Truncated || len(tree.Entries) == emptyCount {
		return emptyString, ErrCatalog
	}
	for _, entry := range tree.Entries {
		if strings.EqualFold(entry.Path, path) {
			return emptyString, ErrMarketListed
		}
	}
	if err := c.checkPending(ctx, full, path); err != nil {
		return emptyString, err
	}
	query := url.Values{}
	query.Set(marketFormKey, marketForm)
	query.Set(marketTitleKey, marketTitlePrefix+marketSpace+full)
	query.Set(marketRepositoryKey, githubBaseURL+full)
	add := func(key, value string) {
		if value != emptyString {
			query.Set(key, value)
			if len(marketIssuePage)+len(query.Encode()) > marketFormMaxBytes {
				query.Del(key)
			}
		}
	}
	add(marketCategoryKey, hints.Category)
	add(marketDescriptionKey, marketDescription(hints.Description))
	add(marketIconKey, hints.Icon)
	return marketIssuePage + query.Encode(), nil
}
