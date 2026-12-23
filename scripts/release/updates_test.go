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

const (
	repoRoot           = "../.."
	windowsUpdateEntry = "GitHub Downloader.exe"
	productDisplayName = "GitTrove"
)

// Installed versions restart the original executable path after applying an update.
func TestWindowsUpdateEntryPoint(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, configFile))
	if err != nil {
		t.Fatal(err)
	}
	var build struct {
		Name    string
		Windows struct{ DisplayName string }
	}
	if err := json.Unmarshal(data, &build); err != nil {
		t.Fatal(err)
	}
	if build.Name+exeSuffix != windowsUpdateEntry || build.Windows.DisplayName != productDisplayName {
		t.Fatal(build)
	}
}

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
	c := config{Slug: sampleApp, Version: sample123, Identifier: sampleTestApp}
	c.Updates.PublicKey = base64.StdEncoding.EncodeToString(pub)
	c.Updates.GitHub = sampleOwnerRepo
	c.Updates.Deltas = sampleCount3
	archive := sampleApp123 + target + archiveSuffix
	delta := sampleApp122To12 + target + deltaSuffix
	manifest := updatePrefix + target + jsonSuffix
	for _, mode := range []string{sampleFirst, sampleIncremental, sampleChangedFile, sampleWrongPlatform, sampleWrongKind, sampleWrongRepo, sampleMissingDelta} {
		t.Run(mode, func(t *testing.T) {
			dir, dest := t.TempDir(), t.TempDir()
			write := func(name string, b []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), b, privateFileMode); err != nil {
					t.Fatal(err)
				}
			}
			sign := func(name, kind, from, data string) updateFile {
				write(name, []byte(data))
				digest := sha256.Sum256([]byte(data))
				signedTarget := target
				if mode == sampleWrongPlatform {
					signedTarget = darwinARM64
				}
				statement := fmt.Sprintf(formatMygoUpdateFile2NappTest, kind, signedTarget, from, digest)
				return updateFile{
					From: from, Size: int64(len(data)),
					URL:        urlGithubComOwnerRepoReleasesDownload + name,
					Signature:  base64.StdEncoding.EncodeToString(ed25519.Sign(key, digest[:])),
					Signature2: base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(statement))),
				}
			}
			full := sign(archive, archiveKind, emptyString, sampleFullArchive)
			patch := sign(delta, deltaKind, sample122, samplePatch)
			switch mode {
			case sampleChangedFile:
				write(delta, []byte(sampleOther))
			case sampleWrongKind:
				patch = sign(delta, archiveKind, sample122, samplePatch)
			case sampleWrongRepo:
				full.URL = urlGithubComOtherRepoReleasesDownload + archive
			case sampleMissingDelta:
				if err := os.Remove(filepath.Join(dir, delta)); err != nil {
					t.Fatal(err)
				}
			}
			var patches []updateFile
			if mode != sampleFirst {
				patches = append(patches, patch)
			}
			b, err := json.Marshal(struct {
				updateFile
				Version, Notes string
				Deltas         []updateFile
			}{full, c.Version, sampleReleaseNotes, patches})
			if err != nil {
				t.Fatal(err)
			}
			write(manifest, b)
			err = c.collectUpdates(dir, dest, target)
			if mode != sampleFirst && mode != sampleIncremental {
				if err == nil {
					t.Fatal(msgAcceptedInvalidUpdate)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			files, err := os.ReadDir(dest)
			if err != nil || len(files) != wantCount2+len(patches) {
				t.Fatal(files, err)
			}
		})
	}
}

const (
	formatMygoUpdateFile2NappTest         = "mygo-update-file-2\napp test.app\nkind %s\ntarget %s\nversion 1.2.3\nfrom %s\nsha256 %x\n"
	msgAcceptedInvalidUpdate              = "accepted invalid update"
	sample122                             = "1.2.2"
	sample123                             = "1.2.3"
	sampleApp                             = "app"
	sampleApp122To12                      = "app-1.2.2-to-1.2.3-"
	sampleApp123                          = "app-1.2.3-"
	sampleChangedFile                     = "changed-file"
	sampleFirst                           = "first"
	sampleFullArchive                     = "full archive"
	sampleIncremental                     = "incremental"
	sampleMissingDelta                    = "missing-delta"
	sampleOther                           = "other"
	sampleOwnerRepo                       = "owner/repo"
	samplePatch                           = "patch"
	sampleReleaseNotes                    = "Release notes"
	sampleTestApp                         = "test.app"
	sampleWrongKind                       = "wrong-kind"
	sampleWrongPlatform                   = "wrong-platform"
	sampleWrongRepo                       = "wrong-repo"
	urlGithubComOtherRepoReleasesDownload = "https://github.com/other/repo/releases/download/v1.2.3/"
	urlGithubComOwnerRepoReleasesDownload = "https://github.com/owner/repo/releases/download/v1.2.3/"
)
