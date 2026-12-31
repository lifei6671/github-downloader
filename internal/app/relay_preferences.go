package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const relayGroupKey = "relay.group.v1"

// Group membership is kept out of the legacy list. Its first original ID
// marks the visible position, even for interleaved legacy choices.
type relayGroupPreference struct {
	Enabled    bool
	Excluded   []string
	Projection string
}

func relayProjection(choices []network.RelayChoice) string {
	// RelayChoice contains only value fields with deterministic JSON encodings.
	data, _ := json.Marshal(choices)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (a *App) relayPreferenceValuesLocked(saved storedPreferences, projected []network.RelayChoice) map[string]any {
	group := relayGroupPreference{
		Enabled:    saved.BuiltinEnabled(),
		Excluded:   saved.excludedRelays(),
		Projection: relayProjection(projected),
	}
	saved.Relays = projected
	return map[string]any{preferencesKey: saved, relayGroupKey: group}
}

func (p Preferences) BuiltinEnabled() bool {
	return slices.ContainsFunc(p.Relays, func(c network.RelayChoice) bool {
		return c.Enabled && network.IsBuiltinRelay(c.ID)
	})
}

func (p Preferences) excludedRelays() []string {
	if !p.BuiltinEnabled() {
		return p.relayExclusions
	}
	var disabled []string
	for _, c := range p.Relays {
		if !c.Enabled && network.IsBuiltinRelay(c.ID) {
			disabled = append(disabled, c.ID)
		}
	}
	return disabled
}

// When the group is off, all legacy switches must also be off. Keep the
// individual exclusions separately until the group is deliberately reenabled.
func (p *Preferences) setBuiltin(enabled bool, excluded []string) {
	p.relayExclusions = nil
	if !enabled {
		p.relayExclusions = excluded
	}
	p.Relays = slices.Clone(p.Relays)
	for i, c := range p.Relays {
		if network.IsBuiltinRelay(c.ID) {
			p.Relays[i].Enabled = enabled && !slices.Contains(excluded, c.ID)
		}
	}
}

func (p *Preferences) SetBuiltinEnabled(enabled bool) {
	p.setBuiltin(enabled, p.excludedRelays())
}

// Unreadable choices should not prevent access to official routes or
// otherwise valid settings. Salvage only independently valid custom entries.
func (a *App) loadRelayChoices(p *Preferences, raw json.RawMessage, values store.Settings) bool {
	if raw == nil {
		return a.loadRelayGroup(p, values)
	}
	var choices []network.RelayChoice
	if json.Unmarshal(raw, &choices) == nil {
		// Remove the retired API endpoint before validating an older list.
		choices = slices.DeleteFunc(choices, network.RelayChoice.TargetsGitHubAPI)
		if network.ValidateRelays(choices) == nil {
			p.Relays = choices
			return a.loadRelayGroup(p, values)
		}
	}
	var entries []json.RawMessage
	p.setBuiltin(false, nil)
	if json.Unmarshal(raw, &entries) == nil {
		for _, entry := range entries {
			var c network.RelayChoice
			if json.Unmarshal(entry, &c) != nil || !network.IsCustomRelay(c.ID) || c.TargetsGitHubAPI() {
				continue
			}
			if next := append(p.Relays, c); network.ValidateRelays(next) == nil {
				p.Relays = next
			}
		}
	}
	return true
}

// Return whether the projection must be committed before using the choices.
// Older copies may contain an Updates field. Only the enabled group and
// master switch determine whether signed updates apply.
func (a *App) loadRelayGroup(p *Preferences, values store.Settings) bool {
	if values[relayGroupKey] == nil {
		return true
	}
	var group relayGroupPreference
	if values.Get(relayGroupKey, &group) != nil || group.Projection == emptyString {
		p.setBuiltin(false, p.excludedRelays())
		return true
	}
	if group.Projection == relayProjection(p.Relays) {
		p.setBuiltin(group.Enabled, group.Excluded)
		return false
	}
	// Rebuild the old switches in the newly saved order, including any
	// forced withdrawals. A custom edit or reorder changes the full hash
	// without changing the user's choice of built-in sites.
	expected := *p
	expected.setBuiltin(group.Enabled, group.Excluded)
	if slices.Equal(p.Relays, a.projectRelaysLocked(expected)) {
		*p = expected
		return true
	}
	for i, c := range p.Relays {
		if slices.Contains(group.Excluded, c.ID) && network.IsBuiltinRelay(c.ID) {
			p.Relays[i].Enabled = false
		}
	}
	if !p.BuiltinEnabled() {
		p.relayExclusions = group.Excluded
	}
	return true
}

// VisibleRelays is a display projection only. It cannot be persisted as
// preferences or used to construct network endpoints.
func (p Preferences) VisibleRelays() []network.RelayChoice {
	var result []network.RelayChoice
	added := false
	for _, c := range p.Relays {
		if network.IsBuiltinRelay(c.ID) {
			if added {
				continue
			}
			added = true
			c = network.RelayChoice{ID: network.BuiltinRelayID, Enabled: p.BuiltinEnabled()}
		}
		result = append(result, c)
	}
	return result
}

// VisibleRelayStatuses exposes one built-in result. A single endpoint
// cooling down does not mean all the other endpoints are unavailable.
func (p Preferences) VisibleRelayStatuses(statuses []network.RelayStatus) []network.RelayStatus {
	group := network.RelayStatus{Enabled: p.BuiltinEnabled()}
	custom := make(map[string]network.RelayStatus)
	var cooling time.Time
	available := false
	for _, current := range statuses {
		if !network.IsBuiltinRelay(current.ID) {
			custom[current.ID] = current
			continue
		}
		if !current.Enabled {
			continue
		}
		if current.CoolingUntil.IsZero() {
			available = true
		} else if cooling.IsZero() || current.CoolingUntil.Before(cooling) {
			cooling = current.CoolingUntil
		}
		if current.CheckedAt.After(group.CheckedAt) {
			group = current
		}
	}
	group.RelaySource = network.RelaySource{ID: network.BuiltinRelayID, Name: network.BuiltinRelayID, Group: network.BuiltinRelayID}
	if available {
		cooling = time.Time{}
	}
	group.CoolingUntil = cooling
	var result []network.RelayStatus
	for _, choice := range p.VisibleRelays() {
		if choice.ID == network.BuiltinRelayID {
			result = append(result, group)
		} else if item, ok := custom[choice.ID]; ok {
			result = append(result, item)
		}
	}
	return result
}

func (p *Preferences) SetRelayEnabled(id string, enabled bool) {
	if id == network.BuiltinRelayID {
		p.SetBuiltinEnabled(enabled)
		return
	}
	p.Relays = slices.Clone(p.Relays)
	for i, c := range p.Relays {
		if c.ID == id && network.IsCustomRelay(c.ID) {
			p.Relays[i].Enabled = enabled
		}
	}
}

// Change order only on an actual drag, preserving mixed legacy order on edits.
func (p *Preferences) MoveRelay(from, to int) {
	if from == to {
		return
	}
	rows := p.VisibleRelays()
	moved := rows[from]
	rows = slices.Insert(slices.Delete(rows, from, from+singleItem), to, moved)
	result := make([]network.RelayChoice, emptyCount, len(p.Relays))
	for _, row := range rows {
		if row.ID != network.BuiltinRelayID {
			result = append(result, row)
			continue
		}
		for _, c := range p.Relays {
			if network.IsBuiltinRelay(c.ID) {
				result = append(result, c)
			}
		}
	}
	p.Relays = result
}
