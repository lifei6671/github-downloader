// Command release builds a local Windows or macOS distribution. It never uploads files.
package main

import (
	"archive/zip"
	"bytes"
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

	"github.com/lifei6671/github-downloader/internal/app"
)

const updaterPrivateKeyEnv = "MYGO_UPDATER_PRIVATE_KEY"
const oauthPackagePrefix = "github.com/lifei6671/github-downloader/internal/auth/github."

const (
	windowsTarget = "windows-amd64"
	macTarget     = "darwin-universal"
)

type config struct {
	Name, Slug, Identifier, Version string
	Updates                         struct {
		GitHub, PublicKey, Changelog string
		Deltas                       int
	}
	summary, fullNotes string
}

var stable = regexp.MustCompile(stableVersionPattern)

func main() {
	out := flag.String(outFlag, defaultOutput, outHelp)
	signed := flag.Bool(signedFlag, false, signedHelp)
	tag := flag.String(tagFlag, emptyString, tagHelp)
	prepare := flag.String(prepareMarketFlag, emptyString, prepareMarketHelp)
	market := flag.String(marketFlag, emptyString, marketHelp)
	notes := flag.Bool(notesFlag, false, notesHelp)
	flag.Parse()
	if *prepare != emptyString {
		if err := prepareMarket(*prepare); err != nil {
			log.Fatal(err)
		}
		return
	}
	c, err := releaseConfig(emptyString, *tag)
	if err != nil {
		log.Fatal(err)
	}
	if *notes {
		fmt.Println(c.fullNotes)
		return
	}
	if err := c.build(*out, *signed || *tag != emptyString, *tag, *market); err != nil {
		log.Fatal(err)
	}
}

func releaseConfig(root, tag string) (config, error) {
	var c config
	data, err := os.ReadFile(filepath.Join(root, configFile))
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, err
	}
	if !stable.MatchString(c.Version) || tag != emptyString && tag != versionPrefix+c.Version {
		return c, fmt.Errorf(errTagFormat, c.Version, tag)
	}
	if c.Updates.Changelog != summaryFile {
		return c, fmt.Errorf(errSummaryPath, summaryFile)
	}
	c.summary, err = versionNotes(filepath.Join(root, c.Updates.Changelog), c.Version)
	if err != nil {
		return c, err
	}
	c.fullNotes, err = versionNotes(filepath.Join(root, changelogFile), c.Version)
	return c, err
}

func (c config) build(out string, signed bool, tag, market string) error {
	target := runtime.GOOS + hyphen + runtime.GOARCH
	switch target {
	case windowsTarget:
	case darwinARM64, darwinAMD64:
		target = macTarget
	default:
		return errors.New(errPlatform)
	}
	key := os.Getenv(updaterPrivateKeyEnv)
	if err := os.Unsetenv(updaterPrivateKeyEnv); err != nil {
		return err
	}
	if signed && strings.TrimSpace(key) == emptyString {
		return errors.New(errSigningKey)
	}
	id, oauthSecret := os.Getenv(clientIDEnv), os.Getenv(clientSecretEnv)
	for _, name := range []string{clientIDEnv, clientSecretEnv, ldflagsEnv} {
		if err := os.Unsetenv(name); err != nil {
			return err
		}
	}
	var flags string
	var err error
	if tag != emptyString {
		flags, err = oauthFlags(id, oauthSecret)
		if err != nil {
			return err
		}
	}
	if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf(errOutputFormat, out)
	}
	if err := os.MkdirAll(filepath.Dir(out), releaseDirMode); err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(out), packageTempPrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	dest := filepath.Join(work, assetsDir)
	if err := os.Mkdir(dest, releaseDirMode); err != nil {
		return err
	}
	version, err := exec.Command(goCommand, listCommand, moduleFlag, formatFlag, versionTemplate, mygoModule).Output()
	if err != nil {
		return fmt.Errorf(errGoVersionFormat, err)
	}
	cmd := exec.Command(goCommand, runCommand, mygoCommand+strings.TrimSpace(string(version)), buildCommand, platformFlag, strings.Replace(target, hyphen, slash, firstReplacement), outputFlag, work)
	if signed {
		cmd.Env = append(os.Environ(), updaterPrivateKeyEnv+equals+strings.TrimSpace(key))
	}
	if flags != emptyString {
		cmd.Env = append(cmd.Env, ldflagsPrefix+flags)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	seed, err := marketSnapshot(market)
	if err != nil {
		return err
	}
	staged := filepath.Join(commandDir, desktopDir, app.MarketSeedFile)
	if err = writeSnapshot(staged, seed); err != nil {
		return err
	}
	if err = errors.Join(cmd.Run(), os.Remove(staged)); err != nil {
		return err
	}
	dir := filepath.Join(work, target)
	exe := filepath.Join(dir, c.Name+exeSuffix)
	if target == macTarget {
		exe = filepath.Join(dir, c.Name+appSuffix, contentsDir, macOSDir, c.Name)
	}
	binary, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	if !bytes.Contains(binary, seed) {
		return errors.New(errMissingMarket)
	}
	if flags != emptyString {
		if !bytes.Contains(binary, []byte(id)) || !bytes.Contains(binary, []byte(oauthSecret)) || bytes.Contains(binary, []byte(localOAuthFile)) {
			return errors.New(errDesktopOAuth)
		}
	}
	setup := c.Slug + setupSeparator + c.Version + setupSuffix
	if target == macTarget {
		setup = c.Slug + hyphen + c.Version + dmgSuffix
	}
	if err := os.Rename(filepath.Join(dir, setup), filepath.Join(dest, setup)); err != nil {
		return err
	}
	if signed {
		if err := c.collectUpdates(dir, dest, target); err != nil {
			return err
		}
	}
	suffix := hyphen + c.Version + hyphen + target + zipSuffix
	resources := filepath.Join(dir, c.Name+appSuffix, contentsDir, resourcesDir)
	if target == windowsTarget {
		resources, err = c.packWindowsDesktop(dir, work, filepath.Join(dest, c.Slug+suffix))
		if err != nil {
			return err
		}
	}
	cli := filepath.Join(work, cliDir, c.Slug+cliSuffix)
	if err := os.MkdirAll(cli, releaseDirMode); err != nil {
		return err
	}
	if err := buildCLIWithRelays(work, filepath.Join(cli, c.Slug+cliSuffix), target, seed); err != nil {
		return err
	}
	for _, name := range []string{licensesDir, noticesFile} {
		if err := os.Rename(filepath.Join(resources, name), filepath.Join(cli, name)); err != nil {
			return err
		}
	}
	if err := pack(cli, filepath.Join(dest, c.Slug+cliSuffix+suffix)); err != nil {
		return err
	}
	if err := checksums(dest); err != nil {
		return err
	}
	return os.Rename(dest, out)
}

// MyGo passes these values to the Go linker. Reject delimiters before
// constructing flags and never include either input in diagnostics.
func oauthFlags(id, secret string) (string, error) {
	value := regexp.MustCompile(oauthPattern)
	if !value.MatchString(id) || !value.MatchString(secret) {
		return emptyString, errors.New(errOAuth)
	}
	return linkerSetFlag + oauthPackagePrefix + clientIDAssignment + id + linkerSetNext + oauthPackagePrefix + clientSecretAssignment + secret, nil
}

func (c config) packWindowsDesktop(dir, work, dest string) (string, error) {
	// The updater owns only the entries in .mygo-files. Keep the list in
	// the ZIP too, and leave the installer and update archives outside it.
	list, err := os.ReadFile(filepath.Join(dir, fileListName))
	if err != nil {
		return emptyString, err
	}
	desktop := filepath.Join(work, desktopDir, c.Slug)
	if err := os.MkdirAll(desktop, releaseDirMode); err != nil {
		return emptyString, err
	}
	for _, name := range strings.Split(strings.TrimSpace(string(list))+fileListLine, newline) {
		name = strings.TrimSuffix(name, carriageReturn)
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(desktop, name)); err != nil {
			return emptyString, err
		}
	}
	if err := pack(desktop, dest); err != nil {
		return emptyString, err
	}
	return desktop, nil
}

func buildCLI(work, path, target string) error {
	build := func(arch, out string) error {
		cmd := exec.Command(goCommand, buildCommand, trimPathFlag, cliLinkFlags, outputFlag, out, cliPackage)
		cmd.Env = append(os.Environ(), architecturePrefix+arch)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}
	if target == windowsTarget {
		return build(amd64, path+exeSuffix)
	}
	arm, intel := filepath.Join(work, armCLIFilename), filepath.Join(work, intelCLIFilename)
	if err := build(arm64, arm); err != nil {
		return err
	}
	if err := build(amd64, intel); err != nil {
		return err
	}
	if out, err := exec.Command(lipoCommand, createFlag, arm, intel, lipoOutputFlag, path).CombinedOutput(); err != nil {
		return fmt.Errorf(errCombineFormat, err, out)
	}
	if out, err := exec.Command(signCommand, forceFlag, signFlag, hyphen, path).CombinedOutput(); err != nil {
		return fmt.Errorf(errSignFormat, err, out)
	}
	return nil
}

func pack(dir, dest string) (err error) {
	license, err := os.ReadFile(licenseFile)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, licenseFile), license, releaseFileMode); err != nil {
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
		fmt.Fprintf(&sums, checksumFormat, sha256.Sum256(b), f.Name())
	}
	return os.WriteFile(filepath.Join(dir, checksumFile), []byte(sums.String()), releaseFileMode)
}

const (
	amd64                  = "amd64"
	appSuffix              = ".app"
	architecturePrefix     = "GOARCH="
	arm64                  = "arm64"
	armCLIFilename         = "cli-arm64"
	assetsDir              = "assets"
	buildCommand           = "build"
	carriageReturn         = "\r"
	checksumFile           = "SHA256SUMS"
	checksumFormat         = "%x  %s\n"
	cliDir                 = "cli"
	cliLinkFlags           = "-ldflags=-s -w"
	cliPackage             = "./cmd/cli"
	cliSuffix              = "-cli"
	clientIDAssignment     = "clientID="
	clientIDEnv            = "OAUTH_CLIENT_ID"
	clientSecretAssignment = "clientSecret="
	clientSecretEnv        = "OAUTH_CLIENT_SECRET"
	configFile             = "mygo.json"
	contentsDir            = "Contents"
	createFlag             = "-create"
	darwinAMD64            = "darwin-amd64"
	darwinARM64            = "darwin-arm64"
	defaultOutput          = "build/release"
	desktopDir             = "desktop"
	dmgSuffix              = ".dmg"
	emptyString            = ""
	equals                 = "="
	errCombineFormat       = "combine CLI: %w: %s"
	errDesktopOAuth        = "desktop OAuth configuration verification failed"
	errGoVersionFormat     = "resolve MyGo version: %w"
	errOAuth               = "tagged release requires valid OAUTH_CLIENT_ID and OAUTH_CLIENT_SECRET"
	errOutputFormat        = "choose a new output directory: %s"
	errPlatform            = "run on Windows x64 or macOS arm64/amd64"
	errSignFormat          = "sign CLI: %w: %s"
	errSigningKey          = "signed build requires MYGO_UPDATER_PRIVATE_KEY"
	errTagFormat           = "expected stable tag v%s from mygo.json, got %q"
	exeSuffix              = ".exe"
	fileListLine           = "\n.mygo-files"
	fileListName           = ".mygo-files"
	firstReplacement       = 1
	forceFlag              = "--force"
	formatFlag             = "-f"
	goCommand              = "go"
	hyphen                 = "-"
	intelCLIFilename       = "cli-amd64"
	ldflagsEnv             = "MYGO_LDFLAGS"
	ldflagsPrefix          = "MYGO_LDFLAGS="
	licenseFile            = "LICENSE"
	licensesDir            = "licenses"
	linkerSetFlag          = "-X "
	linkerSetNext          = " -X "
	lipoCommand            = "lipo"
	lipoOutputFlag         = "-output"
	listCommand            = "list"
	localOAuthFile         = ".github-oauth.local.json"
	macOSDir               = "MacOS"
	moduleFlag             = "-m"
	mygoCommand            = "github.com/egoist/mygo/cmd/mygo@"
	mygoModule             = "github.com/egoist/mygo"
	newline                = "\n"
	noticesFile            = "THIRD_PARTY_NOTICES.md"
	oauthPattern           = `^[A-Za-z0-9_-]{16,128}$`
	outFlag                = "out"
	outHelp                = "new directory for the release assets"
	outputFlag             = "-o"
	packageTempPrefix      = ".package-"
	platformFlag           = "-platform"
	releaseDirMode         = 0755
	releaseFileMode        = 0644
	resourcesDir           = "Resources"
	runCommand             = "run"
	setupSeparator         = "-setup-"
	setupSuffix            = "-amd64.exe"
	signCommand            = "codesign"
	signFlag               = "--sign"
	signedFlag             = "signed"
	signedHelp             = "require signed MyGo updates"
	slash                  = "/"
	stableVersionPattern   = `^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`
	tagFlag                = "tag"
	tagHelp                = "require this tag to match mygo.json and build signed updates"
	trimPathFlag           = "-trimpath"
	versionPrefix          = "v"
	versionTemplate        = "{{.Version}}"
	zipSuffix              = ".zip"
)
