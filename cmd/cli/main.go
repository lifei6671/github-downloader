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

const (
	keyProxyConflict    = "proxy_conflict"
	keyProxyActive      = "proxy_active"
	keyProxyCredentials = "proxy_credentials"
)

func main() {
	if err := run(os.Args[secondIndex:], os.Stdout, os.Stderr); err != nil {
		if _, writeErr := fmt.Fprintln(os.Stderr, err); writeErr != nil {
			os.Exit(usageExitCode)
		}
		os.Exit(failureExitCode)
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
	if len(args) == emptyCount {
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
	switch args[commandIndex] {
	case commandTasks:
		return jsonOut.Encode(visibleTasks(a.Downloads.Tasks()))
	case commandFallback, commandRelayBuiltin:
		return editRelays(ctx, a, jsonOut, args, tr)
	case commandRelayTest:
		if len(args) != singleArgCount {
			return errors.New(tr(keyCliRelayTestArgs))
		}
		id := args[firstArgIndex]
		if network.IsBuiltinRelay(id) && id != network.BuiltinRelayID {
			return errors.New(tr(keyCliRelayMigrated))
		}
		if id != network.BuiltinRelayID && !network.IsCustomRelay(id) {
			return errors.New(tr(keyCliRelayTestArgs))
		}
	}
	if settings, unavailable := a.ProxySettings(); settings.Enabled && args[commandIndex] != commandCandidate {
		switch {
		case *system:
			return errors.New(tr(keyProxyConflict))
		case args[commandIndex] == commandHosts:
			return errors.New(tr(keyProxyActive))
		case unavailable:
			return errors.New(tr(keyProxyCredentials))
		}
	}
	if args[commandIndex] == commandHosts {
		if err := a.Hosts.Refresh(ctx); err != nil {
			return err
		}
		return jsonOut.Encode(a.Hosts.Snapshot())
	}
	if args[commandIndex] == commandRelayRefresh {
		if len(args) != singleItem {
			return errors.New(tr(keyCliUsage))
		}
		err := a.RefreshRelays(ctx)
		status := a.RelayUpdateStatus()
		result := status.Result(err)
		if err != nil {
			err = errors.New(tr(string(result)))
		}
		return errors.Join(err, jsonOut.Encode(map[string]any{fieldResult: result, fieldRevision: status.Revision, fieldLatest: status.Latest, fieldEnabled: status.Authorized}))
	}
	if args[commandIndex] == commandRelayTest {
		err := a.Network.ProbeRelay(ctx, args[firstArgIndex])
		if err != nil && args[firstArgIndex] == network.BuiltinRelayID {
			err = errors.New(tr(keyCliRelayFailed))
		}
		return errors.Join(err, jsonOut.Encode(a.Preferences().VisibleRelayStatuses(a.Network.RelayStatuses())))
	}
	if args[commandIndex] == commandCandidate {
		if len(args) < overrideMinArgs {
			return errors.New(tr(keyCliCandidateArgs))
		}
		if err := a.Hosts.Override(ctx, args[firstArgIndex], args[overrideIPsIndex:]); err != nil {
			return err
		}
		return jsonOut.Encode(map[string]any{fieldHost: args[firstArgIndex], fieldIPs: args[overrideIPsIndex:], fieldExpiresIn: candidateLifetime})
	}
	if a.MappingDue() {
		if err := a.Hosts.Refresh(ctx); err != nil {
			if _, writeErr := fmt.Fprintln(diagnostics, tr(keyCliMappingFailed), err); writeErr != nil {
				return errors.Join(err, writeErr)
			}
		}
	}
	switch args[commandIndex] {
	case commandRelease:
		if len(args) != singleArgCount {
			return errors.New(tr(keyCliReleaseArgs))
		}
		q, err := github.Parse(args[firstArgIndex])
		if err != nil {
			return err
		}
		release, err := a.GitHub.Fetch(ctx, q)
		if err != nil {
			return err
		}
		return jsonOut.Encode(release)
	case commandDownload:
		if len(args) < downloadMinArgs || len(args) > downloadMaxArgs {
			return errors.New(tr(keyCliDownloadArgs))
		}
		q, err := github.Parse(args[firstArgIndex])
		if err != nil || q.AssetURL == emptyString {
			return errors.New(tr(keyCliAssetUrl))
		}
		r := downloader.Resource{URL: q.AssetURL, Size: unknownSize}
		if len(args) == downloadMaxArgs {
			r.SHA256 = strings.TrimPrefix(args[digestArgIndex], sha256Prefix)
		}
		task, err := a.Downloads.Enqueue(ctx, r, args[directoryArgIndex])
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(diagnostics, tr(keyCliTask), task.ID); err != nil {
			return err
		}
		if err := a.Downloads.Run(ctx, task.ID, nil); err != nil {
			return errors.New(tr(downloader.PublicTaskReason(err)))
		}
		if err := a.FinishDownload(ctx, task.ID); err != nil {
			return err
		}
	case commandResume:
		if len(args) != singleArgCount {
			return errors.New(tr(keyCliResumeArgs))
		}
		if err := a.Downloads.Run(ctx, args[firstArgIndex], nil); err != nil {
			return errors.New(tr(downloader.PublicTaskReason(err)))
		}
		if err := a.FinishDownload(ctx, args[firstArgIndex]); err != nil {
			return err
		}
	default:
		return errors.New(tr(keyCliUnknown) + space + args[commandIndex])
	}
	return jsonOut.Encode(struct {
		Tasks       []downloader.Task `json:"tasks"`
		Diagnostics any               `json:"diagnostics"`
	}{visibleTasks(a.Downloads.Tasks()), visibleDiagnostics(a.Network.Observations())})
}

const (
	commandIndex      = 0
	digestArgIndex    = 3
	directoryArgIndex = 2
	downloadMaxArgs   = 4
	downloadMinArgs   = 3
	failureExitCode   = 1
	firstArgIndex     = 1
	overrideIPsIndex  = 2
	overrideMinArgs   = 3
	singleArgCount    = 2
	unknownSize       = -1
	usageExitCode     = 2
)
