package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"tash.dev/tash/internal/plugins"
)

const pluginsUsage = `Usage: tash plugins <command> [flags]

Plugins are folders in the plugins directory, each with a plugin.json manifest
and an entry script or program. When run, a plugin receives a JSON description
of the host on stdin and prints widgets as JSON on stdout.

Commands:
  list [--json]        List plugins with enabled/broken state and last result
  run <id> [--json]    Run one plugin immediately and print its widgets
  sample               Create the starter "sample" plugin if missing
  dir                  Print the plugins directory
  catalog [--json]     List valid downloadable plugins from nypryt/Tash-Plugins
  install <id>         Download and install a catalog plugin
  remove <id>          Remove an installed plugin folder
  config <id> [k=v...] Show or change plugin setting values
  extensions [--json]  Show modules, settings, tabs and deck cards plugins add

Run "tash plugins <command> --help" for command flags.
`

func cmdPlugins(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, pluginsUsage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(pluginsUsage)
		return 0
	case "list", "ls":
		return pluginsList(args[1:])
	case "run":
		return pluginsRun(args[1:])
	case "sample", "init":
		return pluginsSample(args[1:])
	case "dir":
		return pluginsDir(args[1:])
	case "catalog", "available":
		return pluginsCatalog(args[1:])
	case "install", "add":
		return pluginsInstall(args[1:])
	case "remove", "rm", "uninstall":
		return pluginsRemove(args[1:])
	case "config", "configure", "settings":
		return pluginsConfig(args[1:])
	case "extensions", "ext":
		return pluginsExtensions(args[1:])
	}
	fmt.Fprintf(os.Stderr, "tash plugins: unknown command %q\n\n%s", args[0], pluginsUsage)
	return 2
}

func pluginsFail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "tash plugins: "+format+"\n", a...)
	return 1
}

func pluginIntervalText(sec int) string {
	if sec <= 0 {
		return "—"
	}
	switch {
	case sec%3600 == 0:
		return fmt.Sprintf("%dh", sec/3600)
	case sec%60 == 0:
		return fmt.Sprintf("%dm", sec/60)
	default:
		return fmt.Sprintf("%ds", sec)
	}
}

func pluginsList(args []string) int {
	fs := flag.NewFlagSet("tash plugins list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash plugins list [--json] [--config PATH]") }
	asJSON := fs.Bool("json", false, "emit JSON")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	statuses := mgr.Statuses()
	if *asJSON {
		return printJSON(statuses)
	}
	fmt.Printf("Plugins folder: %s\n\n", cfg.PluginDir())
	if len(statuses) == 0 {
		fmt.Println("No plugins found. Create the starter plugin with:  tash plugins sample")
		return 0
	}
	rows := make([][]string, 0, len(statuses))
	for _, st := range statuses {
		state := "enabled"
		switch {
		case st.Broken:
			state = "broken"
		case !st.Enabled:
			state = "disabled"
		}
		last := "never"
		if st.Broken {
			last = st.Last.Error
		} else if !st.Last.At.IsZero() {
			last = st.Last.At.Format("2006-01-02 15:04")
			if st.Last.Error != "" {
				last += " (error: " + st.Last.Error + ")"
			} else if n := len(st.Last.Widgets); n > 0 {
				last += fmt.Sprintf(" (%d widgets, %d ms)", n, st.Last.DurationMS)
			}
		}
		rows = append(rows, []string{
			st.ID, state, st.Name, st.Version, pluginIntervalText(st.Interval), last,
		})
	}
	printTable([]string{"ID", "STATE", "NAME", "VERSION", "EVERY", "LAST RUN"}, rows)
	return 0
}

func pluginsRun(args []string) int {
	fs := flag.NewFlagSet("tash plugins run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash plugins run <id> [--json] [--config PATH]") }
	asJSON := fs.Bool("json", false, "emit the raw result as JSON")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash plugins run: provide a plugin id (see `tash plugins list`)")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	timeout := time.Duration(cfg.Plugins.TimeoutSeconds+15) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	res, err := mgr.RunNow(ctx, strings.TrimSpace(fs.Arg(0)))
	if *asJSON {
		out := map[string]any{"result": res}
		if err != nil {
			out["error"] = err.Error()
		}
		printJSON(out)
		if err != nil || res.Error != "" {
			return 1
		}
		return 0
	}
	if err != nil {
		return pluginsFail("%v", err)
	}
	if res.Error != "" {
		fmt.Fprintf(os.Stderr, "Plugin reported an error: %s\n", res.Error)
	}
	if len(res.Widgets) == 0 {
		fmt.Printf("Plugin ran in %d ms and returned no widgets.\n", res.DurationMS)
		if res.Error != "" {
			return 1
		}
		return 0
	}
	fmt.Printf("Plugin ran in %d ms — %d widget(s):\n\n", res.DurationMS, len(res.Widgets))
	for _, w := range res.Widgets {
		status := w.Status
		if status == "" {
			status = "info"
		}
		fmt.Printf("  %s: %s   [%s]\n", w.Title, w.Value, status)
		if w.Detail != "" {
			fmt.Printf("      %s\n", w.Detail)
		}
		if len(w.Spark) > 0 {
			parts := make([]string, 0, len(w.Spark))
			for _, v := range w.Spark {
				parts = append(parts, strconv.FormatFloat(v, 'f', -1, 64))
			}
			fmt.Printf("      sparkline: %s\n", strings.Join(parts, " "))
		}
	}
	if res.Error != "" {
		return 1
	}
	return 0
}

func pluginsSample(args []string) int {
	fs := flag.NewFlagSet("tash plugins sample", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash plugins sample [--config PATH]") }
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	dir, created, err := mgr.CreateSample()
	if err != nil {
		return pluginsFail("%v", err)
	}
	if created {
		fmt.Printf("Created sample plugin in %s\n", dir)
		fmt.Println("Run it with:  tash plugins run sample")
	} else {
		fmt.Printf("Sample plugin already exists in %s\n", dir)
	}
	return 0
}

func pluginsCatalog(args []string) int {
	fs := flag.NewFlagSet("tash plugins catalog", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash plugins catalog [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nList valid downloadable plugins from github.com/nypryt/Tash-Plugins.")
	}
	asJSON := fs.Bool("json", false, "emit JSON")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	entries, err := mgr.FetchCatalog(ctx)
	if err != nil {
		return pluginsFail("catalog: %v", err)
	}
	if *asJSON {
		return printJSON(entries)
	}
	fmt.Printf("Plugin Catalog — github.com/%s (valid plugin folders only)\n\n", plugins.CatalogRepo)
	if len(entries) == 0 {
		fmt.Println("No downloadable plugins found.")
		return 0
	}
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		state := "not installed"
		if e.Installed {
			state = e.LocalState
			if state == "" {
				state = "installed"
			}
		}
		rows = append(rows, []string{e.ID, e.Name, e.Version, pluginIntervalText(e.Interval), state, e.Description})
	}
	printTable([]string{"ID", "NAME", "VERSION", "EVERY", "STATE", "DESCRIPTION"}, rows)
	fmt.Println("\nInstall with: tash plugins install <id>")
	return 0
}

func pluginsInstall(args []string) int {
	fs := flag.NewFlagSet("tash plugins install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash plugins install <id> [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nDownload a valid plugin from the Tash-Plugins catalog and install it")
		fmt.Fprintln(os.Stderr, "atomically into the local plugins folder.")
	}
	asJSON := fs.Bool("json", false, "emit JSON")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash plugins install: provide the catalog plugin id (see `tash plugins catalog`)")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	mf, err := mgr.InstallFromCatalog(ctx, fs.Arg(0))
	if err != nil {
		return pluginsFail("install: %v", err)
	}
	if *asJSON {
		return printJSON(mf)
	}
	fmt.Printf("Installed %s (%s) into %s\n", mf.Name, mf.ID, mf.Dir)
	return 0
}

func pluginsRemove(args []string) int {
	fs := flag.NewFlagSet("tash plugins remove", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash plugins remove <id> [--json] [--config PATH]")
	}
	asJSON := fs.Bool("json", false, "emit JSON")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash plugins remove: provide a plugin id")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	id := fs.Arg(0)
	if err := mgr.Remove(id); err != nil {
		return pluginsFail("remove: %v", err)
	}
	if *asJSON {
		return printJSON(map[string]any{"removed": id})
	}
	fmt.Printf("Removed plugin %s\n", id)
	return 0
}

func pluginsConfig(args []string) int {
	fs := flag.NewFlagSet("tash plugins config", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash plugins config <id> [key=value ...] [--unset KEY] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nShow or change saved setting values declared in the plugin's manifest.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	asJSON := fs.Bool("json", false, "emit JSON")
	unset := fs.String("unset", "", "remove a saved setting value (reverts to default)")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "tash plugins config: provide a plugin id")
		return 2
	}
	cfg, path, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	id := fs.Arg(0)
	statuses := mgr.Statuses()
	var mf *plugins.Manifest
	for _, st := range statuses {
		if st.ID == id && !st.Broken {
			m := st.Manifest
			mf = &m
			break
		}
	}
	if mf == nil {
		return pluginsFail("plugin %q not found or invalid", id)
	}
	changed := false
	if *unset != "" {
		if cfg.PluginConfig != nil && cfg.PluginConfig[id] != nil {
			delete(cfg.PluginConfig[id], *unset)
			changed = true
		}
	}
	for _, arg := range fs.Args()[1:] {
		eq := strings.IndexByte(arg, '=')
		if eq <= 0 {
			return pluginsFail("expected key=value, got %q", arg)
		}
		key, raw := strings.TrimSpace(arg[:eq]), arg[eq+1:]
		var spec *plugins.SettingSpec
		for i := range mf.Settings {
			if mf.Settings[i].ID == key {
				spec = &mf.Settings[i]
				break
			}
		}
		if spec == nil {
			return pluginsFail("plugin %q has no setting %q", id, key)
		}
		val, perr := plugins.ParseSettingValue(*spec, raw)
		if perr != nil {
			return pluginsFail("%s: %v", key, perr)
		}
		if err := plugins.SetPluginSetting(&cfg, id, *spec, val); err != nil {
			return pluginsFail("%v", err)
		}
		changed = true
	}
	if changed {
		if err := saveConfig(path, cfg); err != nil {
			return pluginsFail("save config: %v", err)
		}
	}
	vals := plugins.EffectiveConfig(*mf, cfg, id)
	if *asJSON {
		return printJSON(vals)
	}
	fmt.Printf("Settings for %s (%s)\n", mf.Name, id)
	if len(mf.Settings) == 0 {
		fmt.Println("  (no settings declared)")
		return 0
	}
	rows := make([][]string, 0, len(mf.Settings))
	for _, s := range mf.Settings {
		rows = append(rows, []string{s.ID, s.DisplayName(), s.Type, fmt.Sprintf("%v", vals[s.ID]), s.Description})
	}
	printTable([]string{"KEY", "NAME", "TYPE", "VALUE", "DESCRIPTION"}, rows)
	return 0
}

func pluginsExtensions(args []string) int {
	fs := flag.NewFlagSet("tash plugins extensions", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash plugins extensions [--json] [--config PATH]") }
	cfgPath := fs.String("config", "", "config file to use")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	mgr := plugins.NewManager(cfg)
	ext := mgr.Extensions()
	if *asJSON {
		return printJSON(ext)
	}
	fmt.Printf("Modules (%d)\n", len(ext.Modules))
	for _, m := range ext.Modules {
		owner := m.PluginID
		if m.Builtin {
			owner = "built-in"
		}
		name := m.Name
		if name == "" {
			name = m.ID
		}
		fmt.Printf("  %-24s %-22s %s\n", m.ID, name, owner)
	}
	fmt.Printf("Settings (%d)\n", len(ext.Settings))
	for _, s := range ext.Settings {
		fmt.Printf("  %s.%s = %v (%s)\n", s.PluginID, s.ID, s.Value, s.Type)
	}
	if len(ext.Tabs) > 0 {
		fmt.Printf("Tabs (%d)\n", len(ext.Tabs))
		for _, t := range ext.Tabs {
			fmt.Printf("  %s.%s — %s\n", t.PluginID, t.ID, t.Name)
		}
	}
	if len(ext.Cards) > 0 {
		fmt.Printf("Deck cards (%d)\n", len(ext.Cards))
		for _, c := range ext.Cards {
			fmt.Printf("  %s.%s — %s\n", c.PluginID, c.ID, c.Title)
		}
	}
	if len(ext.CatalogApps) > 0 {
		fmt.Printf("Catalog apps (%d)\n", len(ext.CatalogApps))
		for _, a := range ext.CatalogApps {
			fmt.Printf("  %s — %s (%s)\n", a.App.ID, a.App.Name, a.PluginID)
		}
	}
	return 0
}

func pluginsDir(args []string) int {
	fs := flag.NewFlagSet("tash plugins dir", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash plugins dir [--config PATH]") }
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return pluginsFail("%v", err)
	}
	fmt.Println(cfg.PluginDir())
	return 0
}
