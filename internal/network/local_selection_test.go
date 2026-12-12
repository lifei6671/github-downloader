package network

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/net/dns/dnsmessage"
)

func TestLocalAnswersRespectOwnerTTLAndTUNBoundary(t *testing.T) {
	now := time.Now()
	q := dnsmessage.Question{Name: dnsmessage.MustNewName(testGithubCom), Class: dnsmessage.ClassINET, Type: dnsmessage.TypeA}
	name := dnsmessage.MustNewName(testAliasExample)
	h := dnsmessage.ResourceHeader{Name: name, Class: q.Class, Type: q.Type, TTL: 300}
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{q}, Answers: []dnsmessage.Resource{
		{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: dnsmessage.TypeCNAME, TTL: 27}, Body: &dnsmessage.CNAMEResource{CNAME: name}},
		{Header: h, Body: &dnsmessage.AResource{A: [4]byte{8, 8, 8, 8}}},
		{Header: h, Body: &dnsmessage.AResource{A: [4]byte{198, 18, 0, 5}}},
		{Header: h, Body: &dnsmessage.AResource{A: [4]byte{10, 0, 0, 5}}},
		{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(testOtherExample), Class: q.Class, Type: q.Type, TTL: 1}, Body: &dnsmessage.AResource{A: [4]byte{1, 1, 1, 1}}},
	}}
	got, err := answerCandidates(m, q, now)
	if err != nil || len(got) != 1 || got[0].ip != test8888 || got[0].until.Sub(now) != 27*time.Second {
		t.Fatal(got, err)
	}
	got = mergeCandidates(got, localCandidate{testFfff8888, systemOther, now.Add(time.Hour)})
	got = mergeCandidates(got, localCandidate{test2606470047001111, systemOther, now.Add(time.Hour)})
	got = mergeCandidates(got, localCandidate{testFfff1981944, systemOther, now.Add(time.Hour)})
	if len(got) != 2 || got[0].until.Sub(now) != 27*time.Second {
		t.Fatal(got)
	}
	m.Answers[0].Header.TTL = 0
	if _, err := answerCandidates(m, q, now); err == nil {
		t.Fatal(msgAcceptedExpiredAlias)
	}
	m.Answers[0].Header.TTL = 30
	m.Answers[0].Body = &dnsmessage.CNAMEResource{CNAME: q.Name}
	if _, err := answerCandidates(m, q, now); err == nil {
		t.Fatal(msgCycle)
	}
	m.Truncated = true
	if _, err := answerCandidates(m, q, now); err == nil {
		t.Fatal(msgTruncatedResponse)
	}
}

func TestLocalChoiceRequiresTwoWinsAndRespectsExpiry(t *testing.T) {
	now := time.Now()
	old := LocalChoice{IP: test8888, Until: now.Add(time.Minute), Samples: []time.Duration{time.Second, 100 * time.Millisecond, 90 * time.Millisecond}}
	r := trial{LocalResult: LocalResult{State: codeLocalVerified, Choice: LocalChoice{IP: test1111, Samples: []time.Duration{80 * time.Millisecond}, Until: now.Add(time.Minute)}}}
	pick, win := pickChoice(old, r, emptyString, now)
	if pick.IP != old.IP || win != r.Choice.IP {
		t.Fatal(pick, win)
	}
	if p, _ := pickChoice(old, r, win, now); p.IP != r.Choice.IP {
		t.Fatal(p)
	}
	r.Choice.Samples[0] = 81 * time.Millisecond
	if p, _ := pickChoice(old, r, win, now); p.IP != old.IP {
		t.Fatal(p)
	}
	r.failed = true
	if p, _ := pickChoice(old, r, emptyString, now); p.IP != r.Choice.IP {
		t.Fatal(p)
	}
	if p, _ := pickChoice(old, r, emptyString, old.Until); p.IP != emptyString {
		t.Fatal(msgExpired, p)
	}
}

func TestLocalSelectionPublishesOnlyVerifiedPublicRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	h, err := NewHosts(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	host := apiHost
	h.snapshot = HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{host: {test8888, test1111}}}
	s := New(h, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test1981807)}, nil
	}
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		t.Error(msgMustReuseAPIObservation)
		return nil, errors.New(testUnexpectedDial)
	}
	s.record(Observation{Host: host, IP: test1111, Status: 200, Duration: 40 * time.Millisecond})
	s.record(Observation{Host: host, IP: test8888, Status: 200, Duration: time.Millisecond, Diagnostic: true})
	count := 0
	err = s.SelectLocal(t.Context(), false, func(r LocalResult) {
		count++
		if !r.TUN {
			t.Error(r)
		}
	})
	if err != nil || count != 5 {
		t.Fatal(err, count)
	}
	if err = h.Override(t.Context(), host, []string{test9999}); err != nil {
		t.Fatal(err)
	}
	if got := s.candidates(host); !slices.Equal(got, []string{test9999, test1111, test8888}) {
		t.Fatal(got)
	}
	var saved map[string]LocalChoice
	if err = db.Get(t.Context(), localKey, &saved); err != nil || len(saved) != 1 || saved[host].IP != test1111 || time.Until(saved[host].Until) > 30*time.Minute {
		t.Fatal(saved, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	err = s.SelectLocal(ctx, false, func(LocalResult) { cancel() })
	if !errors.Is(err, context.Canceled) || s.localIP(host) != test1111 {
		t.Fatal(err, s.LocalChoices())
	}
	s.local.fingerprint = testPreviousNetwork
	if err = s.CheckLocalNetwork(t.Context()); err != nil || s.localIP(host) != emptyString {
		t.Fatal(msgStaleNetwork, err)
	}
	if err = db.Get(t.Context(), localKey, &saved); err != nil || len(saved) != 0 {
		t.Fatal(err, saved)
	}
	if h.Preferred(host) != test9999 {
		t.Fatal(msgManualSelectionRemoved)
	}
}

func TestArchiveOnlyForDiagnostics(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	req, requestErr := http.NewRequest(http.MethodGet, httpsPrefix+ArchiveHost+slash, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	if ValidateURL(req.URL) == nil {
		t.Fatal(msgArchiveOpenedForDownloads)
	}
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodHead || req.URL.Host != ArchiveHost {
			t.Error(req.URL)
		}
		return &http.Response{StatusCode: 302, Body: http.NoBody}, nil
	})
	if c := s.CompareEndpoint(t.Context(), ArchiveHost); c.Status != 302 {
		t.Fatal(c)
	}
}

func TestLocalDoHLimitStopsNextQuery(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	count := 0
	client := &http.Client{Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		count++
		if r.URL.String() != aliURL || r.Method != http.MethodPost || r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 429, Header: http.Header{headerRetryAfter: {test120}}, Body: http.NoBody}, nil
	})}
	if _, err := s.lookupAli(t.Context(), client, githubHost, dnsmessage.TypeA); err == nil {
		t.Fatal(msg429Ignored)
	}
	if _, err := s.lookupAli(t.Context(), client, githubHost, dnsmessage.TypeAAAA); !errors.Is(err, ErrBudget) || count != 1 {
		t.Fatal(count, err)
	}
}
