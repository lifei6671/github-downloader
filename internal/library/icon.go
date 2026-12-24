package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/image/draw"
)

const (
	// MaxIconBytes bounds PNG and JPEG input before decoding and scaling.
	MaxIconBytes            = 5 << 20
	maxICOBytes             = 1 << 20
	iconScanVersion         = 1
	maxReadmeBytes          = 64 << 10
	iconTransportRetryDelay = 3 * time.Second
)

// ErrInvalidIcon indicates unsupported image data, size or proportions.
var ErrInvalidIcon = errors.New(errMsgInvalidApplicationIcon)

type iconTransport interface {
	DoIcon(*http.Request) (*http.Response, error)
}

// Icons owns the optional project artwork cache, separate from version state.
type Icons struct {
	db         *store.Store
	net        iconTransport
	dir        string
	refreshing sync.Map
}

// NewIcons stores downloaded thumbnails under the application data directory.
func NewIcons(db *store.Store, net iconTransport, dataDir string) *Icons {
	return &Icons{db: db, net: net, dir: filepath.Join(dataDir, iconDirectory)}
}

type iconValidators struct {
	ETag, LastModified string
}

type iconRecord struct {
	Repo, Ref, Path, Hash string
	Readme, Image         iconValidators
	CheckedAt, Next       time.Time
	PendingImage          bool
	ScannedSVG            bool
	ScanVersion           int
	Embedded              bool
	FileKey               string
	Fallback              []string
	Probed                bool
	Failures              int
	Reason                iconReason
}

type localIcon struct {
	Repo string
	PNG  []byte
}

func (i *Icons) local(ctx context.Context, id int64, repo string) ([]byte, error) {
	var m localIcon
	err := i.db.Get(ctx, fmt.Sprintf(localIconKeyFormat, id), &m)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(m.Repo, repo) {
		return nil, nil
	}
	return m.PNG, nil
}

// SetLocal stores a normalized user choice outside the disposable network
// cache. Passing nil restores the previously discovered image, if any.
func (i *Icons) SetLocal(ctx context.Context, id int64, repo string, data []byte) ([]byte, error) {
	var err error
	if data != nil {
		data, err = Thumbnail(data)
		if err != nil {
			return nil, err
		}
	}
	if err = i.db.Put(ctx, fmt.Sprintf(localIconKeyFormat, id), localIcon{repo, data}); err != nil {
		return nil, err
	}
	if data == nil {
		return i.Load(ctx, id, repo)
	}
	return data, nil
}

// Load returns the cached PNG for a card without making a network request.
func (i *Icons) Load(ctx context.Context, id int64, repo string) ([]byte, error) {
	if local, err := i.local(ctx, id, repo); local != nil || err != nil {
		return local, err
	}
	_, data, err := i.cached(ctx, id, repo)
	return data, err
}

func (i *Icons) cached(ctx context.Context, id int64, repo string) (record iconRecord, imageData []byte, returnErr error) {
	var rec iconRecord
	err := i.db.Get(ctx, fmt.Sprintf(iconKeyFormat, id), &rec)
	if errors.Is(err, sql.ErrNoRows) {
		return iconRecord{}, nil, nil
	}
	if err != nil {
		return iconRecord{}, nil, err
	}
	if !strings.EqualFold(rec.Repo, repo) {
		return iconRecord{}, nil, nil
	}
	if rec.Hash == emptyString {
		return rec, nil, nil
	}
	f, err := os.Open(i.filename(id))
	if errors.Is(err, os.ErrNotExist) {
		return rec, nil, nil
	}
	if err != nil {
		return rec, nil, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	data, err := io.ReadAll(io.LimitReader(f, MaxIconBytes))
	if err != nil {
		return rec, nil, err
	}
	if fmt.Sprintf(hexFormat, sha256.Sum256(data)) != rec.Hash {
		return rec, nil, nil
	}
	return rec, data, nil
}

func (i *Icons) filename(id int64) string {
	return filepath.Join(i.dir, fmt.Sprintf(iconFilenameFormat, id))
}

func (i *Icons) savePNG(id int64, data []byte) (returnErr error) {
	if err := os.MkdirAll(i.dir, privateDirMode); err != nil {
		return err
	}
	f, err := os.CreateTemp(i.dir, temporaryIconPattern)
	if err != nil {
		return err
	}
	defer func() {
		if returnErr != nil {
			if err := os.Remove(f.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
				returnErr = errors.Join(returnErr, err)
			}
		}
	}()
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), i.filename(id))
}

// SVGRenderer rasterizes an untrusted static icon without loading any external
// resources. The desktop supplies the renderer to keep MyGo out of the library.
type SVGRenderer func([]byte) (image.Image, error)

// RefreshVisible lets a mounted card finish a deferred README or image fetch.
// Wait outside Refresh so a recycled card never holds the per-entry lock.
func (i *Icons) RefreshVisible(ctx context.Context, card Card, renderSVG SVGRenderer) ([]byte, error) {
	for {
		data, retry, err := i.refresh(ctx, card, renderSVG)
		if len(data) > emptyCount || retry.IsZero() {
			return data, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Until(retry)):
		}
	}
}

// Refresh conditionally updates one visible card. Transient failures return
// both the previous thumbnail and the underlying error. A budget pause between
// README and image persists the candidate, avoiding another README request.
func (i *Icons) Refresh(ctx context.Context, id int64, repo, branch string, renderSVG SVGRenderer) ([]byte, error) {
	var card Card
	card.ID, card.Repo, card.Metadata.DefaultBranch = id, repo, branch
	data, _, err := i.refresh(ctx, card, renderSVG)
	return data, err
}

// Respect server cooldowns and retry a missing thumbnail once after a
// transient failure. Remounting a card must not restart its backoff.
func (rec iconRecord) visibleRetry() time.Time {
	if rec.Reason == codeRateLimited || rec.Reason == codeRequestFailed && rec.Failures == firstFailure {
		return rec.Next
	}
	return time.Time{}
}

func (i *Icons) refresh(ctx context.Context, card Card, renderSVG SVGRenderer) ([]byte, time.Time, error) {
	id, repo, branch := card.ID, card.Repo, card.Metadata.DefaultBranch
	var retry time.Time
	if _, busy := i.refreshing.LoadOrStore(id, struct{}{}); busy {
		data, err := i.Load(ctx, id, repo)
		return data, retry, err
	}
	defer i.refreshing.Delete(id)
	if local, err := i.local(ctx, id, repo); local != nil || err != nil {
		return local, retry, err
	}
	rec, old, err := i.cached(ctx, id, repo)
	if err != nil {
		return old, retry, err
	}
	// Local resources do not require repository metadata or network budget.
	if file, key := iconFile(card.History); key != emptyString && (key != rec.FileKey || rec.Embedded && old == nil) {
		img := packageIcon(file)
		if ctx.Err() != nil {
			return old, retry, ctx.Err()
		}
		if len(img) > emptyCount {
			if err := i.savePNG(id, img); err != nil {
				return old, retry, err
			}
			rec = iconRecord{Repo: repo, Embedded: true, Hash: fmt.Sprintf(hexFormat, sha256.Sum256(img))}
		}
		rec.Repo, rec.FileKey = repo, key
		if err := i.db.Put(ctx, fmt.Sprintf(iconKeyFormat, id), rec); err != nil {
			return old, retry, err
		}
		if len(img) > emptyCount {
			data, err := i.Load(ctx, id, repo)
			return data, retry, err
		}
	}
	if branch == emptyString || rec.Embedded && old != nil {
		return old, retry, nil
	}
	if !iconRepo.MatchString(repo) || !validIconPath(repo) || path.Clean(repo) != repo ||
		!validIconPath(branch) || path.Clean(branch) != branch || branch == dot || strings.ContainsAny(branch, queryOrFragment) {
		return old, retry, errors.New(errMsgInvalidIconRepositoryOrBranch)
	}
	if rec.Ref != branch {
		rec = iconRecord{Repo: repo, Ref: branch, Hash: rec.Hash, FileKey: rec.FileKey}
	}
	if rec.Hash != emptyString && old == nil {
		rec.Hash = emptyString
		rec.Image = iconValidators{}
		rec.PendingImage = rec.Path != emptyString
		rec.Next = time.Time{}
	}
	// A 304 cannot recover candidates discarded by older discovery rules.
	// Keep request failures and server cooldowns on their original schedules.
	miss := rec.Reason == codeNoCandidate || rec.Reason == codeImageMissing || rec.Reason == codeUnsupportedImage
	if miss && (rec.ScanVersion < iconScanVersion || renderSVG != nil && !rec.ScannedSVG) {
		rec = iconRecord{Repo: repo, Ref: branch, FileKey: rec.FileKey}
	} else if rec.Reason == codeNoCandidate && !rec.Probed && card.Metadata.Language != emptyString {
		// Upgrade an existing README miss without fetching it a second time.
		rec.startFallback(card.Metadata.Language)
		rec.Next = time.Time{}
	}
	if time.Now().Before(rec.Next) {
		return old, rec.visibleRetry(), nil
	}
	img, err := i.discover(ctx, &rec, old, card.Metadata.Language, renderSVG)
	if ctx.Err() != nil {
		return old, retry, ctx.Err()
	}
	now := time.Now()
	rec.CheckedAt = now
	switch {
	case err != nil:
		img = old
		rec.Reason = codeRequestFailed
		rec.Next = now.Add(min(maxBackoffHours*time.Hour, initialBackoffMinutes*time.Minute<<min(maxBackoffShift, rec.Failures)))
		rec.Failures++
		var status *network.StatusError
		if errors.Is(err, network.ErrBudget) {
			rec.Reason = codeRateLimited
			if until := network.RetryAt(err); until.After(now) {
				rec.Next = until
			}
		} else if errors.As(err, &status) {
			if !status.Retryable() {
				rec.Reason = codeRequestRejected
			}
		} else if len(old) == emptyCount && rec.Failures == firstFailure {
			// Only a missing image gets a short transport retry. HTTP responses
			// keep the server's cooldown or the normal refresh backoff.
			rec.Next = now.Add(iconTransportRetryDelay)
		}
	case img == nil:
		rec.Hash = emptyString
		rec.Image = iconValidators{}
		rec.Failures = emptyCount
		rec.Next = now.Add(iconRetryDays * hoursPerDay * time.Hour)
	default:
		if !bytes.Equal(img, old) {
			if err := i.savePNG(id, img); err != nil {
				return old, retry, err
			}
		}
		rec.Hash = fmt.Sprintf(hexFormat, sha256.Sum256(img))
		rec.Reason = emptyString
		rec.Failures = emptyCount
		rec.Next = now.Add(iconCacheDays * hoursPerDay * time.Hour)
	}
	if saveErr := i.db.Put(ctx, fmt.Sprintf(iconKeyFormat, id), rec); saveErr != nil {
		return old, retry, errors.Join(saveErr, err)
	}
	// A user may have chosen an image while the HTTP requests were in flight.
	if local, loadErr := i.local(ctx, id, repo); loadErr != nil || local != nil {
		return local, retry, loadErr
	}
	return img, rec.visibleRetry(), err
}

func (i *Icons) discover(ctx context.Context, rec *iconRecord, old []byte, language string, renderSVG SVGRenderer) ([]byte, error) {
	if !rec.PendingImage {
		text, status, err := i.fetch(ctx, rec, readmeFilename, &rec.Readme, maxReadmeBytes)
		if err != nil {
			return nil, err
		}
		if status != http.StatusNotModified {
			rec.Probed = false
			rec.ScanVersion = iconScanVersion
			rec.ScannedSVG = renderSVG != nil
			p := discoverIcon(rec.Repo, rec.Ref, text)
			if p != rec.Path {
				rec.Image = iconValidators{}
			}
			rec.Path = p
		}
		if rec.Path == emptyString {
			rec.Reason = codeNoCandidate
			rec.startFallback(language)
		}
		rec.PendingImage = rec.Path != emptyString
	}
	for rec.PendingImage {
		if rec.Path == tauriConfig || rec.Path == electronConfig {
			data, _, err := i.fetch(ctx, rec, rec.Path, &iconValidators{}, maxReadmeBytes)
			if err != nil {
				return nil, err
			}
			p := rec.configuredIcon(data)
			if p == emptyString {
				rec.Reason = codeNoCandidate
				rec.advance()
			} else {
				// A configured image may also be one of the queued web icons.
				rec.Fallback = slices.DeleteFunc(rec.Fallback, func(name string) bool { return name == p })
				rec.Path = p
			}
			continue
		}
		img, err := i.fetchImage(ctx, rec, old, renderSVG)
		if err != nil {
			return nil, err
		}
		if img != nil {
			rec.PendingImage, rec.Fallback = false, nil
			return img, nil
		}
		if !rec.Probed {
			rec.startFallback(language)
		} else {
			rec.advance()
		}
	}
	return nil, nil
}

func (i *Icons) fetchImage(ctx context.Context, rec *iconRecord, old []byte, renderSVG SVGRenderer) ([]byte, error) {
	ext := strings.ToLower(path.Ext(rec.Path))
	limit := int64(MaxIconBytes)
	switch ext {
	case extSvg:
		limit = MaxArtworkBytes
	case extIco:
		limit = maxICOBytes
	}
	data, status, err := i.fetch(ctx, rec, rec.Path, &rec.Image, limit)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotModified {
		return old, nil
	}
	if status == http.StatusNotFound {
		rec.Reason = codeImageMissing
		return nil, nil
	}
	var img []byte
	switch ext {
	case extIco:
		img = iconFrames(data, nil)
		if img == nil {
			err = ErrInvalidIcon
		}
	case extSvg:
		if renderSVG == nil || len(data) > MaxArtworkBytes {
			rec.Reason = codeUnsupportedImage
			return nil, nil
		}
		var src image.Image
		src, err = renderSVG(data)
		if err == nil {
			img, err = encodeIcon(src)
		}
	default:
		img, err = Thumbnail(data)
	}
	if err != nil {
		rec.Reason = codeUnsupportedImage
		return nil, nil
	}
	return img, nil
}

func (i *Icons) fetch(ctx context.Context, rec *iconRecord, name string, cache *iconValidators, limit int64) (result []byte, status int, returnErr error) {
	ctx, cancel := context.WithTimeout(ctx, iconTimeoutSeconds*time.Second)
	defer cancel()
	u := url.URL{Scheme: httpsScheme, Host: rawHost, Path: slash + rec.Repo + slash + rec.Ref + slash + name}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, noHTTPStatus, err
	}
	if cache.ETag != emptyString {
		req.Header.Set(headerIfNoneMatch, cache.ETag)
	}
	if cache.LastModified != emptyString {
		req.Header.Set(headerIfModifiedSince, cache.LastModified)
	}
	res, err := i.net.DoIcon(req)
	if err != nil {
		return nil, noHTTPStatus, err
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	switch res.StatusCode {
	case http.StatusNotModified:
		if *cache == (iconValidators{}) {
			return nil, noHTTPStatus, errors.New(errMsgUnexpectedIcon304)
		}
		return nil, res.StatusCode, nil
	case http.StatusNotFound:
		*cache = iconValidators{}
		return nil, res.StatusCode, nil
	case http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(res.Body, limit+overflowByte))
		if err != nil {
			return nil, noHTTPStatus, err
		}
		if name == readmeFilename && int64(len(data)) > limit {
			data = data[:limit]
		}
		*cache = iconValidators{res.Header.Get(headerETag), res.Header.Get(headerLastModified)}
		return data, res.StatusCode, nil
	default:
		if err := network.CheckStatus(res); err != nil {
			return nil, noHTTPStatus, err
		}
		return nil, noHTTPStatus, fmt.Errorf(errMsgIconHTTP, res.StatusCode)
	}
}

// Thumbnail validates and normalizes an untrusted PNG or JPEG for display.
func Thumbnail(data []byte) ([]byte, error) {
	if len(data) > MaxIconBytes {
		return nil, ErrInvalidIcon
	}
	// Restrict decoding even when other formats are registered by the UI.
	config, decode := png.DecodeConfig, png.Decode
	if bytes.HasPrefix(data, []byte{jpegMarker, jpegSOI}) {
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	}
	cfg, err := config(bytes.NewReader(data))
	w, h := cfg.Width, cfg.Height
	if err != nil || min(w, h) < minIconSize || max(w, h) > maxIconSize || min(w, h)*aspectDenominator < max(w, h)*aspectNumerator {
		return nil, ErrInvalidIcon
	}
	src, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidIcon
	}
	return scaleIcon(src)
}

func scaleIcon(src image.Image) ([]byte, error) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if side := max(w, h); side > thumbnailSize {
		dst := image.NewRGBA(image.Rect(imageOrigin, imageOrigin, w*thumbnailSize/side, h*thumbnailSize/side))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	return encodeIcon(src)
}

func encodeIcon(src image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := png.Encode(&out, src); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

const (
	aspectDenominator = 5
	aspectNumerator   = 4

	iconCacheDays      = 30
	iconRetryDays      = 7
	iconTimeoutSeconds = 12
	imageOrigin        = 0

	jpegMarker = 0xff
	jpegSOI    = 0xd8

	maxIconSize = 2048

	overflowByte  = 1
	thumbnailSize = 128
)
