package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
)

func editRelays(ctx context.Context, a *app.App, out *json.Encoder, args []string, tr func(string) string) error {
	p := a.Preferences()
	if len(args) == singleArgCount && (args[firstArgIndex] == optionOn || args[firstArgIndex] == optionOff) {
		enabled := args[firstArgIndex] == optionOn
		if args[commandIndex] == commandFallback {
			if err := a.SetFallback(ctx, enabled); err != nil {
				return err
			}
		} else {
			p.SetBuiltinEnabled(enabled)
			if err := a.Save(ctx, p); err != nil {
				return err
			}
		}
	} else if len(args) != singleItem {
		if args[commandIndex] == commandFallback {
			return errors.New(tr(keyCliFallbackArgs))
		}
		return errors.New(tr(keyCliUsage))
	}
	return out.Encode(map[string]any{
		fieldID: network.BuiltinRelayID, fieldEnabled: a.Network.FallbackEnabled(), fieldUpdates: a.RelayUpdateStatus().Authorized,
		fieldCapability: capabilityReleaseAsset, fieldRequiresSHA256: true, fieldPolicyURL: emptyString,
		fieldSources: p.VisibleRelayStatuses(a.Network.RelayStatuses()),
	})
}

// Never write the redacted source back to the engine. A validator belongs to
// its real source, and the retry accounting contains operator identities.
func visibleTasks(tasks []downloader.Task) []downloader.Task {
	result := slices.Clone(tasks)
	for i, t := range result {
		if network.IsBuiltinRelay(t.Source) {
			result[i].Source = network.BuiltinRelayID
			result[i].Validator = emptyString
		}
		result[i].PrefixSource = emptyString
		result[i].PrefixOrigin = network.RelayOrigin{}
		result[i].RelayRound = network.RelayRound{}
	}
	return result
}

// Do not expose individual connection attempts or their count. Unrecognised
// third-party hosts may be from a definition that has just been removed.
func visibleDiagnostics(items []network.Observation) []network.Observation {
	visible := network.CandidateHosts()
	result := make([]network.Observation, emptyCount, len(items))
	group := emptyCount
	for _, item := range items {
		if item.IsOfficialRequest() || slices.Contains(visible, item.Host) || network.IsCustomRelay(item.RelayID) {
			result = append(result, item)
			continue
		}
		item.RelayID, item.Host, item.IP, item.Route = emptyString, emptyString, emptyString, network.BuiltinRelayID
		if group == emptyCount {
			result = append(result, item)
			group = len(result)
		} else {
			result[group-singleItem] = item
		}
	}
	return result
}
