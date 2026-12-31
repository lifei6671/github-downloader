package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	relayResumeOriginal       = "https://github.com/jqlang/jq/releases/download/jq-1.8.2/jq-1.8.2.tar.gz"
	relayResumeExpected       = "71b8d6e8f5fe81f6c6d0d110e3892251f6ce76ed095abd315e26e6e1193af3af"
	relayResumeLength   int64 = 1959950
)

// Public-network capability verification is opt-in and uses independent state.
func TestLiveReviewedRelayResume(t *testing.T) {
	if os.Getenv(envRelayLIVE) != oneText {
		t.Skip(msgSetGHDRelayLIVE1ForPublicRelayCapabilityVerificat)
	}
	for _, source := range RelaySources() {
		t.Run(source.ID, func(t *testing.T) { liveRelayResume(t, source) })
	}
}

func liveRelayResume(t *testing.T, source RelaySource) {
	ctx, cancel := context.WithTimeout(context.Background(), testSeconds90*time.Second)
	defer cancel()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	hosts, err := NewHosts(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	candidates := map[string][]string{}
	if raw := os.Getenv(envRelayCandidates); raw != emptyString {
		if err := json.Unmarshal([]byte(raw), &candidates); err != nil {
			t.Fatal(err)
		}
	}
	if ips := candidates[source.Host]; len(ips) > emptyCount {
		if err := hosts.Override(ctx, source.Host, ips); err != nil {
			t.Fatal(err)
		}
	}
	if raw := os.Getenv(envRelayIPS); raw != emptyString && source.ID == RelayID {
		var ips []string
		if err := json.Unmarshal([]byte(raw), &ips); err != nil {
			t.Fatal(err)
		}
		if err := hosts.Override(ctx, source.Host, ips); err != nil {
			t.Fatal(err)
		}
	}
	s := New(hosts, false)
	defer s.Close()
	s.SetFallbackEnabled(true)
	// Isolate each capability sample; it must not silently use a different endpoint.
	for _, other := range RelaySources() {
		if other.ID != source.ID {
			s.relays[other.ID].status.CoolingUntil = time.Now().Add(time.Hour)
		}
	}
	if err := s.ProbeRelay(ctx, BuiltinRelayID); err != nil {
		t.Fatal(err)
	}

	// Failure injection stays inside this test client, never in user configuration.
	s.SetAssetOrder(officialFirstOrder())
	s.client.Transport = diagnosticTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New(testTestOfficialConnectionFailure)
	})
	hash := sha256.New()
	req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, relayResumeOriginal, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, sourceID, err := s.DoAsset(req, AssetPolicy{SHA256: relayResumeExpected})
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || sourceID != source.ID {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		t.Fatalf(msgInitialResponse, res.StatusCode, sourceID)
	}
	etag := res.Header.Get(headerETag)
	offset, err := io.CopyN(hash, res.Body, sampleSize16384)
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf(msgPausedAtBytesVia, offset, sourceID)
	for attempt := firstIndex; offset < relayResumeLength && attempt < wantCount3; attempt++ {
		req, requestErr = http.NewRequestWithContext(ctx, http.MethodGet, relayResumeOriginal, nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		req.Header.Set(headerRange, fmt.Sprintf(rangeFormat, offset))
		if etag != emptyString {
			req.Header.Set(headerIfRange, etag)
		}
		res, sourceID, err = s.DoAsset(req, AssetPolicy{SHA256: relayResumeExpected, ValidatorSource: source.ID})
		if err != nil {
			t.Fatal(err)
		}
		var start, end, total int64
		_, rangeErr := fmt.Sscanf(res.Header.Get(headerContentRange), contentRangeFormat, &start, &end, &total)
		if res.StatusCode != http.StatusPartialContent || rangeErr != nil || start != offset || end != relayResumeLength-unitStep || total != relayResumeLength {
			if err := res.Body.Close(); err != nil {
				t.Error(err)
			}
			t.Fatalf(msgResume, res.StatusCode, res.Header.Get(headerContentRange))
		}
		n, copyErr := io.Copy(hash, io.LimitReader(res.Body, relayResumeLength-offset+indexStep))
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		offset += n
		t.Logf(msgResumeOffsetSourceError, attempt+unitStep, offset, sourceID, copyErr)
		if offset > relayResumeLength {
			t.Fatal(msgOversizedResponse)
		}
	}
	if offset != relayResumeLength || hex.EncodeToString(hash.Sum(nil)) != relayResumeExpected {
		t.Fatalf(msgRelayIntegrityFailedAtBytes, offset)
	}
	missing, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, fixtureLiveRelayResume, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, _, err = s.DoAsset(missing, AssetPolicy{SHA256: relayResumeExpected})
	var status *StatusError
	if res != nil {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf(msgMissingAssetReturned, res.StatusCode)
		}
	} else if !errors.As(err, &status) || status.Status != http.StatusNotFound {
		t.Fatalf(msgMissingAsset, err)
	}
	t.Logf(msgSha256MissingAssetHTTP404, relayResumeExpected)
}
