// Command release builds a local Windows distribution. It never uploads files.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const target = "windows-amd64"

type config struct {
	Name, Slug, Identifier, Version string
	Updates                         struct {
		GitHub, PublicKey string
		Deltas            int
	}
}

var stable = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func main() {
	out := flag.String("out", "build/release", "new directory for the release assets")
	signed := flag.Bool("signed", false, "require signed MyGo updates")
	tag := flag.String("tag", "", "require this tag to match mygo.json and build signed updates")
	flag.Parse()
	if err := build(*out, *signed || *tag != "", *tag); err != nil {
		log.Fatal(err)
	}
}

func build(out string, signed bool, tag string) error {
	var c config
	data, err := os.ReadFile("mygo.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return err
	}
	if !stable.MatchString(c.Version) || tag != "" && tag != "v"+c.Version {
		return fmt.Errorf("expected stable tag v%s from mygo.json, got %q", c.Version, tag)
	}
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return errors.New("run on Windows x64")
	}
	const secret = "MYGO_UPDATER_PRIVATE_KEY"
	key := os.Getenv(secret)
	if err := os.Unsetenv(secret); err != nil {
		return err
	}
	if signed && strings.TrimSpace(key) == "" {
		return errors.New("signed build requires MYGO_UPDATER_PRIVATE_KEY")
	}
	if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("choose a new output directory: %s", out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(out), ".package-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	dest := filepath.Join(work, "assets")
	if err := os.Mkdir(dest, 0755); err != nil {
		return err
	}
	version, err := exec.Command("go", "list", "-m", "-f", "{{.Version}}", "github.com/egoist/mygo").Output()
	if err != nil {
		return fmt.Errorf("resolve MyGo version: %w", err)
	}
	cmd := exec.Command("go", "run", "github.com/egoist/mygo/cmd/mygo@"+strings.TrimSpace(string(version)), "build", "-platform", "windows/amd64", "-o", work)
	if signed {
		cmd.Env = append(os.Environ(), secret+"="+strings.TrimSpace(key))
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	dir := filepath.Join(work, target)
	setup := c.Slug + "-setup-" + c.Version + "-amd64.exe"
	if err := os.Rename(filepath.Join(dir, setup), filepath.Join(dest, setup)); err != nil {
		return err
	}
	if signed {
		if err := c.collectUpdates(dir, dest); err != nil {
			return err
		}
	}
	// The updater owns only the entries in .mygo-files. Keep the list in
	// the ZIP too, and leave the installer and update archives outside it.
	list, err := os.ReadFile(filepath.Join(dir, ".mygo-files"))
	if err != nil {
		return err
	}
	desktop := filepath.Join(work, "desktop", c.Slug)
	if err := os.MkdirAll(desktop, 0755); err != nil {
		return err
	}
	for _, name := range strings.Split(strings.TrimSpace(string(list))+"\n.mygo-files", "\n") {
		name = strings.TrimSuffix(name, "\r")
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(desktop, name)); err != nil {
			return err
		}
	}
	suffix := "-" + c.Version + "-" + target + ".zip"
	if err := pack(desktop, filepath.Join(dest, c.Slug+suffix)); err != nil {
		return err
	}
	cli := filepath.Join(work, "cli", c.Slug+"-cli")
	if err := os.MkdirAll(cli, 0755); err != nil {
		return err
	}
	cmd = exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", filepath.Join(cli, c.Slug+"-cli.exe"), "./cmd/cli")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	for _, name := range []string{"licenses", "THIRD_PARTY_NOTICES.md"} {
		if err := os.Rename(filepath.Join(desktop, name), filepath.Join(cli, name)); err != nil {
			return err
		}
	}
	if err := pack(cli, filepath.Join(dest, c.Slug+"-cli"+suffix)); err != nil {
		return err
	}
	if err := checksums(dest); err != nil {
		return err
	}
	return os.Rename(dest, out)
}

func pack(dir, dest string) (err error) {
	license, err := os.ReadFile("LICENSE")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), license, 0644); err != nil {
		return err
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	z := zip.NewWriter(f)
	defer func() { err = errors.Join(err, z.Close()) }()
	return z.AddFS(os.DirFS(filepath.Dir(dir)))
}

func checksums(dir string) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var sums strings.Builder
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), f.Name())
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0644)
}
