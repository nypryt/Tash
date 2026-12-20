package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/tashnet"
)

const configUsage = `Usage: tash config <command> [flags]

Commands:
  path                         Print the active config file path
  show [--json] [--reveal]     Print settings (Tashnet key redacted unless --reveal)
  validate [--json]            Check that the config file parses and is valid
  init [--force]               Create the config file with defaults if missing
  backup                       Copy config.json next to itself with a timestamp

Run "tash config <command> --help" for command flags.
`

func cmdConfig(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, configUsage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(configUsage)
		return 0
	case "path":
		return configPathCmd(args[1:])
	case "show", "print":
		return configShow(args[1:])
	case "validate", "check":
		return configValidate(args[1:])
	case "init", "create":
		return configInit(args[1:])
	case "backup":
		return configBackup(args[1:])
	}
	fmt.Fprintf(os.Stderr, "tash config: unknown command %q\n\n%s", args[0], configUsage)
	return 2
}

func configFail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "tash config: "+format+"\n", a...)
	return 1
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func configPathCmd(args []string) int {
	fs := flag.NewFlagSet("tash config path", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash config path [--config PATH]") }
	cfgPath := fs.String("config", "", "override the config path to print")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	p, err := resolveConfigPath(*cfgPath)
	if err != nil {
		return configFail("%v", err)
	}
	fmt.Println(p)
	return 0
}

func configShow(args []string) int {
	fs := flag.NewFlagSet("tash config show", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash config show [--json] [--reveal] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nPrints effective settings. The Tashnet key is redacted unless --reveal is passed.")
	}
	asJSON := fs.Bool("json", false, "emit JSON")
	reveal := fs.Bool("reveal", false, "print the Tashnet network key in full")
	cfgPath := fs.String("config", "", "config file to read")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, path, err := loadConfig(*cfgPath, false)
	if err != nil {
		return configFail("%v", err)
	}
	out := config.Redacted(cfg)
	if *reveal {
		out = cfg
	}
	if *asJSON {
		return printJSON(out)
	}
	exists := "exists"
	if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
		exists = "missing — showing defaults"
	}
	fmt.Printf("Config file: %s (%s)\n\n", path, exists)

	fmt.Println("APPEARANCE")
	fmt.Printf("  theme            %s\n", cfg.Theme)
	fmt.Printf("  refresh          every %ds\n", cfg.RefreshSeconds)
	fmt.Printf("  compact          %s\n", onOff(cfg.Compact))
	fmt.Printf("  unicode          %s\n", onOff(cfg.UseUnicode))
	fmt.Printf("  borders          %s\n", onOff(cfg.ShowBorders))
	fmt.Printf("  header clock     %s\n", onOff(cfg.ShowClock))
	fmt.Printf("  animations       %s\n", onOff(cfg.Animations))
	fmt.Printf("  auto-hide unused %s\n", onOff(cfg.AutoHideUnused))

	fmt.Println("\nMODULES")
	fmt.Printf("  docker %s · tailscale %s · tashnet %s · catalog %s · plugins %s · map %s\n",
		onOff(cfg.Modules.Docker), onOff(cfg.Modules.Tailscale), onOff(cfg.Modules.Tashnet),
		onOff(cfg.Modules.Catalog), onOff(cfg.Modules.Plugins), onOff(cfg.Modules.Map))

	fmt.Println("\nDECK")
	fmt.Printf("  order  %s\n", strings.Join(cfg.Deck.Order, ", "))
	card := func(name string, on bool) string { return name + "=" + onOff(on) }
	fmt.Printf("  cards  %s\n", strings.Join([]string{
		card("system", cfg.Deck.ShowSystem), card("tailscale", cfg.Deck.ShowTailscale),
		card("tashnet", cfg.Deck.ShowTashnet), card("docker", cfg.Deck.ShowDocker),
		card("plugins", cfg.Deck.ShowPlugins), card("quick", cfg.Deck.ShowQuickActions),
		card("activity", cfg.Deck.ShowActivity),
	}, " "))

	fmt.Println("\nMAP")
	fmt.Printf("  relays %s · labels %s · grid %s · auto-fit %s\n",
		onOff(cfg.Map.ShowRelays), onOff(cfg.Map.ShowLabels), onOff(cfg.Map.ShowGrid), onOff(cfg.Map.AutoFit))

	fmt.Println("\nNETWORK")
	fmt.Printf("  probe timeout %d ms · discovery TTL %ds · ping timeout %ds\n",
		cfg.Network.ProbeTimeoutMS, cfg.Network.DiscoveryTTLSeconds, cfg.Network.PingTimeoutSeconds)

	fmt.Println("\nTASHNET")
	keyText := "not set"
	if cfg.HasTashnetKey() {
		if verr := tashnet.ValidateKey(cfg.Tashnet.Key); verr != nil {
			keyText = "invalid (" + verr.Error() + ")"
		} else if *reveal {
			keyText = cfg.Tashnet.Key + " (network " + tashnet.NetworkID(cfg.Tashnet.Key) + ")"
		} else {
			keyText = "set (network " + tashnet.NetworkID(cfg.Tashnet.Key) + ", use --reveal to print)"
		}
	}
	fmt.Printf("  key           %s\n", keyText)
	fmt.Printf("  device name   %s\n", cfg.Tashnet.Name)
	fmt.Printf("  agent port    %d\n", cfg.Tashnet.Port)
	fmt.Printf("  auto-discover %s\n", onOff(cfg.Tashnet.AutoDiscover))
	if cfg.Tashnet.Inbox != "" {
		fmt.Printf("  inbox         %s\n", cfg.Tashnet.Inbox)
	}

	fmt.Println("\nPLUGINS")
	fmt.Printf("  folder   %s\n", cfg.PluginDir())
	fmt.Printf("  auto-run %s · default timeout %ds\n", onOff(cfg.Plugins.AutoRun), cfg.Plugins.TimeoutSeconds)
	if len(cfg.DisabledPlugins) > 0 {
		fmt.Printf("  disabled %s\n", strings.Join(cfg.DisabledPlugins, ", "))
	} else {
		fmt.Println("  disabled none")
	}

	fmt.Println("\nLOCATIONS")
	if len(cfg.Locations) == 0 {
		fmt.Println("  no manual overrides")
	} else {
		names := make([]string, 0, len(cfg.Locations))
		for name := range cfg.Locations {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			loc := cfg.Locations[name]
			label := loc.Short()
			if label == "" {
				label = fmt.Sprintf("%.4f, %.4f", loc.Lat, loc.Lon)
			}
			fmt.Printf("  %-24s %s\n", name, label)
		}
	}
	return 0
}

func configValidate(args []string) int {
	fs := flag.NewFlagSet("tash config validate", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash config validate [--json] [--config PATH]") }
	asJSON := fs.Bool("json", false, "emit JSON")
	cfgPath := fs.String("config", "", "config file to check")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	path, err := resolveConfigPath(*cfgPath)
	if err != nil {
		return configFail("%v", err)
	}
	_, statErr := os.Stat(path)
	exists := statErr == nil
	result := map[string]any{"path": path, "exists": exists, "valid": true}
	if exists {
		cfg, _, lerr := loadConfig(*cfgPath, false)
		if lerr != nil {
			if *asJSON {
				result["valid"] = false
				result["error"] = lerr.Error()
				printJSON(result)
			} else {
				fmt.Fprintf(os.Stderr, "Invalid config: %v\n", lerr)
			}
			return 1
		}
		cfg.Validate()
		b, _ := json.Marshal(cfg)
		result["schema"] = cfg.Version
		result["theme"] = cfg.Theme
		result["bytes"] = len(b)
		if !*asJSON {
			fmt.Printf("Config OK: %s\n  schema %d · theme %s · refresh %ds · %d deck cards\n",
				path, cfg.Version, cfg.Theme, cfg.RefreshSeconds, len(cfg.Deck.Order))
			if cfg.HasTashnetKey() {
				if kerr := tashnet.ValidateKey(cfg.Tashnet.Key); kerr != nil {
					fmt.Printf("  warning: Tashnet key is invalid: %v\n", kerr)
				}
			}
		}
	} else if !*asJSON {
		fmt.Printf("No config file at %s — defaults are valid and will be created on first run.\n", path)
	}
	if *asJSON {
		return printJSON(result)
	}
	return 0
}

func configInit(args []string) int {
	fs := flag.NewFlagSet("tash config init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash config init [--force] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nCreate the config file with defaults. With --force an existing file is")
		fmt.Fprintln(os.Stderr, "replaced by defaults, including a new Tashnet agent id and device name.")
	}
	force := fs.Bool("force", false, "overwrite an existing config with defaults")
	cfgPath := fs.String("config", "", "config file to create")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	path, err := resolveConfigPath(*cfgPath)
	if err != nil {
		return configFail("%v", err)
	}
	if _, statErr := os.Stat(path); statErr == nil && !*force {
		fmt.Printf("Config already exists at %s (use --force to replace it with defaults)\n", path)
		return 0
	}
	cfg := config.Default()
	cfg.Validate()
	if err := saveConfig(path, cfg); err != nil {
		return configFail("write config: %v", err)
	}
	fmt.Printf("Wrote default config to %s\n", path)
	return 0
}

func configBackup(args []string) int {
	fs := flag.NewFlagSet("tash config backup", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash config backup [--config PATH]") }
	cfgPath := fs.String("config", "", "config file to back up")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	path, err := resolveConfigPath(*cfgPath)
	if err != nil {
		return configFail("%v", err)
	}
	if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
		return configFail("no config file at %s — nothing to back up", path)
	}
	dst, err := config.Backup(path)
	if err != nil {
		return configFail("backup failed: %v", err)
	}
	fmt.Printf("Config backed up to %s\n", dst)
	return 0
}
