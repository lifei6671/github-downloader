package network

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	dailyMiB    = 1 << 20
	dailyQuota  = 1024 * dailyMiB
	dailyUsed   = 900 * dailyMiB
	dailyAsset  = 800 * dailyMiB
	dailyPart   = 200 * dailyMiB
	dailySpare  = dailyQuota - dailyAsset + dailyPart
	dailyWindow = 24 * time.Hour
)

func TestRelayDailyWindowRollover(t *testing.T) {
	for _, mode := range []billingMode{billByTransfer, billAtStart, billConservatively} {
		synctest.Test(t, func(t *testing.T) {
			var b requestBudget
			b.usage.limits = map[string]dailyLimit{RelayID: {Bytes: dailyQuota, Mode: mode, Zone: time.UTC}}
			src := RelaySources()[firstIndex]
			reserve := func(size int64) (*usageBody, error) {
				return b.reserveUsage(t.Context(), src, size, time.Now())
			}
			first, err := reserve(dailyAsset)
			if err != nil {
				t.Fatal(err)
			}
			first.sent.Store(true)
			first.row.Used, first.row.Held = dailyPart, dailyAsset-dailyPart
			if _, err = reserve(dailySpare); !errors.Is(err, errNoAvailableRelay) {
				t.Fatal(err)
			}
			time.Sleep(dailyWindow)
			free := int64(dailySpare)
			if mode == billAtStart {
				free = dailyQuota
			}
			if _, err = reserve(free + singleItem); !errors.Is(err, errNoAvailableRelay) {
				t.Fatal(mode, err)
			}
			second, err := reserve(free)
			if err != nil {
				t.Fatal(mode, err)
			}
			if err = errors.Join(first.Close(), second.Close()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRelayUsageRestartAndRegroup(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	src, alias := RelaySources()[firstIndex], RelaySources()[secondIndex]
	open := func() *requestBudget {
		b := &requestBudget{groups: make(map[string]*relayGroup)}
		b.usage.limits = map[string]dailyLimit{RelayID: {Bytes: dailyQuota, Zone: time.UTC}}
		if err := b.usage.restore(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		b.bindGroup(src)
		b.bindGroup(alias)
		return b
	}
	b := open()
	// Crash with an outstanding charge, then change identity and split the group.
	if _, err = b.reserveUsage(t.Context(), src, dailyUsed, time.Now()); err != nil {
		t.Fatal(err)
	}
	b = open()
	alias.ID, alias.Group = extensionTestID, extensionOtherGroup
	b.bindGroup(alias)
	for _, target := range []RelaySource{src, alias} {
		if _, err = b.reserveUsage(t.Context(), target, dailyPart, time.Now()); !errors.Is(err, errNoAvailableRelay) {
			t.Fatal(target, err)
		}
	}
	if _, err = b.reserveUsage(t.Context(), alias, dailyQuota-dailyUsed, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = b.reserveUsage(t.Context(), src, singleItem, time.Now()); !errors.Is(err, errNoAvailableRelay) {
		t.Fatal(err)
	}
}

func TestRelayDailyDebitAtTransport(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	s.SetRelayChoices(DefaultRelays()[:singleItem])
	size := int64(len(testLay))
	s.budget.usage.limits = map[string]dailyLimit{RelayID: {Bytes: size, Zone: time.UTC}}
	var calls int
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		res := budgetResponse(req, http.StatusPartialContent)
		res.Body = io.NopCloser(strings.NewReader(testLay))
		res.ContentLength = size
		return res, nil
	})
	for _, tooLarge := range []int64{emptyCount, size + singleItem} {
		if _, id := openTestRelay(t, s, AssetPolicy{SHA256: testSHA, Size: tooLarge}); id != sourceOfficial {
			t.Fatal(id)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(headerRange, probeRange)
	policy := AssetPolicy{SHA256: testSHA, Size: dailyAsset, Offset: dailyAsset - size}
	res, id, err := s.DoAsset(req, policy)
	if err != nil || id != RelayID {
		t.Fatal(id, err)
	}
	data, err := io.ReadAll(res.Body)
	if err = errors.Join(err, res.Body.Close()); err != nil || string(data) != testLay {
		t.Fatal(err, data)
	}
	FinishAsset(res, RelayInterrupted)
	if _, id = openTestRelay(t, s, policy); id != sourceOfficial || calls != singleItem {
		t.Fatal(id, calls)
	}
	if row := s.budget.usage.rows[firstIndex]; row.Used != size || row.Held != emptyCount || row.Requests != singleItem {
		t.Fatal(row)
	}
}
