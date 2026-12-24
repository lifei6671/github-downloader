package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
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
	iconSourceEnv      = "REGISTRY_ICON_SOURCE"
	artworkRepository  = network.ProjectCatalog
	artworkBranch      = "master"
	artworkDir         = "icons"
	artworkPNG         = ".png"
	artworkSVG         = ".svg"
	iconError          = "%s: %w"
	iconDuration       = time.Minute
	iconBatch          = 64
	iconRotationPeriod = 24 * time.Hour
	repoSeparator      = "/"
)

// Use the reviewed checkout for mirrored artwork, including previews before
// merge. Never turn an arbitrary URL path into a local filename.
func bundledIcon(root string, repo catalog.Repository, src library.IconSource) (catalog.ProjectIcon, error) {
	ext := filepath.Ext(src.Path)
	file := repo.ID + ext
	if (ext != artworkPNG && ext != artworkSVG) || src.Path != artworkDir+repoSeparator+file {
		return catalog.ProjectIcon{}, catalog.ErrInvalid
	}
	dir := filepath.Join(root, artworkDir)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return catalog.ProjectIcon{}, errors.Join(err, catalog.ErrInvalid)
	}
	if info, err := os.Lstat(filepath.Join(dir, file)); err != nil || !info.Mode().IsRegular() {
		return catalog.ProjectIcon{}, errors.Join(err, catalog.ErrInvalid)
	}
	f, err := os.OpenInRoot(root, filepath.Join(artworkDir, file))
	if err != nil {
		return catalog.ProjectIcon{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, library.MaxArtworkBytes+one))
	if err != nil || len(data) > library.MaxArtworkBytes {
		return catalog.ProjectIcon{}, errors.Join(err, catalog.ErrInvalid)
	}
	if ext == artworkPNG {
		data, err = library.Thumbnail(data)
		if err != nil {
			return catalog.ProjectIcon{}, err
		}
	}
	icon := catalog.ProjectIcon{Repository: repo, SVG: ext == artworkSVG, Data: base64.StdEncoding.EncodeToString(data)}
	_, err = icon.Bytes()
	return icon, err
}

func configuredIcons(root string, packages []catalog.Package, cached map[catalog.Repository]catalog.ProjectIcon) (map[catalog.Repository]library.IconSource, error) {
	remote := make(map[catalog.Repository]library.IconSource)
	for _, p := range packages {
		if p.IconURL == empty {
			continue
		}
		src, err := library.ParseIconURL(p.IconURL)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(src.Repository, artworkRepository) && src.Ref == artworkBranch {
			icon, err := bundledIcon(root, p.Repository, src)
			if err != nil {
				return nil, fmt.Errorf(iconError, p.SubmissionPath(), err)
			}
			if cached != nil {
				cached[p.Repository] = icon
			}
		} else {
			remote[p.Repository] = src
		}
	}
	return remote, nil
}

func collectIcons(ctx context.Context, input, previousPath, output string) (any, error) {
	net := network.New(&network.Hosts{}, true)
	defer net.Close()
	return collectWithTransport(ctx, input, previousPath, output, net)
}

type iconTransport interface {
	DoIcon(*http.Request) (*http.Response, error)
}

func collectWithTransport(ctx context.Context, input, previousPath, output string, net iconTransport) (any, error) {
	h := sha256.New()
	c, err := readFile(input, func(r io.Reader) (catalog.Catalog, error) { return catalog.Read(io.TeeReader(r, h)) })
	if err != nil {
		return nil, err
	}
	var prior catalog.IconPack
	if previousPath != initial {
		prior, err = readFile(previousPath, catalog.ReadIconCache)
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
	var configured map[catalog.Repository]library.IconSource
	if root := os.Getenv(iconSourceEnv); root != empty {
		tree, err := catalog.ReadTree(root)
		if err != nil {
			return nil, err
		}
		if tree.ID != c.ID || !slices.EqualFunc(tree.Packages, c.Packages, func(a, b catalog.Package) bool {
			return a.Repository == b.Repository
		}) {
			return nil, catalog.ErrChanged
		}
		configured, err = configuredIcons(root, tree.Packages, cached)
		if err != nil {
			return nil, err
		}
	}
	// Keep one complete cache for the next publication. The publisher splits
	// the output for transport, independently of which icons were refreshed.
	attempts, failed := first, first
	var state catalog.Rotation
	if path := os.Getenv(stateEnv); path != empty {
		state, err = readFile(path, catalog.ReadRotation)
		if err != nil {
			return nil, err
		}
		if !state.MatchesSnapshot(c) || state.Pending != first || len(state.Entries) != len(c.Packages) {
			return nil, catalog.ErrChanged
		}
	}
	now := time.Now()
	queue := iconQueue(c.Packages, configured, cached, state.Entries, now)
	for _, task := range queue {
		if collect.Err() != nil || attempts >= iconBatch {
			break
		}
		p := task.pkg
		_, found := cached[p.Repository]
		if src, explicit := configured[p.Repository]; explicit {
			attempts++
			data, svg, fetchErr := src.Collect(collect, net)
			if fetchErr == nil && len(data) != first {
				cached[p.Repository] = catalog.ProjectIcon{Repository: p.Repository, SVG: svg, Data: base64.StdEncoding.EncodeToString(data)}
				task.record()
				continue
			}
			failed++
			if collect.Err() != nil || errors.Is(fetchErr, network.ErrBudget) {
				break
			}
			if !found && attempts >= iconBatch {
				break
			}
		}
		if found {
			task.record()
			continue
		}
		repo := p.Repository.Owner + repoSeparator + p.Repository.Name
		attempts++
		data, svg, err := library.CollectIcon(collect, net, repo, paths[strings.ToLower(repo)], updates[p.ID].Language)
		if collect.Err() != nil || errors.Is(err, network.ErrBudget) {
			break
		}
		task.record()
		if err != nil {
			failed++
			continue
		}
		if len(data) != first {
			cached[p.Repository] = catalog.ProjectIcon{Repository: p.Repository, SVG: svg, Data: base64.StdEncoding.EncodeToString(data)}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, p := range c.Packages {
		if icon, ok := cached[p.Repository]; ok {
			pack.Icons = append(pack.Icons, icon)
		}
	}
	slices.SortFunc(pack.Icons, func(a, b catalog.ProjectIcon) int { return strings.Compare(a.Repository.ID, b.Repository.ID) })
	raw, err := json.Marshal(pack)
	if err != nil {
		return nil, err
	}
	if len(raw) >= catalog.MaxIconsBytes {
		return nil, catalog.ErrLimit
	}
	if err := save(output, append(raw, lineFeed)); err != nil {
		return nil, err
	}
	if path := os.Getenv(freshEnv); path != empty {
		if !state.MatchesSnapshot(c) {
			return nil, catalog.ErrChanged
		}
		if err = state.Bind(c); err != nil {
			return nil, err
		}
		if err = saveJSON(path, state); err != nil {
			return nil, err
		}
	}
	return struct{ Total, Included, Attempted, Failed int }{len(c.Packages), len(pack.Icons), attempts, failed}, nil
}

type iconPriority int

const (
	missingConfigured iconPriority = iota
	missingAutomatic
	refreshConfigured
)

type iconTask struct {
	pkg      catalog.Package
	priority iconPriority
	previous int64
	progress *catalog.Progress
	attempt  catalog.IconAttempt
}

func (task iconTask) record() {
	if task.progress != nil {
		task.progress.Icon = &task.attempt
	}
}

// Missing artwork takes precedence over refreshes. Within each class the
// least recently attempted repository goes first, even across same-day runs.
func iconQueue(packages []catalog.Package, configured map[catalog.Repository]library.IconSource, cached map[catalog.Repository]catalog.ProjectIcon, entries []catalog.Progress, now time.Time) []iconTask {
	byID := make(map[string]*catalog.Progress, len(entries))
	for j := range entries {
		byID[entries[j].ID] = &entries[j]
	}
	var queue []iconTask
	for _, p := range packages {
		src, explicit := configured[p.Repository]
		_, found := cached[p.Repository]
		if found && !explicit {
			continue
		}
		task := iconTask{pkg: p, progress: byID[p.ID], attempt: catalog.IconAttempt{Checked: now.Unix()}}
		if explicit {
			task.attempt.Source = catalog.Digest([]byte(src.Repository + repoSeparator + src.Ref + repoSeparator + src.Path))
		}
		switch {
		case found:
			task.priority = refreshConfigured
		case explicit:
			task.priority = missingConfigured
		default:
			task.priority = missingAutomatic
		}
		if task.progress != nil {
			last := task.progress.Icon
			if last != nil && last.Source == task.attempt.Source && last.Checked <= now.Unix() {
				if time.Unix(last.Checked, first).Add(iconRotationPeriod).After(now) {
					continue
				}
				task.previous = last.Checked
			}
		}
		queue = append(queue, task)
	}
	slices.SortStableFunc(queue, func(a, b iconTask) int {
		return cmp.Or(cmp.Compare(a.priority, b.priority), cmp.Compare(a.previous, b.previous))
	})
	return queue
}
