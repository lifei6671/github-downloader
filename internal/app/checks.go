package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/network"
)

const lastChecksKey = "network.diagnostics.last.v1"

// LastChecks returns the last completed desktop report for display only.
// It must not seed the transport's health, DNS or rate-limit caches.
func (a *App) LastChecks(ctx context.Context) ([]network.Check, error) {
	var items []network.Check
	err := a.Store.Get(ctx, lastChecksKey, &items)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return items, nil
}

// SaveChecks atomically replaces the report. Passing nil clears it.
func (a *App) SaveChecks(ctx context.Context, checks []network.Check) error {
	items := slices.Clone(checks)
	for i := range items {
		c := &items[i]
		c.Error = storedCheckError(c.Error)
		if c.Baseline != nil {
			b := *c.Baseline
			b.Error = storedCheckError(b.Error)
			b.Baseline = nil
			c.Baseline = &b
		}
	}
	return a.Store.Put(ctx, lastChecksKey, items)
}

// Transport errors may contain local network details or URLs.
func storedCheckError(message string) string {
	if message == emptyString {
		return emptyString
	}
	if strings.Contains(message, codeTimeout) || strings.Contains(message, codeDeadline) {
		return codeTimeout
	}
	return codeConnectionFailed
}
