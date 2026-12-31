package app

import (
	"github.com/lifei6671/github-downloader/internal/network"
)

type MobileChannel uint8

const (
	DirectChannel MobileChannel = iota
	PrefixChannel
	BuiltinChannels
)

// The phone has one editable prefix. Keep the ID when unchanged so that
// resuming an old transfer never confuses two different services.
func (p *Preferences) SetMobileChannel(mode MobileChannel, address string) error {
	draft := *p
	draft.SetBuiltinEnabled(mode == BuiltinChannels)
	var prefix network.RelayChoice
	choices := make([]network.RelayChoice, emptyCount, len(p.Relays))
	for _, r := range draft.Relays {
		if network.IsCustomRelay(r.ID) {
			prefix = r
			continue
		}
		choices = append(choices, r)
	}
	if mode == PrefixChannel {
		ep, err := network.ParseRelayEndpoint(address, network.RelayURL)
		if err != nil || ep.Format != network.RelayURL {
			return network.ErrRelayAddress
		}
		prefix = prefix.Edit(ep.Host, ep, true)
	}
	if prefix.ID != emptyString {
		prefix.Enabled = mode == PrefixChannel
		choices = append(choices, prefix)
	}
	if err := network.ValidateRelays(choices); err != nil {
		return err
	}
	draft.Relays = choices
	p.CopyRelaySettings(draft)
	return nil
}

// CopyRelaySettings keeps channel choices and their exclusions together.
func (p *Preferences) CopyRelaySettings(draft Preferences) {
	p.Relays = draft.Relays
	p.relayExclusions = draft.relayExclusions
}
