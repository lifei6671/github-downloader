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
	manifest := updatePrefix + target + jsonSuffix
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
	if len(b) > singleItem<<mibShift || m.Version != c.Version || m.Notes == emptyString || m.From != emptyString || len(m.Deltas) > c.Updates.Deltas {
		return fmt.Errorf(errNotesFormat, manifest, c.Version)
	}
	key, err := base64.StdEncoding.DecodeString(c.Updates.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New(errPublicKey)
	}
	for i, file := range append([]updateFile{m.updateFile}, m.Deltas...) {
		name := c.Slug + hyphen + c.Version + hyphen + target + archiveSuffix
		kind := archiveKind
		if i > firstIndex {
			if !stable.MatchString(file.From) || file.Size >= m.Size {
				return fmt.Errorf(errDeltaFormat, file.From)
			}
			name = c.Slug + hyphen + file.From + deltaSeparator + c.Version + hyphen + target + deltaSuffix
			kind = deltaKind
		}
		if file.URL != githubPrefix+c.Updates.GitHub+releasePath+c.Version+slash+name {
			return fmt.Errorf(errURLFormat, name)
		}
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(data)
		// MyGo v1.0.0-beta.13 internal/update.File.Statement.
		statement := fmt.Appendf(nil, signatureFormat, c.Identifier, kind, target, c.Version, file.From, digest)
		if file.Size <= emptyBytes || int64(len(data)) != file.Size || !validSignature(key, digest[:], file.Signature) || !validSignature(key, statement, file.Signature2) {
			return fmt.Errorf(errSignatureFormat, name)
		}
		if err := os.Rename(path, filepath.Join(dest, name)); err != nil {
			return err
		}
	}
	fmt.Printf(verifiedFormat, len(m.Deltas), target)
	return os.Rename(filepath.Join(dir, manifest), filepath.Join(dest, manifest))
}

func validSignature(key ed25519.PublicKey, message []byte, signature string) bool {
	sig, err := base64.StdEncoding.DecodeString(signature)
	return err == nil && ed25519.Verify(key, message, sig)
}

const (
	archiveKind        = "archive"
	archiveSuffix      = ".tar.gz"
	deltaKind          = "delta"
	deltaSeparator     = "-to-"
	deltaSuffix        = ".delta"
	emptyBytes         = 0
	errDeltaFormat     = "invalid delta from %q"
	errNotesFormat     = "invalid %s or missing CHANGELOG.md notes for %s"
	errPublicKey       = "invalid updates.publicKey"
	errSignatureFormat = "size or signature mismatch for %s"
	errURLFormat       = "unexpected URL for %s"
	githubPrefix       = "https://github.com/"
	jsonSuffix         = ".json"
	releasePath        = "/releases/download/v"
	signatureFormat    = "mygo-update-file-2\napp %s\nkind %s\ntarget %s\nversion %s\nfrom %s\nsha256 %x\n"
	updatePrefix       = "update-"
	verifiedFormat     = "Verified signed archive and %d delta(s) for %s\n"
)
