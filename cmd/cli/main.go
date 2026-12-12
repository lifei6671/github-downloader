package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if _, writeErr := fmt.Fprintln(os.Stderr, err); writeErr != nil {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(args []string, out, diagnostics io.Writer) (result error) {
	tr := func(key string) string { return locales.T(languageChinese, key) }
	flags := flag.NewFlagSet(applicationID, flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	data := flags.String(flagDataDir, emptyString, tr(keyCliDataDir))
	system := flags.Bool(flagSystemDNS, false, tr(keyCliSystemDns))
	if err := flags.Parse(args); err != nil {
		return err
	}
	args = flags.Args()
	if len(args) == 0 {
		return errors.New(tr(keyCliUsage))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	a, err := app.Open(ctx, *data, *system)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, a.Close()) }()
	jsonOut := json.NewEncoder(out)
	jsonOut.SetIndent(emptyString, doubleSpace)
	if args[0] == commandHosts {
		if err := a.Hosts.Refresh(ctx); err != nil {
			return err
		}
		return jsonOut.Encode(a.Hosts.Snapshot())
	}
	if args[0] == commandTasks {
		return jsonOut.Encode(a.Downloads.Tasks())
	}
	if args[0] == commandFallback {
		if len(args) == 2 && (args[1] == optionOn || args[1] == optionOff) {
			if err := a.SetFallback(ctx, args[1] == optionOn); err != nil {
				return err
			}
		} else if len(args) != 1 {
			return errors.New(tr(keyCliFallbackArgs))
		}
		return jsonOut.Encode(map[string]any{fieldID: network.RelayID, fieldEnabled: a.Network.FallbackEnabled(), fieldCapability: capabilityReleaseAsset, fieldRequiresSHA256: true, fieldPolicyURL: network.RelayPolicyURL, fieldSources: a.Network.RelayStatuses()})
	}
	if args[0] == commandRelayTest {
		if len(args) != 2 {
			return errors.New(tr(keyCliRelayTestArgs))
		}
		err := a.Network.ProbeRelay(ctx, args[1])
		if outputErr := jsonOut.Encode(a.Network.RelayStatuses()); outputErr != nil {
			return errors.Join(err, outputErr)
		}
		return err
	}
	if args[0] == commandCandidate {
		if len(args) < 3 {
			return errors.New(tr(keyCliCandidateArgs))
		}
		if err := a.Hosts.Override(ctx, args[1], args[2:]); err != nil {
			return err
		}
		return jsonOut.Encode(map[string]any{fieldHost: args[1], fieldIPs: args[2:], fieldExpiresIn: candidateLifetime})
	}
	if a.MappingDue() {
		if err := a.Hosts.Refresh(ctx); err != nil {
			if _, writeErr := fmt.Fprintln(diagnostics, tr(keyCliMappingFailed), err); writeErr != nil {
				return errors.Join(err, writeErr)
			}
		}
	}
	switch args[0] {
	case commandRelease:
		if len(args) != 2 {
			return errors.New(tr(keyCliReleaseArgs))
		}
		q, err := github.Parse(args[1])
		if err != nil {
			return err
		}
		release, err := a.GitHub.Fetch(ctx, q)
		if err != nil {
			return err
		}
		return jsonOut.Encode(release)
	case commandDownload:
		if len(args) < 3 || len(args) > 4 {
			return errors.New(tr(keyCliDownloadArgs))
		}
		q, err := github.Parse(args[1])
		if err != nil || q.AssetURL == emptyString {
			return errors.New(tr(keyCliAssetUrl))
		}
		r := downloader.Resource{URL: q.AssetURL, Size: -1}
		if len(args) == 4 {
			r.SHA256 = strings.TrimPrefix(args[3], sha256Prefix)
		}
		task, err := a.Downloads.Enqueue(ctx, r, args[2])
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(diagnostics, tr(keyCliTask), task.ID); err != nil {
			return err
		}
		if err := a.Downloads.Run(ctx, task.ID, nil); err != nil {
			return err
		}
		if err := a.FinishDownload(ctx, task.ID); err != nil {
			return err
		}
	case commandResume:
		if len(args) != 2 {
			return errors.New(tr(keyCliResumeArgs))
		}
		if err := a.Downloads.Run(ctx, args[1], nil); err != nil {
			return err
		}
		if err := a.FinishDownload(ctx, args[1]); err != nil {
			return err
		}
	default:
		return errors.New(tr(keyCliUnknown) + space + args[0])
	}
	return jsonOut.Encode(struct {
		Tasks       []downloader.Task `json:"tasks"`
		Diagnostics any               `json:"diagnostics"`
	}{a.Downloads.Tasks(), a.Network.Observations()})
}
