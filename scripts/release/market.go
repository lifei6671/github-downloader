package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	prepareMarketFlag = "prepare-market"
	prepareMarketHelp = "Fetch and validate a shared registry snapshot, then exit"
	marketFlag        = "market"
	marketHelp        = "Use a prepared registry snapshot instead of fetching one"
	marketTimeout     = 3 * time.Minute
	commandDir        = "cmd"
	appSourceDir      = "internal/app"
	errMissingMarket  = "desktop executable is missing the registry snapshot"
	registryRemote    = "https://github.com/" + github.ProjectCatalog + ".git"
	archivePrefix     = "catalog-signatures-*"
	archiveBranch     = "catalog-signatures"
	archiveRecord     = "record.json"
	gitProgram        = "git"
	gitClone          = "clone"
	gitBranch         = "--branch"
	gitShallow        = "--depth=1"
	gitNoTags         = "--no-tags"
)

func buildCLIWithRelays(work, path, target string, seed []byte) (err error) {
	data, err := app.PrepareRelaySeed(seed)
	if err != nil {
		return err
	}
	staged := filepath.Join(appSourceDir, app.RelaySeedPath)
	if err = writeSnapshot(staged, data); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.Remove(staged)) }()
	return buildCLI(work, path, target)
}

func marketSnapshot(path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), marketTimeout)
	defer cancel()
	var data []byte
	var err error
	if path != emptyString {
		data, err = os.ReadFile(path)
		if err == nil {
			err = app.ValidateMarketSeed(data)
		}
	} else {
		svc := network.New(&network.Hosts{}, true)
		defer svc.Close()
		reader := github.CatalogReader{HTTP: svc, Raw: svc.RawCatalog, Market: svc.MarketRoutes()}
		data, err = app.PrepareMarketSeed(ctx, reader.RequireSignature())
	}
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(emptyString, archivePrefix)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	// Use the protected Git ref, independent of the potentially stale Raw
	// response. A missing log or pending publication blocks packaging.
	cmd := exec.CommandContext(ctx, gitProgram, gitClone, gitShallow, gitNoTags, gitBranch, archiveBranch, registryRemote, dir)
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return nil, err
	}
	record, err := os.ReadFile(filepath.Join(dir, archiveRecord))
	if err != nil {
		return nil, err
	}
	if err = app.ConfirmReleaseSeed(data, record); err != nil {
		return nil, err
	}
	return data, nil
}

// Never overwrite or reuse a snapshot left behind by another build.
func writeSnapshot(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), releaseDirMode); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, releaseFileMode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func prepareMarket(path string) error {
	data, err := marketSnapshot(emptyString)
	if err != nil {
		return err
	}
	return writeSnapshot(path, data)
}
