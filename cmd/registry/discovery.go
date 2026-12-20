package main

import (
	"context"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/network"
	"os"
	"path/filepath"
	"time"
)

const (
	qualityFile      = "quality-input.json"
	discoveryStage   = ".discovery-*"
	discoveryReport  = "report.json"
	discoveryReplay  = "replay.json"
	discoveryDirMode = 0700
)

func discoverPackages(ctx context.Context, tree, input, result string) (any, error) {
	t, e := catalog.ReadTree(tree)
	if e != nil {
		return nil, e
	}
	in, e := readFile(input, catalog.ReadDiscovery)
	if e != nil {
		return nil, e
	}
	if _, e = os.Lstat(result); !os.IsNotExist(e) {
		return nil, os.ErrExist
	}
	ctx, cancel := context.WithTimeout(ctx, catalog.MaxRun)
	defer cancel()
	var client *catalog.DiscoveryClient
	if in.Mode != catalog.ReplayMode {
		svc := network.New(&network.Hosts{}, true)
		defer svc.Close()
		client = &catalog.DiscoveryClient{Diagnostics: os.Stderr, Reader: svc.NewRegistryReader(os.Getenv(tokenKey)), Now: time.Now}
	}
	report, replay, e := t.Discover(ctx, in, client)
	if e != nil {
		return nil, e
	}
	return writeDiscovery(ctx, result, report, replay)
}

func writeDiscovery(ctx context.Context, result string, report catalog.DiscoveryReport, replay catalog.DiscoveryInput) (any, error) {
	tmp, e := os.MkdirTemp(filepath.Dir(result), discoveryStage)
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(tmp)
	for _, row := range report.Rows {
		if len(row.Body) == first {
			continue
		}
		if !filepath.IsLocal(row.Path) {
			return nil, catalog.ErrInvalid
		}
		path := filepath.Join(tmp, filepath.FromSlash(row.Path))
		if e = os.MkdirAll(filepath.Dir(path), discoveryDirMode); e != nil {
			return nil, e
		}
		if e = save(path, row.Body); e != nil {
			return nil, e
		}
	}
	if len(replay.Samples) > first {
		if e = saveJSON(filepath.Join(tmp, discoveryReplay), replay); e != nil {
			return nil, e
		}
	}
	quality, e := report.QualityInput(replay)
	if e != nil {
		return nil, e
	}
	if quality != nil {
		if e = save(filepath.Join(tmp, qualityFile), quality); e != nil {
			return nil, e
		}
	}
	if e = saveJSON(filepath.Join(tmp, discoveryReport), report); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = os.Rename(tmp, result); e != nil {
		return nil, e
	}
	return struct {
		Rows     int   `json:"rows"`
		Requests int   `json:"requests"`
		Cooldown int64 `json:"cooldown"`
	}{len(report.Rows), report.Requests, report.Cooldown}, nil
}
