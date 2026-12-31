// Package mobiletransfer joins Android execution grants to the existing
// downloader. Calls are serialized by the host, never by an Activity.
package mobiletransfer

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"path/filepath"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type Action string

const (
	Schedule         Action = "schedule"
	Grant            Action = "grant"
	invalidatePools  Action = "network-invalid"
	poolTTL                 = 180 * time.Second
	maxIdlePools            = 2
	Waiting          Action = "waiting"
	NetworkWait      Action = "network_wait"
	Stopped          Action = "stopped"
	Pause            Action = "pause"
	Finish           Action = "finish"
	Progress         Action = "progress"
	Ready            Action = "ready"
	Saving           Action = "saving"
	stateKey                = "android.userTransfers"
	maxActive               = 2
	initialJob              = 1000
	unset                   = 0
	emptyID                 = ""
	recoveryIssue           = "M0.3 recovery pending"
	privateDirectory        = "transfers"
	routeFormat             = "M0.2 route task=%s host=%s status=%d reuse=%t failure=%s"
	recordFormat            = "M0.2 job=%d task=%s state=%s bytes=%d sha256=%s reason=%s"
	requestFormat           = "M0.2 authorized job=%d handle=%d epoch=%d offset=%d"
	rejected                = "system rejected transfer"
)

type Ticket struct {
	Automatic bool
	ID        string
	Job       int
	Execution string `json:",omitempty"` // Per dispatch, never restored from the ledger.
	// Generation is immutable in Android's job extras and notification intents.
	// FileGeneration records a later checkpoint owned by this same job.
	Generation     int
	FileGeneration int `json:",omitempty"`
	Issued         int64
	Retry          bool `json:",omitempty"`
	Restart        bool
	WiFi           bool
	Size           int64
	Name           string
}
type Event struct {
	Ticket
	Action            Action
	Monitored         bool `json:",omitempty"`
	Default, Assigned Link
	Epoch             int64
	Text              string
	Locked            bool
}

// Link is the capability snapshot for the app default or assigned network.
// An absent network must never fall back to the process default.
type Link struct {
	Handle                      int64
	VPN, WiFi, Cellular, Usable bool
}

func (e Event) allowed() bool {
	a, d := e.Assigned, e.Default
	if a.Handle == unset || d.Handle == unset || !a.Usable || !d.Usable {
		return false
	}
	if (d.VPN || a.VPN) && (d.Handle != a.Handle || d.VPN != a.VPN) {
		return false
	}
	return !e.WiFi || a.WiFi && !a.Cellular
}

type Startup struct {
	MaxActive int
	WiFiOnly  bool // The committed preference overrides older ticket snapshots.
	Pending   []int
	StoppedAt int64
}
type ledger struct {
	Last int
	Jobs map[string]Ticket
}
type route struct{ handle, epoch int64 }
type pool struct {
	service   *network.Service
	users     int
	monitored bool
	idleSince time.Time
	expiry    *time.Timer
}
type worker struct {
	ticket  Ticket
	cancel  context.CancelFunc
	key     route
	revoked bool
}
type Controller struct {
	engine         *downloader.Engine
	db             *store.Store
	dir            string
	saved          ledger
	workers        map[string]*worker
	granted        map[string]Event
	pools          map[route]*pool
	invalidThrough int64
	bind           func(context.Context, *store.Store, int64, int64) (*network.Service, error)
	send           func(Event) error
	post           func(func())
	update         func(downloader.Task, Ticket, Action)
}

// Open never activates desktop startup recovery or installs a default client.
func Open(ctx context.Context, db *store.Store, engine *downloader.Engine, dir string, startup Startup, media downloader.MediaCall, send func(Event) error, post func(func()), update func(downloader.Task, Ticket, Action)) (*Controller, error) {
	var err error
	engine.Media = media
	if media != nil {
		if err := engine.RecoverMedia(ctx); err != nil {
			log.Print(recoveryIssue)
		}
	}
	if startup.MaxActive == unset {
		startup.MaxActive = maxActive
	}
	engine.SetMaxActive(startup.MaxActive)
	engine.RouteLog = func(e network.RouteEvent) { log.Printf(routeFormat, e.Task, e.Host, e.Status, e.Reused, e.Failure) }
	c := &Controller{
		engine: engine, db: db, dir: filepath.Join(dir, privateDirectory),
		send: send, post: post, update: update,
		workers: make(map[string]*worker), granted: make(map[string]Event), pools: make(map[route]*pool),
	}
	c.saved = ledger{Last: initialJob, Jobs: make(map[string]Ticket)}
	if err = db.Get(ctx, stateKey, &c.saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	pending := make(map[int]bool)
	for _, job := range startup.Pending {
		pending[job] = true
	}
	for id, t := range c.saved.Jobs {
		task := c.task(id)
		// The checkpoint may have advanced before the worker could report back.
		t.advance(task)
		if pending[t.Job] && retain(t, task, startup.StoppedAt) {
			delete(pending, t.Job)
			t.Execution = emptyID
			t.WiFi = startup.WiFiOnly || t.Automatic
			c.saved.Jobs[id] = t
		} else {
			delete(c.saved.Jobs, id)
		}
	}
	// The process can die after the durable pause but before jobFinished.
	for job := range pending {
		if err := send(Event{Ticket: Ticket{Job: job}, Action: Finish}); err != nil {
			return nil, err
		}
	}
	if err := db.Put(ctx, stateKey, c.saved); err != nil {
		return nil, err
	}
	for _, task := range engine.Tasks() {
		a := Waiting
		if _, ok := c.saved.Jobs[task.ID]; !ok {
			a = Finish
		}
		update(task, c.saved.Jobs[task.ID], a)
	}
	return c, nil
}

func (t Ticket) fileGeneration() int {
	if t.FileGeneration != unset {
		return t.FileGeneration
	}
	return t.Generation
}

func (t *Ticket) advance(task downloader.Task) bool {
	if task.GrantJob != t.Job || task.Generation <= t.fileGeneration() {
		return false
	}
	t.FileGeneration = task.Generation
	t.Restart = false
	return true
}

func retain(t Ticket, task downloader.Task, stoppedAt int64) bool {
	// A newly scheduled retry still sees the previous failure until admission.
	// A failure written by this job, however, is terminal for its grant.
	if task.State == downloader.StateFailed && (!t.Retry || task.GrantJob == t.Job) {
		return false
	}
	return t.Issued > stoppedAt && task.ID == t.ID && task.Generation == t.fileGeneration() &&
		!terminal(task) && task.State != downloader.StateFinalizing
}

func terminal(t downloader.Task) bool {
	return t.State == downloader.StateCompleted || t.State == downloader.StateCanceled || t.State == downloader.StateUnknown
}

func (c *Controller) task(id string) downloader.Task {
	for _, t := range c.engine.Tasks() {
		if t.ID == id {
			return t
		}
	}
	return downloader.Task{}
}

// Configure updates existing network pools as well as future grants.
func (c *Controller) Configure(bind func(context.Context, *store.Store, int64, int64) (*network.Service, error), apply func(*network.Service)) {
	c.bind = bind
	for _, p := range c.pools {
		apply(p.service)
	}
}

// ApplyWiFi re-evaluates every grant after the single preference commit.
// Open restores the same policy, even if the process exits before another job update.
func (c *Controller) ApplyWiFi(wifi bool) error {
	var problem error
	for id, t := range c.saved.Jobs {
		t.WiFi = wifi || t.Automatic
		c.saved.Jobs[id] = t
		e, ok := c.granted[id]
		if !ok {
			continue
		}
		e.Ticket = t
		c.granted[id] = e
		if w := c.workers[id]; w != nil {
			if !e.allowed() {
				c.revokeNetwork(id, w)
			}
		} else if err := c.admit(e); err != nil {
			problem = errors.Join(problem, err)
		}
	}
	return problem
}

// Start runs only for an explicit, visible confirmation. The ticket is durable
// before JobScheduler can dispatch, even when the Go queue is already full.
func (c *Controller) Start(ctx context.Context, selection downloader.Selection, wifi bool) error {
	return c.start(ctx, selection, wifi, false)
}

func (c *Controller) Resume(ctx context.Context, shown downloader.Task, wifi, restart bool) error {
	t := c.task(shown.ID)
	if t.ID == emptyID || t.Generation != shown.Generation || t.State != shown.State || terminal(t) || t.Error != shown.Error {
		return nil
	}
	return c.start(ctx, Selection(t), wifi, restart)
}

func Selection(t downloader.Task) downloader.Selection {
	name := t.Media.OriginalName
	if name == emptyID {
		name = filepath.Base(t.Path)
	}
	return downloader.Selection{Name: name, Resource: t.Resource, ExpectedSHA256: t.ExpectedSHA256, CatalogOrigin: t.CatalogOrigin}
}

func (c *Controller) start(ctx context.Context, selection downloader.Selection, wifi, restart bool) error {
	var task downloader.Task
	for _, t := range c.engine.Tasks() {
		if selection.Mobile != nil && selection.Mobile.Learn == emptyID && t.State != downloader.StateCanceled && (selection.Resource.SameAsset(t.Resource) || selection.Resource.RepositoryID == t.Resource.RepositoryID && selection.Resource.AssetID == t.Resource.AssetID) {
			return downloader.ErrAssetChanged
		}
		if !terminal(t) && selection.Resource.SameAsset(t.Resource) {
			if !selection.MatchesPending(t) {
				return downloader.ErrAssetChanged
			}
			task = t
			break
		}
	}
	if task.ID == emptyID {
		for _, t := range c.engine.Tasks() {
			if t.State != downloader.StateCompleted || !selection.MatchesPending(t) {
				continue
			}
			err := c.engine.CheckSaved(ctx, t, false)
			if err == nil {
				c.update(t, Ticket{}, Finish)
				return nil
			}
			if !errors.Is(err, downloader.ErrMediaMissing) {
				return err
			}
		}
	}
	created := task.ID == emptyID
	if created {
		var err error
		r := selection.Resource
		asset := github.Asset{Name: selection.Name}
		os, arch, _ := assetmatch.DisplayTarget(asset, r.Tag, r.Repo)
		variant := assetmatch.ParseFeatures(selection.Name, r.Tag).Template
		task, err = c.engine.EnqueueForGrant(ctx, selection, c.dir, downloader.Publication{TargetOS: os, TargetArch: arch, TargetVariant: variant})
		if err != nil {
			return err
		}
	}
	id := task.ID
	if _, ok := c.saved.Jobs[id]; ok || terminal(task) || c.workers[id] != nil {
		return nil
	}
	// The process can die after the last sync but before verification.
	// Run checks the private prefix and digest again before publication.
	if task.State == downloader.StateFinalizing || (task.State == downloader.StatePaused &&
		task.Committed > unset && task.Committed == task.Resource.Size) {
		if task.Media.Review || task.Media.Intent {
			return c.Check(ctx, task, false)
		}
		ctx, cancel := context.WithCancel(ctx)
		c.workers[id] = &worker{cancel: cancel}
		c.update(task, Ticket{}, Saving)
		go func() {
			defer cancel()
			err := c.engine.Run(ctx, id, func(snapshot downloader.Task) {
				c.post(func() {
					if ctx.Err() == nil {
						c.update(snapshot, Ticket{}, Saving)
					}
				})
			})
			c.post(func() {
				delete(c.workers, id)
				t := c.task(id)
				log.Printf(recordFormat, unset, id, t.State, t.Committed, t.FinalSHA256, t.Error)
				c.update(t, Ticket{}, Finish)
				if err != nil {
					log.Print(t.Error)
				}
			})
		}()
		return nil
	}
	c.saved.Last++
	retry := task.State == downloader.StateFailed
	t := Ticket{
		Automatic: task.Media.Automatic, Retry: retry, Restart: restart && retry && task.Error == network.ErrNoRange.Error(),
		ID: id, Job: c.saved.Last, Generation: task.Generation, Issued: time.Now().UnixMilli(),
		WiFi: wifi || task.Media.Automatic, Size: task.Resource.Size - task.Committed, Name: selection.Name,
	}
	c.saved.Jobs[id] = t
	err := c.db.Put(ctx, stateKey, c.saved)
	if err == nil {
		if sendErr := c.send(Event{Ticket: t, Action: Schedule}); sendErr == nil {
			c.update(task, t, Waiting)
			return nil
		} else {
			err = errors.Join(errors.New(rejected), sendErr)
		}
		delete(c.saved.Jobs, id)
		err = errors.Join(err, c.db.Put(context.Background(), stateKey, c.saved), c.send(Event{Ticket: t, Action: Finish}))
	} else {
		delete(c.saved.Jobs, id)
	}
	// A rejected first start must not leave a phantom resumable download.
	// An existing paused/failed task keeps its checkpoint and error.
	if created {
		err = errors.Join(err, c.engine.Cancel(context.Background(), id))
		if current := c.task(id); current.State != downloader.StateCanceled {
			c.update(current, Ticket{}, Finish)
		}
	}
	return err
}

func (c *Controller) Handle(e Event) error {
	if e.Action == invalidatePools {
		c.invalidThrough = max(c.invalidThrough, e.Epoch)
		c.trimPools(time.Now())
		return nil
	}
	t, ok := c.saved.Jobs[e.ID]
	if !ok || e.Job != t.Job || e.Generation != t.Generation {
		return nil
	}
	switch e.Action {
	case Pause, Stopped:
		if e.Action == Pause {
			// Only a waiting job can be paused before a lease exists.
			_, dispatched := c.granted[e.ID]
			if e.Execution != t.Execution || (dispatched && e.Execution == emptyID) || c.task(e.ID).Media.Intent {
				return nil
			}
		}
		return c.end(t, e.Action)
	case Grant:
		old := c.granted[t.ID]
		if e.Epoch <= old.Epoch {
			return nil
		}
		t.Execution = e.Execution
		c.saved.Jobs[t.ID] = t
		e.Ticket = t
		c.granted[t.ID] = e
		if w := c.workers[t.ID]; w != nil {
			c.revokeNetwork(t.ID, w)
			return nil
		}
		return c.admit(e)
	}
	return nil
}

func (c *Controller) revokeNetwork(id string, w *worker) {
	// Neither phase can issue another request. Explicit stops still cancel both.
	switch c.task(id).State {
	case downloader.StateVerifying, downloader.StateFinalizing:
		return
	}
	w.revoked = true
	w.cancel()
}

func (c *Controller) admit(e Event) error {
	task := c.task(e.ID)
	if task.Generation != e.fileGeneration() || terminal(task) {
		return c.end(e.Ticket, Finish)
	}
	if !e.allowed() {
		c.update(task, e.Ticket, NetworkWait)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	key := route{e.Assigned.Handle, e.Epoch}
	c.trimPools(time.Now())
	p := c.pools[key]
	if p == nil {
		svc, err := c.bind(ctx, c.db, e.Assigned.Handle, e.Epoch)
		if err != nil {
			cancel()
			return errors.Join(err, c.end(e.Ticket, Finish))
		}
		p = &pool{service: svc, monitored: e.Monitored}
		c.pools[key] = p
	}
	if p.expiry != nil {
		p.expiry.Stop()
		p.expiry = nil
	}
	p.idleSince = time.Time{}
	p.users++
	w := &worker{ticket: e.Ticket, cancel: cancel, key: key}
	c.workers[e.ID] = w
	log.Printf(requestFormat, e.Job, e.Assigned.Handle, e.Epoch, task.Committed)
	run := c.engine.PrepareAuthorized(ctx, e.ID, p.service, e.Job, e.Restart, func(snapshot downloader.Task) {
		if ctx.Err() != nil {
			return
		}
		c.post(func() {
			if ctx.Err() != nil || c.workers[e.ID] != w {
				return
			}
			c.update(snapshot, e.Ticket, Progress)
		})
	})
	go func() {
		err := run()
		c.post(func() {
			if doneErr := c.complete(w, err); doneErr != nil {
				log.Print(doneErr)
			}
		})
	}()
	return nil
}

// The host serializes grant admission, invalidation, release and expiry.
// Timer callbacks never close a pool directly: a previously idle key can
// already have a new borrower or point at an entirely different service.
func (c *Controller) trimPools(now time.Time) {
	closePool := func(key route, p *pool) {
		delete(c.pools, key)
		if p.expiry != nil {
			p.expiry.Stop()
		}
		go p.service.Close()
	}
	var oldest route
	var idle int
	for key, p := range c.pools {
		if p.users != unset {
			continue
		}
		if !p.monitored || key.epoch <= c.invalidThrough || now.Sub(p.idleSince) >= poolTTL {
			closePool(key, p)
			continue
		}
		if idle == unset || p.idleSince.Before(c.pools[oldest].idleSince) {
			oldest = key
		}
		idle++
	}
	if idle > maxIdlePools {
		closePool(oldest, c.pools[oldest])
	}
}

func (c *Controller) complete(w *worker, runErr error) error {
	w.cancel()
	id := w.ticket.ID
	delete(c.workers, id)
	p := c.pools[w.key]
	p.users--
	if p.users == unset {
		p.idleSince = time.Now()
		if w.revoked || errors.Is(runErr, network.ErrBinding) {
			p.monitored = false
		}
		c.trimPools(p.idleSince)
		if c.pools[w.key] == p {
			p.expiry = time.AfterFunc(poolTTL, func() { c.post(func() { c.trimPools(time.Now()) }) })
		}
	}
	task := c.task(id)
	log.Printf(recordFormat, w.ticket.Job, id, task.State, task.Committed, task.FinalSHA256, task.Error)
	ticket := c.saved.Jobs[id]
	if ticket.Job != w.ticket.Job {
		c.update(task, Ticket{}, Finish)
		return nil
	}
	wait := errors.Is(runErr, network.ErrBinding)
	rebind := w.revoked && (task.State == downloader.StatePaused && (errors.Is(runErr, context.Canceled) || wait) ||
		task.State == downloader.StateFailed && (task.Error == downloader.ReasonNetwork || task.Error == downloader.ReasonDNS))
	// Only the retiring writer can advance the checkpoint for a live grant.
	if (rebind || wait) && ticket.advance(task) {
		c.saved.Jobs[id] = ticket
		if err := c.db.Put(context.Background(), stateKey, c.saved); err != nil {
			return errors.Join(err, c.end(ticket, Finish))
		}
		grant := c.granted[id]
		grant.Ticket = ticket
		c.granted[id] = grant
	}
	if rebind {
		return c.admit(c.granted[id])
	}
	if wait {
		c.update(task, ticket, NetworkWait)
		return nil
	}
	return c.end(w.ticket, Finish)
}

func (c *Controller) end(t Ticket, why Action) error {
	delete(c.saved.Jobs, t.ID)
	err := c.db.Put(context.Background(), stateKey, c.saved)
	// A pause is reversible until the system accepts it. Keep the worker
	// and its grant intact if either persistence or the native call fails.
	if why == Pause {
		if err != nil {
			c.saved.Jobs[t.ID] = t
			return err
		}
		if err = c.send(Event{Ticket: t, Action: Pause}); err != nil {
			c.saved.Jobs[t.ID] = t
			return errors.Join(err, c.db.Put(context.Background(), stateKey, c.saved))
		}
	}
	delete(c.granted, t.ID)
	if w := c.workers[t.ID]; w != nil {
		w.cancel()
	} else {
		c.update(c.task(t.ID), Ticket{}, Finish)
	}
	if why == Finish {
		return errors.Join(err, c.send(Event{Ticket: t, Action: Finish}))
	}
	return err
}

// Background revokes only foreground-local copies. Network jobs remain subject
// to JobService or the foreground service grant.
func (c *Controller) Background() {
	for _, w := range c.workers {
		if w.ticket.Job == unset {
			w.cancel()
		}
	}
}

func (c *Controller) Check(ctx context.Context, shown downloader.Task, end bool) error {
	t := c.task(shown.ID)
	if t.Generation != shown.Generation || t.Media.Token != shown.Media.Token || c.workers[t.ID] != nil {
		return nil
	}
	err := c.engine.RecheckMedia(ctx, t.ID, end)
	c.update(c.task(t.ID), Ticket{}, Finish)
	if errors.Is(err, downloader.ErrMediaUnclear) {
		return nil
	}
	return err
}

func (c *Controller) Forget(ctx context.Context, shown downloader.Task) error {
	return c.engine.ForgetUnknown(ctx, shown)
}

func (c *Controller) Cancel(ctx context.Context, shown downloader.Task, shownTicket Ticket) error {
	t := c.task(shown.ID)
	ticket := c.saved.Jobs[t.ID]
	if t.State != shown.State || t.Generation != shown.Generation || ticket.Job != shownTicket.Job || ticket.Execution != shownTicket.Execution ||
		t.Media.Intent || t.Media.Review || terminal(t) {
		return nil
	}
	// Commit cancellation before retiring the system grant. Stop waits for
	// checkpoints. A rejected write can reuse the still-valid grant.
	err := c.engine.CancelSnapshot(ctx, shown)
	current := c.task(t.ID)
	w := c.workers[t.ID]
	if current.State != downloader.StateCanceled {
		if w != nil && current.State == downloader.StatePaused {
			w.revoked = true
		}
		if w == nil && current != t {
			c.update(current, ticket, Finish)
		}
		return err
	}
	if err != nil {
		err = errors.Join(downloader.ErrCancelCleanup, err)
	}
	if ticket.Job != unset {
		if finishErr := c.end(ticket, Finish); finishErr != nil {
			err = errors.Join(err, downloader.ErrCancelCleanup, finishErr)
		}
		if w == nil {
			return err
		}
	}
	c.update(current, Ticket{}, Finish)
	return err
}
