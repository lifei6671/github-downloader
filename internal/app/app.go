// Package app assembles the shared services for the CLI and desktop.
package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/locales"
)

type App struct {
	proxy         proxyState
	catalog       catalogSync
	search        projectSearchCache
	recentMu      sync.Mutex
	Account       *auth.Service
	dataDir       string
	scanSession   string
	logMu         sync.Mutex
	Library       *library.Library
	prefs         preferences
	wake          chan struct{}
	Store         *store.Store
	Hosts         *network.Hosts
	Network       *network.Service
	GitHub        *github.Client
	Introductions *readme.Service
	Downloads     *downloader.Engine
}

func (a *App) AccountAvatar(ctx context.Context, id int64) ([]byte, error) {
	data, err := a.Network.Avatar(ctx, id)
	if err != nil {
		return nil, err
	}
	return library.Thumbnail(data)
}

func Open(ctx context.Context, dataDir string, systemDNS bool) (*App, error) {
	if dataDir == emptyString {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		dataDir = filepath.Join(dir, applicationDirName)
	}
	db, err := store.Open(filepath.Join(dataDir, databaseFilename))
	if err != nil {
		return nil, err
	}
	hosts, err := network.NewHosts(ctx, db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	net := network.New(hosts, systemDNS)
	if err := net.RestoreBudget(ctx); err != nil {
		net.Close()
		return nil, errors.Join(err, db.Close())
	}
	var fallback bool
	if err := db.Get(ctx, fallbackSettingsKey, &fallback); err != nil && !errors.Is(err, sql.ErrNoRows) {
		net.Close()
		return nil, errors.Join(err, db.Close())
	}
	// The CLI baseline must remain official-only even after a saved relay opt-in.
	net.SetFallbackEnabled(fallback && !systemDNS)
	engine, err := downloader.New(ctx, db, net)
	if err != nil {
		net.Close()
		return nil, errors.Join(err, db.Close())
	}
	client := &github.Client{HTTP: net, Store: db}
	a := &App{dataDir: dataDir, scanSession: rand.Text(), Store: db, Hosts: hosts, Network: net, GitHub: client, Downloads: engine,
		Library: library.New(db, client, library.NewIcons(db, net, dataDir)), wake: make(chan struct{}, signalBuffer)}
	a.Introductions = readme.New(dataDir, client, net)
	engine.RouteLog = a.recordRoute
	a.prefs.baseline = systemDNS
	if err := a.load(ctx); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	if err := a.loadProxy(ctx); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	if err := net.RestoreLocal(ctx); err != nil || len(net.LocalChoices()) > emptyCount {
		a.RecordEvent(eventRestoreLocal, err)
	}
	presets := func(lang string) store.CategoryPresets {
		return store.CategoryPresets{Previous: legacyCategories(lang), Current: DefaultCategories(lang)}
	}
	preferred, alternate := presets(languageChinese), presets(languageEnglish)
	if a.Preferences().Language == languageEnglish {
		preferred, alternate = alternate, preferred
	}
	if err := db.SeedCategories(ctx, preferred, alternate); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	if err := a.Library.Reconcile(ctx, engine.Tasks()); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	return a, nil
}

// EnableAccount is called only by the desktop before starting background work.
func (a *App) EnableAccount(ctx context.Context) {
	transport := a.Network.NewAccountTransport()
	transport.OnDialFailure = a.recordAccountDialFailure
	a.Account = auth.NewDesktop(ctx, a.Store, transport)
	a.GitHub.Account = a.Account
}
func (a *App) Close() error {
	a.ClearProjectSearch()
	a.closeCatalog()
	a.Account.Close()
	a.Downloads.Shutdown()
	a.Network.Close()
	return a.Store.Close()
}

// SetFallback stores the explicit opt-in for the reviewed attachment service.
func (a *App) SetFallback(ctx context.Context, enabled bool) error {
	if err := a.Store.Put(ctx, fallbackSettingsKey, enabled); err != nil {
		return err
	}
	a.Network.SetFallbackEnabled(enabled && !a.prefs.baseline)
	return nil
}

// The six original presets identify untouched libraries during the one-time upgrade.
func legacyCategories(lang string) []store.Category {
	return []store.Category{
		{Name: locales.T(lang, categoryDevelopment), Icon: iconCode, Color: colorBlue},
		{Name: locales.T(lang, categoryNetwork), Icon: iconRouter, Color: colorTeal},
		{Name: locales.T(lang, categoryProductivity), Icon: iconCheckbox, Color: colorOrange},
		{Name: locales.T(lang, categorySystem), Icon: iconSettings},
		{Name: locales.T(lang, categoryMedia), Icon: iconPlay, Color: colorPurple},
		{Name: locales.T(lang, categoryDesign), Icon: iconFocus, Color: colorPink},
	}
}

const (
	eventRestoreLocal    = "restore_local_ips"
	categoryDesign       = "category_design"
	categoryDevelopment  = "category_development"
	categoryMedia        = "category_media"
	categoryNetwork      = "category_network"
	categoryProductivity = "category_productivity"
	categorySystem       = "category_system"
	colorBlue            = "blue"
	colorOrange          = "orange"
	colorPink            = "pink"
	colorPurple          = "purple"
	colorTeal            = "teal"
	iconCheckbox         = "checkbox-circle"
	iconCode             = "code-s-slash"
	iconFocus            = "focus-3"
	iconPlay             = "play"
	iconRouter           = "router"
	iconSettings         = "settings-3"
)
