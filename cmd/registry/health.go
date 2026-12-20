package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	rotationEnv      = "REGISTRY_ROTATION"
	healthStateFile  = "health-state.json"
	healthReportFile = "health-report.json"
	healthMarkdown   = "health-report.md"
	repairFile       = "repair.json"
	privateDir       = 0700
	verifiedCatalog  = "verified published catalog authenticated=%t requests=%d\n"
	restoredCooldown = "restored cooldown_until=%d: %w"
	headerFormat     = "## Catalog %d (%s)\n\nChecked %d, complete %d/%d, requests %d, cooldown %d. Counts %v. Truncated %t.\n\n"
	findingFormat    = "- [%s](%s) %s %s, checked %d, last successful %d, due %d, %s %s\n"
	profileFormat    = "  - %s %s %s %s %s\n"
	releaseFormat    = "  - Release %s %s\n"
	trimmedReport    = "\nPartial summary. See health-report.json.\n"
)

const markdownUnsafe = "@|＠|<|&lt;|>|&gt;|\r| |\n| |[|［|]|］|`|′|!|！|\\|＼"
const markdownSeparator = "|"

var markdownEscape = strings.NewReplacer(strings.Split(markdownUnsafe, markdownSeparator)...)

func summaryMarkdown(r catalog.CheckReport) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, headerFormat, r.Revision, r.Commit, r.Checked, r.Complete, r.Total, r.Requests, r.Cooldown, r.Counts, r.Truncated)
	for _, f := range r.Items {
		var row strings.Builder
		fmt.Fprintf(&row, findingFormat, f.ID, f.Link, f.Status, f.Problem, f.Checked, f.Success, f.Due, f.Path, f.Canonical)
		if f.Release != nil {
			fmt.Fprintf(&row, releaseFormat, f.Release.ID, markdownEscape.Replace(f.Release.Tag))
		}
		for _, d := range f.Profiles {
			fmt.Fprintf(&row, profileFormat, markdownEscape.Replace(d.ID), markdownEscape.Replace(d.Group), d.Problem, d.Fingerprint, markdownEscape.Replace(fmt.Sprint(d.Matches)))
		}
		if b.Len()+row.Len()+len(trimmedReport) > catalog.HealthReportBytes {
			b.WriteString(trimmedReport)
			break
		}
		b.WriteString(row.String())
	}
	return []byte(b.String())
}
func maintain(ctx context.Context, cmd command, args []string) (any, error) {
	in, e := readFile(args[one], catalog.ReadCheck)
	if e != nil {
		return nil, e
	}
	data, e := readFile(args[first], func(r io.Reader) ([]byte, error) { return io.ReadAll(io.LimitReader(r, catalog.MaxBytes+one)) })
	if e != nil {
		return nil, e
	}
	c, e := catalog.Read(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	if e = in.Validate(c, catalog.Digest(data), cmd == repair); e != nil {
		return nil, e
	}
	var prior catalog.CheckState
	if path := os.Getenv(stateEnv); path != empty {
		prior, e = readFile(path, catalog.ReadHealth)
		if e != nil {
			return nil, e
		}
	}
	var rotation catalog.Rotation
	if path := os.Getenv(rotationEnv); path != empty {
		rotation, e = readFile(path, catalog.ReadRotation)
		if e != nil {
			return nil, e
		}
	}
	out := args[two]
	if e = os.Mkdir(out, privateDir); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, catalog.MaxRun)
	defer cancel()
	checker := toolVersion + dash + commit
	token := os.Getenv(tokenKey)
	poll := &catalog.Poller{Diagnostics: os.Stderr, Now: time.Now, Budget: in.Budget, Scope: in.Source, Authenticated: token != empty, Cooldown: max(in.Cooldown, prior.Cooldown, rotation.Cooldown)}
	if in.Mode != catalog.ReplayCheck && poll.Cooldown > time.Now().Unix() {
		return nil, fmt.Errorf(restoredCooldown, poll.Cooldown, catalog.ErrLimit)
	}
	if in.Mode != catalog.ReplayCheck {
		svc := network.New(&network.Hosts{}, true)
		defer svc.Close()
		reader := svc.NewRegistryReader(token)
		if e = in.VerifyPublished(ctx, network.RegistryCatalogReader{Reader: reader}, poll); e != nil {
			return nil, e
		}
		fmt.Fprintf(os.Stderr, verifiedCatalog, poll.Authenticated, poll.Requests)
		poll.Public = network.RegistryPublicReader{Service: svc}
		poll.Reader = reader
	}
	if cmd == repair {
		result, err := c.Repair(ctx, in, checker, prior, poll)
		if err != nil {
			return nil, err
		}
		return result, saveJSON(filepath.Join(out, repairFile), result)
	}
	state, report, e := c.Check(ctx, in, checker, prior, rotation, poll)
	if e != nil {
		return nil, e
	}
	b, e := state.Bytes()
	if e != nil {
		return nil, e
	}
	payload, e := report.Bytes()
	if e != nil {
		return nil, e
	}
	if e = save(filepath.Join(out, healthStateFile), b); e != nil {
		return nil, e
	}
	if e = save(filepath.Join(out, healthMarkdown), summaryMarkdown(report)); e != nil {
		return nil, e
	}
	report.Items = nil
	return report, save(filepath.Join(out, healthReportFile), payload)
}
