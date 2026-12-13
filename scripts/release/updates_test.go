package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCollectSignedUpdates(t *testing.T) {
	for _, target := range []string{windowsTarget, macTarget} {
		t.Run(target, func(t *testing.T) { checkSignedUpdates(t, target) })
	}
}

func checkSignedUpdates(t *testing.T, target string) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := config{Slug: "app", Version: "1.2.3", Identifier: "test.app"}
	c.Updates.PublicKey = base64.StdEncoding.EncodeToString(pub)
	c.Updates.GitHub = "owner/repo"
	c.Updates.Deltas = 3
	archive := "app-1.2.3-" + target + ".tar.gz"
	delta := "app-1.2.2-to-1.2.3-" + target + ".delta"
	manifest := "update-" + target + ".json"
	for _, mode := range []string{"first", "incremental", "changed-file", "wrong-platform", "wrong-kind", "wrong-repo", "missing-delta"} {
		t.Run(mode, func(t *testing.T) {
			dir, dest := t.TempDir(), t.TempDir()
			write := func(name string, b []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			sign := func(name, kind, from, data string) updateFile {
				write(name, []byte(data))
				digest := sha256.Sum256([]byte(data))
				signedTarget := target
				if mode == "wrong-platform" {
					signedTarget = "darwin-arm64"
				}
				statement := fmt.Sprintf("mygo-update-file-2\napp test.app\nkind %s\ntarget %s\nversion 1.2.3\nfrom %s\nsha256 %x\n", kind, signedTarget, from, digest)
				return updateFile{
					From: from, Size: int64(len(data)),
					URL:        "https://github.com/owner/repo/releases/download/v1.2.3/" + name,
					Signature:  base64.StdEncoding.EncodeToString(ed25519.Sign(key, digest[:])),
					Signature2: base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(statement))),
				}
			}
			full := sign(archive, "archive", "", "full archive")
			patch := sign(delta, "delta", "1.2.2", "patch")
			switch mode {
			case "changed-file":
				write(delta, []byte("other"))
			case "wrong-kind":
				patch = sign(delta, "archive", "1.2.2", "patch")
			case "wrong-repo":
				full.URL = "https://github.com/other/repo/releases/download/v1.2.3/" + archive
			case "missing-delta":
				if err := os.Remove(filepath.Join(dir, delta)); err != nil {
					t.Fatal(err)
				}
			}
			var patches []updateFile
			if mode != "first" {
				patches = append(patches, patch)
			}
			b, err := json.Marshal(struct {
				updateFile
				Version, Notes string
				Deltas         []updateFile
			}{full, c.Version, "Release notes", patches})
			if err != nil {
				t.Fatal(err)
			}
			write(manifest, b)
			err = c.collectUpdates(dir, dest, target)
			if mode != "first" && mode != "incremental" {
				if err == nil {
					t.Fatal("accepted invalid update")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			files, err := os.ReadDir(dest)
			if err != nil || len(files) != 2+len(patches) {
				t.Fatal(files, err)
			}
		})
	}
}
