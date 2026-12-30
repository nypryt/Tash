// Command installer is Tash's native, self-contained installer.
//
// One executable is built for each supported target and embeds the Tash
// binary, the embedded Terms & Conditions and documentation for that target.
// It requires accepting the Terms, installs the binary and docs, records the
// acceptance in config.json, sets TASH_HOME and PATH, and installs Tailscale
// and Go when they are missing (best effort).
package main

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed payload
var payloadFS embed.FS

var (
	version    = "dev"
	commit     = "dev"
	buildDate  = ""
	targetOS   = ""
	targetArch = ""
)

const (
	termsURL = "https://github.com/nypryt/Tash/blob/main/TERMS.md"
	repoURL  = "https://github.com/nypryt/Tash"
)

var errTermsDeclined = errors.New("installation cancelled: the Tash Terms & Conditions must be accepted")

type options struct {
	acceptTerms   bool
	skipTailscale bool
	skipGo        bool
	noTools       bool
	noPath        bool
	dir           string
	prefix        string
	home          string
	showVersion   bool
}

type installPlan struct {
	goos     string
	arch     string // release label: amd64, arm64, 386 or armv7
	binDir   string
	binPath  string
	docsDir  string
	tashHome string
	userHome string
}

func main() {
	code := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	if shouldPauseAtEnd() {
		fmt.Fprint(os.Stdout, "\nPress Enter to close...")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(code)
}

func usage() string {
	target := runtimeTarget()
	if stamped := stampedTarget(); stamped != "" {
		target = stamped
	}
	return fmt.Sprintf(`Tash %s installer (%s)

Usage:
  %s [options]

Options:
  --accept-terms       Accept the Tash Terms & Conditions without prompting
  --dir PATH           Install folder (Windows) or install prefix (Unix)
  --prefix PATH        Alias for --dir on Linux, macOS and FreeBSD
  --home PATH          Folder for TASH_HOME (config, plugins, stacks, NAS)
  --skip-tailscale     Do not install Tailscale when it is missing
  --skip-go            Do not install the Go toolchain when it is missing
  --no-tools           Do not check for or install Tailscale or Go
  --no-path            Do not add the install folder to PATH / shell profiles
  --version            Print the installer version and exit
  -h, --help           Show this help

Without --accept-terms the installer asks you to accept the Terms & Conditions
with a [y/N] prompt; an empty answer or anything other than an affirmative
response cancels before any change is made. The installer is self-contained:
Tash, the Terms & Conditions and
the documentation are embedded, and Tailscale and Go are installed when they
are missing (best effort) using the platform's package manager or official
downloads.

Project: %s
Terms:   %s
`, version, target, executableName(), repoURL, termsURL)
}

func executableName() string {
	if runtime.GOOS == "windows" {
		return "tash_<version>_windows_<arch>_setup.exe"
	}
	return "tash_<version>_<os>_<arch>_installer"
}

func runtimeTarget() string {
	return runtime.GOOS + "-" + archLabel(runtime.GOARCH)
}

func stampedTarget() string {
	if targetOS == "" && targetArch == "" {
		return ""
	}
	osName := targetOS
	if osName == "" {
		osName = runtime.GOOS
	}
	arch := targetArch
	if arch == "" {
		arch = archLabel(runtime.GOARCH)
	}
	return osName + "-" + arch
}

func archLabel(goarch string) string {
	if goarch == "arm" {
		return "armv7"
	}
	return goarch
}

func parseOptions(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("tash-installer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&o.acceptTerms, "accept-terms", false, "accept the Terms & Conditions non-interactively")
	fs.BoolVar(&o.skipTailscale, "skip-tailscale", false, "do not install Tailscale when missing")
	fs.BoolVar(&o.skipGo, "skip-go", false, "do not install Go when missing")
	fs.BoolVar(&o.noTools, "no-tools", false, "do not check for or install Tailscale or Go")
	fs.BoolVar(&o.noPath, "no-path", false, "do not edit PATH or shell profiles")
	fs.StringVar(&o.dir, "dir", "", "install folder or prefix")
	fs.StringVar(&o.prefix, "prefix", "", "alias for --dir on Unix")
	fs.StringVar(&o.home, "home", "", "folder for TASH_HOME")
	fs.BoolVar(&o.showVersion, "version", false, "print installer version and exit")
	fs.Usage = func() {}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return o, flag.ErrHelp
		}
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return o, nil
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, err := parseOptions(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, usage())
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "installer: %v\nTry --help for usage.\n", err)
		return 2
	}
	if opts.showVersion {
		fmt.Fprintf(stdout, "Tash installer %s (%s)\n", version, stampedTargetOrRuntime())
		return 0
	}
	if err := checkTargetStamp(); err != nil {
		fmt.Fprintf(stderr, "installer: %v\n", err)
		return 1
	}

	plan, err := makeInstallPlan(opts)
	if err != nil {
		fmt.Fprintf(stderr, "installer: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout)
	fmt.Fprintf(stdout, "Tash %s installer\n", version)
	fmt.Fprintf(stdout, "Nypr Studioz  ·  %s\n", repoURL)
	fmt.Fprintf(stdout, "Target: %s   Install: %s\n", plan.goos+"-"+plan.arch, plan.binDir)
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, "Tash is licensed under the LICENSE.md included with this installer and comes")
	fmt.Fprintln(stdout, "with Terms & Conditions that include a warranty disclaimer and a limitation of")
	fmt.Fprintln(stdout, "liability: Nypr Studioz, Opencode and Nypr are not responsible for damage")
	fmt.Fprintln(stdout, "arising from installing or using Tash.")
	fmt.Fprintf(stdout, "Read the full text: %s\n", termsURL)
	fmt.Fprintln(stdout, "It is also embedded in Tash: run 'tash terms' at any time.")
	fmt.Fprintln(stdout)

	// One shared buffered reader for every prompt so lines read ahead by one
	// answer are never lost before the next question.
	reader := bufio.NewReader(stdin)
	if err := acceptTermsWithReader(opts.acceptTerms, reader, stdout); err != nil {
		fmt.Fprintln(stdout, err.Error())
		return 1
	}
	fmt.Fprintln(stdout)

	// --- Install binary, docs and Terms acceptance -------------------------
	installedVersion, err := installFiles(plan, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "installer: %v\n", err)
		return 1
	}

	// --- Optional tools: Tailscale and Go -----------------------------------
	extraPath := installToolsWithReader(plan, opts, reader, stdout, stderr)

	// --- Environment: TASH_HOME and PATH ------------------------------------
	fmt.Fprintln(stdout)
	envSummary, err := applyUserEnvironment(plan, opts, extraPath, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "installer: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout)
	fmt.Fprintf(stdout, "%s is ready.\n", installedVersion)
	fmt.Fprintf(stdout, "  Binary:    %s\n", plan.binPath)
	fmt.Fprintf(stdout, "  Config:    %s\n", filepath.Join(plan.tashHome, "config.json"))
	fmt.Fprintf(stdout, "  TASH_HOME: %s\n", plan.tashHome)
	fmt.Fprintln(stdout, "  Terms:     accepted")
	if envSummary != "" {
		fmt.Fprintf(stdout, "  Profile:   %s\n", envSummary)
	}
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, "Open a new terminal, then run: tash        (or: tash --demo)")
	fmt.Fprintln(stdout, "Other commands: tash doctor · tash terms · tash version")
	return 0
}

func stampedTargetOrRuntime() string {
	if stamped := stampedTarget(); stamped != "" {
		return stamped
	}
	return runtimeTarget()
}

func checkTargetStamp() error {
	if targetOS != "" && targetOS != runtime.GOOS {
		return fmt.Errorf("this installer was built for %s but is running on %s", stampedTargetOrRuntime(), runtimeTarget())
	}
	if targetArch != "" && targetArch != archLabel(runtime.GOARCH) {
		return fmt.Errorf("this installer was built for %s but is running on %s", stampedTargetOrRuntime(), runtimeTarget())
	}
	return nil
}

func acceptTerms(accepted bool, stdin io.Reader, stdout io.Writer) error {
	return acceptTermsWithReader(accepted, bufio.NewReader(stdin), stdout)
}

func acceptTermsWithReader(accepted bool, r *bufio.Reader, stdout io.Writer) error {
	if accepted {
		fmt.Fprintln(stdout, "Terms accepted (--accept-terms).")
		return nil
	}
	fmt.Fprint(stdout, "Do you accept the Tash Terms & Conditions? [y/N]: ")
	line, err := r.ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return errTermsDeclined
	}
	if !termsAffirmative(line) {
		return errTermsDeclined
	}
	fmt.Fprintln(stdout, "Terms accepted.")
	return nil
}

// termsAffirmative reports whether a prompt answer accepts the Terms. The
// default is no: blanks, declines and any unrecognized answer cancel.
func termsAffirmative(answer string) bool {
	norm := strings.ToLower(strings.Join(strings.Fields(answer), " "))
	norm = strings.TrimRight(norm, ".!")
	switch norm {
	case "y", "ye", "yes", "yep", "yea", "yeah", "yup", "ya",
		"sure", "ok", "okay", "affirmative",
		"accept", "accepted", "agree", "agreed", "i agree", "i accept":
		return true
	}
	return false
}

func expandPath(p, userHome string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" {
		p = userHome
	} else if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		p = filepath.Join(userHome, p[2:])
	}
	p = os.ExpandEnv(p)
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

func makeInstallPlan(o options) (installPlan, error) {
	userHome, err := os.UserHomeDir()
	if err != nil || userHome == "" {
		userHome = os.Getenv("HOME")
	}
	if userHome == "" && runtime.GOOS == "windows" {
		userHome = os.Getenv("USERPROFILE")
	}
	if userHome == "" {
		return installPlan{}, errors.New("cannot determine your home folder; set HOME or pass --dir and --home")
	}
	userHome = filepath.Clean(userHome)

	goos := runtime.GOOS
	arch := archLabel(runtime.GOARCH)
	plan := installPlan{goos: goos, arch: arch, userHome: userHome}

	rawDir := strings.TrimSpace(o.dir)
	if rawDir == "" {
		rawDir = strings.TrimSpace(o.prefix)
	}
	rawHome := strings.TrimSpace(o.home)

	if goos == "windows" {
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(userHome, "AppData", "Local")
		}
		appData := os.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(userHome, "AppData", "Roaming")
		}
		if rawDir == "" {
			rawDir = filepath.Join(localAppData, "Programs", "Tash")
		}
		plan.binDir = expandPath(rawDir, userHome)
		plan.binPath = filepath.Join(plan.binDir, "tash.exe")
		plan.docsDir = plan.binDir

		homeValue := rawHome
		if homeValue == "" {
			homeValue = os.Getenv("TASH_HOME")
		}
		if homeValue == "" {
			homeValue = filepath.Join(appData, "Tash")
		}
		plan.tashHome = expandPath(homeValue, userHome)
		return plan, nil
	}

	prefix := rawDir
	if prefix == "" {
		prefix = filepath.Join(userHome, ".local")
	}
	prefix = expandPath(prefix, userHome)
	plan.binDir = filepath.Join(prefix, "bin")
	plan.binPath = filepath.Join(plan.binDir, "tash")
	plan.docsDir = filepath.Join(prefix, "share", "tash")

	homeValue := rawHome
	if homeValue == "" {
		homeValue = os.Getenv("TASH_HOME")
	}
	if homeValue == "" {
		if goos == "darwin" {
			homeValue = filepath.Join(userHome, "Library", "Application Support", "Tash")
		} else {
			xdg := os.Getenv("XDG_CONFIG_HOME")
			if xdg == "" {
				xdg = filepath.Join(userHome, ".config")
			}
			homeValue = filepath.Join(xdg, "Tash")
		}
	}
	plan.tashHome = expandPath(homeValue, userHome)
	return plan, nil
}

func payloadFile(name string) ([]byte, error) {
	b, err := payloadFS.ReadFile("payload/" + name)
	if err != nil {
		return nil, fmt.Errorf("installer payload is missing %s (build the installer with scripts/build.ps1 or scripts/build.sh): %w", name, err)
	}
	if len(b) == 0 {
		return nil, fmt.Errorf("installer payload %s is empty", name)
	}
	return b, nil
}

func installFiles(plan installPlan, stdout io.Writer) (string, error) {
	binName := "tash"
	if plan.goos == "windows" {
		binName = "tash.exe"
	}
	binData, err := payloadFile(binName)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(plan.binDir, 0o755); err != nil {
		return "", fmt.Errorf("create install folder: %w", err)
	}
	if err := os.MkdirAll(plan.docsDir, 0o755); err != nil {
		return "", fmt.Errorf("create docs folder: %w", err)
	}
	if err := os.MkdirAll(plan.tashHome, 0o700); err != nil {
		return "", fmt.Errorf("create TASH_HOME: %w", err)
	}

	fmt.Fprintf(stdout, "==> Installing Tash to %s\n", plan.binPath)
	if err := writeFileAtomic(plan.binPath, binData, 0o755); err != nil {
		return "", fmt.Errorf("install tash binary: %w", err)
	}
	for _, doc := range []string{"README.md", "LICENSE.md", "NOTICE", "TERMS.md"} {
		data, err := payloadFile(doc)
		if err != nil {
			return "", err
		}
		if err := writeFileAtomic(filepath.Join(plan.docsDir, doc), data, 0o644); err != nil {
			return "", fmt.Errorf("install %s: %w", doc, err)
		}
	}

	installed, err := runTash(plan, "version", "--short")
	if err != nil {
		return "", fmt.Errorf("installed binary did not run: %w", err)
	}
	installed = strings.TrimSpace(installed)
	if installed == "" {
		return "", errors.New("installed binary returned an empty version")
	}
	if version != "" && version != "dev" && !strings.Contains(installed, version) {
		return "", fmt.Errorf("installed binary reports %q, expected version %s", installed, version)
	}
	fmt.Fprintf(stdout, "    Installed: %s\n", installed)

	fmt.Fprintln(stdout, "==> Recording Terms acceptance")
	out, err := runTash(plan, "terms", "--accept")
	if err != nil {
		return "", fmt.Errorf("tash terms --accept failed: %w", err)
	}
	_ = out
	status, err := runTash(plan, "terms", "--json")
	if err != nil {
		return "", fmt.Errorf("tash terms --json failed: %w", err)
	}
	if err := verifyTermsAccepted([]byte(status)); err != nil {
		return "", fmt.Errorf("Terms acceptance was not saved to config.json: %w", err)
	}
	fmt.Fprintln(stdout, "    Terms & Conditions accepted and saved.")
	return installed, nil
}

func runTash(plan installPlan, args ...string) (string, error) {
	cmd := exec.Command(plan.binPath, args...)
	cmd.Env = withEnv(os.Environ(), "TASH_HOME", plan.tashHome)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(buf.String())
		if msg != "" {
			return "", fmt.Errorf("%v: %s", err, msg)
		}
		return "", err
	}
	return buf.String(), nil
}

func verifyTermsAccepted(data []byte) error {
	var status struct {
		Accepted     bool   `json:"accepted"`
		Version      string `json:"version"`
		TermsVersion string `json:"terms_version"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return fmt.Errorf("parse tash terms --json output: %w", err)
	}
	if !status.Accepted {
		return errors.New("config reports accepted=false")
	}
	return nil
}

func withEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if len(e) >= len(prefix) && strings.EqualFold(e[:len(prefix)], prefix) {
			continue
		}
		out = append(out, e)
	}
	return append(out, prefix+value)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tash-install-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Chmod works on Unix and is harmless on Windows; 0755 is needed for the
	// installed binary, 0644 for the docs.
	_ = os.Chmod(tmpName, mode)
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
