package ui

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	projectQuotaTestDB     = "quota.db"
	projectQuotaTestBudget = "network_request_budget"
	projectQuotaTestSearch = "search"
)

func TestProjectQuotaAlert(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	db, err := store.Open(filepath.Join(t.TempDir(), projectQuotaTestDB))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	reset := now.Add(time.Minute).Truncate(time.Second)
	state := map[string]map[int64]network.Quota{projectQuotaTestSearch: {unsetID: {Reset: reset}}}
	if err = db.Put(t.Context(), projectQuotaTestBudget, state); err != nil {
		t.Fatal(err)
	}
	hosts, err := network.NewHosts(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	s := network.New(hosts, true)
	defer s.Close()
	if err = s.RestoreBudget(t.Context()); err != nil {
		t.Fatal(err)
	}
	v.app = &app.App{Network: s}
	v.clock.Set(now.Add(time.Second))
	tt.Frame()
	if !tt.HasText(reset.Format(clockSecondsLayout)) {
		t.Fatal(tt.Texts())
	}
	v.window.CloseToast(projectQuotaEvent)
	tt.Advance(time.Second)
	v.clock.Set(now.Add(time.Minute))
	tt.Frame()
	if tt.HasText(reset.Format(clockSecondsLayout)) || v.projectQuotaMessage(false, nil) != emptyString {
		t.Fatal(tt.Texts())
	}
	// An inline success at the end of a quota window suppresses a second toast.
	v.projectQuotas = projectQuotaState{}
	if msg := v.projectQuotaMessage(true, nil); !strings.Contains(msg, reset.Format(clockSecondsLayout)) {
		t.Fatal(msg)
	}
	v.clock.Set(now.Add(testMinutes2 * time.Minute))
	tt.Frame()
	if tt.HasText(reset.Format(clockSecondsLayout)) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectQuotaKinds(t *testing.T) {
	_, v := shellFixture(t)
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		for _, err := range []error{nil, &network.StatusError{Status: http.StatusForbidden}, errors.Join(network.ErrBudget, network.ErrBackgroundBudget)} {
			if msg := v.projectQuotaMessage(true, err); msg != emptyString {
				t.Fatal(msg)
			}
		}
		if got := v.projectQuotaMessage(true, network.ErrBudget); got != v.tr(keySearchQuotaExhausted)() {
			t.Fatal(got)
		}
		if got := v.projectQuotaMessage(false, &network.StatusError{Status: http.StatusTooManyRequests}); got != v.tr(keyQuotaExhausted)() {
			t.Fatal(got)
		}
		until := time.Now().Add(testHours24 * time.Hour)
		stamp := until.Format(dateLayout) + singleSpace + until.Format(clockSecondsLayout)
		q := projectQuotaState{core: until, cooldown: until.Add(-time.Minute)}
		if got := v.quotaText(q, false, nil); got != fmt.Sprintf(v.tr(keyQuotaRetry)(), stamp) {
			t.Fatal(got)
		}
		q.cooldown = until
		if got := v.quotaText(q, true, nil); got != fmt.Sprintf(v.tr(keyAPICooldownRetry)(), stamp) {
			t.Fatal(got)
		}
	}
}
