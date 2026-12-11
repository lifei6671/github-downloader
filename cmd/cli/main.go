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
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out, diagnostics io.Writer) (result error) {
	tr := func(key string) string { return locales.T("zh-Hans", key) }
	flags := flag.NewFlagSet("github-downloader", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	data := flags.String("data-dir", "", tr("cli_data_dir"))
	system := flags.Bool("system-dns", false, tr("cli_system_dns"))
	if err := flags.Parse(args); err != nil {
		return err
	}
	args = flags.Args()
	if len(args) == 0 {
		return errors.New(tr("cli_usage"))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	a, err := app.Open(ctx, *data, *system)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, a.Close()) }()
	jsonOut := json.NewEncoder(out)
	jsonOut.SetIndent("", "  ")
	if args[0] == "hosts" {
		if err := a.Hosts.Refresh(ctx); err != nil {
			return err
		}
		return jsonOut.Encode(a.Hosts.Snapshot())
	}
	if args[0] == "tasks" {
		return jsonOut.Encode(a.Downloads.Tasks())
	}
	if args[0] == "fallback" {
		if len(args) == 2 && (args[1] == "on" || args[1] == "off") {
			if err := a.SetFallback(ctx, args[1] == "on"); err != nil {
				return err
			}
		} else if len(args) != 1 {
			return errors.New(tr("cli_fallback_args"))
		}
		return jsonOut.Encode(map[string]any{"id": network.RelayID, "enabled": a.Network.FallbackEnabled(), "capability": "release_asset", "requires_sha256": true, "policy_url": network.RelayPolicyURL, "sources": a.Network.RelayStatuses()})
	}
	if args[0] == "relay-test" {
		if len(args) != 2 {
			return errors.New(tr("cli_relay_test_args"))
		}
		err := a.Network.ProbeRelay(ctx, args[1])
		if outputErr := jsonOut.Encode(a.Network.RelayStatuses()); outputErr != nil {
			return outputErr
		}
		return err
	}
	if args[0] == "candidate" {
		if len(args) < 3 {
			return errors.New(tr("cli_candidate_args"))
		}
		if err := a.Hosts.Override(ctx, args[1], args[2:]); err != nil {
			return err
		}
		return jsonOut.Encode(map[string]any{"host": args[1], "ips": args[2:], "expires_in": "1h"})
	}
	if !*system && time.Since(a.Hosts.Snapshot().ConfirmedAt) > 30*time.Minute {
		if err := a.Hosts.Refresh(ctx); err != nil {
			fmt.Fprintln(diagnostics, tr("cli_mapping_failed"), err)
		}
	}
	switch args[0] {
	case "release":
		if len(args) != 2 {
			return errors.New(tr("cli_release_args"))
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
	case "download":
		if len(args) < 3 || len(args) > 4 {
			return errors.New(tr("cli_download_args"))
		}
		q, err := github.Parse(args[1])
		if err != nil || q.AssetURL == "" {
			return errors.New(tr("cli_asset_url"))
		}
		r := downloader.Resource{URL: q.AssetURL, Size: -1}
		if len(args) == 4 {
			r.SHA256 = strings.TrimPrefix(args[3], "sha256:")
		}
		task, err := a.Downloads.Enqueue(ctx, r, args[2])
		if err != nil {
			return err
		}
		fmt.Fprintln(diagnostics, tr("cli_task"), task.ID)
		if err := a.Downloads.Run(ctx, task.ID, nil); err != nil {
			return err
		}
	case "resume":
		if len(args) != 2 {
			return errors.New(tr("cli_resume_args"))
		}
		if err := a.Downloads.Run(ctx, args[1], nil); err != nil {
			return err
		}
	default:
		return errors.New(tr("cli_unknown") + " " + args[0])
	}
	return jsonOut.Encode(struct {
		Tasks       []downloader.Task `json:"tasks"`
		Diagnostics any               `json:"diagnostics"`
	}{a.Downloads.Tasks(), a.Network.Observations()})
}
