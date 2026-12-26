package github

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	catalogIconsFile  = "/contents/icons.json?ref="
	catalogIconIndex  = "/contents/icons-index.json?ref="
	catalogPartPrefix = "/contents/icons-"
	catalogPartSuffix = ".part?ref="
)

// Request raw bytes while retaining the smaller metadata limit in CatalogReader.read.
type iconContents struct{ HTTPDoer }

func (c iconContents) Do(req *http.Request) (*http.Response, error) {
	req.Header.Set(headerAccept, CatalogMedia)
	return c.HTTPDoer.Do(req)
}

// MarketIcons reads the legacy single-file pack at the verified commit.
func (c CatalogReader) MarketIcons(ctx context.Context, commit string) ([]byte, error) {
	return c.optionalArtwork(network.WithRouteStage(ctx, network.MarketIcons), catalogIconsFile, commit)
}

func (c CatalogReader) MarketIconIndex(ctx context.Context, commit string) ([]byte, error) {
	ctx = network.WithRouteStage(ctx, network.MarketIndex)
	if c.Market != nil && ValidCommit(commit) {
		data, err := c.Market.Index(ctx, commit)
		var status *network.StatusError
		if errors.As(err, &status) && status.Status == http.StatusNotFound {
			return nil, nil
		}
		if !marketCanRetry(ctx, err) {
			return data, err
		}
		network.RouteFallback(ctx, err)
	}
	return c.optionalArtwork(ctx, catalogIconIndex, commit)
}

// A manifest can never supply a URL, pathname or ref. Missing parts are errors.
func (c CatalogReader) MarketIconPart(ctx context.Context, commit string, index int, digest string) ([]byte, error) {
	if !ValidCommit(commit) || index < emptyCount {
		return nil, ErrCatalog
	}
	ctx = network.WithRouteStage(ctx, network.MarketIcons)
	if c.Market != nil {
		data, err := c.Market.IconPart(ctx, commit, index, digest)
		if !marketCanRetry(ctx, err) {
			return data, err
		}
		network.RouteFallback(ctx, err)
	}
	c.HTTP = iconContents{c.HTTP}
	data, _, err := c.read(ctx, ProjectCatalog, catalogPartPrefix+strconv.Itoa(index)+catalogPartSuffix+commit, CatalogBinding{})
	return data, err
}

func (c CatalogReader) optionalArtwork(ctx context.Context, file, commit string) ([]byte, error) {
	if !ValidCommit(commit) {
		return nil, ErrCatalog
	}
	c.HTTP = iconContents{c.HTTP}
	b, _, err := c.read(ctx, ProjectCatalog, file+commit, CatalogBinding{})
	var status *network.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return nil, nil
	}
	return b, err
}
