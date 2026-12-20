package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

//go:embed icon_paths.json
var iconPathsJSON []byte

const (
	marketEnv          = "REGISTRY_MARKET_DATA"
	iconDuration       = time.Minute
	iconBatch          = 64
	iconRotationPeriod = 24 * time.Hour
	repoSeparator      = "/"
)

func collectIcons(ctx context.Context, input, previousPath, output string) (any, error) {
	h := sha256.New()
	c, err := readFile(input, func(r io.Reader) (catalog.Catalog, error) { return catalog.Read(io.TeeReader(r, h)) })
	if err != nil {
		return nil, err
	}
	var prior catalog.IconPack
	if previousPath != initial {
		prior, err = readFile(previousPath, catalog.ReadIcons)
		if err != nil {
			return nil, err
		}
		if prior.ID != c.ID {
			return nil, catalog.ErrInvalid
		}
	}
	var paths map[string]string
	if err = json.Unmarshal(iconPathsJSON, &paths); err != nil {
		return nil, err
	}
	net := network.New(&network.Hosts{}, true)
	defer net.Close()
	collect, stop := context.WithTimeout(ctx, iconDuration)
	defer stop()
	pack := catalog.IconPack{ID: c.ID, Snapshot: hex.EncodeToString(h.Sum(nil)), Icons: []catalog.ProjectIcon{}}
	updates := make(map[string]catalog.MarketApp)
	if path := os.Getenv(marketEnv); path != empty {
		data, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(data, &updates); e != nil {
			return nil, e
		}
		if updates == nil {
			return nil, catalog.ErrInvalid
		}
	}
	for _, a := range prior.Apps {
		if _, fresh := updates[a.ID]; !fresh {
			updates[a.ID] = a
		}
	}
	displays := make(map[string]catalog.Display)
	for _, d := range c.Display {
		displays[d.ID] = d
	}
	for _, p := range c.Packages {
		if a, ok := updates[p.ID]; ok && a.Matches(p, displays[p.ID]) {
			pack.Apps = append(pack.Apps, a)
		}
	}
	cached := make(map[catalog.Repository]catalog.ProjectIcon)
	for _, i := range prior.Icons {
		cached[i.Repository] = i
	}
	// Reserve space for existing artwork before spending the remaining budget.
	header, err := json.Marshal(pack)
	if err != nil {
		return nil, err
	}
	available := catalog.MaxIconsBytes - len(header) - one
	// Prefer summary data and existing icons to long asset lists. v1 still
	// provides the profile samples for packages whose file lists do not fit.
	for _, pkg := range c.Packages {
		if icon, ok := cached[pkg.Repository]; ok {
			b, _ := json.Marshal(icon)
			available -= len(b) + one
		}
	}
	for n := range pack.Apps {
		if available >= first {
			break
		}
		if len(pack.Apps[n].Assets) > first {
			b, _ := json.Marshal(pack.Apps[n].Assets)
			pack.Apps[n].Assets = nil
			available += len(b)
		}
	}
	header, err = json.Marshal(pack)
	if err != nil {
		return nil, err
	}
	available = catalog.MaxIconsBytes - len(header) - one
	if available < first {
		return nil, catalog.ErrLimit
	}
	add := func(icon catalog.ProjectIcon) {
		b, _ := json.Marshal(icon)
		if len(b)+one <= available {
			available -= len(b) + one
			pack.Icons = append(pack.Icons, icon)
		}
	}
	for _, p := range c.Packages {
		if i, ok := cached[p.Repository]; ok {
			add(i)
		}
	}
	attempts, failed := first, first
	// Rotate the starting point so permanently missing artwork cannot starve new projects.
	offset := first
	if len(c.Packages) > iconBatch {
		offset = int(time.Now().Unix()/int64(iconRotationPeriod/time.Second)) * iconBatch % len(c.Packages)
	}
	for j := range c.Packages {
		p := c.Packages[(offset+j)%len(c.Packages)]
		if collect.Err() != nil || attempts >= iconBatch {
			break
		}
		if _, ok := cached[p.Repository]; ok {
			continue
		}
		repo := p.Repository.Owner + repoSeparator + p.Repository.Name
		attempts++
		data, svg, err := library.CollectIcon(collect, net, repo, paths[strings.ToLower(repo)])
		if err != nil {
			failed++
			if errors.Is(err, network.ErrBudget) {
				break
			}
			continue
		}
		if len(data) != first {
			add(catalog.ProjectIcon{Repository: p.Repository, SVG: svg, Data: base64.StdEncoding.EncodeToString(data)})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(pack.Icons, func(a, b catalog.ProjectIcon) int { return strings.Compare(a.Repository.ID, b.Repository.ID) })
	if err := saveJSON(output, pack); err != nil {
		return nil, err
	}
	return struct{ Total, Included, Attempted, Failed int }{len(c.Packages), len(pack.Icons), attempts, failed}, nil
}
