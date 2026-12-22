package main

import (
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
	positions := make(map[catalog.Repository]int)
	add := func(icon catalog.ProjectIcon) {
		b, _ := json.Marshal(icon)
		if pos, ok := positions[icon.Repository]; ok {
			old, _ := json.Marshal(pack.Icons[pos])
			if len(b)-len(old) <= available {
				available += len(old) - len(b)
				pack.Icons[pos] = icon
			}
			return
		}
		if len(b)+one <= available {
			available -= len(b) + one
			positions[icon.Repository] = len(pack.Icons)
			pack.Icons = append(pack.Icons, icon)
		}
	}
	for _, p := range c.Packages {
		if icon, ok := cached[p.Repository]; ok {
			add(icon)
		}
	}
	attempts, failed := first, first
	offset := iconOffset(len(c.Packages), time.Now())
	for j := range c.Packages {
		p := c.Packages[(offset+j)%len(c.Packages)]
		if collect.Err() != nil || attempts >= iconBatch {
			break
		}
		_, found := cached[p.Repository]
		if src, explicit := configured[p.Repository]; explicit {
			attempts++
			data, svg, fetchErr := src.Collect(collect, net)
			if fetchErr == nil && len(data) != first {
				add(catalog.ProjectIcon{Repository: p.Repository, SVG: svg, Data: base64.StdEncoding.EncodeToString(data)})
				continue
			}
			failed++
			if errors.Is(fetchErr, network.ErrBudget) {
				break
			}
			if attempts >= iconBatch {
				break
			}
		}
		if found {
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

// Each project may cost two attempts. Shift the starting position by one
// after each sweep so a timeout cannot permanently starve the same projects.
func iconOffset(count int, now time.Time) int {
	if count == first {
		return first
	}
	const projectsPerBatch = iconBatch / two
	days := int(now.Unix() / int64(iconRotationPeriod/time.Second))
	batches := (count + projectsPerBatch - one) / projectsPerBatch
	return (days%batches*projectsPerBatch + days/batches) % count
}
