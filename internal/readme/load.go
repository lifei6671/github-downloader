package readme

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/github"
)

func (s *Service) index(t Target) index {
	var idx index
	if t.ID <= first || !readCache(s.file(t.ID, metaKey, t.Repo), &idx) || idx.Target != t || !safePath(idx.Ref) || !safePath(idx.Default) {
		return index{}
	}
	return idx
}

func (b *Book) use(p page) {
	b.Path = p.Path
	b.Digest = p.Digest
	b.Text = string(p.Data)
	b.Checked = p.Checked
}

// Cached returns a readable local copy immediately, including stale copies for
// display during revalidation. It never authorizes external translation.
func (s *Service) Cached(ctx context.Context, req Request) (Book, error) {
	t := s.start(req.ID)
	idx := s.index(req.Target)
	if idx.ID == first {
		return Book{}, nil
	}
	if idx.Missing && time.Since(idx.Checked) < missingTTL && !req.Refresh {
		return Book{}, ErrMissing
	}
	owner, name, _ := strings.Cut(req.Repo, slash)
	if e := s.git.CheckRepositoryIdentity(ctx, owner, name, req.ID); e != nil {
		if errors.Is(e, github.ErrSubscriptionIdentity) {
			s.revoke(req.ID, t)
			return Book{}, ErrRevoked
		}
		return Book{}, e
	}
	for i, o := range idx.Options {
		if req.Path != empty && req.Path != o.Path {
			continue
		}
		var p page
		if !readCache(s.file(idx.ID, pageKey, idx.Repo, idx.Ref, o.Path), &p) || !p.ok() || p.Path != o.Path || !utf8Text(p.Data) {
			continue
		}
		b := Book{Target: req.Target, Ref: idx.Ref, Options: idx.Options, stamp: t, proof: new(atomic.Bool)}
		b.use(p)
		b.Stale = req.Refresh || time.Since(idx.Checked) >= fresh || time.Since(p.Checked) >= fresh || req.Path == empty && i != first
		if !s.Valid(b) {
			return Book{}, ErrRevoked
		}
		return b, nil
	}
	return Book{}, nil
}

func (s *Service) parent(ctx context.Context, t Target, stamp ticket) (github.Repository, error) {
	k := key(metaKey, number(t.ID), t.Repo, stamp.key())
	return share(ctx, s, stamp, k, func(ctx context.Context) (github.Repository, error) {
		p, err := s.git.ReadmeParent(ctx, t.Repo, t.ID)
		if errors.Is(err, github.ErrSubscriptionIdentity) || github.RepositoryUnavailable(err) || github.ReleaseAccessDenied(err) {
			s.revoke(t.ID, stamp)
			return github.Repository{}, ErrRevoked
		}
		return p, err
	})
}

func (s *Service) Load(ctx context.Context, req Request, inspect Inspect) (Book, error) {
	stamp := s.start(req.ID)
	k := key(pageKey, number(req.ID), req.Repo, req.Path, strconv.FormatBool(req.Refresh), stamp.key())
	return share(ctx, s, stamp, k, func(ctx context.Context) (Book, error) {
		ctx, cancel := context.WithTimeout(ctx, visitTimeout)
		defer cancel()
		parent, err := s.parent(ctx, req.Target, stamp)
		if err != nil {
			return Book{}, err
		}
		if req.ID == first {
			req.ID = parent.ID
			stamp.Repo = s.start(req.ID).Repo
		}
		if !s.valid(req.ID, stamp) {
			return Book{}, ErrRevoked
		}
		idx := s.index(req.Target)
		b := Book{Target: req.Target, Ref: parent.DefaultBranch, stamp: stamp, verified: true}
		if idx.Ref != b.Ref {
			idx = index{binding: binding{req.Target, b.Ref}, Default: rootFile}
		}
		r := round{s: s, b: b}
		if req.Path != empty && slices.ContainsFunc(idx.Options, func(o Option) bool { return o.Path == req.Path }) {
			p, e := r.text(ctx, req.Path, req.Path == idx.Default, true)
			if e != nil {
				if missing(e) {
					s.forget(ctx, &idx, req.Path, stamp)
				}
				return Book{}, e
			}
			b.use(p)
			b.Options = idx.Options
			if !s.Valid(b) {
				return Book{}, ErrRevoked
			}
			return b, nil
		}
		p, e := r.text(ctx, idx.Default, true, true)
		var options []Option
		if e == nil {
			b.use(p)
			idx.Default = b.Path
			options = discover(b, inspect, idx.Options)
		} else if !missing(e) {
			return Book{}, e
		} else {
			b.Path = idx.Default
		}
		r.b = b
		if e != nil || req.Refresh && (len(options) == first || options[first].Lang != Simplified) {
			found, de := r.directories(ctx, options)
			if de != nil && e != nil {
				return Book{}, de
			}
			if de == nil {
				options = found
			}
		}
		idx.Options = options
		idx.Checked = time.Now()
		idx.Missing = false
		for _, o := range options {
			if o.Path == b.Path && b.Text != empty {
				break
			}
			if r.candidates >= maxCandidate {
				break
			}
			q, err := r.text(ctx, o.Path, false, req.Refresh)
			if err != nil {
				if missing(err) {
					idx.Options = slices.DeleteFunc(slices.Clone(idx.Options), func(c Option) bool { return c.Path == o.Path })
					continue
				}
				if errors.Is(err, ErrInvalid) || errors.Is(err, ErrLarge) {
					continue
				}
				var cached page
				if readCache(s.file(b.ID, pageKey, b.Repo, b.Ref, o.Path), &cached) && cached.ok() && cached.Path == o.Path && utf8Text(cached.Data) {
					b.use(cached)
				}
				if b.Text == empty {
					return Book{}, err
				}
				b.Stale = true
				break
			}
			if p.Digest == q.Digest && p.Path != q.Path {
				idx.Options = slices.DeleteFunc(slices.Clone(idx.Options), func(c Option) bool { return c.Path == p.Path })
			}
			b.use(q)
			break
		}
		b.Options = idx.Options
		idx.Missing = b.Text == empty && len(idx.Options) == first
		if !s.Valid(b) {
			return Book{}, ErrRevoked
		}
		s.put(ctx, b.ID, b.stamp, s.file(b.ID, metaKey, b.Repo), idx)
		if b.Text == empty {
			return Book{}, ErrMissing
		}
		return b, nil
	})
}

func (s *Service) forget(ctx context.Context, idx *index, file string, stamp ticket) {
	idx.Options = slices.DeleteFunc(idx.Options, func(o Option) bool { return o.Path == file })
	s.put(ctx, idx.ID, stamp, s.file(idx.ID, metaKey, idx.Repo), idx)
}

func (s *Service) check(ctx context.Context, b Book) error {
	if !s.Valid(b) {
		return ErrRevoked
	}
	if !b.verified && (b.proof == nil || !b.proof.Load()) {
		p, err := s.parent(ctx, b.Target, b.stamp)
		if err != nil {
			return err
		}
		if p.DefaultBranch != b.Ref || !s.Valid(b) {
			return ErrStale
		}
		if b.proof != nil {
			b.proof.Store(true)
		}
	}
	return ctx.Err()
}

func utf8Text(data []byte) bool {
	return len(data) <= maxText && len(data) > first && utf8.Valid(data)
}
