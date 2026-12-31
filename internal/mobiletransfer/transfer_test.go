package mobiletransfer

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	testDB            = "tasks.db"
	assetName         = "asset.zip"
	assetURL          = "https://github.com/test/repo/releases/download/v1/asset.zip"
	testCatalogOrigin = `{"Source":"test/repo","PackageID":"test"}`
	firstNetwork      = 101
	vpnNetwork        = 102
	firstEpoch        = 1
	oneTicket         = 1
	testSize          = 4096
	testPrefix        = 1024
	oldExecution      = "old-execution"
	newExecution      = "new-execution"
	queueBlocker      = "blocker-%d.zip"
	oneGeneration     = 1
)

func TestAssignedPath(t *testing.T) {
	wifi := Link{Handle: firstNetwork, WiFi: true, Usable: true}
	vpn := Link{Handle: vpnNetwork, VPN: true, Usable: true, WiFi: true}
	dual := vpn
	dual.Cellular = true
	cell := dual
	cell.WiFi = false
	unknown := cell
	unknown.Cellular = false
	blocked := wifi
	blocked.Usable = false
	for _, tc := range []struct {
		d, a              Link
		wifiOnly, allowed bool
	}{
		{wifi, wifi, true, true}, {vpn, wifi, true, false}, {vpn, wifi, false, false},
		{vpn, vpn, true, true}, {dual, dual, true, false}, {cell, cell, true, false},
		{unknown, unknown, true, false}, {vpn, vpn, true, true}, {cell, cell, false, true},
		{wifi, vpn, false, false}, {Link{}, wifi, true, false}, {wifi, Link{}, false, false},
		{wifi, blocked, false, false}, {blocked, wifi, true, false},
	} {
		e := Event{Default: tc.d, Assigned: tc.a, Ticket: Ticket{WiFi: tc.wifiOnly}}
		if e.allowed() != tc.allowed {
			t.Fatal(tc)
		}
	}
}

func TestDetailCannotResumeRevokedCatalogDigest(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	db, err := store.Open(filepath.Join(dir, testDB))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine, err := downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	selection := downloader.Selection{Name: assetName, Resource: downloader.Resource{URL: assetURL, Size: testSize},
		CatalogOrigin: testCatalogOrigin, ExpectedSHA256: catalog.Digest([]byte(assetName))}
	task, err := engine.EnqueueForGrant(ctx, selection, dir, downloader.Publication{})
	if err != nil {
		t.Fatal(err)
	}
	engine.Shutdown()
	engine, err = downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Shutdown()
	if engine.Tasks()[unset].State != downloader.StatePaused {
		t.Fatal(engine.Tasks())
	}
	var sent []Event
	c, err := Open(ctx, db, engine, dir, Startup{}, nil, func(e Event) error {
		sent = append(sent, e)
		return nil
	}, func(f func()) { f() }, func(downloader.Task, Ticket, Action) {})
	if err != nil {
		t.Fatal(err)
	}
	selection.ExpectedSHA256 = emptyID
	if err = c.Start(ctx, selection, true); !errors.Is(err, downloader.ErrAssetChanged) || len(sent) != unset {
		t.Fatal(err, sent)
	}
	selection.Resource.SHA256 = task.ExpectedSHA256
	if err = c.Start(ctx, selection, true); err != nil || len(sent) != oneTicket {
		t.Fatal(err, sent)
	}
}

func TestRestartRebindsAfterNetworkLoss(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	db, err := store.Open(filepath.Join(dir, testDB))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine, err := downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	selection := downloader.Selection{Name: assetName, Resource: downloader.Resource{URL: assetURL, Size: testSize}}
	task, err := engine.EnqueueForGrant(ctx, selection, dir, downloader.Publication{})
	if err != nil {
		t.Fatal(err)
	}
	task.State, task.Error, task.Committed = downloader.StateFailed, network.ErrNoRange.Error(), testPrefix
	if err := db.SaveTask(ctx, task.ID, task); err != nil {
		t.Fatal(err)
	}
	engine, err = downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Stop at the resolving callback before the worker can contact GitHub.
	posted, ack := make(chan func()), make(chan struct{})
	post := func(f func()) { posted <- f; <-ack }
	var sent []Event
	var state Action
	var current downloader.Task
	c, err := Open(ctx, db, engine, dir, Startup{}, nil, func(e Event) error {
		sent = append(sent, e)
		return nil
	}, post, func(t downloader.Task, _ Ticket, a Action) { current, state = t, a })
	if err != nil {
		t.Fatal(err)
	}
	c.Configure(func(context.Context, *store.Store, int64, int64) (*network.Service, error) {
		return network.New(nil, true), nil
	}, nil)
	if err := c.Resume(ctx, task, true, true); err != nil {
		t.Fatal(err)
	}
	ticket := sent[unset].Ticket
	ticket.Execution = newExecution
	wifi := Link{Handle: firstNetwork, WiFi: true, Usable: true}
	grant := Event{Ticket: ticket, Action: Grant, Epoch: firstEpoch, Default: wifi, Assigned: wifi}
	handle := func(event Event) {
		t.Helper()
		if err := c.Handle(event); err != nil {
			t.Fatal(err)
		}
	}
	finishWorker := func() {
		ack <- struct{}{}
		(<-posted)()
		ack <- struct{}{}
	}
	// Read the durable state at two crash boundaries, without running the
	// recovered controller alongside the original writer.
	checkRecovery := func(generation int, restart bool) {
		t.Helper()
		reloaded, err := downloader.New(ctx, db, nil)
		if err != nil {
			t.Fatal(err)
		}
		recovered, err := Open(ctx, db, reloaded, dir, Startup{Pending: []int{ticket.Job}, WiFiOnly: true}, nil,
			func(e Event) error { t.Fatal(e); return nil }, nil, func(downloader.Task, Ticket, Action) {})
		if err != nil {
			t.Fatal(err)
		}
		got := recovered.saved.Jobs[task.ID]
		if got.Job != ticket.Job || got.Generation != ticket.Generation || got.fileGeneration() != generation || got.Restart != restart {
			t.Fatal(got, generation, restart)
		}
	}
	checkRecovery(task.Generation, true)
	// A queued restart must survive a loss of permission before it can
	// discard the old prefix. Reserve both slots without starting IO.
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	var blockers []func() error
	for i := range maxActive {
		blocker, err := engine.Enqueue(ctx, task.Resource, filepath.Join(dir, fmt.Sprintf(queueBlocker, i)))
		if err != nil {
			t.Fatal(err)
		}
		blockers = append(blockers, engine.PrepareQueued(wait, blocker.ID, nil))
	}
	handle(grant)
	(<-posted)()
	if current.State != downloader.StateQueued {
		t.Fatal(current)
	}
	grant.Epoch++
	handle(Event{Ticket: ticket, Action: Grant, Epoch: grant.Epoch})
	finishWorker()
	if state != NetworkWait || current.Committed != testPrefix || current.Generation != task.Generation {
		t.Fatal(state, current)
	}
	cancel()
	for _, release := range blockers {
		if err := release(); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	grant.Epoch++
	handle(grant)
	(<-posted)()
	next := current.Generation
	if current.Committed != unset || next != task.Generation+oneGeneration {
		t.Fatal(current)
	}
	checkRecovery(next, false)
	grant.Epoch++
	handle(Event{Ticket: ticket, Action: Grant, Epoch: grant.Epoch})
	finishWorker()
	if next <= task.Generation || state != NetworkWait || current.State != downloader.StatePaused || len(sent) != oneTicket {
		t.Fatal(next, state, current, sent)
	}
	var saved ledger
	if err := db.Get(ctx, stateKey, &saved); err != nil || !retain(saved.Jobs[task.ID], current, unset) {
		t.Fatal(err, saved)
	}
	// Android still uses the original ticket for network and notification events.
	grant.Epoch++
	handle(grant)
	if c.workers[task.ID] == nil {
		t.Fatal(state, sent)
	}
	(<-posted)()
	if state != Progress || current.Generation != next {
		t.Fatal(state, current)
	}
	handle(Event{Ticket: ticket, Action: Pause})
	finishWorker()
	if state != Finish || current.State != downloader.StatePaused || len(c.saved.Jobs) != unset {
		t.Fatal(state, current, sent)
	}
}

func TestRetryRequiresUnconsumedJob(t *testing.T) {
	task := downloader.Task{ID: assetName, Generation: firstEpoch, State: downloader.StateFailed, GrantJob: initialJob}
	retry := Ticket{ID: task.ID, Job: initialJob + oneTicket, Issued: firstEpoch, Generation: task.Generation, Retry: true}
	if !retain(retry, task, unset) || retain(retry, task, retry.Issued) {
		t.Fatal(retry, task)
	}
	task.GrantJob = retry.Job
	if retain(retry, task, unset) {
		t.Fatal(retry, task)
	}
	task.State = downloader.StatePaused
	task.GrantJob = initialJob
	task.Generation++
	if retry.advance(task) || retain(retry, task, unset) {
		t.Fatal(retry, task)
	}
}

func TestSystemLeaseRecoveryAndStaleActions(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, testDB))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var events []Event
	rejectedSchedule := false
	open := func(s Startup) *Controller {
		engine, err := downloader.New(ctx, db, nil)
		if err != nil {
			t.Fatal(err)
		}
		c, err := Open(ctx, db, engine, dir, s, nil, func(e Event) error {
			events = append(events, e)
			if rejectedSchedule && e.Action == Schedule {
				return context.Canceled
			}
			return nil
		}, nil, func(downloader.Task, Ticket, Action) {})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := open(Startup{})
	sample := downloader.Selection{Name: assetName, Resource: downloader.Resource{URL: assetURL, Size: testSize}}
	start := func() Ticket {
		if err := c.Start(ctx, sample, true); err != nil {
			t.Fatal(err)
		}
		return events[len(events)-oneTicket].Ticket
	}
	first := start()
	if c.task(first.ID).ResumeOnStartup || start() != first || len(events) != oneTicket || len(c.engine.StartupTasks()) != unset {
		t.Fatal(events)
	}
	s := Startup{Pending: []int{first.Job}, WiFiOnly: true}
	c = open(s)
	if c.saved.Jobs[first.ID] != first || len(c.workers) != unset {
		t.Fatal(c.saved)
	}
	handle := func(e Event) {
		if err := c.Handle(e); err != nil {
			t.Fatal(err)
		}
	}
	// A new dispatch may have the same job and file generation. Neither
	// the old pause intent nor an open confirmation can affect it.
	old, current := first, first
	old.Execution, current.Execution = oldExecution, newExecution
	handle(Event{Ticket: old, Action: Grant, Epoch: firstEpoch})
	c = open(s)
	handle(Event{Ticket: current, Action: Grant, Epoch: firstEpoch})
	handle(Event{Ticket: first, Action: Pause})
	handle(Event{Ticket: old, Action: Pause})
	if err := c.Cancel(ctx, c.task(first.ID), old); err != nil || c.saved.Jobs[first.ID] != current || len(events) != oneTicket {
		t.Fatal(err, events, c.saved)
	}
	handle(Event{Ticket: current, Action: Stopped})
	handle(Event{Ticket: first, Action: Grant, Epoch: firstEpoch})
	if len(events) != oneTicket || len(c.workers) != unset || len(c.saved.Jobs) != unset {
		t.Fatal(events)
	}
	second := start()
	handle(Event{Ticket: first, Action: Pause})
	if err := c.Cancel(ctx, c.task(first.ID), first); err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyWiFi(false); err != nil || c.saved.Jobs[first.ID].WiFi {
		t.Fatal(err, c.saved)
	}
	if err := c.ApplyWiFi(true); err != nil || !c.saved.Jobs[first.ID].WiFi {
		t.Fatal(err, c.saved)
	}
	// Reopen with an older ticket and a newer committed preference.
	c = open(Startup{Pending: []int{second.Job}})
	if ticket, ok := c.saved.Jobs[second.ID]; !ok || ticket.WiFi {
		t.Fatal(c.saved)
	}
	c = open(Startup{Pending: []int{second.Job}, WiFiOnly: true})
	if ticket := c.saved.Jobs[second.ID]; ticket != second {
		t.Fatal(c.saved)
	}
	stale := second
	stale.Generation++
	handle(Event{Ticket: stale, Action: Stopped})
	handle(Event{Ticket: second, Action: Grant, Epoch: firstEpoch})
	if len(c.workers) != unset || c.saved.Jobs[first.ID] != second || second.Job == first.Job {
		t.Fatal(c.saved)
	}
	c = open(Startup{Pending: []int{second.Job}, StoppedAt: second.Issued})
	if len(c.saved.Jobs) != unset || events[len(events)-oneTicket].Action != Finish {
		t.Fatal(events)
	}
	rejectedSchedule = true
	if err := c.Start(ctx, sample, true); !errors.Is(err, context.Canceled) || len(c.saved.Jobs) != unset {
		t.Fatal(err, c.saved)
	}
	rejectedSchedule = false
	third := start()
	handle(Event{Ticket: third, Action: Pause})
	c = open(Startup{Pending: []int{third.Job}})
	if len(c.saved.Jobs) != unset || len(c.engine.Tasks()) != oneTicket {
		t.Fatal(c.saved)
	}
}

const (
	shareList     = "download\n" + assetURL + " " + assetURL
	shareOwner    = "test"
	shareRepo     = "repo"
	badSharedURLs = "https://github.com/test/repo/releases/download/v1/%2e%2e/asset.zip " +
		"https://github.com/test/repo/releases/download/v1/a%2fb " +
		"https://github.com/test/repo/releases/download/v1/b%00in " +
		"https://github.com.example.org/test/repo/releases/download/v1/asset.zip " +
		assetURL + "?query " + assetURL + "#fragment"
)

func TestSharedAssetsRequiresPublicDirectLinks(t *testing.T) {
	if got := SharedQueries(badSharedURLs); len(got) != unset {
		t.Fatal(got)
	}
	got := SharedQueries(shareList)
	if len(got) != oneTicket {
		t.Fatal(got)
	}
	s, ok := DirectAsset(got[unset])
	if !ok {
		t.Fatal(got)
	}
	if s.Name != assetName || s.Resource.URL != assetURL || s.Resource.Size != unknownSize || s.Resource.Owner != shareOwner || s.Resource.Repo != shareRepo || s.Resource.Tag != emptyID || s.Resource.SHA256 != emptyID {
		t.Fatal(s)
	}
}

func TestSharedTagsKeepCaseAndRejectSignedLinks(t *testing.T) {
	const (
		repoLink   = "https://github.com/test/repo"
		tagPath    = "/releases/tag/"
		upper      = "V1"
		lower      = "v1"
		mixed      = "Release notes\n" + repoLink + tagPath + upper + " " + repoLink + tagPath + lower + " " + repoLink + tagPath + upper + " " + assetURL + "?signature=a " + repoLink
		candidates = 3
	)
	got := SharedQueries(mixed)
	if len(got) != candidates || got[unset].Tag != upper || got[oneTicket].Tag != lower || got[candidates-oneTicket].Repo != shareRepo {
		t.Fatal(got)
	}
}

func TestRejectedControlsPreserveGrantAndCheckpoint(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	db, err := store.Open(filepath.Join(dir, testDB))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	engine, err := downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	var reject Action = Schedule
	var shown downloader.Task
	var ticket Ticket
	schedules := unset
	c, err := Open(ctx, db, engine, dir, Startup{}, nil, func(e Event) error {
		if e.Action == reject {
			return context.Canceled
		}
		if e.Action == Schedule {
			schedules++
		}
		return nil
	}, nil, func(task downloader.Task, grant Ticket, _ Action) { shown, ticket = task, grant })
	if err != nil {
		t.Fatal(err)
	}
	sample := downloader.Selection{Name: assetName, Resource: downloader.Resource{URL: assetURL, Size: testSize}}
	if err = c.Start(ctx, sample, false); !errors.Is(err, context.Canceled) || shown.ID != emptyID || len(c.saved.Jobs) != unset {
		t.Fatal(err, shown, c.saved)
	}
	for _, task := range engine.Tasks() {
		if task.State != downloader.StateCanceled {
			t.Fatal(task)
		}
	}
	reject = Pause
	if err = c.Start(ctx, sample, false); err != nil {
		t.Fatal(err)
	}
	original := ticket
	assertGrant := func(want Ticket) {
		t.Helper()
		var saved ledger
		if err := db.Get(ctx, stateKey, &saved); err != nil || saved.Jobs[shown.ID] != want || c.saved.Jobs[shown.ID] != want || ticket != want {
			t.Fatal(err, saved, c.saved, ticket, want)
		}
	}
	if err = c.Handle(Event{Ticket: original, Action: Pause}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	assertGrant(original)
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err = c.Cancel(stopped, shown, original); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	assertGrant(original)
	reject = Schedule
	if err = c.Handle(Event{Ticket: original, Action: Pause}); err != nil {
		t.Fatal(err)
	}
	assertGrant(Ticket{})
	paused := shown
	if err = c.Resume(ctx, paused, false, false); !errors.Is(err, context.Canceled) || paused != shown {
		t.Fatal(err, shown)
	}
	assertGrant(Ticket{})
	reject = Pause
	if err = c.Resume(ctx, paused, false, false); err != nil {
		t.Fatal(err)
	}
	resumed := ticket
	if err = c.Resume(ctx, paused, false, false); err != nil || schedules != oneTicket+oneTicket || resumed.Job == original.Job {
		t.Fatal(err, schedules, resumed)
	}
	if err = c.Cancel(ctx, paused, original); err != nil {
		t.Fatal(err)
	}
	assertGrant(resumed)
	if err = c.Cancel(ctx, shown, resumed); err != nil || shown.State != downloader.StateCanceled {
		t.Fatal(err, shown)
	}
	assertGrant(Ticket{})
}
func TestIdlePoolsRequireContinuousMonitoring(t *testing.T) {
	now := time.Now()
	c := &Controller{pools: map[route]*pool{}}
	add := func(key route, when time.Time, monitored bool) *pool {
		p := &pool{service: network.New(nil, true), monitored: monitored, idleSince: when}
		c.pools[key] = p
		return p
	}
	first := route{firstNetwork, firstEpoch}
	second := route{vpnNetwork, firstEpoch}
	latest := route{firstNetwork, firstEpoch + oneGeneration}
	add(first, now.Add(-time.Minute), true)
	add(second, now.Add(-time.Second), true)
	active := add(latest, now, true)
	c.trimPools(now)
	if len(c.pools) != maxIdlePools || c.pools[first] != nil {
		t.Fatal(c.pools)
	}
	active.users = oneTicket
	if err := c.Handle(Event{Action: invalidatePools, Epoch: firstEpoch}); err != nil {
		t.Fatal(err)
	}
	c.trimPools(now.Add(poolTTL))
	if len(c.pools) != oneTicket || c.pools[latest] != active {
		t.Fatal(c.pools)
	}
	active.users = unset
	add(second, now, false)
	c.trimPools(now.Add(poolTTL))
	if len(c.pools) != unset {
		t.Fatal(c.pools)
	}
}
