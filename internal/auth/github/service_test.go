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
	if n.rotations.Add(1) == 1 && n.started != nil {
		close(n.started)
		<-n.finish
	}
	return []byte(tokenResponse), 200, n.failure
}
func (n *mockAPI) User(context.Context, string) ([]byte, int, error) {
	if n.otherAccount {
		return []byte(`{"id":6,"login":"second"}`), 200, nil
	}
	return []byte(`{"id":5,"login":"example"}`), 200, nil
}
func (n *mockAPI) API(ctx context.Context, id int64, url, access string) (*http.Response, error) {
	n.gets.Add(1)
	status := n.status
	if status == 0 {
		status = 200
		if access == "old" {
			status = 401
		}
	}
	return &http.Response{StatusCode: status, Body: http.NoBody}, nil
}
func accountFixture(t *testing.T) (*Service, *memoryVault, *mockAPI) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	v := &memoryVault{data: map[string]Pair{}}
	n := &mockAPI{}
	s := newService(t.Context(), Config{"app", "fixture"}, db, v, n)
	t.Cleanup(s.Close)
	s.candidate = Pair{Version: 1, ClientID: "app", AccountID: 5, Login: "example", Access: "old", Refresh: "previous", ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(24 * time.Hour)}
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
		err := s.Connect(t.Context(), "en", func(target string) error {
			u, _ := url.Parse(target)
			q := u.Query()
			client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
			res, err := client.Get(q.Get("redirect_uri") + "?state=" + q.Get("state") + "&code=fixture")
			if err != nil {
				return ErrBrowser
			}
			res.Body.Close()
			if res.StatusCode != http.StatusAccepted {
				t.Error("pending switch reported as final")
			}
			return nil
		})
		snapshot := s.Snapshot()
		if !errors.Is(err, ErrSwitch) || snapshot.ID != 5 || snapshot.PendingLogin != "second" || snapshot.Generation != generation || old.Err() != nil {
			t.Fatal("unconfirmed account change", err)
		}
		if !accept {
			s.Cancel()
			if s.Snapshot().PendingLogin != "" || s.Snapshot().ID != 5 {
				t.Fatal("cancel changed account")
			}
			continue
		}
		if err := s.Accept(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		select {
		case <-old.Done():
		case <-time.After(time.Second):
			t.Fatal("previous account still active")
		}
		if s.Snapshot().ID != 6 || len(v.data) != 1 || s.Snapshot().Generation == generation {
			t.Fatal("switch not committed")
		}
	}
}

func TestConcurrentRefresh(t *testing.T) {
	s, v, n := accountFixture(t)
	n.started, n.finish = make(chan struct{}), make(chan struct{})
	gen := s.Snapshot().Generation
	ctx, cancel := context.WithCancel(t.Context())
	wait := make(chan error, 1)
	go func() { _, err := s.Get(ctx, gen, ""); wait <- err }()
	<-n.started
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			r, err := s.Get(t.Context(), gen, "")
			if err != nil || r.StatusCode != 200 {
				t.Error(err)
			}
		})
	}
	cancel()
	if !errors.Is(<-wait, context.Canceled) {
		t.Fatal("waiter did not cancel")
	}
	close(n.finish)
	group.Wait()
	if n.rotations.Load() != 1 || v.data[s.ref.Key].Refresh != "refresh" {
		t.Fatal("rotation not shared")
	}
	restarted := newService(t.Context(), s.cfg, s.db, v, n)
	defer restarted.Close()
	if !restarted.Snapshot().Active || restarted.pair.Access != "access" {
		t.Fatal("restore")
	}
}
func TestDisconnectDuringRefresh(t *testing.T) {
	s, v, n := accountFixture(t)
	n.started, n.finish = make(chan struct{}), make(chan struct{})
	gen := s.Snapshot().Generation
	result := make(chan error, 1)
	go func() { _, err := s.Get(t.Context(), gen, ""); result <- err }()
	<-n.started
	if err := s.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	close(n.finish)
	if <-result == nil {
		t.Fatal("late success")
	}
	s.Close()
	if len(v.data) != 0 || s.Snapshot().Active {
		t.Fatal("resurrected credentials")
	}
}
func TestFailedRotationAndRecovery(t *testing.T) {
	for _, mode := range []string{"lost", "locked", "expired", "401", "403", "429", "unsent"} {
		t.Run(mode, func(t *testing.T) {
			s, v, n := accountFixture(t)
			switch mode {
			case "lost":
				n.failure = network.ErrOAuthTransport
			case "locked":
				v.locked = true
			case "expired":
				s.pair.RefreshExpiresAt = time.Now()
			case "401":
				n.status = 401
			case "403":
				n.status = 403
			case "429":
				n.status = 429
			case "unsent":
				n.failure = network.ErrNotSent
			}
			r, err := s.Get(t.Context(), s.Snapshot().Generation, "")
			if n.status > 401 {
				if err != nil || r.StatusCode != n.status || n.rotations.Load() != 0 {
					t.Fatal("unexpected refresh")
				}
				return
			}
			if mode == "unsent" {
				if !errors.Is(err, network.ErrNotSent) || !s.Snapshot().Active {
					t.Fatal("lost active account")
				}
				return
			}
			if err == nil || s.Snapshot().Active || n.gets.Load() > 2 || n.rotations.Load() > 1 {
				t.Fatal("wrong retry or state")
			}
			restart := newService(t.Context(), s.cfg, s.db, v, n)
			defer restart.Close()
			if restart.Snapshot().Active {
				t.Fatal("restored old pair")
			}
			if mode == "locked" {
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
		t.Fatal("cleanup failure hidden")
	}
	again := newService(t.Context(), s.cfg, s.db, v, n)
	defer again.Close()
	if again.Snapshot().Active || !again.Snapshot().CleanupFailed {
		t.Fatal("restored leftover")
	}
	if newService(t.Context(), Config{}, s.db, v, n).Snapshot().Status != Unconfigured {
		t.Fatal("missing config")
	}
}
