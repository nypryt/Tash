// Command tash is the Tash terminal dashboard and its companion CLI.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/legal"
	"tash.dev/tash/internal/ui"
	"tash.dev/tash/internal/version"
)

const usageText = `Tash — your network, at a glance.

Usage:
  tash [flags]                     Launch the interactive dashboard
  tash render [flags]              Render one dashboard frame to stdout
  tash doctor [flags]              Check config, tools and platform readiness
  tash catalog <command> ...       Browse, install and uninstall catalog apps
  tash net <command> ...           Tashnet peers, messages, files and agent
  tash nas <command> ...           Browse and manage the Tashnet NAS
  tash plugins <command> ...       List, run and scaffold plugins
  tash config <command> ...        Show, validate, back up or locate config
  tash update [flags]              Check, download, upgrade or downgrade Tash source
  tash webterm [flags]             Serve a browser terminal over Tailscale (port 9090)
  tash terms [flags]               Read and accept the Terms & Conditions
  tash version [flags]             Print version information

Dashboard flags:
  --demo              Run with realistic simulated data (no system calls)
  --config PATH       Use a specific config.json instead of the default
  --theme NAME        Start with a theme for this session
  --ascii             Force ASCII-only symbols
  --compact           Use compact panel padding
  --no-borders        Disable panel borders

Run "tash <command> --help" for command-specific flags and examples.
`

const tuiUsage = `Usage: tash [flags]

Launch the full-screen interactive dashboard. Press ? inside Tash for the full
key map, : for the command palette, and q to quit.
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return runTUI(nil)
	}
	cmd := args[0]
	switch cmd {
	case "-h", "--help", "help":
		fmt.Print(usageText)
		return 0
	case "-v", "--version":
		return runVersion(args[1:])
	case "version":
		return runVersion(args[1:])
	case "render":
		return cmdRender(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "net", "tashnet":
		if code, ok := requireTermsAcceptance(args[1:]); !ok {
			return code
		}
		return cmdNet(args[1:])
	case "nas", "storage":
		if code, ok := requireTermsAcceptance(args[1:]); !ok {
			return code
		}
		return cmdNAS(args[1:])
	case "catalog", "apps":
		if code, ok := requireTermsAcceptance(args[1:]); !ok {
			return code
		}
		return cmdCatalog(args[1:])
	case "plugins", "plugin":
		if code, ok := requireTermsAcceptance(args[1:]); !ok {
			return code
		}
		return cmdPlugins(args[1:])
	case "config":
		return cmdConfig(args[1:])
	case "update", "upgrade", "downgrade":
		return cmdUpdate(args[1:])
	case "webterm", "web-term":
		return cmdWebTerm(args[1:])
	case "terms", "terms-conditions", "legal":
		return cmdTerms(args[1:])
	}
	if strings.HasPrefix(cmd, "-") {
		return runTUI(args)
	}
	fmt.Fprintf(os.Stderr, "tash: unknown command %q\n\n%s", cmd, usageText)
	return 2
}

func runVersion(args []string) int {
	fs := flag.NewFlagSet("tash version", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash version [--short|--json]")
		fmt.Fprintln(os.Stderr, "\nPrint version, commit, build date and platform.")
	}
	short := fs.Bool("short", false, "print only the short version line")
	asJSON := fs.Bool("json", false, "print version metadata as JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if *asJSON {
		out := map[string]any{
			"app":           version.AppName,
			"version":       version.Version,
			"codename":      version.Codename,
			"tagline":       version.Tagline,
			"commit":        version.Commit,
			"built":         version.Date,
			"go":            runtime.Version(),
			"os":            runtime.GOOS,
			"arch":          runtime.GOARCH,
			"protocol":      version.Protocol,
			"tashnet":       version.TashnetTag,
			"company":       version.Company,
			"owner":         version.Company,
			"creators":      version.Creators(),
			"license":       version.License,
			"license_name":  version.LicenseName,
			"terms_version": version.TermsVer,
			"terms":         legal.Version,
			"copyright":     version.Copyright,
			"repo":          version.RepoURL,
			"docs":          version.DocsURL,
		}
		return printJSON(out)
	}
	if *short {
		fmt.Println(version.Short())
		return 0
	}
	fmt.Println(version.Full())
	fmt.Println(version.Tagline)
	fmt.Println()
	fmt.Printf("Owner:     %s\n", version.Company)
	fmt.Printf("Creators:  %s\n", version.CreatorsLine())
	fmt.Printf("Commit:    %s\n", version.Commit)
	fmt.Printf("Built:     %s\n", version.Date)
	fmt.Printf("Protocol:  Tashnet protocol v%d\n", version.Protocol)
	fmt.Printf("License:   %s (%s)\n", version.LicenseName, version.License)
	fmt.Printf("Terms:     v%s (run \"tash terms\" to read them)\n", version.TermsVer)
	fmt.Printf("Repo:      %s\n", version.RepoURL)
	fmt.Printf("Docs:      %s\n", version.DocsURL)
	fmt.Println(version.Copyright)
	return 0
}

func tuiFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("tash", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, tuiUsage)
		fs.PrintDefaults()
	}
	return fs
}

func runTUI(args []string) int {
	fs := tuiFlagSet()
	demoMode := fs.Bool("demo", false, "run with realistic simulated data")
	cfgPath := fs.String("config", "", "path to config.json (default: user config dir)")
	theme := fs.String("theme", "", "theme for this session")
	ascii := fs.Bool("ascii", false, "force ASCII-only symbols")
	compact := fs.Bool("compact", false, "use compact panel padding")
	noBorders := fs.Bool("no-borders", false, "disable panel borders")
	shortVersion := fs.Bool("version", false, "print version and exit")
	fs.BoolVar(shortVersion, "v", false, "print version and exit")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if *shortVersion {
		return runVersion(nil)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "tash: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	cfg, path, err := loadConfig(*cfgPath, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash:", err)
		return 1
	}
	// The Terms & Conditions must be accepted before the dashboard is used.
	if !cfg.HasAcceptedTerms(legal.Version) {
		accepted, terr := ui.RunTerms(cfg, path)
		if terr != nil {
			fmt.Fprintln(os.Stderr, "tash:", terr)
			return 1
		}
		if !accepted {
			fmt.Fprintln(os.Stderr, "tash: the Tash Terms & Conditions must be accepted before using Tash.")
			fmt.Fprintln(os.Stderr, "Run `tash terms` to read them, then `tash terms --accept` or launch `tash` again to accept.")
			return 1
		}
	}
	if err := applyOverrides(&cfg, *theme, *ascii, *compact, *noBorders); err != nil {
		fmt.Fprintln(os.Stderr, "tash:", err)
		return 2
	}
	if !*demoMode {
		syncCtx, stopSync := context.WithCancel(context.Background())
		defer stopSync()
		go autoSync(syncCtx, path)
	}
	if err := ui.Run(cfg, path, *demoMode); err != nil {
		fmt.Fprintln(os.Stderr, "tash:", err)
		return 1
	}
	return 0
}

// Shared helpers --------------------------------------------------------------

func flagExit(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}

// parseFlags parses args like fs.Parse but also accepts flags placed after
// positional arguments (for example `tash catalog install jellyfin --yes`).
// The standard flag package stops at the first non-flag argument, which is
// surprising for command lines shown in the help text.
func parseFlags(fs *flag.FlagSet, args []string) error {
	var flags, positional []string
	passedDashDash := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			passedDashDash = len(positional) > 0
			break
		}
		if len(arg) > 1 && arg[0] == '-' {
			flags = append(flags, arg)
			name := strings.TrimLeft(arg, "-")
			if strings.Contains(name, "=") {
				continue
			}
			f := fs.Lookup(name)
			if f == nil {
				continue // let fs.Parse report the unknown flag
			}
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
				continue
			}
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positional = append(positional, arg)
	}
	if passedDashDash {
		flags = append(flags, "--")
	}
	return fs.Parse(append(flags, positional...))
}

func resolveConfigPath(path string) (string, error) {
	if strings.TrimSpace(path) != "" {
		return path, nil
	}
	return config.DefaultPath()
}

// loadConfig loads the config from path (or the default location). When create
// is false a missing file is not written; defaults are returned instead.
func loadConfig(path string, create bool) (config.Config, string, error) {
	resolved, err := resolveConfigPath(path)
	if err != nil {
		return config.Default(), "", err
	}
	if create {
		return config.Load(resolved)
	}
	if _, err := os.Stat(resolved); err == nil {
		return config.Load(resolved)
	} else if !os.IsNotExist(err) {
		cfg := config.Default()
		cfg.Validate()
		return cfg, resolved, err
	}
	cfg := config.Default()
	cfg.Validate()
	return cfg, resolved, nil
}

func validThemeName(name string) bool {
	return config.IsValidTheme(name)
}

func availableThemes() []string {
	out := append([]string{}, config.Themes...)
	out = append(out, config.CustomThemeNames()...)
	return out
}

func applyOverrides(cfg *config.Config, theme string, ascii, compact, noBorders bool) error {
	if theme = strings.TrimSpace(strings.ToLower(theme)); theme != "" {
		if !validThemeName(theme) {
			return fmt.Errorf("unknown theme %q (available: %s)", theme, strings.Join(availableThemes(), ", "))
		}
		cfg.Theme = theme
	}
	if ascii {
		cfg.UseUnicode = false
	}
	if compact {
		cfg.Compact = true
	}
	if noBorders {
		cfg.ShowBorders = false
	}
	cfg.Validate()
	return nil
}

func saveConfig(path string, cfg config.Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return config.SaveTo(path, cfg)
}

func printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash: encode json:", err)
		return 1
	}
	fmt.Println(string(b))
	return 0
}

// confirmPrompt asks a yes/no question when assumeYes is false. The default
// answer is always no so a stray Enter never installs or removes anything.
func confirmPrompt(prompt string, assumeYes bool) bool {
	if assumeYes {
		return true
	}
	fmt.Fprintf(os.Stderr, "%s [y/N]: ", prompt)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes"
}

func printTable(headers []string, rows [][]string) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, r := range rows {
		for i, c := range r {
			if i < len(widths) && len(c) > widths[i] {
				widths[i] = len(c)
			}
		}
	}
	line := func(cols []string) {
		var sb strings.Builder
		for i, c := range cols {
			if i < len(cols)-1 {
				sb.WriteString(padCol(c, widths[i]+2))
			} else {
				sb.WriteString(c)
			}
		}
		fmt.Println(strings.TrimRight(sb.String(), " "))
	}
	line(headers)
	sep := make([]string, len(headers))
	for i := range sep {
		sep[i] = strings.Repeat("-", widths[i])
	}
	line(sep)
	for _, r := range rows {
		line(r)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func padCol(s string, w int) string {
	if len(s) >= w {
		return s + " "
	}
	return s + strings.Repeat(" ", w-len(s))
}
