package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"tash.dev/tash/internal/catalog"
	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/plugins"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/version"
)

type doctorCheck struct {
	Group  string `json:"group"`
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail, info
	Detail string `json:"detail"`
}

const doctorUsage = `Usage: tash doctor [flags]

Inspect the local platform, configuration, folders and optional tools
(Docker, Tailscale, Tashnet) and print what is ready and what needs attention.
Doctor never modifies the system and never prints your Tashnet key.

Flags:
`

func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("tash doctor", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprint(os.Stderr, doctorUsage); fs.PrintDefaults() }
	cfgPath := fs.String("config", "", "config file to inspect")
	asJSON := fs.Bool("json", false, "emit checks as JSON")
	fast := fs.Bool("fast", false, "skip Docker, Tailscale and agent probes")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}

	var checks []doctorCheck
	add := func(group, name, status, detail string) {
		checks = append(checks, doctorCheck{Group: group, Name: name, Status: status, Detail: detail})
	}

	// Build & platform ------------------------------------------------------
	add("build", "Version", "info", version.Full())
	plat := fmt.Sprintf("%s/%s · %s · %s", runtime.GOOS, runtime.GOARCH, platform.ArchLabel(), runtime.Version())
	priv := "standard user"
	if platform.Admin() {
		priv = "administrator"
	}
	if platform.IsWSL() {
		priv += " · WSL"
	}
	add("build", "Platform", "info", plat+" · "+priv)
	add("build", "Shell", "info", platform.ShellName())

	// Config ----------------------------------------------------------------
	cfg, resolved, err := loadConfig(*cfgPath, false)
	if err != nil {
		add("config", "Load", "fail", err.Error())
		return finishDoctor(checks, *asJSON, true)
	}
	if _, statErr := os.Stat(resolved); statErr == nil {
		add("config", "File", "ok", resolved)
	} else {
		add("config", "File", "warn", resolved+" does not exist yet (defaults in effect; run `tash config init`)")
	}
	switch {
	case !cfg.HasTashnetKey():
		add("config", "Tashnet key", "warn", "not set — generate one with `tash net key --new` or in Settings")
	default:
		if kerr := tashnet.ValidateKey(cfg.Tashnet.Key); kerr != nil {
			add("config", "Tashnet key", "fail", "invalid: "+kerr.Error())
		} else {
			add("config", "Tashnet key", "ok", "set · network "+tashnet.NetworkID(cfg.Tashnet.Key))
		}
	}
	add("config", "Appearance", "info", fmt.Sprintf("theme %s · refresh %ds · unicode %t · borders %t · compact %t",
		cfg.Theme, cfg.RefreshSeconds, cfg.UseUnicode, cfg.ShowBorders, cfg.Compact))

	// Folders ---------------------------------------------------------------
	checkDir := func(name, path string) {
		if path == "" {
			add("folders", name, "info", "not available")
			return
		}
		if info, serr := os.Stat(path); serr == nil && info.IsDir() {
			add("folders", name, "ok", path)
			return
		}
		add("folders", name, "info", path+" (created on demand)")
	}
	checkDir("Config dir", dirName(resolved))
	checkDir("Data", cfg.DataDir())
	checkDir("Stacks", cfg.StacksDir())
	checkDir("Plugins", cfg.PluginDir())
	checkDir("Inbox", cfg.InboxDir())

	// Tools -----------------------------------------------------------------
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var ts tailscale.Status
	if *fast {
		add("tools", "Docker", "info", "probe skipped (--fast)")
		add("tools", "Tailscale", "info", "probe skipped (--fast)")
	} else {
		ds := docker.Collect(ctx, 6*time.Second)
		switch {
		case !ds.Installed:
			add("tools", "Docker", "warn", "not found — install Docker Desktop or Docker Engine to use containers and catalog apps")
		case !ds.Daemon:
			add("tools", "Docker", "warn", "installed but daemon not running — "+ds.Hint())
		default:
			detail := fmt.Sprintf("%s · %d/%d containers running", ds.Version, ds.RunningCount(), len(ds.Containers))
			if ds.Compose {
				detail += " · compose " + strings.TrimSpace(ds.ComposeVersion)
				add("tools", "Docker", "ok", detail)
			} else {
				add("tools", "Docker", "warn", detail+" · Compose v2 missing")
			}
		}

		ts = tailscale.Collect(ctx, &cfg)
		switch {
		case !ts.Installed:
			add("tools", "Tailscale", "warn", "not found — install Tailscale to see devices, relays and locations")
		case !ts.Running:
			add("tools", "Tailscale", "warn", "installed but not connected ("+ts.StateLabel()+")")
		default:
			detail := fmt.Sprintf("%s · %d/%d devices online", ts.Version, ts.OnlineCount(), ts.DeviceCount())
			if ip := ts.SelfIP(); ip != "" {
				detail += " · this device " + ip
			}
			add("tools", "Tailscale", "ok", detail)
		}
	}

	// Tashnet ---------------------------------------------------------------
	add("tashnet", "Settings", "info", fmt.Sprintf("port %d · auto-discover %t · device name %q",
		cfg.Tashnet.Port, cfg.Tashnet.AutoDiscover, cfg.Tashnet.Name))
	if *fast || !ts.Running || ts.SelfIP() == "" {
		add("tashnet", "Agent", "info", "not probed (needs a connected tailnet; use --fast to silence)")
	} else if tashnet.HealthCheck(ctx, ts.SelfIP(), cfg.Tashnet.Port, 500*time.Millisecond) {
		add("tashnet", "Agent", "ok", fmt.Sprintf("answering on %s:%d", ts.SelfIP(), cfg.Tashnet.Port))
	} else {
		add("tashnet", "Agent", "info", "not running — start it in the TUI (Network → a) or with `tash net agent`")
	}

	// Embedded content ------------------------------------------------------
	mgr, cerr := catalog.Load()
	if cerr != nil {
		add("content", "Catalog", "fail", cerr.Error())
	} else {
		compose, system := 0, 0
		cats := map[string]bool{}
		for _, app := range mgr.Apps {
			if app.IsDocker() {
				compose++
			} else {
				system++
			}
			if app.Category != "" {
				cats[app.Category] = true
			}
		}
		add("content", "Catalog", "ok", fmt.Sprintf("%d apps embedded · %d Compose · %d native · %d categories",
			len(mgr.Apps), compose, system, len(cats)))
	}
	pm := plugins.NewManager(cfg)
	statuses := pm.Statuses()
	enabled, broken := 0, 0
	for _, st := range statuses {
		switch {
		case st.Broken:
			broken++
		case st.Enabled:
			enabled++
		}
	}
	if broken > 0 {
		add("content", "Plugins", "warn", fmt.Sprintf("%d found · %d enabled · %d invalid (%s)", len(statuses), enabled, broken, cfg.PluginDir()))
	} else {
		add("content", "Plugins", "ok", fmt.Sprintf("%d found · %d enabled · %s", len(statuses), enabled, cfg.PluginDir()))
	}

	return finishDoctor(checks, *asJSON, false)
}

func dirName(path string) string {
	i := strings.LastIndexAny(path, `/\`)
	if i <= 0 {
		return path
	}
	return path[:i]
}

func finishDoctor(checks []doctorCheck, asJSON bool, fatal bool) int {
	okN, warnN, failN := 0, 0, 0
	for _, c := range checks {
		switch c.Status {
		case "ok":
			okN++
		case "warn":
			warnN++
		case "fail":
			failN++
		}
	}
	if asJSON {
		printJSON(map[string]any{
			"ok":     failN == 0 && !fatal,
			"passed": okN,
			"warned": warnN,
			"failed": failN,
			"checks": checks,
		})
	} else {
		fmt.Println("Tash doctor — " + version.Full())
		group := ""
		for _, c := range checks {
			if c.Group != group {
				group = c.Group
				fmt.Printf("\n%s\n", strings.ToUpper(group))
			}
			fmt.Printf("  %s %-13s %s\n", doctorTag(c.Status), c.Name, c.Detail)
		}
		fmt.Printf("\nResult: %d ok · %d warnings · %d failures\n", okN, warnN, failN)
		if warnN > 0 && failN == 0 {
			fmt.Println("Tash is ready to run; warnings only affect optional features.")
		}
	}
	if fatal || failN > 0 {
		return 1
	}
	return 0
}

func doctorTag(status string) string {
	switch status {
	case "ok":
		return "[ ok ]"
	case "warn":
		return "[warn]"
	case "fail":
		return "[fail]"
	default:
		return "[info]"
	}
}
