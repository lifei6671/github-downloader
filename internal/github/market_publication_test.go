package github

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

type rootFixture struct {
	*marketDigestFixture
	signed *signedMarketFixture
}

func (r rootFixture) Head(ctx context.Context, check func([]byte) error) ([]byte, error) {
	return r.signed.Head(ctx, check)
}

func TestRelayRootStopsBeforeCatalogAndPinsRenewal(t *testing.T) {
	key, secret, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	original := marketPublicKey
	marketPublicKey = base64.StdEncoding.EncodeToString(key)
	defer func() { marketPublicKey = original }()
	sum := sha256.Sum256([]byte(catBody))
	raw := []byte(testMarketIndex + hex.EncodeToString(sum[:]) + testMarketIndexEnd)
	root := sha256.Sum256(raw)
	now := time.Now()
	h := marketStatement{Version: marketHeadVersion, Repository: store.MarketRepository, Owner: store.MarketOwner, Catalog: store.MarketCatalog, Branch: marketBranch, Commit: catSHA, Index: hex.EncodeToString(root[:]), Sequence: singleItem, Published: now.Unix(), Expires: now.Add(marketValidity).Unix(), Key: marketHeadKey}
	fixture := &marketFixture{t: t, catalogIndex: raw}
	source := rootFixture{&marketDigestFixture{marketFixture: fixture}, &signedMarketFixture{marketFixture: fixture}}
	sign := func() {
		data, e := json.Marshal(h)
		if e != nil {
			t.Fatal(e)
		}
		source.signed.data, e = json.Marshal(marketEnvelope{Signed: h, Signature: ed25519.Sign(secret, data)})
		if e != nil {
			t.Fatal(e)
		}
	}
	sign()
	reader := CatalogReader{Market: source, HTTP: source}
	p, f, err := reader.ReadPublication(t.Context(), CatalogBinding{}, store.MarketRelease{}, true)
	if err != nil || f.Data != nil || p.Sequence != h.Sequence || source.metadataCalls != singleItem || len(fixture.calls) != emptyCount {
		t.Fatal(p, err, fixture.calls)
	}
	h.Sequence++
	sign()
	next, _, err := reader.ReadPublication(t.Context(), CatalogBinding{}, p.MarketRelease, true)
	if err != nil || next.Sequence != h.Sequence || source.metadataCalls != singleItem {
		t.Fatal(next, err)
	}
	h.Sequence--
	sign()
	if _, _, err = reader.ReadPublication(t.Context(), CatalogBinding{}, next.MarketRelease, true); !errors.Is(err, ErrMarketHead) {
		t.Fatal(err)
	}
	if _, err = VerifyPublication(next.MarketRelease, next.Expires); !errors.Is(err, ErrMarketHead) {
		t.Fatal(err)
	}
	if _, _, err = (CatalogReader{Market: fixture, HTTP: fixture}).ReadPublication(t.Context(), CatalogBinding{}, store.MarketRelease{}, true); !errors.Is(err, ErrMarketHead) || len(fixture.calls) != emptyCount {
		t.Fatal(err, fixture.calls)
	}
}
