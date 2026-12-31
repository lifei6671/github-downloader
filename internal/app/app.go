// Package app assembles the shared services for the CLI and desktop.
package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	mobile        bool
	backup        backupManager
	proxy         proxyState
	catalog       catalogSync
	relays        relayState
	relayFiles    relayTransfers
	search        projectSearchCache
	recentMu      sync.Mutex
	Account       *auth.Service
	dataDir       string
	portable      bool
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
	return openApp(ctx, dataDir, databaseFilename, systemDNS, false)
}

// PortableDirectory is also used for desktop framework state. Explicit CLI
// directories are independent of the Windows portable mode.
func (a *App) PortableDirectory() string {
	if a.portable {
		return a.dataDir
	}
	return emptyString
}

// Only an existing directory beside the executable opts in. Never create it
// on a normal launch or silently switch profiles after an access failure.
func windowsPortableDirectory() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return emptyString, err
	}
	dir := filepath.Join(filepath.Dir(exe), portableDirName)
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return emptyString, nil
	}
	if err != nil {
		return emptyString, err
	}
	if !info.IsDir() {
		return emptyString, nil
	}
	return dir, nil
}

// OpenMobile shares the prototype database with the job controller. Android
// commits history together with publication and must not run desktop path reconciliation.
func OpenMobile(ctx context.Context, dataDir, filename string) (*App, error) {
	return openApp(ctx, dataDir, filename, false, true)
}

func openApp(ctx context.Context, dataDir, filename string, systemDNS, mobile bool) (*App, error) {
	var portable bool
	if dataDir == emptyString && !mobile && runtime.GOOS == systemWindows {
		dir, err := windowsPortableDirectory()
		if err != nil {
			return nil, err
		}
		dataDir, portable = dir, dir != emptyString
	}
	if dataDir == emptyString {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		dataDir = filepath.Join(dir, applicationDirName)
	}
	dbPath := filepath.Join(dataDir, filename)
	_, statErr := os.Stat(dbPath)
	db, err := store.Open(dbPath)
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
	// Existing installations without a saved switch used the off default.
	err = db.Get(ctx, fallbackSettingsKey, &fallback)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
		if !mobile && errors.Is(statErr, os.ErrNotExist) {
			fallback = true
			err = db.Put(ctx, fallbackSettingsKey, fallback)
		}
	}
	if err != nil {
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
	a := &App{mobile: mobile, dataDir: dataDir, portable: portable, scanSession: rand.Text(), Store: db, Hosts: hosts, Network: net, GitHub: client, Downloads: engine,
		Library: library.New(db, client, library.NewIcons(db, net, dataDir)), wake: make(chan struct{}, signalBuffer)}
	a.Introductions = readme.New(dataDir, client, net)
	a.Introductions.LogLoad = a.recordReadme
	engine.RouteLog = a.recordRoute
	net.SetAPILog(a.recordRoute)
	a.prefs.baseline = systemDNS
	if err := a.restoreRelays(ctx); err != nil {
		a.RecordEvent(relayUpdateEvent, err)
	}
	if err := a.loadPreferences(ctx); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	if err := a.restoreInstalledRelays(ctx); err != nil {
		a.suspendBundledRelays(ctx, err)
	}
	if err := a.restoreCLISeed(ctx); err != nil {
		a.suspendBundledRelays(ctx, err)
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
	if mobile {
		if err := db.RecoverMobileChecks(ctx); err != nil {
			return nil, errors.Join(err, a.Close())
		}
		return a, nil
	}
	engine.CheckCatalogTask = a.checkDesktopCatalogTask
	if err := a.loadBackup(ctx); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	if err := a.loadProxy(ctx); err != nil {
		return nil, errors.Join(err, a.Close())
	}
	if err := net.RestoreLocal(ctx); err != nil || len(net.LocalChoices()) > emptyCount {
		a.RecordEvent(eventRestoreLocal, err)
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
	a.search.mu.Lock()
	a.search.reset()
	a.search.mu.Unlock()
	a.closeCatalog()
	a.relayFiles.close()
	a.Account.Close()
	a.Downloads.Shutdown()
	a.Network.Close()
	return a.Store.Close()
}

// SetFallback stores the user's attachment channel preference.
func (a *App) SetFallback(ctx context.Context, enabled bool) error {
	if err := a.Store.Put(ctx, fallbackSettingsKey, enabled); err != nil {
		return err
	}
	a.Network.SetFallbackEnabled(enabled && !a.prefs.baseline)
	if enabled {
		a.scheduleRelayRepair(ctx)
	}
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

func (a *App) EnableMobileAccount(ctx context.Context, v auth.MobileVault) {
	transport := a.Network.NewAccountTransport()
	transport.OnDialFailure = a.recordAccountDialFailure
	a.Account = auth.NewMobile(ctx, a.Store, transport, v)
	a.GitHub.Account = a.Account
}
