package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
)

const (
	addTestURL        = "https://github.com/example-owner/editor"
	addTestForeign    = "https://example.org/logo.png"
	addTestIcon       = "https://github.com/example-owner/editor/blob/main/icon.png"
	addTestTree       = "registry"
	addTestLabel      = "Editor"
	addTestTags       = "editor, tools, editor"
	addTestCategory   = "development"
	addTestBad        = "unknown-choice"
	addTestCancel     = "n\n"
	addTestLine       = "\n"
	addTestFirst      = "1"
	addTestSecond     = "2"
	addTestIndex      = "#1"
	addTestMarker     = "REVIEW_DUMMY"
	addTestQuery      = "?token=" + addTestMarker
	addTestUserURL    = "https://" + addTestMarker + "@github.com/example-owner/editor/blob/main/icon.png"
	addTestFlag       = "--"
	addTestArgs       = addTestFlag + addCategory
	addTestYes        = addTestFlag + addYes
	addTestBrowse     = addTestFlag + addBrowse
	addTestRoot       = addTestFlag + addTree
	addTestProfiles   = addTestFlag + addProfiles
	addTestHelp       = "--help"
	addTestIssueBody  = "### GitHub 仓库地址\n\n" + addTestURL
	addTestIssueTitle = "[收录] editor"
	addTestWait       = three * time.Second
	addTestEditStart  = addEdit + addTestLine
	addTestBlankEdit  = addTestEditStart + addTestLine + addTestLine + addTestLine + addTestLine + addTestLine + addTestLine
	addTestClearEdit  = addTestEditStart + addTestLine + addTestLine + dash + addTestLine + dash + addTestLine + dash + addTestLine + addTestLine
	addTestEdit       = addEdit + addTestLine + addTestCategory + addTestLine + addTestLabel + addTestLine + addTestLine + addTestTags + addTestLine + addTestIcon + addTestLine + addTestFirst + addTestLine + addAccept + addTestLine
)

func addFixture(t *testing.T, browse bool) (catalog.Tree, addOptions, catalog.DiscoveryRow) {
	t.Helper()
	tree, err := catalog.ReadTree(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), addTestTree)
	if err = tree.ExportDirectory(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	req, err := readFile(discoveryInputFile, catalog.ReadDiscovery)
	if err != nil {
		t.Fatal(err)
	}
	req.Browse = browse
	report, _, err := tree.Discover(t.Context(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tree, addOptions{tree: dir, repo: addTestURL, category: req.Category, browse: browse}, report.Rows[first]
}

type addBlockingReader struct {
	started chan struct{}
	release chan struct{}
}

func (r addBlockingReader) Read([]byte) (int, error) {
	close(r.started)
	<-r.release
	return first, io.EOF
}

func TestAddCancelDuringInput(t *testing.T) {
	tree, o, row := addFixture(t, false)
	for _, tc := range []struct{ label, prefix string }{
		{addAccept, empty}, {addCategory, addTestEditStart}, {addName, addTestEditStart + addTestLine},
	} {
		t.Run(tc.label, func(t *testing.T) {
			prefix := tc.prefix
			input := addBlockingReader{make(chan struct{}), make(chan struct{})}
			defer close(input.release)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			finished := make(chan error, one)
			go func() {
				_, err := confirmAdd(ctx, o, tree, row, io.MultiReader(strings.NewReader(prefix), input), io.Discard)
				finished <- err
			}()
			select {
			case <-input.started:
				cancel()
			case err := <-finished:
				t.Fatal(prefix, err)
			case <-time.After(addTestWait):
				t.Fatal(prefix)
			}
			select {
			case err := <-finished:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(prefix, err)
				}
			case <-time.After(addTestWait):
				t.Fatal(addCancelled)
			}
			if _, err := os.Stat(filepath.Join(o.tree, discoveryTestPackage)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		})
	}
}

func TestAddPrivateURLsStayOutOfDiagnostics(t *testing.T) {
	tree, o, row := addFixture(t, false)
	var output bytes.Buffer
	check := func(err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), addTestMarker) || strings.Contains(output.String(), addTestMarker) {
			t.Error(addTestMarker)
		}
		if _, statErr := os.Stat(filepath.Join(o.tree, discoveryTestPackage)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatal(statErr)
		}
		output.Reset()
	}
	_, err := addCommand(t.Context(), []string{addTestURL + addTestQuery, addTestRoot, o.tree, addTestArgs, addTestCategory, addTestYes}, strings.NewReader(empty), &output)
	check(err)
	for _, address := range []string{addTestIcon + addTestQuery, addTestUserURL} {
		o.icon, o.yes = address, true
		_, err = confirmAdd(t.Context(), o, tree, row, strings.NewReader(empty), &output)
		check(err)
		o.icon, o.yes = empty, false
		edit := strings.Replace(addTestEdit, addTestIcon, address, one)
		_, err = confirmAdd(t.Context(), o, tree, row, strings.NewReader(edit), &output)
		check(err)
	}
}

func TestAddNumericCategory(t *testing.T) {
	categories := []catalog.Category{{ID: addTestCategory, Name: addTestLabel}, {ID: addTestFirst, Name: addTestTree}}
	for _, tc := range []struct{ input, current, want string }{
		{empty, addTestFirst, addTestFirst},
		{addTestFirst, empty, addTestFirst},
		{addTestIndex, addTestFirst, addTestCategory},
		{addTestSecond, empty, addTestFirst},
	} {
		ui := addPromptIO{ctx: t.Context(), reader: bufio.NewScanner(strings.NewReader(tc.input + addTestLine)), out: io.Discard}
		if got, err := ui.category(categories, tc.current); err != nil || got != tc.want {
			t.Error(tc, got, err)
		}
	}
}

func TestAddClearOptionalFields(t *testing.T) {
	for _, edit := range []string{addTestBlankEdit, addTestClearEdit} {
		tree, o, row := addFixture(t, false)
		o.icon, o.tags, o.description = addTestIcon, addTestTags, addTestLabel
		_, err := confirmAdd(t.Context(), o, tree, row, strings.NewReader(edit+addAccept+addTestLine), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(o.tree, discoveryTestPackage))
		if err != nil {
			t.Fatal(err)
		}
		got, err := catalog.ParsePackage(data)
		if err != nil {
			t.Fatal(err)
		}
		if edit == addTestClearEdit {
			if got.IconURL != empty || got.Description != empty || len(got.Tags) != first {
				t.Fatal(got)
			}
		} else if got.IconURL != addTestIcon || got.Description != addTestLabel || len(got.Tags) != two {
			t.Fatal(got)
		}
	}
}

func TestAddInteractive(t *testing.T) {
	tree, o, row := addFixture(t, false)
	o.pr = true
	var preview bytes.Buffer
	result, err := confirmAdd(t.Context(), o, tree, row, strings.NewReader(addTestEdit), &preview)
	if err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(result.(addResult).Issue)
	if err != nil || !strings.HasPrefix(link.String(), addIssuePage) || link.Query().Get(addIssueBody) != addTestIssueBody || link.Query().Get(addIssueTitle) != addTestIssueTitle || len(link.Query()) != two {
		t.Fatal(result, err)
	}
	if len(row.Reviews) < four || !strings.Contains(preview.String(), row.Reviews[first].Tag) || !strings.Contains(preview.String(), row.Reviews[three].Hits[first]) {
		t.Fatal(preview.String())
	}
	target := filepath.Join(o.tree, discoveryTestPackage)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	p, err := catalog.ParsePackage(data)
	if err != nil || p.Name != addTestLabel || p.IconURL != addTestIcon || len(p.Tags) != two || len(p.Profiles) != one || p.Category != addTestCategory {
		t.Fatal(p, err)
	}
	if _, err = inspect(o.tree); err != nil {
		t.Fatal(err)
	}
	o.yes = true
	if _, err = confirmAdd(t.Context(), o, tree, row, strings.NewReader(empty), io.Discard); err == nil {
		t.Fatal(target)
	}
	after, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatal(target, err)
	}
}

func TestAddDeclinesUnsafeOrIncompleteDraft(t *testing.T) {
	tree, original, sample := addFixture(t, false)
	for _, tc := range []struct {
		input, icon, profile string
		status               catalog.Decision
		cancel               bool
	}{
		{addTestCancel, empty, empty, catalog.Eligible, false},
		{empty, empty, empty, catalog.Eligible, false},
		{addAccept, addTestForeign, empty, catalog.Eligible, false},
		{addAccept, empty, addTestBad, catalog.Eligible, false},
		{addAccept, empty, empty, catalog.Existing, false},
		{addAccept, empty, empty, catalog.Deferred, false},
		{addAccept, empty, empty, catalog.Manual, false},
		{addAccept, empty, empty, catalog.Eligible, true},
	} {
		o, row := original, sample
		o.icon, o.profiles = tc.icon, tc.profile
		row.Status = tc.status
		if tc.status != catalog.Eligible {
			row.Body = nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		if tc.cancel {
			cancel()
		}
		_, err := confirmAdd(ctx, o, tree, row, strings.NewReader(tc.input), io.Discard)
		cancel()
		if err == nil {
			t.Fatal(tc)
		}
		if _, err = os.Stat(filepath.Join(o.tree, discoveryTestPackage)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(tc, err)
		}
	}
}

func TestAddBrowseAndArguments(t *testing.T) {
	tree, original, row := addFixture(t, true)
	o, err := parseAdd([]string{addTestURL, addTestRoot, original.tree, addTestArgs, addTestCategory, addTestYes, addTestBrowse}, io.Discard)
	if err != nil || !o.browse || !o.yes || o.repo != addTestURL {
		t.Fatal(o, err)
	}
	if _, err = confirmAdd(t.Context(), o, tree, row, strings.NewReader(empty), io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(o.tree, discoveryTestPackage))
	if err != nil {
		t.Fatal(err)
	}
	p, err := catalog.ParsePackage(data)
	if err != nil || len(p.Profiles) != first {
		t.Fatal(p, err)
	}
	for _, args := range [][]string{nil, {addTestURL, addTestURL}, {addTestBrowse, addTestProfiles, addTestFirst, addTestURL}, {addTestURL, addTestRoot, original.tree, addTestYes}, {addTestURL, addTestRoot, original.tree, addTestArgs, addTestBad}} {
		if _, err = addCommand(t.Context(), args, strings.NewReader(empty), io.Discard); err == nil {
			t.Fatal(args)
		}
	}
	if _, err = addCommand(t.Context(), []string{addTestHelp}, strings.NewReader(empty), io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Fatal(err)
	}
}
