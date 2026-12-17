package github

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/zalando/go-keyring"
)

const credentialService = "com.lifei6671.githubdownloader.github"
const settingsKey = "github_account_v1"

type settings interface {
	Get(context.Context, string, any) error
	Put(context.Context, string, any) error
}

type vault interface {
	load(string) (Pair, error)
	save(string, Pair) error
	remove(string) error
}

type systemVault struct{}

func (systemVault) load(key string) (Pair, error) {
	raw, err := keyring.Get(credentialService, key)
	if err != nil {
		return Pair{}, err
	}
	var p Pair
	if json.Unmarshal([]byte(raw), &p) != nil {
		return Pair{}, ErrToken
	}
	return p, nil
}
func (systemVault) save(key string, p Pair) error {
	data, err := json.Marshal(p)
	if err != nil || keyring.Set(credentialService, key, string(data)) != nil {
		return ErrStorage
	}
	return nil
}
func (systemVault) remove(key string) error {
	err := keyring.Delete(credentialService, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// Only this non-secret pointer goes into SQLite. A random suffix prevents
// another data directory from sharing the same keyring record.
type pointer struct {
	ID                          int64
	Login, Client, Key, Cleanup string
	Invalid                     bool
}

func (s *Service) restore(ctx context.Context) {
	var ref pointer
	err := s.db.Get(ctx, settingsKey, &ref)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		s.status = StorageError
		return
	}
	if ref.Client != s.cfg.ID {
		return
	}
	s.ref = ref
	if ref.Cleanup != emptyString && ref.Cleanup != ref.Key {
		if s.vault.remove(ref.Cleanup) == nil {
			ref.Cleanup = emptyString
			if s.db.Put(ctx, settingsKey, ref) == nil {
				s.ref = ref
			}
		} else {
			s.cleanupFailed = true
		}
	}
	if ref.ID <= unsetID {
		return
	}
	s.status = ReauthRequired
	if ref.Invalid || ref.Key == emptyString {
		return
	}
	p, err := s.vault.load(ref.Key)
	if err != nil {
		if !errors.Is(err, keyring.ErrNotFound) && !errors.Is(err, ErrToken) {
			s.status = StorageError
		}
		return
	}
	if p.Version != credentialVersion || p.ClientID != s.cfg.ID || p.AccountID != ref.ID || p.Login != ref.Login || !loginPattern.MatchString(p.Login) ||
		p.Access == emptyString || p.Refresh == emptyString || p.Access == p.Refresh || p.Scope != emptyString && p.Scope != offlineScope || p.ExpiresAt.IsZero() ||
		!p.RefreshExpiresAt.After(time.Now()) || !p.RefreshExpiresAt.After(p.ExpiresAt) {
		return
	}
	s.pair = p
	s.status = Connected
}

// Called only by the serial writer. Stage the candidate before keyring IO
// so a crash leaves at most one discoverable orphan. Publish the active
// pointer only after the complete pair has been written.
func (s *Service) persist(ctx context.Context, old pointer, p Pair) (pointer, error) {
	if old.Cleanup != emptyString && s.vault.remove(old.Cleanup) != nil {
		return old, ErrCleanup
	}
	next := pointer{Client: s.cfg.ID, ID: p.AccountID, Login: p.Login, Cleanup: old.Key}
	if p.AccountID != unsetID {
		next.Key = fmt.Sprintf(credentialKeyFormat, s.cfg.ID, p.AccountID, rand.Text())
		staged := old
		staged.Client = s.cfg.ID
		staged.Cleanup = next.Key
		if s.db.Put(ctx, settingsKey, staged) != nil {
			return old, ErrStorage
		}
		if s.vault.save(next.Key, p) != nil {
			if s.vault.remove(next.Key) != nil {
				return old, ErrCleanup
			}
			return old, ErrStorage
		}
	}
	if s.db.Put(ctx, settingsKey, next) != nil {
		if next.Key != emptyString && s.vault.remove(next.Key) != nil {
			return old, ErrCleanup
		}
		return old, ErrStorage
	}
	return s.cleanup(ctx, next), nil
}

func (s *Service) cleanup(ctx context.Context, ref pointer) pointer {
	if ref.Cleanup != emptyString && s.vault.remove(ref.Cleanup) == nil {
		ref.Cleanup = emptyString
		_ = s.db.Put(ctx, settingsKey, ref) // Repeating deletion of an absent item is safe.
	}
	return ref
}

const (
	credentialKeyFormat = "%s:%d:%s"
)
