package github

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

// Publication is authenticated independently of installation of the app list.
type Publication struct {
	store.MarketRelease
	Sequence, Published int64
	Expires             time.Time
	Snapshot            string
}

func VerifyPublication(saved store.MarketRelease, now time.Time) (Publication, error) {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(marketPublicKey))
	h, err := verifyMarketHead([]byte(saved.Head), key, now)
	sum := sha256.Sum256(saved.Index)
	if err != nil || h.Commit != saved.Commit || hex.EncodeToString(sum[:]) != h.Index {
		return Publication{}, ErrMarketHead
	}
	var root struct {
		Version  int
		ID       string `json:"catalog_id"`
		Snapshot string `json:"snapshot_hash"`
	}
	if json.Unmarshal(saved.Index, &root) != nil || root.Version != marketIndexVersion || root.ID != store.MarketCatalog {
		return Publication{}, ErrMarketHead
	}
	digest, err := hex.DecodeString(root.Snapshot)
	if err != nil || len(digest) != sha256.Size || strings.ToLower(root.Snapshot) != root.Snapshot {
		return Publication{}, ErrMarketHead
	}
	return Publication{MarketRelease: saved, Sequence: h.Sequence, Published: h.Published, Expires: time.Unix(h.Expires, emptyCount), Snapshot: root.Snapshot}, nil
}

func (p Publication) File() CatalogFile {
	digest := sha256.Sum256(p.Index)
	return CatalogFile{CatalogBinding: CatalogBinding{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: ProjectCatalog, Commit: p.Commit, Representation: CatalogMedia, IndexSHA: hex.EncodeToString(digest[:]), SignedHead: p.Head}, CatalogIndex: p.Index}
}

// RequireSignature disables web discovery for release builds.
func (c CatalogReader) RequireSignature() CatalogReader {
	c.signedOnly = true
	return c
}

// ReadPublication stops at the signed root. Only an unpinned marketplace
// installation may use the legacy web flow, never a relay-only refresh.
func (c CatalogReader) ReadPublication(ctx context.Context, prior CatalogBinding, floor store.MarketRelease, signedOnly bool) (Publication, CatalogFile, error) {
	ctx = network.MarketRequest(ctx)
	c.signedOnly = c.signedOnly || signedOnly
	if prior.RepoID != unsetID && !marketIdentity(prior) {
		return Publication{}, CatalogFile{}, ErrCatalogIdentity
	}
	b, err := c.discoverMarket(ctx, floor.Head)
	if err != nil {
		if repairableDiscovery(ctx, err) {
			err = errors.Join(ErrMarketDiscovery, err)
		}
		return Publication{}, CatalogFile{}, err
	}
	if b.SignedHead == emptyString {
		legacy, e := c.fetchBinding(ctx, prior, b, true)
		return Publication{}, legacy, e
	}
	raw := floor.Index
	sum := sha256.Sum256(raw)
	if b.IndexSHA != hex.EncodeToString(sum[:]) {
		c.Proof = MarketProof{Commit: b.Commit, IndexSHA: b.IndexSHA}
		raw, err = c.MarketListIndex(ctx, b.Commit)
		if err != nil {
			return Publication{}, CatalogFile{}, err
		}
	}
	p, err := VerifyPublication(store.MarketRelease{Commit: b.Commit, Head: b.SignedHead, Index: raw}, time.Now())
	return p, CatalogFile{}, err
}
