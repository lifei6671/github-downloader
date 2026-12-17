package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/lifei6671/github-downloader/internal/network"
	"golang.org/x/net/html"
)

func (c *Client) fetchPage(ctx context.Context, q Query) (Release, error) {
	base := githubBaseURL + q.Owner + slash + q.Repo + releasesPath
	endpoint := base + latestRef
	if q.Tag != emptyString {
		endpoint = base + pathTag + url.PathEscape(q.Tag)
	}
	doc, err := c.readHTML(ctx, endpoint)
	if err != nil {
		return Release{}, err
	}
	var fragment, title string
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		if n.Data == fragmentTag && strings.Contains(attr(n, srcAttribute), expandedAssetsPath) {
			fragment = attr(n, srcAttribute)
		}
		if n.Data == headingTag && title == emptyString {
			title = strings.TrimSpace(nodeText(n))
		}
	})
	if fragment == emptyString {
		return Release{}, errors.New(errMsgOfficialReleasePageAssetFragmentNotFound)
	}
	u, err := url.Parse(fragment)
	if err != nil {
		return Release{}, errors.New(errMsgInvalidAssetFragmentURL)
	}
	pageURL, err := url.Parse(endpoint)
	if err != nil {
		return Release{}, err
	}
	u = pageURL.ResolveReference(u)
	prefix := expandedAssetsPath
	path, sameRepo := repositoryPath(u.Path, q.Owner, q.Repo)
	if network.ValidateURL(u) != nil || u.Host != githubHost || u.RawQuery != emptyString || u.Fragment != emptyString || !sameRepo || !strings.HasPrefix(path, prefix) {
		return Release{}, errors.New(errMsgUnexpectedAssetFragmentURL)
	}
	tag := strings.TrimPrefix(path, prefix)
	if tag == emptyString || (q.Tag != emptyString && tag != q.Tag) {
		return Release{}, errors.New(errMsgReleaseTagDoesNotMatchAssetFragment)
	}
	assetsDoc, err := c.readHTML(ctx, u.String())
	if err != nil {
		return Release{}, err
	}
	assets, err := pageAssets(assetsDoc, q.Owner, q.Repo, tag)
	if err != nil {
		return Release{}, err
	}
	return Release{Tag: tag, Name: title, URL: base + pathTag + url.PathEscape(tag), Assets: assets, Provider: sourceOfficialWeb}, nil
}

func (c *Client) readHTML(ctx context.Context, endpoint string) (result *html.Node, returnErr error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerAccept, htmlMediaType)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &metadataTransportError{err}
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	if err := network.CheckStatus(res); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (pageLimitMiB<<mibShift)+responseOverflowByte))
	if err != nil {
		return nil, &metadataTransportError{err}
	}
	if len(data) > pageLimitMiB<<mibShift {
		return nil, errors.New(errMsgReleaseHTMLExceeds2MiB)
	}
	doc, err := html.Parse(strings.NewReader(string(data)))
	if err != nil {
		return nil, fmt.Errorf(errMsgParseOfficialReleaseHTML, err)
	}
	return doc, nil
}

func pageAssets(doc *html.Node, owner, repo, tag string) ([]Asset, error) {
	prefix := releaseDownloadPath + tag + slash
	var assets []Asset
	seen := map[string]bool{}
	validList := false
	var parseErr error
	walk(doc, func(n *html.Node) {
		if parseErr != nil || n.Type != html.ElementNode || n.Data != anchorTag {
			return
		}
		u, err := url.Parse(attr(n, hrefAttribute))
		if err != nil {
			parseErr = errors.New(errMsgInvalidAssetLink)
			return
		}
		path, sameRepo := repositoryPath(u.Path, owner, repo)
		if sameRepo && (path == archiveTagPath+tag+extZip || path == archiveTagPath+tag+extTarGz) && (u.Host == emptyString || u.Host == githubHost) && u.RawQuery == emptyString && u.Fragment == emptyString {
			validList = true
			return
		}
		if !strings.Contains(u.Path, releaseDownloadPath) {
			return
		}
		if u.Host == emptyString {
			u.Scheme = httpsScheme
			u.Host = githubHost
		}
		if network.ValidateURL(u) != nil || u.Host != githubHost || u.RawQuery != emptyString || u.Fragment != emptyString || !sameRepo || !strings.HasPrefix(path, prefix) {
			parseErr = errors.New(errMsgAssetLinkDoesNotMatchRelease)
			return
		}
		name := strings.TrimPrefix(path, prefix)
		if name == emptyString || strings.Contains(name, slash) {
			parseErr = errors.New(errMsgInvalidAssetFilename)
			return
		}
		if seen[u.String()] {
			return
		}
		seen[u.String()] = true
		a := Asset{Name: name, URL: u.String(), Size: unknownSize}
		// The official page renders the digest in this asset's list row.
		row := n.Parent
		for row != nil && row.Data != listItemTag {
			row = row.Parent
		}
		if row != nil {
			walk(row, func(d *html.Node) {
				if d.Type == html.ElementNode && d.Data == clipboardTag {
					value := attr(d, valueAttribute)
					candidate := Asset{Digest: value}
					if candidate.SHA256() != emptyString {
						a.Digest = value
					}
				}
			})
		}
		assets = append(assets, a)
		validList = true
		if len(assets) > maxReleaseAssets {
			parseErr = errors.New(errMsgTooManyReleaseAssets)
		}
	})
	if parseErr != nil {
		return nil, parseErr
	}
	if !validList {
		return nil, errors.New(errMsgOfficialAssetFragmentUnrecognizedStructure)
	}
	return assets, nil
}

// GitHub canonicalizes repository casing; tags and filenames remain case-sensitive.
func repositoryPath(path, owner, repo string) (string, bool) {
	parts := strings.SplitN(path, slash, pagePathParts)
	if len(parts) != pagePathParts || parts[firstIndex] != emptyString || !strings.EqualFold(parts[secondIndex], owner) || !strings.EqualFold(parts[pageRepoIndex], repo) {
		return emptyString, false
	}
	return slash + parts[pageSuffixIndex], true
}

func walk(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walk(child, fn)
	}
}
func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return emptyString
}
func nodeText(n *html.Node) string {
	var out []byte
	walk(n, func(n *html.Node) {
		if n.Type == html.TextNode {
			out = append(out, n.Data...)
		}
	})
	return string(out)
}

const (
	pageLimitMiB    = 2
	pagePathParts   = 4
	pageRepoIndex   = 2
	pageSuffixIndex = 3
)
