// Command registry validates metadata and prepares offline catalog snapshots.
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
	"runtime"
	"strconv"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type command string

const (
	addPackage      command = "add"
	icons           command = "icons"
	check           command = "check"
	repair          command = "repair"
	discover        command = "discover"
	version         command = "version"
	validate        command = "validate"
	resolve         command = "resolve"
	build           command = "build"
	diff            command = "diff"
	online                  = "--online"
	rotate                  = "--rotate"
	changes                 = "--changes"
	requestLimitEnv         = "REGISTRY_REQUEST_LIMIT"
	stateEnv                = "REGISTRY_STATE"
	statsEnv                = "REGISTRY_STATS_DATA"
	publishedSchema         = catalog.SchemaVersion
	commitEnv               = "REGISTRY_COMMIT"
	sourceEnv               = "REGISTRY_SOURCE_ID"
	freshEnv                = "REGISTRY_NEXT_STATE"
	clockEnv                = "REGISTRY_UPDATED_AT"
	initial                 = "--init"
	tokenKey                = "GITHUB_TOKEN"
	actionsEnv              = "GITHUB_ACTIONS"
	actionsEnabled          = "true"
	repositoryEnv           = "GITHUB_REPOSITORY"
	empty                   = ""
	dash                    = "-"
	dev                     = "dev"
	unknown                 = "unknown"
	failure                 = 1
	first                   = 0
	one                     = 1
	two                     = 2
	three                   = 3
	four                    = 4
	five                    = 5
	fileMode                = 0600
	usage                   = addUsage + " | icons CATALOG (--init|PREVIOUS_ICONS) OUTPUT | check|repair CATALOG REQUEST OUTPUT | discover TREE REQUEST RESULT | version | validate TREE_OR_FILE | resolve TREE (--init|PREVIOUS) FACTS RESULT | resolve TREE (--init|PREVIOUS) --online FACTS RESULT | build TREE (--init|PREVIOUS) RESULT UTC OUTPUT | diff (--init|PREVIOUS) CANDIDATE"
)

var (
	toolVersion = dev
	commit      = unknown
	platform    = runtime.GOOS + dash + runtime.GOARCH
	errArgs     = errors.New(usage)
)

type identity struct {
	Version  string `json:"version"`
	Commit   string `json:"commit"`
	Platform string `json:"platform"`
	Schema   int    `json:"schema_version"`
	Match    int    `json:"match_version"`
}

func registryReader(svc *network.Service, token string) *network.RegistryReader {
	if os.Getenv(actionsEnv) == actionsEnabled && os.Getenv(repositoryEnv) == network.ProjectCatalog {
		return svc.NewRegistryCIReader(token, os.Stderr)
	}
	return svc.NewRegistryReader(token)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	v, err := run(ctx, os.Args[one:])
	stop()
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(v)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(failure)
	}
}
func readFile[T any](path string, parse func(io.Reader) (T, error)) (T, error) {
	var zero T
	f, e := os.Open(path)
	if e != nil {
		return zero, e
	}
	defer f.Close()
	return parse(f)
}
func previous(path string) (catalog.Catalog, error) {
	if path == initial {
		return catalog.Catalog{}, nil
	}
	return readFile(path, catalog.Read)
}

// Never truncate the last good snapshot or an input on a failed run.
func save(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if err := errors.Join(e, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
func saveJSON(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return save(path, append(b, lineFeed))
}

const lineFeed = '\n'

func inspect(path string) (any, error) {
	info, e := os.Stat(path)
	if e != nil {
		return nil, e
	}
	if info.IsDir() {
		t, e := catalog.ReadTree(path)
		if e != nil {
			return nil, e
		}
		if _, e = configuredIcons(path, t.Packages, nil); e != nil {
			return nil, e
		}
		n, e := t.CheckSize()
		return (catalog.Catalog{Source: t.Source, Packages: t.Packages}).DefinitionReport(n), e
	}
	return catalog.InspectFile(path)
}
func run(ctx context.Context, args []string) (any, error) {
	if len(args) == first {
		return nil, errArgs
	}
	cmd, params := command(args[first]), args[one:]
	switch cmd {
	case addPackage:
		return addCommand(ctx, params, os.Stdin, os.Stderr)
	case check, repair:
		if len(params) != three {
			return nil, errArgs
		}
		return maintain(ctx, cmd, params)
	case icons:
		if len(params) != three {
			return nil, errArgs
		}
		return collectIcons(ctx, params[first], params[one], params[two])
	case discover:
		if len(params) != three {
			return nil, errArgs
		}
		return discoverPackages(ctx, params[first], params[one], params[two])
	case version:
		if len(params) != first {
			return nil, errArgs
		}
		return identity{toolVersion, commit, platform, publishedSchema, catalog.MatchVersion}, nil
	case validate:
		if len(params) != one {
			return nil, errArgs
		}
		return inspect(params[first])
	case diff:
		if len(params) != two {
			return nil, errArgs
		}
		old, e := previous(params[first])
		if e != nil {
			return nil, e
		}
		next, e := readFile(params[one], catalog.Read)
		if e != nil {
			return nil, e
		}
		return catalog.Diff(old, next)
	case resolve, build:
		if len(params) != five && !(cmd == resolve && len(params) == four) {
			return nil, errArgs
		}
		tree, e := catalog.ReadTree(params[first])
		if e != nil {
			return nil, e
		}
		old, e := previous(params[one])
		if e != nil {
			return nil, e
		}
		if cmd == resolve {
			return resolveTree(ctx, tree, old, params[two:])
		}
		rows, e := readFile(params[two], catalog.ReadResolution)
		if e != nil {
			return nil, e
		}
		next, b, e := tree.Build(rows, old, params[three])
		if e != nil {
			return nil, e
		}
		return next.Report(b), save(params[four], b)
	}
	return nil, errArgs
}

type summary struct {
	Pending      int                `json:"pending,omitempty"`
	Boundaries   []catalog.Boundary `json:"boundaries,omitempty"`
	ManualReview []string           `json:"review_boundaries,omitempty"`
	Requests     int                `json:"requests"`
	SourceCommit string             `json:"source_commit,omitempty"`
	Packages     int                `json:"packages"`
	Retry        []string           `json:"retry"`
	Changed      []string           `json:"identity_changed"`
}

func resolveTree(ctx context.Context, t catalog.Tree, old catalog.Catalog, args []string) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, catalog.MaxRun)
	defer cancel()
	var facts catalog.Facts
	var err error
	batched := args[first] == rotate || args[first] == changes
	// The published protocol stays stable even when the reader supports
	// additional formats for local catalogs.
	if batched && (t.Schema != publishedSchema || t.Match != catalog.MatchVersion) {
		return nil, catalog.ErrVersion
	}
	live := args[first] == online || batched
	var result catalog.Resolution
	var poll *catalog.Poller
	if live {
		if batched && len(args) != two || !batched && len(args) != three {
			return nil, errArgs
		}
		svc := network.New(&network.Hosts{}, true)
		defer svc.Close()
		c := &github.Client{HTTP: registryReader(svc, os.Getenv(tokenKey))}
		poll = &catalog.Poller{Diagnostics: os.Stderr, Reader: c.HTTP, Now: time.Now, Authenticated: os.Getenv(tokenKey) != empty}
		if batched {
			if limit := os.Getenv(requestLimitEnv); limit != empty {
				budget, e := strconv.Atoi(limit)
				if e != nil || budget < one || budget > catalog.MaxRequests {
					return nil, errArgs
				}
				poll.Budget = budget
			}
			b := catalog.Batch{StageChanges: args[first] == rotate, Market: make(map[string]catalog.MarketApp), SourceID: os.Getenv(sourceEnv), Commit: os.Getenv(commitEnv), ChangesOnly: args[first] == changes}
			statsPath := os.Getenv(statsEnv)
			if statsPath != empty && !b.ChangesOnly {
				b.Stats = make(map[string]catalog.MarketStats)
			}
			if path := os.Getenv(stateEnv); path != empty {
				if prev, e := readFile(path, catalog.ReadRotation); e == nil {
					b.Previous = prev
				}
			}
			var next catalog.Rotation
			result, next, err = t.Rotate(ctx, poll, old, b)
			if err != nil {
				if poll.Cooldown > time.Now().Unix() && next.CatalogID == t.ID {
					next.Entries = []catalog.Progress{}
					next.Cooldown = poll.Cooldown
					if e := next.Bind(old); e != nil {
						return nil, errors.Join(err, e)
					}
					return nil, errors.Join(err, saveJSON(os.Getenv(freshEnv), next))
				}
				return nil, err
			}
			if next.Pending >= one {
				if e := next.Bind(old); e != nil {
					return nil, e
				}
				return summary{Pending: next.Pending, Requests: poll.Requests, SourceCommit: b.Commit, Packages: len(t.Packages)}, saveJSON(os.Getenv(freshEnv), next)
			}
			candidate, _, e := t.Build(result, old, os.Getenv(clockEnv))
			if e != nil {
				return nil, e
			}
			if path := os.Getenv(marketEnv); path != empty && !b.ChangesOnly {
				if e = saveJSON(path, b.Market); e != nil {
					return nil, e
				}
			}
			if b.Stats != nil {
				if e = saveJSON(statsPath, b.Stats); e != nil {
					return nil, e
				}
			}
			if e = next.Bind(candidate); e != nil {
				return nil, e
			}
			if e = saveJSON(os.Getenv(freshEnv), next); e != nil {
				return nil, e
			}
		} else {
			c.HTTP = poll
			facts, err = t.Collect(ctx, c, old, time.Now)
		}
	} else {
		if len(args) != two {
			return nil, errArgs
		}
		facts, err = readFile(args[first], catalog.ReadFacts)
	}
	if err != nil {
		return nil, err
	}
	if !batched {
		result, err = t.Resolve(facts, old)
	}
	if err != nil {
		return nil, err
	}
	if live && !batched {
		if err = saveJSON(args[one], facts); err != nil {
			return nil, err
		}
	}
	s := summary{Packages: len(result.Rows), Retry: []string{}, Changed: []string{}}
	if poll != nil {
		s.Requests = poll.Requests
		s.SourceCommit = result.SourceCommit
	}
	for _, r := range result.Rows {
		switch r.Issue {
		case catalog.Retry:
			s.Retry = append(s.Retry, r.Display.ID)
		case catalog.Changed:
			s.Changed = append(s.Changed, r.Display.ID)
		}
	}
	if batched && args[first] == changes && len(s.Changed) == first && len(s.Retry) == first {
		s.Boundaries, s.ManualReview, err = t.CheckBoundaries(ctx, poll, old)
		if err != nil {
			return nil, err
		}
		s.Requests = poll.Requests
	}
	return s, saveJSON(args[len(args)-one], result)
}
