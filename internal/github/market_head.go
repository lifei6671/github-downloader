package github

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketHeadVersion    = 1
	marketHeadKey        = "gittrove-catalog-v1"
	marketValidity       = 7 * 24 * time.Hour
	marketClockSkew      = 5 * time.Minute
	marketHeadError      = "untrusted or outdated marketplace publication"
	marketDiscoveryError = "marketplace publication unavailable"
	marketMovedError     = "marketplace changed during refresh"
)

//go:embed catalog-head.pub
var marketPublicKey string

var ErrMarketHead = errors.New(marketHeadError)
var ErrMarketMoved = errors.New(marketMovedError)

// The signing input is the compact ASCII serialization in this field order.
// None of the fields can supply a URL, a key, or a credential.
type marketStatement struct {
	Version    int    `json:"version"`
	Repository int64  `json:"repository_id"`
	Owner      int64  `json:"owner_id"`
	Catalog    string `json:"catalog_id"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit"`
	Sequence   int64  `json:"sequence"`
	Index      string `json:"index_sha256"`
	Published  int64  `json:"published_at"`
	Expires    int64  `json:"expires_at"`
	Key        string `json:"key_id"`
}
type marketEnvelope struct {
	Signed    marketStatement `json:"signed"`
	Signature []byte          `json:"signature"`
}

func verifyMarketHead(raw []byte, key ed25519.PublicKey, now time.Time) (marketStatement, error) {
	var envelope marketEnvelope
	if len(key) != ed25519.PublicKeySize || json.Unmarshal(raw, &envelope) != nil {
		return marketStatement{}, ErrMarketHead
	}
	h := envelope.Signed
	digest, err := hex.DecodeString(h.Index)
	if err != nil || len(digest) != sha256.Size || strings.ToLower(h.Index) != h.Index ||
		h.Version != marketHeadVersion || h.Repository != store.MarketRepository || h.Owner != store.MarketOwner ||
		h.Catalog != store.MarketCatalog || h.Branch != marketBranch || !ValidCommit(h.Commit) ||
		h.Key != marketHeadKey || h.Sequence <= emptyCount || h.Published <= emptyCount ||
		h.Expires <= h.Published || h.Expires-h.Published > int64(marketValidity/time.Second) {
		return marketStatement{}, ErrMarketHead
	}
	// Archived metadata still sets a rollback floor after it expires.
	if !now.IsZero() && (h.Published > now.Add(marketClockSkew).Unix() || h.Expires <= now.Unix()) {
		return marketStatement{}, ErrMarketHead
	}
	canonical, _ := json.Marshal(envelope)
	statement, _ := json.Marshal(h)
	if !bytes.Equal(canonical, raw) || !ed25519.Verify(key, statement, envelope.Signature) {
		return marketStatement{}, ErrMarketHead
	}
	return h, nil
}

// CheckMarketArchive authenticates the local checkpoint, not the current tip.
// An expired signature may only describe an already installed snapshot.
func CheckMarketArchive(raw, commit string, index []byte) error {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(marketPublicKey))
	h, err := verifyMarketHead([]byte(raw), key, time.Time{})
	sum := sha256.Sum256(index)
	if err != nil || h.Commit != commit || h.Index != hex.EncodeToString(sum[:]) {
		return ErrMarketHead
	}
	return nil
}

var ErrMarketDiscovery = errors.New(marketDiscoveryError)

func repairableDiscovery(ctx context.Context, err error) bool {
	if !network.RawFallback(ctx, err) || errors.Is(err, ErrCatalogIdentity) || errors.Is(err, ErrCatalog) || errors.Is(err, ErrMarketHead) || errors.Is(err, network.ErrMarketFile) {
		return false
	}
	reason := network.TLSReason(err)
	return reason == emptyString || reason == network.TLSTimeout || reason == network.TLSInterrupted
}

type headSource interface {
	Head(context.Context, func([]byte) error) ([]byte, error)
}

func (c CatalogReader) discoverMarket(ctx context.Context, prior string) (CatalogBinding, error) {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(marketPublicKey))
	return c.discoverWithKey(ctx, prior, key)
}

func (c CatalogReader) discoverWithKey(ctx context.Context, prior string, key ed25519.PublicKey) (CatalogBinding, error) {
	var floor marketStatement
	if prior != emptyString {
		var err error
		floor, err = verifyMarketHead([]byte(prior), key, time.Time{})
		if err != nil {
			return CatalogBinding{}, err
		}
	}
	if transport, ok := c.Market.(headSource); ok {
		var rejected bool
		var accepted CatalogBinding
		_, err := transport.Head(ctx, func(data []byte) error {
			h, e := verifyMarketHead(data, key, time.Now())
			if e != nil || h.Sequence < floor.Sequence || h.Sequence == floor.Sequence && h != floor ||
				h.Commit == floor.Commit && h.Index != floor.Index || h.Published < floor.Published {
				rejected = true
				return ErrMarketHead
			}
			accepted = CatalogBinding{RepoID: h.Repository, OwnerID: h.Owner, Name: ProjectCatalog, Commit: h.Commit, Representation: CatalogMedia, IndexSHA: h.Index, SignedHead: string(data)}
			return nil
		})
		if err == nil && accepted.SignedHead != emptyString {
			return accepted, nil
		}
		if rejected || err == nil || errors.Is(err, network.ErrMarketFile) {
			var status *network.StatusError
			if errors.As(err, &status) && !network.RawFallback(ctx, err) {
				return CatalogBinding{}, errors.Join(ErrMarketHead, err)
			}
			return CatalogBinding{}, ErrMarketHead
		}
		if c.signedOnly || prior != emptyString || !network.RawFallback(ctx, err) {
			return CatalogBinding{}, err
		}
	} else if c.signedOnly || prior != emptyString {
		return CatalogBinding{}, ErrMarketHead
	}
	// Only installations that have never accepted a signed publication may
	// bootstrap from the older, identity-checked official views.
	return c.webMarket(ctx)
}
