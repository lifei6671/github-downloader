package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type updateFile struct {
	From, URL, Signature, Signature2 string
	Size                             int64
}

// Collect only files the generated manifest actually offers. Check the
// signatures again against the configured client key before distribution.
func (c config) collectUpdates(dir, dest, target string) error {
	manifest := "update-" + target + ".json"
	b, err := os.ReadFile(filepath.Join(dir, manifest))
	if err != nil {
		return err
	}
	var m struct {
		updateFile
		Version, Notes string
		Deltas         []updateFile
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	if len(b) > 1<<20 || m.Version != c.Version || m.Notes == "" || m.From != "" || len(m.Deltas) > c.Updates.Deltas {
		return fmt.Errorf("invalid %s or missing CHANGELOG.md notes for %s", manifest, c.Version)
	}
	key, err := base64.StdEncoding.DecodeString(c.Updates.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid updates.publicKey")
	}
	for i, file := range append([]updateFile{m.updateFile}, m.Deltas...) {
		name := c.Slug + "-" + c.Version + "-" + target + ".tar.gz"
		kind := "archive"
		if i > 0 {
			if !stable.MatchString(file.From) || file.Size >= m.Size {
				return fmt.Errorf("invalid delta from %q", file.From)
			}
			name = c.Slug + "-" + file.From + "-to-" + c.Version + "-" + target + ".delta"
			kind = "delta"
		}
		if file.URL != "https://github.com/"+c.Updates.GitHub+"/releases/download/v"+c.Version+"/"+name {
			return fmt.Errorf("unexpected URL for %s", name)
		}
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(data)
		// MyGo v1.0.0-beta.13 internal/update.File.Statement.
		statement := fmt.Appendf(nil, "mygo-update-file-2\napp %s\nkind %s\ntarget %s\nversion %s\nfrom %s\nsha256 %x\n", c.Identifier, kind, target, c.Version, file.From, digest)
		if file.Size <= 0 || int64(len(data)) != file.Size || !validSignature(key, digest[:], file.Signature) || !validSignature(key, statement, file.Signature2) {
			return fmt.Errorf("size or signature mismatch for %s", name)
		}
		if err := os.Rename(path, filepath.Join(dest, name)); err != nil {
			return err
		}
	}
	fmt.Printf("Verified signed archive and %d delta(s) for %s\n", len(m.Deltas), target)
	return os.Rename(filepath.Join(dir, manifest), filepath.Join(dest, manifest))
}

func validSignature(key ed25519.PublicKey, message []byte, signature string) bool {
	sig, err := base64.StdEncoding.DecodeString(signature)
	return err == nil && ed25519.Verify(key, message, sig)
}
