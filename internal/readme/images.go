package readme

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path"
	"strconv"
	"strings"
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
}

func (s *Service) Image(ctx context.Context, b Book, file string, large bool, limit int) (PictureData, error) {
	return s.image(ctx, b, file, large, limit, false)
}

// CachedThumbnail reads an existing preview without authorizing a network request.
func (s *Service) CachedThumbnail(ctx context.Context, b Book, file string, limit int) (PictureData, error) {
	return s.image(ctx, b, file, false, limit, true)
}

func (s *Service) image(ctx context.Context, b Book, file string, large bool, limit int, localOnly bool) (PictureData, error) {
	if !safePath(file) || !Picture(file) || !s.Valid(b) {
		return PictureData{}, ErrInvalid
	}
	k := s.file(b.ID, imageKey, b.Repo, b.Ref, file)
	return share(ctx, s, b.stamp, key(k, b.stamp.key(), strconv.FormatBool(large), strconv.FormatBool(localOnly)), func(ctx context.Context) (PictureData, error) {
		select {
		case s.images <- struct{}{}:
			defer func() { <-s.images }()
		case <-ctx.Done():
			return PictureData{}, ctx.Err()
		}
		var p page
		cached := readCache(k, &p) && p.Path == file && len(p.Data) <= maxFile && p.ok()
		update := false
		if localOnly && !cached {
			return PictureData{}, ErrMissing
		}
		if !localOnly && (!cached || time.Since(p.Checked) >= pictureTTL) {
			if err := s.check(ctx, b); err != nil {
				return PictureData{}, err
			}
			r := round{s: s, b: b}
			fresh, err := r.fetch(ctx, network.ReadmeRaw, file, p, int64(min(limit, maxFile)))
			if err == nil {
				p = fresh
				update = true
			} else if !cached || missing(err) || !fallback(err) {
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
		if !s.Valid(b) {
			return PictureData{}, ErrRevoked
		}
		return PictureData{img, len(p.Data)}, nil
	})
}
