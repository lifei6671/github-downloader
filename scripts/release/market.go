package main

import (
	"context"
	"errors"
	"os"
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
	errMissingMarket  = "desktop executable is missing the registry snapshot"
)

func marketSnapshot(path string) ([]byte, error) {
	if path != emptyString {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return data, app.ValidateMarketSeed(data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), marketTimeout)
	defer cancel()
	svc := network.New(&network.Hosts{}, true)
	defer svc.Close()
	return app.PrepareMarketSeed(ctx, github.CatalogReader{HTTP: svc})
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
