package readme

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	pngExt          = ".png"
	jpegExt         = ".jpeg"
	jpgExt          = ".jpg"
	webpExt         = ".webp"
	gifExt          = ".gif"
	thumbWidth      = 1080
	thumbHeight     = 900
	AutoImages      = 12
	AutoBytes       = 32 << 20
	MaxPictureBytes = maxFile
)

func Picture(file string) bool {
	switch strings.ToLower(path.Ext(file)) {
	case pngExt, webpExt, jpgExt, jpegExt, gifExt:
		return true
	}
	return false
}

// ResolvePicture keeps local cache keys unchanged. A sibling repository
// needs its own identity even when the two images have identical paths.
func (b Book) ResolvePicture(href string) string {
	if file := b.Resolve(href); file != empty {
		return file
	}
	repo, file := b.siblingPicture(href)
	if file == empty {
		return empty
	}
	u := url.URL{Scheme: https, Host: rawHost, Path: slash + repo + slash + b.Ref + slash + file}
	return u.String()
}

// Only images can cross repository boundaries. Reuse Resolve for the
// host, ref, credentials, query and path checks, including GitHub blob URLs.
func (b Book) siblingPicture(href string) (string, string) {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil || u.Scheme != https {
		return empty, empty
	}
	owner, name, ok := strings.Cut(b.Repo, slash)
	user, rest, _ := strings.Cut(strings.TrimPrefix(u.Path, slash), slash)
	sibling, _, _ := strings.Cut(rest, slash)
	if !ok || !strings.EqualFold(user, owner) || strings.EqualFold(sibling, name) || !safePath(sibling) {
		return empty, empty
	}
	b.Repo = user + slash + sibling
	file := b.Resolve(href)
	if !Picture(file) {
		return empty, empty
	}
	return b.Repo, file
}

func decodeImage(data []byte, large bool) (image.Image, error) {
	cfg, _, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width <= first || cfg.Height <= first {
		return nil, ErrInvalid
	}
	if cfg.Width > maxPixels/cfg.Height {
		return nil, ErrLarge
	}
	img, _, e := image.Decode(bytes.NewReader(data))
	if e != nil {
		return nil, ErrInvalid
	}
	if large || cfg.Width <= thumbWidth && cfg.Height <= thumbHeight {
		return img, nil
	}
	ratio := min(float64(thumbWidth)/float64(cfg.Width), float64(thumbHeight)/float64(cfg.Height))
	small := image.NewRGBA(image.Rect(first, first, max(one, int(float64(cfg.Width)*ratio)), max(one, int(float64(cfg.Height)*ratio))))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
	return small, nil
}

type PictureData struct {
	Image image.Image
	Bytes int
	Stale bool
}

// ThumbnailBudget belongs to one open document. Only network reads consume
// it. Disk hits and explicitly requested pictures remain available at the cap.
type ThumbnailBudget struct {
	mu       sync.Mutex
	files    map[string]bool
	used     int
	reserved int
	changed  chan struct{}
}

func (b *ThumbnailBudget) reserve(ctx context.Context, file string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for {
		if err := ctx.Err(); err != nil {
			return first, err
		}
		if (!b.files[file] && len(b.files) >= AutoImages) || b.used >= AutoBytes {
			return first, ErrLarge
		}
		// A pending download may be much smaller than its reservation.
		// Don't permanently reject a visible picture on a temporary shortage.
		remaining := AutoBytes - b.used
		limit := min(maxFile, remaining)
		if limit <= remaining-b.reserved {
			if b.files == nil {
				b.files = make(map[string]bool)
			}
			b.files[file] = true
			b.reserved += limit
			return limit, nil
		}
		if b.changed == nil {
			b.changed = make(chan struct{})
		}
		changed := b.changed
		b.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-changed:
		}
		b.mu.Lock()
	}
}

func (b *ThumbnailBudget) finish(limit, received int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reserved -= limit
	b.used += received
	if b.changed != nil {
		close(b.changed)
		b.changed = nil
	}
}

func (s *Service) Image(ctx context.Context, b Book, file string, large bool, limit int) (PictureData, error) {
	return s.image(ctx, b, file, large, limit, false, nil)
}

func (s *Service) AutoThumbnail(ctx context.Context, b Book, file string, budget *ThumbnailBudget) (PictureData, error) {
	return s.image(ctx, b, file, false, maxFile, false, budget)
}

// CachedThumbnail reads an existing preview without authorizing a network request.
func (s *Service) CachedThumbnail(ctx context.Context, b Book, file string, limit int) (PictureData, error) {
	return s.image(ctx, b, file, false, limit, true, nil)
}

func (s *Service) image(ctx context.Context, b Book, file string, large bool, limit int, localOnly bool, budget *ThumbnailBudget) (PictureData, error) {
	repo, resource := b.Repo, file
	if !safePath(file) {
		repo, resource = b.siblingPicture(file)
	}
	if !Picture(resource) || !s.Valid(b) {
		return PictureData{}, ErrInvalid
	}
	k := s.file(b.ID, imageKey, b.Repo, b.Ref, file)
	flight := key(k, b.stamp.key(), strconv.FormatBool(large), strconv.FormatBool(localOnly), strconv.FormatBool(budget != nil))
	return share(ctx, s, b.stamp, flight, func(ctx context.Context) (PictureData, error) {
		select {
		case s.images <- struct{}{}:
			defer func() { <-s.images }()
		case <-ctx.Done():
			return PictureData{}, ctx.Err()
		}
		var p page
		cached := readCache(k, &p) && p.Path == resource && len(p.Data) <= maxFile && p.ok()
		update := false
		if localOnly && !cached {
			return PictureData{}, ErrMissing
		}
		refresh := !localOnly && (!cached || time.Since(p.Checked) >= pictureTTL)
		r := round{s: s, b: b}
		if refresh && budget != nil {
			var err error
			limit, err = budget.reserve(ctx, file)
			if err == nil {
				defer func() { budget.finish(limit, r.received) }()
			} else if cached && err == ErrLarge {
				refresh = false
			} else {
				return PictureData{}, err
			}
		}
		if refresh {
			if err := s.check(ctx, b); err != nil {
				return PictureData{}, err
			}
			// Only anonymous Raw can establish public access to a sibling
			// image. Never fall back to an authenticated contents endpoint.
			fresh, err := r.fetchFrom(ctx, repo, network.ReadmeRaw, resource, p, int64(min(limit, maxFile)))
			if err == nil {
				p = fresh
				update = true
			} else if missing(err) {
				s.discardPage(ctx, b, imageKey, file)
				return PictureData{}, err
			} else if !cached || !fallback(err) {
				return PictureData{}, err
			}
		}
		img, err := decodeImage(p.Data, large)
		if err != nil {
			return PictureData{}, err
		}
		if update {
			s.put(ctx, b.ID, b.stamp, k, p)
		}
		if err := s.checkResult(ctx, b.ID, b.stamp, k); err != nil {
			return PictureData{}, err
		}
		return PictureData{Image: img, Bytes: len(p.Data), Stale: time.Since(p.Checked) >= pictureTTL}, nil
	})
}
