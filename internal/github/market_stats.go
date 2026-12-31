package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/lifei6671/github-downloader/internal/network"
)

const verifiedMetadataKey = "market/verified/v1/"

// MarketProof describes the checked index of a signed or web-verified commit.
// Old publications can omit any of these descriptors.
type MarketProof struct {
	Commit, IndexSHA string
	IconsIndex       *MarketFile `json:"icons_index"`
	Icons            *MarketFile `json:"icons"`
	Listings         *MarketFile `json:"listings"`
}

type StatsFile = MarketFile

type MarketFile struct {
	Version int    `json:"version"`
	Size    int    `json:"size"`
	SHA256  string `json:"sha256"`
}

func (f MarketFile) Valid() bool {
	sum, err := hex.DecodeString(f.SHA256)
	return err == nil && len(sum) == sha256.Size && strings.ToLower(f.SHA256) == f.SHA256 &&
		f.Size > emptyCount && f.Size <= catalogMetadataLimit
}

func (f MarketFile) Verify(data []byte) error {
	if len(data) != f.Size {
		return network.ErrMarketFile
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != f.SHA256 {
		return network.ErrMarketFile
	}
	return nil
}

// Only the shared marketplace transport can use the authenticated route.
// Keep official-only readers available for legacy sources and local fixtures.
type marketTransfer interface {
	Metadata(context.Context, string, network.CatalogResource, string) ([]byte, error)
}

func (c CatalogReader) verifiedMetadata(ctx context.Context, commit string, kind network.CatalogResource, digest string) ([]byte, error) {
	if transport, ok := c.Market.(marketTransfer); ok {
		return transport.Metadata(network.MarketRequest(ctx), commit, kind, digest)
	}
	return nil, ErrCatalog
}

func (c CatalogReader) metadataFile(ctx context.Context, commit string, kind network.CatalogResource, file MarketFile) ([]byte, error) {
	if !ValidCommit(commit) || file.Version != marketIndexVersion || !file.Valid() {
		return nil, ErrCatalog
	}
	var data []byte
	var err error
	// One replaceable slot per fixed file kind. Count and digest are
	// rechecked on every read. Business decoders still verify the snapshot.
	cacheKey := verifiedMetadataKey + string(kind)
	if c.MetadataCache != nil {
		err = c.MetadataCache.Get(ctx, cacheKey, &data)
		if err == nil && file.Verify(data) == nil {
			return data, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if _, ok := c.Market.(marketTransfer); ok {
		data, err = c.verifiedMetadata(ctx, commit, kind, file.SHA256)
	} else if kind == network.CatalogIconIndex && c.Market != nil {
		data, err = c.Market.Index(network.MarketRequest(ctx), commit)
	} else if c.Raw != nil {
		data, err = c.rawJSON(network.MarketRequest(ctx), ProjectCatalog, commit, kind, catalogMetadataLimit)
	} else {
		return nil, ErrCatalog
	}
	if err != nil {
		return nil, err
	}
	if err = file.Verify(data); err != nil {
		return nil, err
	}
	if c.MetadataCache != nil {
		if err = c.MetadataCache.Put(ctx, cacheKey, data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (c CatalogReader) MarketStats(ctx context.Context, commit string, file StatsFile) ([]byte, error) {
	return c.metadataFile(network.WithRouteStage(ctx, network.MarketStats), commit, network.CatalogStats, file)
}
