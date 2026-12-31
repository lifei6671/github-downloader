package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const logLimit = 1 << 20

const (
	eventRoute             = "network_route"
	eventMarketMaintenance = "market_maintenance"
	eventReadme            = "readme_load"
	fieldReadme            = "readme"
	codeReadmeRecovered    = "recovered"
	fieldRoute             = "route"
	eventOAuthConnect      = "oauth_connect"
	eventAccountAPIConnect = "account_api_connect"
)

func (a *App) recordAccountDialFailure(token bool, stage network.DialStage) {
	operation := eventAccountAPIConnect
	if token {
		operation = eventOAuthConnect
	}
	a.logEvent(operation, slog.LevelWarn, string(stage))
}

// LogDirectory contains only the desktop application's diagnostic events.
func (a *App) LogDirectory() string { return filepath.Join(a.dataDir, logsDirectory) }

// RecordEvent accepts a fixed operation name. Never serialize the error text,
// which can contain local paths, URLs, response bodies or signed parameters.
func (a *App) RecordEvent(operation string, cause error) {
	level := slog.LevelInfo
	code := codeOK
	var status *network.StatusError
	tlsReason := network.TLSReason(cause)
	addressReason := network.AddressReason(cause)
	switch {
	case cause == nil:
	case errors.Is(cause, context.Canceled):
		code = codeCanceled
	case errors.Is(cause, network.ErrBudget):
		code = codeRateLimited
	case tlsReason != emptyString:
		code = string(tlsReason)
	case addressReason != emptyString:
		code = addressReason
	case errors.Is(cause, network.ErrSyntheticDNS):
		code = codeSyntheticDNS
	case errors.Is(cause, downloader.ErrDiskSpace):
		code = codeInsufficientSpace
	case errors.As(cause, &status):
		code = fmt.Sprintf(httpCodeFormat, status.Status)
	case errors.Is(cause, context.DeadlineExceeded):
		code = codeTimeout
	default:
		code = codeFailed
	}
	if cause != nil {
		level = slog.LevelWarn
	}
	a.logEvent(operation, level, code)
}

func (a *App) recordReadme(report readme.LoadReport) {
	level, code := slog.LevelInfo, codeReadmeRecovered
	if report.Error != emptyString {
		level, code = slog.LevelWarn, report.Error
	}
	a.logEvent(eventReadme, level, code, slog.Any(fieldReadme, report))
}

func (a *App) recordRoute(event network.RouteEvent) {
	level, code := slog.LevelInfo, codeOK
	if event.Failure != emptyString {
		level, code = slog.LevelWarn, event.Failure
	}
	a.logEvent(eventRoute, level, code, slog.Any(fieldRoute, event))
}

func (a *App) logEvent(operation string, level slog.Level, code string, attrs ...slog.Attr) {
	if err := a.writeEvent(operation, level, code, attrs...); err != nil {
		slog.Warn(textDesktopLogUnavailable, fieldErrorType, fmt.Sprintf(typeFormat, err))
	}
}

func (a *App) writeEvent(operation string, level slog.Level, code string, attrs ...slog.Attr) error {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	dir := a.LogDirectory()
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return err
	}
	path := filepath.Join(dir, pathDesktopLog)
	if info, err := os.Stat(path); err == nil {
		if info.Size() >= logLimit {
			if err := os.Rename(path, path+ext1); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, privateFileMode)
	if err != nil {
		return err
	}
	rec := slog.NewRecord(time.Now(), level, operation, unknownCallerPC)
	rec.Add(fieldResult, code)
	rec.AddAttrs(attrs...)
	return errors.Join(slog.NewJSONHandler(f, nil).Handle(context.Background(), rec), f.Close())
}

// DiagnosticSummary is a user-initiated, local copy. Omit paths, repositories,
// host addresses, URLs, usernames and the contents of the event log.
func (a *App) DiagnosticSummary(version string) string {
	p := a.Preferences()
	return fmt.Sprintf(formatDiagnosticSummary, version, runtime.GOOS, runtime.GOARCH, p.Mapping, p.RefreshMinutes, a.Network.FallbackEnabled(), p.MaxActive, p.MaxBytesPerSecond, p.Library.Auto)
}

// LocalUsage covers only known published paths and the mapping payload.
type LocalUsage struct {
	Mapping, Files, Introductions int64
	Missing                       int
}

// LocalUsage does not walk unrelated folders or follow symbolic links.
func (a *App) LocalUsage(ctx context.Context) (LocalUsage, error) {
	var result LocalUsage
	if a.Introductions != nil {
		result.Introductions = a.Introductions.Usage()
	}
	paths, err := a.Store.HistoryPaths(ctx)
	if err != nil {
		return result, err
	}
	seen := map[string]bool{}
	count := func(path string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == emptyString {
			return nil
		}
		key := filepath.Clean(path)
		if runtime.GOOS == systemWindows {
			key = strings.ToLower(key)
		}
		if seen[key] {
			return nil
		}
		seen[key] = true
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			result.Missing++
			return nil
		}
		result.Files += info.Size()
		return nil
	}
	for _, path := range paths {
		if err := count(path); err != nil {
			return result, err
		}
	}
	for _, task := range a.Downloads.Tasks() {
		if task.State == downloader.StateCompleted {
			if err := count(task.Path); err != nil {
				return result, err
			}
		}
	}
	if !a.Hosts.Snapshot().ConfirmedAt.IsZero() {
		result.Mapping, err = a.Store.MappingBytes(ctx)
	}
	return result, err
}

const (
	unknownCallerPC = 0
)
