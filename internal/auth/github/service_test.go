package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type memoryVault struct {
	data               map[string]Pair
	locked, failDelete bool
}

func (v *memoryVault) load(k string) (Pair, error) {
	if v.locked {
		return Pair{}, ErrStorage
	}
	return v.data[k], nil
}
func (v *memoryVault) save(k string, p Pair) error {
	if v.locked {
		return ErrStorage
	}
	v.data[k] = p
	return nil
}
func (v *memoryVault) remove(k string) error {
	if v.failDelete {
		return ErrCleanup
	}
	delete(v.data, k)
	return nil
}

type mockAPI struct {
	rotations, gets atomic.Int32
	otherAccount    bool
	status          int
	failure         error
	started, finish chan struct{}
}

func (n *mockAPI) Token(ctx context.Context, form url.Values) ([]byte, int, error) {
	if n.rotations.Add(singleIncrement) == singleIncrement && n.started != nil {
		close(n.started)
		<-n.finish
	}
	return []byte(tokenResponse), http.StatusOK, n.failure
}
func (n *mockAPI) User(context.Context, string) ([]byte, int, error) {
	if n.otherAccount {
		return []byte(jsonUserId6Login), http.StatusOK, nil
	}
	return []byte(jsonRotationChecksSubjectAndPairId5Login), http.StatusOK, nil
}
func (n *mockAPI) API(ctx context.Context, id int64, url, access string) (*http.Response, error) {
	n.gets.Add(singleIncrement)
	status := n.status
	if status == noHTTPStatus {
		status = http.StatusOK
		if access == sampleOld {
			status = http.StatusUnauthorized
		}
	}
	return &http.Response{StatusCode: status, Body: http.NoBody}, nil
}
func accountFixture(t *testing.T) (*Service, *memoryVault, *mockAPI) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), sampleADb))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	v := &memoryVault{data: map[string]Pair{}}
	n := &mockAPI{}
	s := newService(t.Context(), Config{sampleApp, sampleFixture}, db, v, n)
	t.Cleanup(s.Close)
	s.candidate = Pair{Version: sampleCount1, ClientID: sampleApp, AccountID: sampleID5, Login: sampleExample, Access: sampleOld, Refresh: samplePrevious, ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(testHours24 * time.Hour)}
	if err = s.Accept(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	return s, v, n
}
func TestSwitchRequiresConfirmation(t *testing.T) {
	s, v, n := accountFixture(t)
	n.otherAccount = true
	generation := s.Snapshot().Generation
	old, stop := s.Bind(t.Context(), generation)
	defer stop()
	for _, accept := range []bool{false, true} {
		err := s.Connect(t.Context(), sampleEn, func(target string) error {
			u, _ := url.Parse(target)
			q := u.Query()
			client := &http.Client{Timeout: testSeconds3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
			res, err := client.Get(q.Get(paramRedirectURI) + sampleState + q.Get(paramState) + sampleCodeFixture)
			if err != nil {
				return ErrBrowser
			}
			res.Body.Close()
			if res.StatusCode != http.StatusAccepted {
				t.Error(msgPendingSwitchReportedAsFinal)
			}
			return nil
		})
		snapshot := s.Snapshot()
		if !errors.Is(err, ErrSwitch) || snapshot.ID != sampleID5 || snapshot.PendingLogin != sampleSecond || snapshot.Generation != generation || old.Err() != nil {
			t.Fatal(msgUnconfirmedAccountChange, err)
		}
		if !accept {
			s.Cancel()
			if s.Snapshot().PendingLogin != emptyString || s.Snapshot().ID != sampleID5 {
				t.Fatal(msgCancelChangedAccount)
			}
			continue
		}
		if err := s.Accept(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		select {
		case <-old.Done():
		case <-time.After(time.Second):
			t.Fatal(msgPreviousAccountStillActive)
		}
		if s.Snapshot().ID != sampleID6 || len(v.data) != singleItem || s.Snapshot().Generation == generation {
			t.Fatal(msgSwitchNotCommitted)
		}
	}
}

func TestConcurrentRefresh(t *testing.T) {
	s, v, n := accountFixture(t)
	n.started, n.finish = make(chan struct{}), make(chan struct{})
	gen := s.Snapshot().Generation
	ctx, cancel := context.WithCancel(t.Context())
	wait := make(chan error, signalBuffer)
	go func() { _, err := s.Get(ctx, gen, emptyString); wait <- err }()
	<-n.started
	var group sync.WaitGroup
	for range sampleCount32 {
		group.Go(func() {
			r, err := s.Get(t.Context(), gen, emptyString)
			if err != nil || r.StatusCode != http.StatusOK {
				t.Error(err)
			}
		})
	}
	cancel()
	if !errors.Is(<-wait, context.Canceled) {
		t.Fatal(msgWaiterDidNotCancel)
	}
	close(n.finish)
	group.Wait()
	if n.rotations.Load() != singleIncrement || v.data[s.ref.Key].Refresh != sampleRefresh {
		t.Fatal(msgRotationNotShared)
	}
	restarted := newService(t.Context(), s.cfg, s.db, v, n)
	defer restarted.Close()
	if !restarted.Snapshot().Active || restarted.pair.Access != sampleAccess {
		t.Fatal(msgRestore)
	}
}
func TestDisconnectDuringRefresh(t *testing.T) {
	s, v, n := accountFixture(t)
	n.started, n.finish = make(chan struct{}), make(chan struct{})
	gen := s.Snapshot().Generation
	result := make(chan error, signalBuffer)
	go func() { _, err := s.Get(t.Context(), gen, emptyString); result <- err }()
	<-n.started
	if err := s.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(n.finish)
	if <-result == nil {
		t.Fatal(msgLateSuccess)
	}
	s.Close()
	if len(v.data) != emptyCount || s.Snapshot().Active {
		t.Fatal(msgResurrectedCredentials)
	}
}
func TestRefreshCooldownPreservesCause(t *testing.T) {
	for _, cause := range []error{network.ErrNotSent, network.ErrBudget} {
		s, _, n := accountFixture(t)
		s.pair.ExpiresAt = time.Now()
		n.failure = cause
		for range wantCount2 {
			_, err := s.Get(t.Context(), s.Snapshot().Generation, emptyString)
			if !errors.Is(err, cause) || errors.Is(err, ErrRefreshNotSent) != (cause == network.ErrNotSent) || n.rotations.Load() != singleIncrement || n.gets.Load() != wantCount0 {
				t.Fatal(cause, err, n.rotations.Load(), n.gets.Load())
			}
		}
	}
}

func TestFailedRotationAndRecovery(t *testing.T) {
	for _, mode := range []string{sampleLost, sampleLocked, sampleExpired, text401, text403, text429, sampleUnsent} {
		t.Run(mode, func(t *testing.T) {
			s, v, n := accountFixture(t)
			switch mode {
			case sampleLost:
				n.failure = network.ErrOAuthTransport
			case sampleLocked:
				v.locked = true
			case sampleExpired:
				s.pair.RefreshExpiresAt = time.Now()
			case text401:
				n.status = http.StatusUnauthorized
			case text403:
				n.status = http.StatusForbidden
			case text429:
				n.status = http.StatusTooManyRequests
			case sampleUnsent:
				n.failure = network.ErrNotSent
			}
			r, err := s.Get(t.Context(), s.Snapshot().Generation, emptyString)
			if n.status > http.StatusUnauthorized {
				if err != nil || r.StatusCode != n.status || n.rotations.Load() != wantCount0 {
					t.Fatal(msgUnexpectedRefresh)
				}
				return
			}
			if mode == sampleUnsent {
				if !errors.Is(err, network.ErrNotSent) || errors.Is(err, ErrRefreshNotSent) || !s.Snapshot().Active {
					t.Fatal(msgLostActiveAccount)
				}
				return
			}
			if err == nil || s.Snapshot().Active || n.gets.Load() > wantCount2 || n.rotations.Load() > singleIncrement {
				t.Fatal(msgWrongRetryOrState)
			}
			restart := newService(t.Context(), s.cfg, s.db, v, n)
			defer restart.Close()
			if restart.Snapshot().Active {
				t.Fatal(msgRestoredOldPair)
			}
			if mode == sampleLocked {
				if err = s.Accept(t.Context(), true); err != nil || s.Snapshot().Status != SessionOnly {
					t.Fatal(err)
				}
				v.locked = false
				if err = s.Accept(t.Context(), false); err != nil || !s.Snapshot().Persistent {
					t.Fatal(err)
				}
			}
		})
	}
}
func TestFailedDeleteCannotRestore(t *testing.T) {
	s, v, n := accountFixture(t)
	v.failDelete = true
	if !errors.Is(s.Disconnect(t.Context()), ErrCleanup) {
		t.Fatal(msgCleanupFailureHidden)
	}
	again := newService(t.Context(), s.cfg, s.db, v, n)
	defer again.Close()
	if again.Snapshot().Active || !again.Snapshot().CleanupFailed {
		t.Fatal(msgRestoredLeftover)
	}
	if newService(t.Context(), Config{}, s.db, v, n).Snapshot().Status != Unconfigured {
		t.Fatal(msgMissingConfig)
	}
}

const (
	jsonUserId6Login                = `{"id":6,"login":"second"}`
	msgCancelChangedAccount         = "cancel changed account"
	msgCleanupFailureHidden         = "cleanup failure hidden"
	msgLateSuccess                  = "late success"
	msgLostActiveAccount            = "lost active account"
	msgMissingConfig                = "missing config"
	msgPendingSwitchReportedAsFinal = "pending switch reported as final"
	msgPreviousAccountStillActive   = "previous account still active"
	msgRestore                      = "restore"
	msgRestoredLeftover             = "restored leftover"
	msgRestoredOldPair              = "restored old pair"
	msgResurrectedCredentials       = "resurrected credentials"
	msgRotationNotShared            = "rotation not shared"
	msgSwitchNotCommitted           = "switch not committed"
	msgUnconfirmedAccountChange     = "unconfirmed account change"
	msgUnexpectedRefresh            = "unexpected refresh"
	msgWaiterDidNotCancel           = "waiter did not cancel"
	msgWrongRetryOrState            = "wrong retry or state"
	sampleADb                       = "a.db"
	sampleApp                       = "app"
	sampleCodeFixture               = "&code=fixture"
	sampleExample                   = "example"
	sampleExpired                   = "expired"
	sampleLocked                    = "locked"
	sampleLost                      = "lost"
	sampleSecond                    = "second"
	sampleUnsent                    = "unsent"
	text401                         = "401"
	text403                         = "403"
	text429                         = "429"
)
