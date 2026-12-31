// Loaded only by go test -overlay=tests/relay/overlay.json. Exercise the
// production verifier without shipping a test key or a configurable trust root.
package github

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

func DisposableSigner() func(string, int64, []byte) string {
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	marketPublicKey = base64.StdEncoding.EncodeToString(key)
	return func(commit string, sequence int64, root []byte) string {
		sum := sha256.Sum256(root)
		now := time.Now()
		h := marketStatement{Version: marketHeadVersion, Repository: store.MarketRepository, Owner: store.MarketOwner, Catalog: store.MarketCatalog, Branch: marketBranch, Commit: commit, Index: hex.EncodeToString(sum[:]), Sequence: sequence, Published: now.Unix(), Expires: now.Add(marketValidity).Unix(), Key: marketHeadKey}
		message, _ := json.Marshal(h)
		raw, _ := json.Marshal(marketEnvelope{Signed: h, Signature: ed25519.Sign(private, message)})
		return string(raw)
	}
}
