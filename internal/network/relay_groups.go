package network

import (
	"slices"
	"time"
)

// ShareBudget binds a newly created Android network to the application's
// authorization and request limits, but not its DNS, sockets or route scores.
// Called before handing the child to a downloader.
func (s *Service) ShareBudget(parent *Service) {
	parent.mu.Lock()
	defer parent.mu.Unlock()
	if parent.children == nil {
		parent.children = make(map[*Service]struct{})
	}
	parent.children[s] = struct{}{}
	s.parent = parent
	s.budget = parent.budget
	s.relays = nil
	s.relayEnabled = parent.relayEnabled
	s.setRelayChoicesLocked(parent.choices)
}

// Lock order: parent, children, shared budget. No budget callback locks a service.
func (s *Service) updatePools(change func(*Service)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.parent != nil {
		return
	}
	for child := range s.children {
		child.mu.Lock()
	}
	change(s)
	for child := range s.children {
		change(child)
		child.mu.Unlock()
	}
}

func (s *Service) SetRelayChoices(choices []RelayChoice) {
	s.updatePools(func(pool *Service) { pool.setRelayChoicesLocked(choices) })
}

func (s *Service) setRelayChoicesLocked(choices []RelayChoice) {
	hosts := make(map[string]string)
	endpoints := make(map[RelayEndpoint]bool)
	for _, source := range RelaySources() {
		hosts[source.Host] = source.Group
	}
	for _, choice := range choices {
		if IsCustomRelay(choice.ID) {
			endpoints[choice.Endpoint] = true
			continue
		}
		if source := choice.Source(); source.Host != emptyString {
			if group := hosts[source.Host]; group != emptyString && group != source.Group {
				return
			}
			hosts[source.Host] = source.Group
		}
	}
	// Signed operator facts also apply to custom templates and drafts.
	// A hidden extension grants no permission to probe or download.
	for host, group := range hosts {
		s.budget.bindGroup(RelaySource{Host: host, Group: group})
	}
	s.choices = slices.Clone(choices)
	next := make(map[string]*relayState, len(choices))
	order := make([]string, emptyCount, len(choices))
	for _, choice := range choices {
		source := choice.Source()
		if IsCustomRelay(choice.ID) && (IsFixedRelayEndpoint(choice.Endpoint) || !choice.Endpoint.valid()) || choice.TargetsGitHubAPI() || source.ID == emptyString || next[source.ID] != nil || IsExtensionRelay(source.ID) && (!choice.Enabled || endpoints[source.Endpoint] || relayHost(source.Host)) {
			continue
		}
		if group := hosts[source.Host]; group != emptyString {
			source.Group = group
		}
		group := s.budget.bindGroup(source)
		state := s.relays[source.ID]
		if state == nil || state.relayGroup != group || state.status.Endpoint != source.Endpoint {
			replacement := &relayState{relayGroup: group}
			if state != nil && state.status.Endpoint == source.Endpoint {
				replacement.status = state.status
				replacement.health = state.health
				replacement.health.trial = nil
				replacement.health.rotation = relayRotation{}
			}
			state = replacement
		}
		if until := s.draftCooldown[source.Endpoint]; until.After(state.status.CoolingUntil) {
			state.status.CoolingUntil = until
		}
		state.choice = choice
		state.disabled = !choice.Enabled
		state.status.RelaySource = source
		next[source.ID] = state
		order = append(order, source.ID)
	}
	if next[s.relayPreferred] != s.relays[s.relayPreferred] || next[s.relayPreferred] == nil {
		s.relayPreferred = emptyString
	}
	if s.relayTransport != nil && !slices.Equal(s.relayOrder, order) {
		for id, state := range next {
			if state.health.rotation.stalls != emptyCount && relayBoundaries(s.relayOrder, id) != relayBoundaries(order, id) {
				state.health.rotation = relayRotation{}
			}
		}
		s.relayTransport.CloseIdleConnections()
	}
	s.relayOrder = order
	s.relays = next
	s.revokeRelaysLocked()
	s.wakeRelaysLocked()
}

func (s *Service) SetFallbackEnabled(enabled bool) {
	s.updatePools(func(pool *Service) {
		pool.relayEnabled = enabled
		if !enabled {
			pool.revokeRelaysLocked()
			pool.relayTransport.CloseIdleConnections()
		}
		pool.wakeRelaysLocked()
	})
}

type relayGroup struct {
	budget  *requestBudget
	slot    chan struct{}
	cooling time.Time
	// When an operator changes, its old reservations must drain before
	// another request can be sent. Never transfer ownership of a live slot.
	draining map[*relayGroup]bool
}

func (b *requestBudget) groupLocked(id string) *relayGroup {
	g := b.groups[id]
	if g == nil {
		g = &relayGroup{budget: b, slot: make(chan struct{}, signalBuffer), draining: make(map[*relayGroup]bool)}
		b.groups[id] = g
	}
	return g
}

func (b *requestBudget) bindGroup(src RelaySource) *relayGroup {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.bindGroupLocked(src)
}

func (b *requestBudget) bindGroupLocked(src RelaySource) *relayGroup {
	if b.operators == nil {
		b.operators = make(map[string]string)
	}
	g := b.groupLocked(src.Group)
	if previous := b.operators[src.Host]; previous != emptyString && previous != src.Group {
		old := b.groupLocked(previous)
		g.deferLocked(old.cooling)
		if len(old.slot) != emptyCount {
			g.draining[old] = true
		}
		for active := range old.draining {
			if active != g {
				g.draining[active] = true
			}
		}
	}
	// A newly bound alias can inherit a restriction already flushed to disk.
	if b.operators[src.Host] != src.Group && !g.cooling.IsZero() && g.cooling.After(time.Now()) {
		b.markChanged()
	}
	b.operators[src.Host] = src.Group
	b.usage.bind(src.Host, src.Group)
	g.deferLocked(b.cooldown[src.Host])
	return g
}

func (g *relayGroup) deferLocked(until time.Time) {
	if until.After(g.cooling) {
		g.cooling = until
		g.budget.markChanged()
	}
}

func (g *relayGroup) until() time.Time {
	g.budget.mu.Lock()
	defer g.budget.mu.Unlock()
	return g.cooling
}

func (g *relayGroup) deferHost(host string, until time.Time) {
	b := g.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cooldown[host].After(until) {
		until = b.cooldown[host]
	}
	g.deferLocked(until)
	b.deferHost(host, until)
	if current := b.groups[b.operators[host]]; current != nil {
		current.deferLocked(until)
	}
	for _, other := range b.groups {
		if other.draining[g] {
			other.deferLocked(until)
		}
	}
}

type reservationKey struct{}
type operatorReservation struct {
	group      *relayGroup
	held, wait bool
}

func (g *relayGroup) reserveLocked() bool {
	if len(g.draining) > emptyCount {
		return false
	}
	select {
	case g.slot <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g *relayGroup) release() {
	b := g.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	<-g.slot
	for _, group := range b.groups {
		delete(group.draining, g)
	}
	b.signalLocked()
}

func (s *Service) wakeRelaysLocked() {
	s.budget.mu.Lock()
	defer s.budget.mu.Unlock()
	s.budget.signalLocked()
}
