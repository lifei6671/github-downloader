package github

import (
	"context"
	"errors"
	"net/http"

	"github.com/lifei6671/github-downloader/internal/network"
)

const catalogIconsFile = "/contents/icons.json?ref="

// Request raw bytes while retaining the smaller metadata limit in CatalogReader.read.
type iconContents struct{ HTTPDoer }

func (c iconContents) Do(req *http.Request) (*http.Response, error) {
	req.Header.Set(headerAccept, CatalogMedia)
	return c.HTTPDoer.Do(req)
}

// MarketIcons reads exactly one optional file at the verified catalog commit.
func (c CatalogReader) MarketIcons(ctx context.Context, commit string) ([]byte, error) {
	if !ValidCommit(commit) {
		return nil, ErrCatalog
	}
	c.HTTP = iconContents{c.HTTP}
	b, _, err := c.read(ctx, ProjectCatalog, catalogIconsFile+commit, CatalogBinding{})
	var status *network.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return nil, nil
	}
	return b, err
}
