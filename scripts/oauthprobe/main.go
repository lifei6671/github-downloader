// Command oauthprobe exercises the phase A gate without opening the app DB.
// Only -live reads the ignored developer configuration or contacts GitHub.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/zalando/go-keyring"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const service = "com.lifei6671.githubdownloader.oauth-probe"

var errStore = errors.New("credential storage check failed")
var errCleanup = errors.New("remove temporary OAuth probe credential from system keyring")

func main() {
	live := flag.Bool("live", false, "run two interactive authorizations and verify manual revocation")
	storage := flag.Bool("storage", false, "check the OS keyring with synthetic records only")
	flag.Parse()
	if *live == *storage {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var err error
	if *live {
		result := make(chan error, 1)
		mygo.App.WhenReady(func() {
			go func() {
				result <- run(ctx, true)
				mygo.App.Quit()
			}()
		})
		if mygo.App.Run() != nil {
			err = auth.ErrBrowser
		} else {
			stop()
			select {
			case err = <-result:
			default:
				err = context.Canceled
			}
		}
	} else {
		err = run(ctx, false)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, live bool) error {
	if err := checkStorage(); err != nil {
		return err
	}
	fmt.Println("PASS native keyring write, replace, read and delete")
	if !live {
		return nil
	}
	data, err := os.ReadFile(".github-oauth.local.json")
	var cfg auth.Config
	if err != nil || json.Unmarshal(data, &cfg) != nil || !cfg.Valid() {
		return auth.ErrConfig
	}
	s := network.New(nil, true)
	defer s.Close()
	p := s.NewAccountTransport()
	var pair auth.Pair
	var previous string
	for round := 1; round <= 2; round++ {
		fmt.Printf("Waiting for browser authorization %d/2\n", round)
		err = cfg.Authorize(ctx, "zh-Hans", mygo.Shell.OpenExternal, func(ctx context.Context, form url.Values) error {
			redirect := form.Get("redirect_uri")
			if redirect == previous {
				return errors.New("callback port reused")
			}
			previous = redirect
			next, err := cfg.Exchange(ctx, p, form)
			if err != nil {
				return fmt.Errorf("exchange: %w", err)
			}
			if pair.AccountID != 0 && next.AccountID != pair.AccountID {
				return auth.ErrIdentity
			}
			if err = checkPair(next); err != nil {
				return err
			}
			pair = next
			return nil
		})
		if err != nil {
			return err
		}
		fmt.Printf("PASS %d/2 user, PKCE, no business scopes, expiry %s / %s, keyring round trip\n", round, time.Until(pair.ExpiresAt).Round(time.Minute), time.Until(pair.RefreshExpiresAt).Round(time.Hour))
		if round == 1 {
			if err = stars(ctx, p, pair.Access); err != nil {
				return err
			}
			next, err := cfg.Rotate(ctx, p, pair)
			if err != nil {
				return fmt.Errorf("rotation: %w", err)
			}
			if err = checkPair(next); err != nil {
				return err
			}
			if _, status, err := p.User(ctx, pair.Access); err != nil || status != 401 {
				return fmt.Errorf("previous access token: expected HTTP 401, got %d", status)
			}
			pair = next
			fmt.Println("PASS rotated pair, same account, previous access rejected")
		}
	}
	fmt.Println("PASS distinct ports. Revoke only the test grant in the GitHub settings tab within 5 minutes.")
	if mygo.Shell.OpenExternal("https://github.com/settings/connections/applications/"+cfg.ID) != nil {
		return auth.ErrBrowser
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(15 * time.Second):
		}
		_, status, err := p.User(ctx, pair.Access)
		if err != nil {
			return err
		}
		if status == 200 {
			continue
		}
		if status != 401 {
			return fmt.Errorf("revocation: unexpected HTTP %d", status)
		}
		_, err = cfg.Rotate(ctx, p, pair)
		if !errors.Is(err, auth.ErrRefresh) {
			return errors.New("revoked refresh token rejection not confirmed")
		}
		fmt.Println("PASS revoked access HTTP 401 and refresh rejected")
		return nil
	}
}

func stars(ctx context.Context, p *network.AccountTransport, token string) error {
	data, status, err := p.StarSample(ctx, token)
	if err != nil {
		return err
	}
	var items []struct {
		At   time.Time `json:"starred_at"`
		Repo struct {
			ID         int64
			Private    *bool
			Visibility string
		}
	}
	if status != 200 || json.Unmarshal(data, &items) != nil || items == nil || len(items) > 100 {
		return fmt.Errorf("star sample: invalid response (HTTP %d)", status)
	}
	public := false
	for _, v := range items {
		if v.Repo.ID > 0 && v.Repo.Private != nil && !*v.Repo.Private && v.Repo.Visibility == "public" && !v.At.IsZero() {
			public = true
		}
	}
	if !public {
		return errors.New("no verified public star in sample")
	}
	fmt.Println("PASS API 2026-03-10 and authenticated public Star sample")
	return nil
}

func checkPair(pair auth.Pair) error {
	data, err := json.Marshal(pair)
	if err != nil {
		return errStore
	}
	key := fmt.Sprintf("%s:%d:%s", pair.ClientID, pair.AccountID, rand.Text())
	return roundTrip(key, []string{string(data)})
}

func checkStorage() error {
	key := rand.Text()
	if err := roundTrip(key, []string{rand.Text(), strings.Repeat("x", 2560)}); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		err := keyring.Set(service, key, strings.Repeat("x", 2561))
		if err == nil {
			if keyring.Delete(service, key) != nil {
				return errCleanup
			}
		}
		if !errors.Is(err, keyring.ErrSetDataTooBig) {
			return errStore
		}
	}
	return nil
}

func roundTrip(key string, values []string) (result error) {
	for i, value := range values {
		if keyring.Set(service, key, value) != nil {
			return errStore
		}
		if i == 0 {
			defer func() {
				if keyring.Delete(service, key) != nil {
					result = errCleanup
					return
				}
				if _, err := keyring.Get(service, key); !errors.Is(err, keyring.ErrNotFound) {
					result = errCleanup
				}
			}()
		}
		got, err := keyring.Get(service, key)
		if err != nil || got != value {
			return errStore
		}
	}
	return nil
}
