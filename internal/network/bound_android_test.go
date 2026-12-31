package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/net/dns/dnsmessage"
)

const (
	handleEnv     = "GHD_ANDROID_NETWORK"
	localEnv      = "GHD_ANDROID_LOCAL_IP"
	handleBits    = 64
	probeEpoch    = 1
	sampleIP      = "local=%s"
	officialCheck = "official"
	mappingCheck  = "mapping"
	dohCheck      = "doh"
	relayCheck    = "relay"
)

// Opt in only on a test device with a known Network handle and interface.
// This uses the existing reviewed relay probe, never any user's task or URL.
func TestAndroidBoundRoutes(t *testing.T) {
	if os.Getenv(handleEnv) == emptyString || os.Getenv(localEnv) == emptyString {
		t.Skip(handleEnv)
	}
	handle, err := strconv.ParseInt(os.Getenv(handleEnv), decimalBase, handleBits)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := NewBound(t.Context(), db, handle, probeEpoch)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dial := s.dialSocket
	s.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err == nil {
			ip := conn.LocalAddr().(*net.TCPAddr).IP.String()
			t.Logf(sampleIP, ip)
			if ip != os.Getenv(localEnv) {
				t.Error(ip)
			}
		}
		return conn, err
	}
	t.Run(officialCheck, func(t *testing.T) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, probeURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(headerRange, probeRange)
		res, _, err := s.DoAsset(req, AssetPolicy{SHA256: relayResumeExpected, OfficialOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, probeReadLimit))
		sum := sha256.Sum256(data)
		if err != nil || res.StatusCode != http.StatusPartialContent || res.Header.Get(headerContentRange) != probeContentRange || hex.EncodeToString(sum[:]) != probeSHA256 {
			t.Fatal(res.StatusCode, err)
		}
	})
	t.Run(mappingCheck, func(t *testing.T) {
		if err := s.Hosts.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run(dohCheck, func(t *testing.T) {
		p := providers[DoHAli]
		d := &dohResolver{p, s.dohClient(p)}
		defer d.client.CloseIdleConnections()
		if result, err := s.lookupDoH(t.Context(), d, githubHost, dnsmessage.TypeA); err != nil || len(result) == emptyCount {
			t.Fatal(err)
		}
	})
	t.Run(relayCheck, func(t *testing.T) {
		s.SetFallbackEnabled(true)
		if err := s.ProbeRelay(t.Context(), BuiltinRelayID); err != nil {
			t.Fatal(err)
		}
	})
}
