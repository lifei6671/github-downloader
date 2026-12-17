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
	"net/http"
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

var errStore = errors.New(errMsgStorageCheck)
var errCleanup = errors.New(errMsgCleanup)

func main() {
	live := flag.Bool(flagLive, false, helpLive)
	storage := flag.Bool(flagStorage, false, helpStorage)
	flag.Parse()
	if *live == *storage {
		flag.Usage()
		os.Exit(usageExitCode)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var err error
	if *live {
		result := make(chan error, signalBuffer)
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
		fmt.Fprintln(os.Stderr, failPrefix, err)
		os.Exit(failureExitCode)
	}
}

func run(ctx context.Context, live bool) error {
	if err := checkStorage(); err != nil {
		return err
	}
	fmt.Println(passStorage)
	if !live {
		return nil
	}
	data, err := os.ReadFile(oauthFile)
	var cfg auth.Config
	if err != nil || json.Unmarshal(data, &cfg) != nil || !cfg.Valid() {
		return auth.ErrConfig
	}
	s := network.New(nil, true)
	defer s.Close()
	p := s.NewAccountTransport()
	var pair auth.Pair
	var previous string
	for round := firstRound; round <= authorizationRounds; round++ {
		fmt.Printf(waitingFormat, round)
		err = cfg.Authorize(ctx, languageChinese, mygo.Shell.OpenExternal, func(ctx context.Context, form url.Values) error {
			redirect := form.Get(paramRedirectURI)
			if redirect == previous {
				return errors.New(errMsgPortReused)
			}
			previous = redirect
			next, err := cfg.Exchange(ctx, p, form)
			if err != nil {
				return fmt.Errorf(exchangeErrorFormat, err)
			}
			if pair.AccountID != unsetID && next.AccountID != pair.AccountID {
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
		fmt.Printf(passExchangeFormat, round, time.Until(pair.ExpiresAt).Round(time.Minute), time.Until(pair.RefreshExpiresAt).Round(time.Hour))
		if round == firstRound {
			if err = stars(ctx, p, pair.Access); err != nil {
				return err
			}
			next, err := cfg.Rotate(ctx, p, pair)
			if err != nil {
				return fmt.Errorf(rotationErrorFormat, err)
			}
			if err = checkPair(next); err != nil {
				return err
			}
			if _, status, err := p.User(ctx, pair.Access); err != nil || status != http.StatusUnauthorized {
				return fmt.Errorf(previousTokenErrorFormat, status)
			}
			pair = next
			fmt.Println(passRotation)
		}
	}
	fmt.Println(revokePrompt)
	if mygo.Shell.OpenExternal(connectionsURL+cfg.ID) != nil {
		return auth.ErrBrowser
	}
	ctx, cancel := context.WithTimeout(ctx, revokeWaitMinutes*time.Minute)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(revokePollSeconds * time.Second):
		}
		_, status, err := p.User(ctx, pair.Access)
		if err != nil {
			return err
		}
		if status == http.StatusOK {
			continue
		}
		if status != http.StatusUnauthorized {
			return fmt.Errorf(revocationErrorFormat, status)
		}
		_, err = cfg.Rotate(ctx, p, pair)
		if !errors.Is(err, auth.ErrRefresh) {
			return errors.New(errMsgRefreshRejection)
		}
		fmt.Println(passRevoke)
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
	if status != http.StatusOK || json.Unmarshal(data, &items) != nil || items == nil || len(items) > starPageSize {
		return fmt.Errorf(starErrorFormat, status)
	}
	public := false
	for _, v := range items {
		if v.Repo.ID > unsetID && v.Repo.Private != nil && !*v.Repo.Private && v.Repo.Visibility == publicVisibility && !v.At.IsZero() {
			public = true
		}
	}
	if !public {
		return errors.New(errMsgNoPublicStar)
	}
	fmt.Println(passStar)
	return nil
}

func checkPair(pair auth.Pair) error {
	data, err := json.Marshal(pair)
	if err != nil {
		return errStore
	}
	key := fmt.Sprintf(credentialKeyFormat, pair.ClientID, pair.AccountID, rand.Text())
	return roundTrip(key, []string{string(data)})
}

func checkStorage() error {
	key := rand.Text()
	if err := roundTrip(key, []string{rand.Text(), strings.Repeat(padding, windowsCredentialLimit)}); err != nil {
		return err
	}
	if runtime.GOOS == systemWindows {
		err := keyring.Set(service, key, strings.Repeat(padding, oversizedCredentialLength))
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
		if i == firstIndex {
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

const (
	authorizationRounds       = 2
	connectionsURL            = "https://github.com/settings/connections/applications/"
	credentialKeyFormat       = "%s:%d:%s"
	errMsgCleanup             = "remove temporary OAuth probe credential from system keyring"
	errMsgNoPublicStar        = "no verified public star in sample"
	errMsgPortReused          = "callback port reused"
	errMsgRefreshRejection    = "revoked refresh token rejection not confirmed"
	errMsgStorageCheck        = "credential storage check failed"
	exchangeErrorFormat       = "exchange: %w"
	failPrefix                = "FAIL:"
	failureExitCode           = 1
	firstRound                = 1
	flagLive                  = "live"
	flagStorage               = "storage"
	helpLive                  = "run two interactive authorizations and verify manual revocation"
	helpStorage               = "check the OS keyring with synthetic records only"
	languageChinese           = "zh-Hans"
	oauthFile                 = ".github-oauth.local.json"
	oversizedCredentialLength = 2561
	padding                   = "x"
	paramRedirectURI          = "redirect_uri"
	passExchangeFormat        = "PASS %d/2 user, PKCE, no business scopes, expiry %s / %s, keyring round trip\n"
	passRevoke                = "PASS revoked access HTTP 401 and refresh rejected"
	passRotation              = "PASS rotated pair, same account, previous access rejected"
	passStar                  = "PASS API 2026-03-10 and authenticated public Star sample"
	passStorage               = "PASS native keyring write, replace, read and delete"
	previousTokenErrorFormat  = "previous access token: expected HTTP 401, got %d"
	publicVisibility          = "public"
	revocationErrorFormat     = "revocation: unexpected HTTP %d"
	revokePollSeconds         = 15
	revokePrompt              = "PASS distinct ports. Revoke only the test grant in the GitHub settings tab within 5 minutes."
	revokeWaitMinutes         = 5
	rotationErrorFormat       = "rotation: %w"
	starErrorFormat           = "star sample: invalid response (HTTP %d)"
	starPageSize              = 100
	systemWindows             = "windows"
	usageExitCode             = 2
	waitingFormat             = "Waiting for browser authorization %d/2\n"
	windowsCredentialLimit    = 2560
)
