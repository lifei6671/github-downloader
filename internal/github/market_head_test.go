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
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type signedMarketFixture struct {
	*marketFixture
	data []byte
	err  error
}

type rejectedThenLimited struct{ *marketFixture }

const (
	testRenewal     = "renew unchanged signed index"
	headRetryHeader = "Retry-After"
	headRetryDelay  = "120"
)

func (*rejectedThenLimited) Head(_ context.Context, verify func([]byte) error) ([]byte, error) {
	if err := verify([]byte(catBody)); err == nil {
		return nil, ErrCatalog
	}
	err := network.CheckStatus(&http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{headRetryHeader: {headRetryDelay}}})
	var status *network.StatusError
	if errors.As(err, &status) {
		status.RelayID = network.RelayID
	}
	return nil, err
}

func TestMarketHeadRejectionPreservesLimit(t *testing.T) {
	source := &rejectedThenLimited{&marketFixture{t: t, page: testMarketPage}}
	reader := CatalogReader{Market: source, HTTP: source}
	_, err := reader.discoverMarket(t.Context(), emptyString)
	var status *network.StatusError
	if !errors.Is(err, ErrMarketHead) || !errors.As(err, &status) || status.Status != http.StatusTooManyRequests ||
		status.RelayID != network.RelayID || status.RetryAfter != headRetryDelay || network.RetryAt(err).IsZero() || len(source.calls) != emptyCount {
		t.Fatal(err, source.calls)
	}
}

func (s *signedMarketFixture) Head(_ context.Context, verify func([]byte) error) ([]byte, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.data, verify(s.data)
}

func TestMarketSignedDiscovery(t *testing.T) {
	pin, err := base64.StdEncoding.DecodeString(strings.TrimSpace(marketPublicKey))
	if err != nil || len(pin) != ed25519.PublicKeySize {
		t.Fatal(err, len(pin))
	}
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sum := sha256.Sum256([]byte(catBody))
	h := marketStatement{Version: marketHeadVersion, Repository: store.MarketRepository, Owner: store.MarketOwner, Catalog: store.MarketCatalog, Branch: marketBranch, Commit: catSHA, Index: hex.EncodeToString(sum[:]), Sequence: singleItem + singleItem, Published: now.Unix(), Expires: now.Add(marketValidity).Unix(), Key: marketHeadKey}
	sign := func(v marketStatement) []byte {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := json.Marshal(marketEnvelope{Signed: v, Signature: ed25519.Sign(private, b)})
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	source := &signedMarketFixture{marketFixture: &marketFixture{t: t, page: testMarketPage}, data: sign(h)}
	reader := CatalogReader{Market: source, HTTP: source}
	b, err := reader.discoverWithKey(t.Context(), emptyString, key)
	if err != nil || b.Commit != h.Commit || b.IndexSHA != h.Index || b.SignedHead != string(source.data) {
		t.Fatal(b, err)
	}
	if _, err = reader.discoverWithKey(t.Context(), b.SignedHead, key); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyMarketHead(source.data, pin, now); !errors.Is(err, ErrMarketHead) {
		t.Fatal(err)
	}
	t.Run(testRenewal, func(t *testing.T) {
		original := marketPublicKey
		marketPublicKey = base64.StdEncoding.EncodeToString(key)
		defer func() { marketPublicKey = original }()
		renewed := h
		renewed.Sequence++
		fixture := &signedMarketFixture{marketFixture: &marketFixture{t: t}, data: sign(renewed)}
		client := CatalogReader{Market: fixture, HTTP: fixture}
		prior := b
		prior.SnapshotHash = h.Index
		// This fixture has no metadata transport. Any attempt to re-read
		// the root index fails, and a web or API fallback is recorded.
		got, err := client.Fetch(t.Context(), ProjectCatalog, prior)
		if err != nil || got.SignedHead != string(fixture.data) || got.Data != nil || got.CatalogIndex != nil || len(fixture.calls) != emptyCount {
			t.Fatal(err, fixture.calls)
		}
		prior.IndexSHA = emptyString
		if _, err = client.Fetch(t.Context(), ProjectCatalog, prior); !errors.Is(err, ErrCatalog) {
			t.Fatal(err)
		}
	})
	for _, change := range []func(*marketStatement){
		func(v *marketStatement) { v.Sequence-- },
		func(v *marketStatement) { v.Commit = strings.ToUpper(v.Commit) },
		func(v *marketStatement) { v.Sequence++; v.Index = strings.Repeat(testMarketRetryNow, len(v.Index)) },
		func(v *marketStatement) { v.Repository++ },
		func(v *marketStatement) { v.Owner++ },
		func(v *marketStatement) { v.Catalog = catRepo },
		func(v *marketStatement) { v.Key = catRepo },
		func(v *marketStatement) { v.Branch = testTagType },
		func(v *marketStatement) { v.Expires++ },
		func(v *marketStatement) { v.Published = now.Add(marketClockSkew + time.Minute).Unix() },
		func(v *marketStatement) { v.Published = now.Add(-marketValidity).Unix(); v.Expires = now.Unix() },
		func(v *marketStatement) { v.Expires-- },
	} {
		v := h
		change(&v)
		source.data = sign(v)
		if _, err = reader.discoverWithKey(t.Context(), b.SignedHead, key); !errors.Is(err, ErrMarketHead) {
			t.Fatal(v, err)
		}
	}
	source.data = []byte(strings.Replace(b.SignedHead, h.Index, strings.Repeat(testMarketRetryNow, len(h.Index)), singleItem))
	if _, err = reader.discoverWithKey(t.Context(), emptyString, key); !errors.Is(err, ErrMarketHead) {
		t.Fatal(err)
	}
	h.Sequence++
	h.Commit = strings.Repeat(testMarketRetryNow, len(catSHA))
	source.data = sign(h)
	if next, e := reader.discoverWithKey(t.Context(), b.SignedHead, key); e != nil || next.Commit != h.Commit {
		t.Fatal(next, e)
	}
	source.err = io.ErrUnexpectedEOF
	if _, err = reader.discoverWithKey(t.Context(), b.SignedHead, key); !errors.Is(err, source.err) || len(source.calls) != emptyCount {
		t.Fatal(err, source.calls)
	}
	// Only clients with no signed history may bootstrap from an old Registry.
	source.err = &network.StatusError{Status: http.StatusNotFound}
	if _, err = reader.discoverWithKey(t.Context(), emptyString, key); err != nil || len(source.calls) != singleItem || source.calls[firstIndex] != marketTreeURL {
		t.Fatal(err, source.calls)
	}
}

func TestMarketLegacyRefMovesDuringRead(t *testing.T) {
	sum := sha256.Sum256([]byte(catBody))
	m := &marketFixture{t: t, digest: hex.EncodeToString(sum[:]), page: testMarketPage}
	reader := CatalogReader{Market: m, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		if len(m.calls) != emptyCount {
			m.page = strings.Replace(testMarketPage, catSHA, strings.Repeat(testMarketRetryNow, len(catSHA)), singleItem)
		}
		return m.Do(r)
	})}
	if _, err := reader.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, ErrMarketMoved) {
		t.Fatal(err, m.calls)
	}
}
