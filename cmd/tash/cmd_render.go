package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"tash.dev/tash/internal/plugins"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/ui"
)

const renderUsage = `Usage: tash render [flags]

Render a single dashboard frame to stdout. With --demo the frame uses Tash's
animated demo snapshot, so no system tools or config are touched. Without
--demo Tash collects a live snapshot (Docker, Tailscale, Tashnet, plugins).

Examples:
  tash render --demo --page deck --width 120 --height 36
  tash render --demo --page map --theme nord --width 100 --height 30
  tash render --demo --page about --ascii --no-color
  tash render --page docker > docker.txt

Flags:
`

func cmdRender(args []string) int {
	fs := flag.NewFlagSet("tash render", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprint(os.Stderr, renderUsage); fs.PrintDefaults() }
	demoMode := fs.Bool("demo", false, "render the demo snapshot instead of live data")
	page := fs.String("page", "deck", "page to render: "+strings.Join(ui.PageList(), ", "))
	width := fs.Int("width", 120, "frame width in columns (20–500)")
	height := fs.Int("height", 36, "frame height in rows (8–200)")
	theme := fs.String("theme", "", "theme override: "+strings.Join(ui.ThemeNames(), ", "))
	ascii := fs.Bool("ascii", false, "use ASCII-only symbols")
	compact := fs.Bool("compact", false, "use compact panel padding")
	noBorders := fs.Bool("no-borders", false, "disable panel borders")
	cfgPath := fs.String("config", "", "config file to use instead of the default")
	noColor := fs.Bool("no-color", false, "strip ANSI escape sequences from output")
	forceColor := fs.Bool("color", true, "emit TrueColor ANSI escapes even when redirected")
	listPages := fs.Bool("pages", false, "list valid page names and exit")
	listThemes := fs.Bool("themes", false, "list theme names and exit")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "tash render: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *listPages {
		fmt.Println(strings.Join(ui.PageList(), "\n"))
		return 0
	}
	if *listThemes {
		fmt.Println(strings.Join(ui.ThemeNames(), "\n"))
		return 0
	}

	pageName, ok := normalizePage(*page)
	if !ok {
		fmt.Fprintf(os.Stderr, "tash render: unknown page %q (valid: %s)\n", *page, strings.Join(ui.PageList(), ", "))
		return 2
	}
	if *width < 20 || *width > 500 {
		fmt.Fprintln(os.Stderr, "tash render: --width must be between 20 and 500")
		return 2
	}
	if *height < 8 || *height > 200 {
		fmt.Fprintln(os.Stderr, "tash render: --height must be between 8 and 200")
		return 2
	}

	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash render:", err)
		return 1
	}
	if err := applyOverrides(&cfg, *theme, *ascii, *compact, *noBorders); err != nil {
		fmt.Fprintln(os.Stderr, "tash render:", err)
		return 2
	}

	// A redirected stdout has no terminal color profile, which would strip all
	// styling. Force TrueColor so piped output and screenshots keep the theme.
	if *forceColor && !*noColor {
		lipgloss.SetColorProfile(termenv.TrueColor)
	}

	var out string
	if *demoMode {
		out = ui.RenderDemo(cfg, pageName, *width, *height)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		agent := tashnet.NewController()
		collector := &snapshot.Collector{Cfg: cfg, Plugins: plugins.NewManager(cfg), Agent: agent}
		snap := collector.Collect(ctx)
		out = ui.Render(cfg, snap, pageName, *width, *height)
	}

	if *noColor {
		out = ansi.Strip(out)
	}
	fmt.Print(out)
	if !strings.HasSuffix(out, "\n") {
		fmt.Println()
	}
	return 0
}

// normalizePage maps CLI aliases onto the canonical page list.
func normalizePage(name string) (string, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "home", "main":
		n = "deck"
	case "tailscale", "tashnet":
		n = "network"
	case "containers":
		n = "docker"
	case "apps", "store":
		n = "catalog"
	case "world":
		n = "map"
	case "plugin":
		n = "plugins"
	case "preferences", "config":
		n = "settings"
	case "info":
		n = "about"
	}
	for _, p := range ui.PageList() {
		if p == n {
			return n, true
		}
	}
	return "", false
}
