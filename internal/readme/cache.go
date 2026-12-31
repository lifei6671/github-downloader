// Package readme manages public repository introductions independently of releases.
package readme

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	empty           = ""
	slash           = "/"
	dot             = "."
	up              = ".."
	decimal         = 10
	first           = 0
	one             = 1
	pair            = 2
	cacheName       = "readme"
	cacheVersion    = "v1"
	separator       = "\x00"
	temporary       = ".tmp-"
	folderMode      = 0700
	cacheMax        = 32 << 20
	imageMax        = 256 << 20
	imageDir        = "images"
	dataDir         = "text"
	maxText         = 1 << 20
	maxJSON         = 2 << 20
	maxFile         = 8 << 20
	maxPixels       = 16_000_000
	fresh           = time.Hour * 24
	missingTTL      = 6 * time.Hour
	pictureTTL      = 7 * fresh
	visitTimeout    = 50 * time.Second
	downloadTimeout = 12 * time.Second
	metaKey         = "index"
	pageKey         = "page"
	imageKey        = "image"
	translationKey  = "translation"
)

var (
	ErrMissing = errors.New("no README")
	ErrInvalid = errors.New("invalid README content")
	ErrLarge   = errors.New("README limit exceeded")
	ErrRevoked = errors.New("public repository binding expired")
	ErrStale   = errors.New("README needs revalidation")
	ErrLimited = errors.New("service cooling down")
)

type Target struct {
	ID   int64
	Repo string
}
type Request struct {
	Target
	Path    string
	Refresh bool
}
type ticket struct{ Account, Clear, Repo uint64 }
type binding struct {
	Target
	Ref string
}
type index struct {
	binding
	Default        string
	Options        []Option
	EnglishScanned bool
	Checked        time.Time
	Missing        bool
}
type Book struct {
	Target
	Ref, Path, Text, Digest string
	Options                 []Option
	Checked                 time.Time
	Stale                   bool
	stamp                   ticket
	verified                bool
	proof                   *atomic.Bool
}
type Translator interface {
	Translate(context.Context, network.Translator, []byte) ([]byte, time.Time, error)
}
type Service struct {
	LogLoad    func(LoadReport)
	disk       sync.Mutex
	watchers   map[*Book]func()
	git        *github.Client
	net        Translator
	root       string
	mu         sync.Mutex
	generation uint64
	epochs     map[int64]uint64
	pending    map[string]*flight
	sequence   uint64
	written    map[string]uint64
	validators map[string]validator
	gates      map[network.Translator]chan struct{}
	cooldown   map[network.Translator]time.Time
	microsoft  microsoftPacing
	images     chan struct{}
}

func New(base string, git *github.Client, n Translator) *Service {
	return &Service{
		git: git, net: n, root: filepath.Join(base, cacheName),
		epochs: make(map[int64]uint64), pending: make(map[string]*flight), validators: make(map[string]validator),
		images: make(chan struct{}, pair), watchers: make(map[*Book]func()),
		gates:    map[network.Translator]chan struct{}{network.Google: make(chan struct{}, one), network.Microsoft: make(chan struct{}, one)},
		cooldown: make(map[network.Translator]time.Time),
	}
}

// Observe registers a view for revocation. No file operations run on the UI thread.
func (s *Service) Observe(b *Book, invalid func()) func() {
	s.mu.Lock()
	valid := b.stamp == s.ticket(b.ID)
	if valid {
		s.watchers[b] = invalid
	}
	s.mu.Unlock()
	if !valid {
		invalid()
	}
	return func() { s.mu.Lock(); delete(s.watchers, b); s.mu.Unlock() }
}

func (s *Service) detachLocked(id int64) []func() {
	var actions []func()
	for b, action := range s.watchers {
		if id == first || b.ID == id {
			actions = append(actions, action)
			delete(s.watchers, b)
		}
	}
	return actions
}

func hash(data []byte) string    { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func key(parts ...string) string { return hash([]byte(strings.Join(parts, separator))) }
func number(v int64) string      { return strconv.FormatInt(v, decimal) }
func (s *Service) ticket(id int64) ticket {
	return ticket{s.git.AccountGeneration(), s.generation, s.epochs[id]}
}

func (s *Service) valid(id int64, t ticket) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return t == s.ticket(id)
}

func (s *Service) Valid(b Book) bool { return s.valid(b.ID, b.stamp) }
func (s *Service) file(id int64, kind string, parts ...string) string {
	group := dataDir
	if kind == imageKey {
		group = imageDir
	}
	return filepath.Join(s.root, number(id), group, key(append([]string{cacheVersion, kind}, parts...)...))
}

type flightOrder struct{}

type flight struct {
	done  chan struct{}
	stop  context.CancelFunc
	refs  int
	value any
	err   error
}

// Coalesced reads outlive an individual consumer only while another still waits.
func share[T any](ctx context.Context, s *Service, t ticket, k string, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	s.mu.Lock()
	if t.Clear != s.generation || t.Account != s.git.AccountGeneration() {
		s.mu.Unlock()
		return zero, ErrRevoked
	}
	f := s.pending[k]
	if f == nil {
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		s.sequence++
		work = context.WithValue(work, flightOrder{}, s.sequence)
		f = &flight{done: make(chan struct{}), stop: cancel}
		s.pending[k] = f
		go func() {
			defer cancel()
			f.value, f.err = fn(work)
			s.mu.Lock()
			if s.pending[k] == f {
				delete(s.pending, k)
			}
			if len(s.pending) == first {
				clear(s.written)
			}
			close(f.done)
			s.mu.Unlock()
		}()
	}
	f.refs++
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		s.mu.Lock()
		f.refs--
		if f.refs == first {
			f.stop()
			if s.pending[k] == f {
				delete(s.pending, k)
			}
		}
		s.mu.Unlock()
		return zero, ctx.Err()
	case <-f.done:
		if f.err != nil {
			return zero, f.err
		}
		return f.value.(T), ctx.Err()
	}
}

func (t ticket) key() string {
	return key(strconv.FormatUint(t.Account, decimal), strconv.FormatUint(t.Clear, decimal), strconv.FormatUint(t.Repo, decimal))
}

func (s *Service) start(id int64) ticket { s.mu.Lock(); defer s.mu.Unlock(); return s.ticket(id) }

func readCache(file string, out any) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxFile*pair))
	if err != nil || json.Unmarshal(raw, out) != nil {
		return false
	}
	now := time.Now()
	_ = os.Chtimes(file, now, now)
	return true
}

// Explicit and automatic selections can fetch the same file in separate
// flights. Check before committing to disk or returning content to the UI.
func (s *Service) checkResult(ctx context.Context, id int64, t ticket, file string) error {
	order, _ := ctx.Value(flightOrder{}).(uint64)
	s.mu.Lock()
	defer s.mu.Unlock()
	if t != s.ticket(id) {
		return ErrRevoked
	}
	if order != first && order < s.written[file] {
		return ErrStale
	}
	return ctx.Err()
}

func (s *Service) wrote(ctx context.Context, file string) {
	if order, ok := ctx.Value(flightOrder{}).(uint64); ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.written == nil {
			s.written = make(map[string]uint64)
		}
		s.written[file] = order
	}
}

func (s *Service) put(ctx context.Context, id int64, t ticket, file string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	s.disk.Lock()
	defer s.disk.Unlock()
	if s.checkResult(ctx, id, t, file) != nil {
		return
	}
	dir := filepath.Dir(file)
	if os.MkdirAll(dir, folderMode) != nil {
		return
	}
	f, err := os.CreateTemp(dir, temporary)
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if f.Close() != nil || err != nil || ctx.Err() != nil || !s.valid(id, t) || os.Rename(f.Name(), file) != nil {
		return
	}
	s.wrote(ctx, file)
	s.sweep(filepath.Base(dir))
}

// Record a confirmed absence even on a cold cache. An older fetch may
// still be downloading this page or a different size of the same image.
func (s *Service) discardPage(ctx context.Context, b Book, kind, path string) {
	s.disk.Lock()
	defer s.disk.Unlock()
	file := s.file(b.ID, kind, b.Repo, b.Ref, path)
	if s.checkResult(ctx, b.ID, b.stamp, file) != nil {
		return
	}
	var current page
	hasText := kind == pageKey && readCache(file, &current) && current.Path == path && current.ok()
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	s.wrote(ctx, file)
	if !hasText {
		return
	}
	b.Path, b.Digest = path, current.Digest
	for engine := range s.gates {
		_ = os.Remove(s.translationFile(b, engine))
	}
}

func (s *Service) sweep(group string) int64 {
	type entry struct {
		file string
		info os.FileInfo
	}
	var total int64
	var files []entry
	_ = filepath.WalkDir(s.root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != first || group != empty && filepath.Base(filepath.Dir(p)) != group {
			return nil
		}
		info, e := d.Info()
		if e == nil {
			total += info.Size()
			files = append(files, entry{p, info})
		}
		return nil
	})
	if group == empty {
		return total
	}
	limit := int64(cacheMax)
	if group == imageDir {
		limit = imageMax
	}
	if total > limit {
		slices.SortFunc(files, func(a, b entry) int { return a.info.ModTime().Compare(b.info.ModTime()) })
		for _, f := range files {
			if total <= limit {
				break
			}
			if os.Remove(f.file) == nil {
				total -= f.info.Size()
			}
		}
	}
	return total
}

func (s *Service) Usage() int64 { s.disk.Lock(); defer s.disk.Unlock(); return s.sweep(empty) }
func (s *Service) Clear() error {
	s.disk.Lock()
	defer s.disk.Unlock()
	s.mu.Lock()
	s.generation++
	for _, f := range s.pending {
		f.stop()
	}
	clear(s.pending)
	clear(s.validators)
	callbacks := s.detachLocked(first)
	s.mu.Unlock()
	for _, f := range callbacks {
		f()
	}
	return os.RemoveAll(s.root)
}

func (s *Service) revoke(id int64, t ticket) {
	s.disk.Lock()
	defer s.disk.Unlock()
	s.mu.Lock()
	if id <= first || s.ticket(id) != t {
		s.mu.Unlock()
		return
	}
	s.epochs[id]++
	callbacks := s.detachLocked(id)
	s.mu.Unlock()
	for _, f := range callbacks {
		f()
	}
	_ = os.RemoveAll(filepath.Join(s.root, number(id)))
}
