package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/net/html"
)

const (
	marketBranch       = "catalog"
	marketTreeURL      = catalogHost + ProjectCatalog + "/tree/" + marketBranch
	marketBranchType   = "branch"
	marketMetaTag      = "meta"
	marketScriptTag    = "script"
	marketDataTarget   = "data-target"
	marketData         = "react-app.embeddedData"
	metaName           = "name"
	metaContent        = "content"
	metaRepoID         = "octolytics-dimension-repository_id"
	metaOwnerID        = "octolytics-dimension-user_id"
	metaFullName       = "octolytics-dimension-repository_nwo"
	metaPublic         = "octolytics-dimension-repository_public"
	marketIndexVersion = 1
)

func marketIdentity(b CatalogBinding) bool {
	return b.RepoID == store.MarketRepository && b.OwnerID == store.MarketOwner && b.Name == ProjectCatalog
}

func marketCanRetry(ctx context.Context, err error) bool {
	return ctx.Err() == nil && network.MarketFallback(err) && !errors.Is(err, ErrCatalogIdentity) && !errors.Is(err, ErrCatalog)
}

// The branch page is an independent official first hop when the API is
// unreachable. Neither the repository identity nor the ref comes from a relay.
func (c CatalogReader) webMarket(ctx context.Context) (CatalogBinding, error) {
	ctx = network.WithRouteStage(ctx, network.MarketWeb)
	ctx, cancel := context.WithTimeout(network.FirstHop(ctx), releaseTimeout)
	defer cancel()
	doc, err := (&Client{HTTP: c.HTTP}).readHTML(ctx, marketTreeURL)
	if err != nil {
		return CatalogBinding{}, err
	}
	var commit string
	meta := make(map[string]string)
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case marketMetaTag:
			meta[attr(n, metaName)] = attr(n, metaContent)
		case marketScriptTag:
			if attr(n, marketDataTarget) != marketData {
				return
			}
			var data struct {
				Payload struct {
					CodeViewTreeRoute struct {
						RefInfo struct{ Name, RefType, CurrentOid string }
					}
				}
			}
			if json.Unmarshal([]byte(nodeText(n)), &data) != nil {
				return
			}
			ref := data.Payload.CodeViewTreeRoute.RefInfo
			if ref.Name == marketBranch && ref.RefType == marketBranchType {
				commit = ref.CurrentOid
			}
		}
	})
	if !ValidCommit(commit) || meta[metaRepoID] == emptyString || meta[metaOwnerID] == emptyString || meta[metaFullName] == emptyString || meta[metaPublic] == emptyString {
		return CatalogBinding{}, ErrCatalog
	}
	if meta[metaRepoID] != strconv.Itoa(store.MarketRepository) || meta[metaOwnerID] != strconv.Itoa(store.MarketOwner) || meta[metaFullName] != ProjectCatalog || meta[metaPublic] != strconv.FormatBool(true) {
		return CatalogBinding{}, ErrCatalogIdentity
	}
	return CatalogBinding{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: ProjectCatalog, Commit: commit, Representation: CatalogMedia}, nil
}

func (c CatalogReader) catalogData(ctx context.Context, b CatalogBinding, web bool) ([]byte, error) {
	ctx = network.WithRouteStage(ctx, network.MarketList)
	var expected string
	if c.Market != nil {
		raw, err := c.MarketIconIndex(ctx, b.Commit)
		if err != nil && (web || !marketCanRetry(ctx, err)) {
			return nil, err
		}
		network.RouteFallback(ctx, err)
		if raw != nil && err == nil {
			var index struct {
				Version  int
				ID       string `json:"catalog_id"`
				Snapshot string `json:"snapshot_hash"`
			}
			if json.Unmarshal(raw, &index) != nil || index.Version != marketIndexVersion || index.ID != store.MarketCatalog || index.Snapshot == emptyString {
				return nil, ErrCatalog
			}
			expected = index.Snapshot
			data, err := c.Market.Catalog(ctx, b.Commit, expected)
			if web || !marketCanRetry(ctx, err) {
				return data, err
			}
			network.RouteFallback(ctx, err)
		}
	}
	data, _, err := c.read(ctx, b.Name, catalogFile+b.Commit, CatalogBinding{})
	if err == nil && expected != emptyString {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != expected {
			return nil, network.ErrMarketFile
		}
	}
	return data, err
}
