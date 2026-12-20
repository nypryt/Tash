package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"tash.dev/tash/internal/catalog"
	"tash.dev/tash/internal/docker"
)

const catalogUsage = `Usage: tash catalog <command> [flags]

Browse and install apps from the embedded catalog. Docker apps are installed
with Compose (project "tash-<id>", data under the Tash data dir). System apps
run a per-OS install plan in your terminal. The catalog is embedded in the
binary and never fetches from the network.

Commands:
  list [--category CAT] [--search TEXT] [--json]   List or search apps
  categories [--json]                              List categories with counts
  show <id> [--json] [--compose]                   Show details and plans
  compose <id>                                     Print the rendered Compose file
  install <id> [--yes] [--dry-run]                 Install an app
  uninstall <id> [--yes] [--purge] [--dry-run]     Uninstall an app

Run "tash catalog <command> --help" for command flags.
`

func cmdCatalog(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, catalogUsage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(catalogUsage)
		return 0
	case "list", "ls", "search":
		return catalogList(args[1:])
	case "categories", "cats":
		return catalogCategories(args[1:])
	case "show", "info":
		return catalogShow(args[1:])
	case "compose":
		return catalogCompose(args[1:])
	case "install", "add":
		return catalogInstall(args[1:])
	case "uninstall", "remove", "rm":
		return catalogUninstall(args[1:])
	}
	fmt.Fprintf(os.Stderr, "tash catalog: unknown command %q\n\n%s", args[0], catalogUsage)
	return 2
}

func catalogFail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "tash catalog: "+format+"\n", a...)
	return 1
}

func catalogList(args []string) int {
	fs := flag.NewFlagSet("tash catalog list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash catalog list [--category CAT] [--search TEXT] [--kind docker|system] [--json]")
	}
	cat := fs.String("category", "", "filter by category (see `tash catalog categories`)")
	query := fs.String("search", "", "case-insensitive search across names, tags and descriptions")
	kind := fs.String("kind", "", "filter by kind: docker or system")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	mgr, err := catalog.Load()
	if err != nil {
		return catalogFail("%v", err)
	}
	apps := mgr.Search(*query, *cat)
	if k := strings.ToLower(strings.TrimSpace(*kind)); k != "" {
		filtered := apps[:0]
		for _, app := range apps {
			if app.Kind == k || (k == "compose" && app.IsDocker()) {
				filtered = append(filtered, app)
			}
		}
		apps = filtered
	}
	if *asJSON {
		return printJSON(apps)
	}
	if len(apps) == 0 {
		fmt.Println("No apps match. Try `tash catalog list` or `tash catalog categories`.")
		return 0
	}
	rows := make([][]string, 0, len(apps))
	for _, app := range apps {
		ports := make([]string, 0, len(app.Ports))
		for _, p := range app.Ports {
			if p.Proto == "udp" {
				continue
			}
			ports = append(ports, fmt.Sprintf("%d", p.Port))
		}
		rows = append(rows, []string{app.ID, app.Name, app.Category, app.Kind, strings.Join(ports, ","), app.Tagline})
	}
	printTable([]string{"ID", "NAME", "CATEGORY", "KIND", "PORT", "TAGLINE"}, rows)
	fmt.Printf("\n%d of %d embedded apps\n", len(apps), len(mgr.Apps))
	return 0
}

func catalogCategories(args []string) int {
	fs := flag.NewFlagSet("tash catalog categories", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash catalog categories [--json]") }
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	mgr, err := catalog.Load()
	if err != nil {
		return catalogFail("%v", err)
	}
	counts := map[string]int{}
	for _, app := range mgr.Apps {
		counts[app.Category]++
	}
	cats := mgr.Categories()
	if *asJSON {
		out := make([]map[string]any, 0, len(cats))
		for _, c := range cats {
			n := counts[c]
			if c == "All" {
				n = len(mgr.Apps)
			}
			out = append(out, map[string]any{"name": c, "count": n})
		}
		return printJSON(out)
	}
	rows := make([][]string, 0, len(cats))
	for _, c := range cats {
		n := counts[c]
		if c == "All" {
			n = len(mgr.Apps)
		}
		rows = append(rows, []string{c, fmt.Sprintf("%d", n)})
	}
	printTable([]string{"CATEGORY", "APPS"}, rows)
	return 0
}

func catalogShow(args []string) int {
	fs := flag.NewFlagSet("tash catalog show", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash catalog show <id> [--compose] [--json] [--config PATH]")
	}
	compose := fs.Bool("compose", false, "include the rendered Compose file for Docker apps")
	asJSON := fs.Bool("json", false, "emit JSON")
	cfgPath := fs.String("config", "", "config file used for Compose rendering")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash catalog show: provide an app id (see `tash catalog list`)")
		return 2
	}
	mgr, err := catalog.Load()
	if err != nil {
		return catalogFail("%v", err)
	}
	app, ok := mgr.Get(fs.Arg(0))
	if !ok {
		return catalogFail("unknown app %q — run `tash catalog list` to see ids", fs.Arg(0))
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return catalogFail("%v", err)
	}
	rendered := ""
	if app.IsDocker() {
		if rc, rerr := mgr.RenderCompose(app, cfg); rerr == nil {
			rendered = rc
		}
	}
	if *asJSON {
		out := map[string]any{
			"app": app, "ports": app.Ports, "plans": plansFor(app),
		}
		if rendered != "" {
			out["compose_rendered"] = rendered
		}
		return printJSON(out)
	}
	fmt.Printf("%s — %s\n", app.Name, app.Tagline)
	fmt.Println(strings.Repeat("─", minInt(72, len(app.Name)+len(app.Tagline)+8)))
	fmt.Println(app.Description)
	fmt.Println()
	fmt.Printf("ID:         %s\n", app.ID)
	fmt.Printf("Category:   %s\n", app.Category)
	fmt.Printf("Kind:       %s\n", app.Kind)
	if len(app.Tags) > 0 {
		fmt.Printf("Tags:       %s\n", strings.Join(app.Tags, ", "))
	}
	if app.Homepage != "" {
		fmt.Printf("Homepage:   %s\n", app.Homepage)
	}
	if len(app.Ports) > 0 {
		fmt.Println("\nPorts:")
		for _, p := range app.Ports {
			proto := p.Proto
			if proto == "" {
				proto = "tcp"
			}
			fmt.Printf("  %-16s %d/%s  (%s)\n", p.Label, p.Port, proto, p.Key)
		}
	}
	if u := app.WebURL(); u != "" {
		fmt.Printf("\nWeb UI:     %s\n", u)
	}
	if len(app.Requires) > 0 {
		fmt.Printf("Requires:   %s\n", strings.Join(app.Requires, ", "))
	}
	if len(app.Detect) > 0 {
		fmt.Printf("Detect:     %s\n", strings.Join(app.Detect, ", "))
	}
	if len(app.Notes) > 0 {
		fmt.Println("\nNotes:")
		for _, n := range app.Notes {
			fmt.Printf("  - %s\n", n)
		}
	}
	if app.IsDocker() {
		fmt.Printf("\nDocker project: tash-%s\nData folder:    %s\n", app.ID, cfg.DataDir()+"/"+app.ID)
	}
	plans := plansFor(app)
	oses := make([]string, 0, len(plans))
	for g := range plans {
		oses = append(oses, g)
	}
	sort.Strings(oses)
	for _, g := range oses {
		fmt.Printf("\nInstall plan (%s):\n", g)
		for _, c := range plans[g] {
			fmt.Printf("  $ %s\n", c)
		}
	}
	if *compose && rendered != "" {
		fmt.Println("\nRendered Compose file:")
		fmt.Println(rendered)
	}
	return 0
}

func plansFor(app catalog.App) map[string][]string {
	out := map[string][]string{}
	if app.IsDocker() {
		plan := []string{"docker compose -p tash-" + app.ID + " -f <stacks>/" + app.ID + "/compose.yaml up -d --remove-orphans"}
		for _, g := range []string{"windows", "darwin", "linux"} {
			out[g] = plan
		}
		return out
	}
	for g, cmds := range app.Install {
		out[g] = cmds
	}
	return out
}

func catalogCompose(args []string) int {
	fs := flag.NewFlagSet("tash catalog compose", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintln(os.Stderr, "Usage: tash catalog compose <id> [--config PATH]") }
	cfgPath := fs.String("config", "", "config file used for token substitution")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash catalog compose: provide a Docker app id")
		return 2
	}
	mgr, err := catalog.Load()
	if err != nil {
		return catalogFail("%v", err)
	}
	app, ok := mgr.Get(fs.Arg(0))
	if !ok {
		return catalogFail("unknown app %q", fs.Arg(0))
	}
	if !app.IsDocker() {
		return catalogFail("%s is a system app and has no Compose file; run `tash catalog show %s` for its install plan", app.ID, app.ID)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return catalogFail("%v", err)
	}
	out, err := mgr.RenderCompose(app, cfg)
	if err != nil {
		return catalogFail("%v", err)
	}
	fmt.Print(out)
	if !strings.HasSuffix(out, "\n") {
		fmt.Println()
	}
	return 0
}

func catalogInstall(args []string) int {
	fs := flag.NewFlagSet("tash catalog install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash catalog install <id> [--yes] [--dry-run] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nDocker apps run `docker compose -p tash-<id> up -d` with a generated file under the")
		fmt.Fprintln(os.Stderr, "Tash stacks folder and data under the Tash data folder. System apps run the")
		fmt.Fprintln(os.Stderr, "embedded install plan for this OS in the foreground.")
	}
	assumeYes := fs.Bool("yes", false, "skip the confirmation prompt")
	dryRun := fs.Bool("dry-run", false, "show what would run without changing anything")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash catalog install: provide an app id (see `tash catalog list`)")
		return 2
	}
	mgr, err := catalog.Load()
	if err != nil {
		return catalogFail("%v", err)
	}
	app, ok := mgr.Get(fs.Arg(0))
	if !ok {
		return catalogFail("unknown app %q — run `tash catalog list` to see ids", fs.Arg(0))
	}
	cfg, cfgFile, err := loadConfig(*cfgPath, !*dryRun)
	if err != nil {
		return catalogFail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()

	if app.IsDocker() {
		installer := catalog.NewInstaller(cfg)
		compose, rerr := mgr.RenderCompose(app, cfg)
		if rerr != nil {
			return catalogFail("render compose: %v", rerr)
		}
		if *dryRun {
			fmt.Printf("# would install %s as Docker project tash-%s\n", app.Name, app.ID)
			fmt.Printf("# compose file: %s\n", installer.ComposePath(app))
			fmt.Printf("# data folder:  %s/%s\n\n", cfg.DataDir(), app.ID)
			fmt.Print(compose)
			return 0
		}
		ds := docker.Collect(ctx, 8*time.Second)
		if !ds.Installed {
			return catalogFail("Docker is not installed — %s", ds.Hint())
		}
		if !ds.Daemon {
			return catalogFail("Docker daemon is not running — %s", ds.Hint())
		}
		if !ds.Compose {
			return catalogFail("Docker Compose v2 is required — %s", ds.Hint())
		}
		if installed, _ := catalog.Installed(app, ds); installed {
			return catalogFail("%s is already installed — run `tash catalog uninstall %s` first", app.Name, app.ID)
		}
		if conflicts := installer.CheckPorts(app); len(conflicts) > 0 {
			return catalogFail("port already in use: %s — stop what is using it first", strings.Join(conflicts, ", "))
		}
		fmt.Printf("Docker app %s\n  project  tash-%s\n  compose  %s\n  data     %s/%s\n",
			app.Name, app.ID, installer.ComposePath(app), cfg.DataDir(), app.ID)
		if !confirmPrompt(fmt.Sprintf("Install %s now?", app.Name), *assumeYes) {
			fmt.Println("Cancelled.")
			return 1
		}
		logf := func(s string) {
			if s = strings.TrimRight(s, "\r\n"); strings.TrimSpace(s) != "" {
				fmt.Println(s)
			}
		}
		if err := installer.InstallDocker(ctx, app, logf); err != nil {
			return catalogFail("%v", err)
		}
		fmt.Printf("Installed %s (project tash-%s) using %s\n", app.Name, app.ID, cfgFile)
		if u := app.WebURL(); u != "" {
			fmt.Printf("Open: %s\n", u)
		}
		return 0
	}

	// System app -------------------------------------------------------------
	plan := app.Plan(runtime.GOOS)
	if len(plan) == 0 {
		return catalogFail("no embedded install plan for %s on %s — see %s", app.Name, runtime.GOOS, app.Homepage)
	}
	fmt.Printf("System app %s — install plan for %s:\n", app.Name, runtime.GOOS)
	for _, c := range plan {
		fmt.Printf("  $ %s\n", c)
	}
	if *dryRun {
		return 0
	}
	if catalog.SystemInstalled(app) {
		return catalogFail("%s is already installed — run `tash catalog uninstall %s` first", app.Name, app.ID)
	}
	if !confirmPrompt(fmt.Sprintf("Run this %s install plan now? It may ask for administrator rights in this terminal.", runtime.GOOS), *assumeYes) {
		fmt.Println("Cancelled.")
		return 1
	}
	if err := catalog.RunSystemCommands(ctx, plan); err != nil {
		return catalogFail("%v", err)
	}
	fmt.Printf("Install plan for %s finished.\n", app.Name)
	return 0
}

func catalogUninstall(args []string) int {
	fs := flag.NewFlagSet("tash catalog uninstall", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash catalog uninstall <id> [--yes] [--purge] [--dry-run] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nDocker apps run `docker compose down`; app data is kept unless --purge is given.")
		fmt.Fprintln(os.Stderr, "System apps run the embedded OS uninstall plan in the foreground.")
	}
	assumeYes := fs.Bool("yes", false, "skip the confirmation prompt")
	purge := fs.Bool("purge", false, "also delete the app's data folder (Docker apps)")
	dryRun := fs.Bool("dry-run", false, "show what would run without changing anything")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash catalog uninstall: provide an app id")
		return 2
	}
	mgr, err := catalog.Load()
	if err != nil {
		return catalogFail("%v", err)
	}
	app, ok := mgr.Get(fs.Arg(0))
	if !ok {
		return catalogFail("unknown app %q — run `tash catalog list` to see ids", fs.Arg(0))
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return catalogFail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	if app.IsDocker() {
		installer := catalog.NewInstaller(cfg)
		dataDir := cfg.DataDir() + "/" + app.ID
		if *dryRun {
			fmt.Printf("# would stop and remove Docker project tash-%s using %s\n", app.ID, installer.ComposePath(app))
			if *purge {
				fmt.Printf("# would delete data folder %s and stacks/%s\n", dataDir, app.ID)
			} else {
				fmt.Printf("# data folder %s would be kept\n", dataDir)
			}
			return 0
		}
		prompt := fmt.Sprintf("Remove %s (Docker project tash-%s)?", app.Name, app.ID)
		if *purge {
			prompt = fmt.Sprintf("Remove %s and permanently delete %s?", app.Name, dataDir)
		} else {
			prompt += fmt.Sprintf(" Data in %s is kept.", dataDir)
		}
		if !confirmPrompt(prompt, *assumeYes) {
			fmt.Println("Cancelled.")
			return 1
		}
		logf := func(s string) {
			if s = strings.TrimRight(s, "\r\n"); strings.TrimSpace(s) != "" {
				fmt.Println(s)
			}
		}
		if err := installer.UninstallDocker(ctx, app, *purge, logf); err != nil {
			return catalogFail("%v", err)
		}
		fmt.Printf("Uninstalled %s\n", app.Name)
		return 0
	}

	plan := app.UninstallPlan(runtime.GOOS)
	if len(plan) == 0 {
		return catalogFail("no embedded uninstall plan for %s on %s — remove it with your package manager", app.Name, runtime.GOOS)
	}
	fmt.Printf("System app %s — uninstall plan for %s:\n", app.Name, runtime.GOOS)
	for _, c := range plan {
		fmt.Printf("  $ %s\n", c)
	}
	if *dryRun {
		return 0
	}
	if !confirmPrompt(fmt.Sprintf("Run this %s uninstall plan now?", runtime.GOOS), *assumeYes) {
		fmt.Println("Cancelled.")
		return 1
	}
	if err := catalog.RunSystemCommands(ctx, plan); err != nil {
		return catalogFail("%v", err)
	}
	fmt.Printf("Uninstall plan for %s finished.\n", app.Name)
	return 0
}
