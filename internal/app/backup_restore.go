package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/backupdav"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	backupSafetyDirectory = "backups"
	backupSafetyPrefix    = "before-restore-"
	backupSafetyTime      = "20060102T150405.000000000Z"
	backupTempPattern     = ".gtbak-*"
)

func (a *App) BackupDirectory() string { return filepath.Join(a.dataDir, backupSafetyDirectory) }

func (a *App) EnsureBackupDirectory() (string, error) {
	dir := a.BackupDirectory()
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return emptyString, errors.Join(errBackupFile, err)
	}
	return dir, nil
}

// The active order can differ from the last workspace saved at exit.
func (a *App) SetBackupOrder(order string) {
	if library.ValidAppOrder(order) {
		a.backup.order.Store(&order)
	}
}

// Caller holds prefs.mu.
func (a *App) backupOrder() string {
	if sort := a.backup.order.Load(); sort != nil {
		return *sort
	}
	if saved := a.prefs.value.Workspace.Order; library.ValidAppOrder(saved) {
		return saved
	}
	return library.OrderByAdded
}

func saveBackupFile(ctx context.Context, path string, data []byte) error {
	if !strings.EqualFold(filepath.Ext(path), BackupExtension) {
		return errBackupFile
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), backupTempPattern)
	if err != nil {
		return errors.Join(errBackupFile, err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return errors.Join(errBackupFile, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Save dialogs confirm replacement. Never truncate a user's previous
	// backup before the complete replacement is ready.
	if err := os.Rename(tmp.Name(), path); err != nil {
		return errors.Join(errBackupFile, err)
	}
	return nil
}

func (b backupContent) write(ctx context.Context, path, device string, now time.Time) error {
	data, err := (backupSnapshot{DeviceName: device, Created: now, Content: b}).encode()
	if err != nil {
		return err
	}
	return saveBackupFile(ctx, path, data)
}

func (a *App) ExportBackup(ctx context.Context, path string) error {
	s, err := a.backup.begin()
	if err != nil {
		return err
	}
	defer a.backup.end()
	content, err := a.backupContent(ctx)
	if err != nil {
		return err
	}
	return content.write(ctx, path, s.Config.DeviceName, time.Now().UTC())
}

func readBackupFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.Join(errBackupFile, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errBackupFile
	}
	if info.Size() > backupdav.MaxSize {
		return nil, errBackupFormat
	}
	data, err := io.ReadAll(io.LimitReader(f, backupdav.MaxSize+indexStep))
	if err != nil {
		return nil, errors.Join(errBackupFile, err)
	}
	return data, nil
}

func (a *App) fetchBackup(ctx context.Context, s *savedBackup, r BackupRecord) ([]byte, error) {
	client, err := a.backup.client(s)
	if err != nil {
		return nil, err
	}
	data, err := client.Download(ctx, r)
	if err != nil {
		return nil, backupTransportError(err)
	}
	return data, nil
}

func (a *App) DownloadBackup(ctx context.Context, r BackupRecord, path string) error {
	s, err := a.backup.begin()
	if err != nil {
		return err
	}
	defer a.backup.end()
	data, err := a.fetchBackup(ctx, s, r)
	if err != nil {
		return err
	}
	if _, err = decodeBackup(data); err != nil {
		return err
	}
	return saveBackupFile(ctx, path, data)
}

// Retain both the verified input and the exact local state used for the
// counts. Confirmation never follows a changed file, URL or library.
type BackupPreview struct {
	DeviceName, Order string
	Created           time.Time
	Apps, Categories  int
	Merge, Replace    store.RestoreCounts
	owner             *App
	incoming, local   backupContent
}

func (a *App) PreviewBackup(ctx context.Context, path string, remote *BackupRecord) (*BackupPreview, error) {
	s, err := a.backup.begin()
	if err != nil {
		return nil, err
	}
	defer a.backup.end()
	var data []byte
	if remote != nil {
		data, err = a.fetchBackup(ctx, s, *remote)
	} else {
		data, err = readBackupFile(path)
	}
	if err != nil {
		return nil, err
	}
	snapshot, err := decodeBackup(data)
	if err != nil {
		return nil, err
	}
	local, err := a.backupContent(ctx)
	if err != nil {
		return nil, err
	}
	lib := snapshot.Content.Library
	counts, err := a.Store.RestoreLibrary(ctx, lib, true, nil, true, &local.Library, false)
	if err != nil {
		return nil, err
	}
	p := &BackupPreview{DeviceName: snapshot.DeviceName, Order: snapshot.Content.Order, Created: snapshot.Created,
		Apps: len(lib.Entries), Categories: len(lib.Categories), Merge: counts, Replace: counts, owner: a, incoming: snapshot.Content, local: local}
	p.Merge.Removed = emptyCount
	p.Merge.RemovedCategories = emptyCount
	return p, nil
}

func (a *App) RestoreBackup(ctx context.Context, p *BackupPreview, replace, preferences bool) error {
	if p == nil || p.owner != a {
		return errBackupFormat
	}
	s, err := a.backup.begin()
	if err != nil {
		return err
	}
	defer a.backup.end()
	now := time.Now().UTC()
	dir, err := a.EnsureBackupDirectory()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, backupSafetyPrefix+now.Format(backupSafetyTime)+BackupExtension)
	if err := p.local.write(ctx, path, s.Config.DeviceName, now); err != nil {
		return err
	}
	a.prefs.mu.Lock()
	current := a.prefs.value.Preferences
	if portablePrefs(current) != p.local.Preferences || a.backupOrder() != p.local.Order {
		a.prefs.mu.Unlock()
		return store.ErrBackupConflict
	}
	var values map[string]any
	var saved storedPreferences
	var reset, stopMarket bool
	if preferences {
		next := p.incoming.Preferences.apply(current)
		stopMarket = current.Recommendations && !next.Recommendations
		saved, reset = a.preparePreferences(next)
		values = a.relayPreferenceValuesLocked(saved, a.projectRelaysLocked(next))
	}
	a.Library.Interrupt()
	_, err = a.Store.RestoreLibrary(ctx, p.incoming.Library, replace, values, false, &p.local.Library, reset)
	if err == nil {
		if preferences {
			a.apply(saved)
		}
		if replace || len(p.local.Library.Entries) == emptyCount {
			a.SetBackupOrder(p.incoming.Order)
		}
	}
	a.prefs.mu.Unlock()
	if err != nil {
		return err
	}
	if stopMarket {
		a.stopMarketRefresh()
	}
	a.Library.Notify()
	return nil
}
