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
	base := "https://github.com/" + q.Owner + "/" + q.Repo + "/releases/"
	endpoint := base + "latest"
	if q.Tag != "" {
		endpoint = base + "tag/" + url.PathEscape(q.Tag)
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
		if n.Data == "include-fragment" && strings.Contains(attr(n, "src"), "/releases/expanded_assets/") {
			fragment = attr(n, "src")
		}
		if n.Data == "h1" && title == "" {
			title = strings.TrimSpace(nodeText(n))
		}
	})
	if fragment == "" {
		return Release{}, errors.New("official Release page: asset fragment not found")
	}
	u, err := url.Parse(fragment)
	if err != nil {
		return Release{}, errors.New("invalid asset fragment URL")
	}
	pageURL, _ := url.Parse(endpoint)
	u = pageURL.ResolveReference(u)
	prefix := "/releases/expanded_assets/"
	path, sameRepo := repositoryPath(u.Path, q.Owner, q.Repo)
	if network.ValidateURL(u) != nil || u.Host != "github.com" || u.RawQuery != "" || u.Fragment != "" || !sameRepo || !strings.HasPrefix(path, prefix) {
		return Release{}, errors.New("unexpected asset fragment URL")
	}
	tag := strings.TrimPrefix(path, prefix)
	if tag == "" || (q.Tag != "" && tag != q.Tag) {
		return Release{}, errors.New("Release tag does not match asset fragment")
	}
	assetsDoc, err := c.readHTML(ctx, u.String())
	if err != nil {
		return Release{}, err
	}
	assets, err := pageAssets(assetsDoc, q.Owner, q.Repo, tag)
	if err != nil {
		return Release{}, err
	}
	return Release{Tag: tag, Name: title, URL: base + "tag/" + url.PathEscape(tag), Assets: assets, Provider: "official-web"}, nil
}

func (c *Client) readHTML(ctx context.Context, endpoint string) (*html.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &metadataTransportError{err}
	}
	defer res.Body.Close()
	if err := network.CheckStatus(res); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil {
		return nil, &metadataTransportError{err}
	}
	if len(data) > 2<<20 {
		return nil, errors.New("Release HTML exceeds 2 MiB")
	}
	doc, err := html.Parse(strings.NewReader(string(data)))
	if err != nil {
		return nil, fmt.Errorf("parse official Release HTML: %w", err)
	}
	return doc, nil
}

func pageAssets(doc *html.Node, owner, repo, tag string) ([]Asset, error) {
	prefix := "/releases/download/" + tag + "/"
	var assets []Asset
	seen := map[string]bool{}
	validList := false
	var parseErr error
	walk(doc, func(n *html.Node) {
		if parseErr != nil || n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		u, err := url.Parse(attr(n, "href"))
		if err != nil {
			parseErr = errors.New("invalid asset link")
			return
		}
		path, sameRepo := repositoryPath(u.Path, owner, repo)
		if sameRepo && (path == "/archive/refs/tags/"+tag+".zip" || path == "/archive/refs/tags/"+tag+".tar.gz") && (u.Host == "" || u.Host == "github.com") && u.RawQuery == "" && u.Fragment == "" {
			validList = true
			return
		}
		if !strings.Contains(u.Path, "/releases/download/") {
			return
		}
		if u.Host == "" {
			u.Scheme = "https"
			u.Host = "github.com"
		}
		if network.ValidateURL(u) != nil || u.Host != "github.com" || u.RawQuery != "" || u.Fragment != "" || !sameRepo || !strings.HasPrefix(path, prefix) {
			parseErr = errors.New("asset link does not match Release")
			return
		}
		name := strings.TrimPrefix(path, prefix)
		if name == "" || strings.Contains(name, "/") {
			parseErr = errors.New("invalid asset filename")
			return
		}
		if seen[u.String()] {
			return
		}
		seen[u.String()] = true
		a := Asset{Name: name, URL: u.String(), Size: -1}
		// The official page renders the digest in this asset's list row.
		row := n.Parent
		for row != nil && row.Data != "li" {
			row = row.Parent
		}
		if row != nil {
			walk(row, func(d *html.Node) {
				if d.Type == html.ElementNode && d.Data == "clipboard-copy" {
					value := attr(d, "value")
					candidate := Asset{Digest: value}
					if candidate.SHA256() != "" {
						a.Digest = value
					}
				}
			})
		}
		assets = append(assets, a)
		validList = true
		if len(assets) > 1000 {
			parseErr = errors.New("too many Release assets")
		}
	})
	if parseErr != nil {
		return nil, parseErr
	}
	if !validList {
		return nil, errors.New("official asset fragment: unrecognized structure")
	}
	return assets, nil
}

// GitHub canonicalizes repository casing; tags and filenames remain case-sensitive.
func repositoryPath(path, owner, repo string) (string, bool) {
	parts := strings.SplitN(path, "/", 4)
	if len(parts) != 4 || parts[0] != "" || !strings.EqualFold(parts[1], owner) || !strings.EqualFold(parts[2], repo) {
		return "", false
	}
	return "/" + parts[3], true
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
	return ""
}
func nodeText(n *html.Node) string {
	var out strings.Builder
	walk(n, func(n *html.Node) {
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
		}
	})
	return out.String()
}
