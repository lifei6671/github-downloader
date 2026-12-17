package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

// Populated only by protected desktop builds.
var clientID, clientSecret string

var (
	ErrStorage   = errors.New(errMsgStorage)
	ErrCleanup   = errors.New(errMsgCleanup)
	ErrSwitch    = errors.New(errMsgConfirmChange)
	ErrReconnect = errors.New(errMsgReconnect)
	ErrChanged   = errors.New(errMsgGenerationChanged)
	ErrActive    = errors.New(errMsgBusy)
)

type Status string

const (
	Unconfigured   Status = "unconfigured"
	Disconnected   Status = "disconnected"
	Authorizing    Status = "authorizing"
	Exchanging     Status = "exchanging"
	Connected      Status = "connected"
	Refreshing     Status = "refreshing"
	SessionOnly    Status = "session"
	ReauthRequired Status = "reauth"
	StorageError   Status = "storage"
)

type Snapshot struct {
	Status                                       Status
	ID                                           int64
	Login, PendingLogin                          string
	Generation                                   uint64
	ExpiresAt                                    time.Time
	Persistent, Active, CanReopen, CleanupFailed bool
}

type transport interface {
	Protocol
	API(context.Context, int64, string, string) (*http.Response, error)
}
type Service struct {
	cfg   Config
	db    settings
	vault vault
	net   transport
	mu    sync.Mutex
	// The writer serializes credential commits, never network calls or UI callbacks.
	writer                chan struct{}
	ref                   pointer
	pair, candidate       Pair
	status                Status
	generation            uint64
	life                  context.Context
	cancel                context.CancelFunc
	loginCancel           context.CancelFunc
	browserURL            string
	flight                *refreshCall
	cooldown              time.Time
	cooldownCause         error
	closed, cleanupFailed bool
	workers               sync.WaitGroup
}

func NewDesktop(ctx context.Context, db settings, transport *network.AccountTransport) *Service {
	return newService(ctx, desktopConfig(), db, systemVault{}, transport)
}

func newService(ctx context.Context, c Config, db settings, v vault, n transport) *Service {
	life, cancel := context.WithCancel(context.Background())
	s := &Service{cfg: c, db: db, vault: v, net: n, writer: make(chan struct{}, signalBuffer), life: life, cancel: cancel, status: Disconnected, generation: initialGeneration}
	if !c.Valid() {
		s.status = Unconfigured
	} else {
		s.restore(ctx)
	}
	return s
}

func (s *Service) Snapshot() Snapshot {
	if s == nil {
		return Snapshot{Status: Unconfigured}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, login := s.pair.AccountID, s.pair.Login
	if id == unsetID {
		id, login = s.ref.ID, s.ref.Login
	}
	return Snapshot{Status: s.status, ID: id, Login: login, PendingLogin: s.candidate.Login, Generation: s.generation, ExpiresAt: s.pair.ExpiresAt,
		Persistent: s.ref.Key != emptyString && !s.ref.Invalid, Active: s.pair.Access != emptyString && !s.closed, CanReopen: s.browserURL != emptyString, CleanupFailed: s.cleanupFailed}
}

func (s *Service) Manage(open func(string) error) error {
	if !s.cfg.Valid() {
		return ErrConfig
	}
	if open(connectionsURL+s.cfg.ID) != nil {
		return ErrBrowser
	}
	return nil
}

func (s *Service) Reopen(open func(string) error) error {
	s.mu.Lock()
	target := s.browserURL
	s.mu.Unlock()
	if target == emptyString {
		return ErrChanged
	}
	if open(target) != nil {
		return ErrBrowser
	}
	return nil
}
func (s *Service) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loginCancel != nil {
		s.loginCancel()
	}
	s.candidate = Pair{}
	if s.status == StorageError {
		s.status = s.idle()
	}
}
func (s *Service) idle() Status {
	if s.pair.Access != emptyString {
		if s.ref.Key == emptyString || s.ref.Invalid {
			return SessionOnly
		}
		return Connected
	}
	if s.ref.ID > unsetID {
		return ReauthRequired
	}
	return Disconnected
}

func (s *Service) Connect(ctx context.Context, language string, open func(string) error) error {
	s.mu.Lock()
	if !s.cfg.Valid() {
		s.mu.Unlock()
		return ErrConfig
	}
	if s.closed || s.loginCancel != nil || s.flight != nil || s.candidate.Access != emptyString {
		s.mu.Unlock()
		return ErrActive
	}
	ctx, cancel := context.WithCancel(ctx)
	s.workers.Add(singleWorker)
	s.loginCancel = cancel
	gen := s.generation
	s.status = Authorizing
	s.mu.Unlock()
	defer s.workers.Done()
	defer cancel()
	defer func() {
		s.mu.Lock()
		s.browserURL = emptyString
		s.loginCancel = nil
		if s.status == Authorizing || s.status == Exchanging {
			s.status = s.idle()
		}
		s.mu.Unlock()
	}()
	return s.cfg.Authorize(ctx, language, func(target string) error {
		s.mu.Lock()
		if ctx.Err() != nil || gen != s.generation {
			s.mu.Unlock()
			return ErrChanged
		}
		s.browserURL = target
		s.mu.Unlock()
		return open(target)
	}, func(ctx context.Context, form url.Values) error {
		s.mu.Lock()
		if gen != s.generation || ctx.Err() != nil {
			s.mu.Unlock()
			return ErrChanged
		}
		s.browserURL = emptyString
		s.status = Exchanging
		s.mu.Unlock()
		p, err := s.cfg.Exchange(ctx, s.net, form)
		if err != nil {
			return err
		}
		s.mu.Lock()
		if gen != s.generation || ctx.Err() != nil {
			s.mu.Unlock()
			return ErrChanged
		}
		s.candidate = p
		current := s.pair.AccountID
		if current == unsetID {
			current = s.ref.ID
		}
		s.mu.Unlock()
		if current != unsetID && current != p.AccountID {
			return ErrSwitch
		}
		return s.accept(ctx, gen, false)
	})
}

// Accept commits an explicitly selected account or retries a failed save.
func (s *Service) Accept(ctx context.Context, session bool) error {
	return s.accept(ctx, s.Snapshot().Generation, session)
}
func (s *Service) accept(ctx context.Context, gen uint64, session bool) error {
	s.writer <- struct{}{}
	defer func() { <-s.writer }()
	s.mu.Lock()
	p, old := s.candidate, s.ref
	if p.Access == emptyString && s.status == SessionOnly {
		p = s.pair
	}
	if s.closed || gen != s.generation || p.Access == emptyString || ctx.Err() != nil || s.flight != nil {
		s.mu.Unlock()
		return ErrChanged
	}
	s.mu.Unlock()
	saved := p
	if session {
		saved = Pair{}
	}
	var ref pointer
	var err error
	if !session || old.Key != emptyString || old.ID > unsetID {
		ref, err = s.persist(ctx, old, saved)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		if gen == s.generation && !s.closed && ctx.Err() == nil {
			s.status = StorageError
			s.candidate = p
		}
		return err
	}
	s.ref = ref
	s.cleanupFailed = ref.Cleanup != emptyString
	if gen != s.generation || s.closed {
		return ErrChanged
	}
	s.resetLocked()
	s.pair = p
	s.status = s.idle()
	if s.cleanupFailed {
		return ErrCleanup
	}
	return nil
}

func (s *Service) resetLocked() {
	s.cancel()
	s.life, s.cancel = context.WithCancel(context.Background())
	s.generation++
	s.pair, s.candidate = Pair{}, Pair{}
	s.cooldown = time.Time{}
	s.cooldownCause = nil
	s.flight = nil
}

func (s *Service) Disconnect(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrChanged
	}
	if s.loginCancel != nil {
		s.loginCancel()
	}
	s.resetLocked()
	gen := s.generation
	s.status = Disconnected
	s.mu.Unlock()
	s.writer <- struct{}{}
	defer func() { <-s.writer }()
	s.mu.Lock()
	old := s.ref
	s.mu.Unlock()
	// A residual record must never reactivate the account.
	cleared := pointer{Client: s.cfg.ID, Cleanup: old.Key}
	err := s.db.Put(ctx, settingsKey, cleared)
	cleared = s.cleanup(ctx, cleared)
	if old.Cleanup != emptyString && s.vault.remove(old.Cleanup) != nil {
		err = ErrCleanup
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen == s.generation {
		s.ref = cleared
		s.cleanupFailed = err != nil || cleared.Cleanup != emptyString
	}
	if err != nil || cleared.Cleanup != emptyString {
		return ErrCleanup
	}
	return nil
}

func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	if s.loginCancel != nil {
		s.loginCancel()
	}
	s.cancel()
	s.generation++
	s.pair, s.candidate = Pair{}, Pair{}
	s.mu.Unlock()
	s.workers.Wait()
	s.writer <- struct{}{}
	<-s.writer
}

const (
	connectionsURL          = "https://github.com/settings/connections/applications/"
	errMsgBusy              = "operation already in progress"
	errMsgCleanup           = "credential cleanup failed"
	errMsgConfirmChange     = "confirm account change"
	errMsgGenerationChanged = "account generation changed"
	errMsgReconnect         = "GitHub reconnection required"
	errMsgStorage           = "system credential storage unavailable"
	initialGeneration       = 1
)
