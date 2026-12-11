// Package app assembles the shared services for the CLI and desktop.
package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type App struct {
	Store     *store.Store
	Hosts     *network.Hosts
	Network   *network.Service
	GitHub    *github.Client
	Downloads *downloader.Engine
}

func Open(ctx context.Context, dataDir string, systemDNS bool) (*App, error) {
	if dataDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		dataDir = filepath.Join(dir, "GitHubDownloader")
	}
	db, err := store.Open(filepath.Join(dataDir, "state.db"))
	if err != nil {
		return nil, err
	}
	hosts, err := network.NewHosts(ctx, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	net := network.New(hosts, systemDNS)
	var fallback bool
	if err := db.Get(ctx, "attachment_fallback", &fallback); err != nil && !errors.Is(err, sql.ErrNoRows) {
		net.Close()
		db.Close()
		return nil, err
	}
	// The CLI baseline must remain official-only even after a saved relay opt-in.
	net.SetFallbackEnabled(fallback && !systemDNS)
	engine, err := downloader.New(ctx, db, net)
	if err != nil {
		net.Close()
		db.Close()
		return nil, err
	}
	return &App{Store: db, Hosts: hosts, Network: net, GitHub: &github.Client{HTTP: net, Store: db}, Downloads: engine}, nil
}

func (a *App) Close() error { a.Downloads.Shutdown(); a.Network.Close(); return a.Store.Close() }

// SetFallback stores the explicit opt-in for the reviewed attachment service.
func (a *App) SetFallback(ctx context.Context, enabled bool) error {
	if err := a.Store.Put(ctx, "attachment_fallback", enabled); err != nil {
		return err
	}
	a.Network.SetFallbackEnabled(enabled)
	return nil
}
