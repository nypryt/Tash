package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"tash.dev/tash/internal/catalog"
	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/ui"
)

func TestNormalizePage(t *testing.T) {
	aliases := map[string]string{
		"deck": "deck", "home": "deck", "main": "deck", " Deck ": "deck",
		"network": "network", "tailscale": "network", "tashnet": "network",
		"docker": "docker", "containers": "docker",
		"catalog": "catalog", "apps": "catalog", "store": "catalog",
		"map": "map", "world": "map",
		"plugins": "plugins", "plugin": "plugins",
		"settings": "settings", "preferences": "settings", "config": "settings",
		"about": "about", "info": "about",
	}
	for in, want := range aliases {
		got, ok := normalizePage(in)
		if !ok || got != want {
			t.Errorf("normalizePage(%q) = (%q, %v), want (%q, true)", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "nope", "deck2", "dashboard"} {
		if got, ok := normalizePage(bad); ok || got != "" {
			t.Errorf("normalizePage(%q) = (%q, %v), want failure", bad, got, ok)
		}
	}
	// Every canonical page round-trips and matches the UI page list.
	for _, page := range ui.PageList() {
		got, ok := normalizePage(page)
		if !ok || got != page {
			t.Errorf("canonical page %q does not round-trip: (%q, %v)", page, got, ok)
		}
	}
}

func TestApplyOverrides(t *testing.T) {
	cfg := config.Default()
	cfg.Validate()
	if err := applyOverrides(&cfg, "nord", true, true, true); err != nil {
		t.Fatalf("applyOverrides: %v", err)
	}
	if cfg.Theme != "nord" || cfg.UseUnicode || !cfg.Compact || cfg.ShowBorders {
		t.Errorf("overrides not applied: theme=%s unicode=%v compact=%v borders=%v",
			cfg.Theme, cfg.UseUnicode, cfg.Compact, cfg.ShowBorders)
	}

	// Empty values leave the config untouched.
	before := cfg
	if err := applyOverrides(&cfg, "  ", false, false, false); err != nil {
		t.Fatalf("no-op overrides: %v", err)
	}
	if cfg.Theme != before.Theme || cfg.UseUnicode != before.UseUnicode || cfg.Compact != before.Compact || cfg.ShowBorders != before.ShowBorders {
		t.Error("empty overrides modified the config")
	}

	if err := applyOverrides(&cfg, "neon", false, false, false); err == nil {
		t.Error("unknown theme should be rejected")
	}
	if !validThemeName("Aurora ") || !validThemeName("gruvbox") || validThemeName("neon") {
		t.Error("validThemeName behaved unexpectedly")
	}
}

func TestLoadConfigRespectsCreateFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	path := filepath.Join(home, "custom", "config.json")

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("precondition failed: %v", err)
	}

	// create=false must not touch the filesystem.
	cfg, resolved, err := loadConfig(path, false)
	if err != nil {
		t.Fatalf("loadConfig(create=false): %v", err)
	}
	if resolved != path {
		t.Errorf("resolved = %q, want %q", resolved, path)
	}
	if cfg.Theme != "aurora" || cfg.Tashnet.Port != tashnet.DefaultPort || cfg.RefreshSeconds != 5 {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("loadConfig(create=false) must not create a config file")
	}

	// create=true writes defaults.
	cfg, _, err = loadConfig(path, true)
	if err != nil {
		t.Fatalf("loadConfig(create=true): %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file was not created: %v", err)
	}
	if cfg.Deck.Order == nil || len(cfg.Deck.Order) != 9 {
		t.Errorf("default deck order not populated: %v", cfg.Deck.Order)
	}

	// Modifications persist through saveConfig and reload.
	key, kerr := tashnet.NewKey()
	if kerr != nil {
		t.Fatal(kerr)
	}
	cfg.Theme = "dracula"
	cfg.Tashnet.Key = key
	if err := saveConfig(path, cfg); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	loaded, _, err := loadConfig(path, false)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if loaded.Theme != "dracula" || loaded.Tashnet.Key != key {
		t.Errorf("saved config did not round-trip: theme=%s keyMatch=%v", loaded.Theme, loaded.Tashnet.Key == key)
	}
	if !loaded.HasTashnetKey() {
		t.Error("HasTashnetKey should be true after saving a key")
	}

	// The default path honours TASH_HOME.
	def, err := resolveConfigPath("")
	if err != nil {
		t.Fatalf("resolveConfigPath: %v", err)
	}
	want := filepath.Join(home, "config.json")
	if runtime.GOOS == "windows" {
		if strings.ToLower(filepath.Clean(def)) != strings.ToLower(filepath.Clean(want)) {
			t.Errorf("default config path = %q, want %q", def, want)
		}
	} else if def != want {
		t.Errorf("default config path = %q, want %q", def, want)
	}
}

func TestConfigRedacted(t *testing.T) {
	cfg := config.Default()
	key, _ := tashnet.NewKey()
	cfg.Tashnet.Key = key
	red := config.Redacted(cfg)
	if red.Tashnet.Key == key || strings.Contains(red.Tashnet.Key, strings.TrimPrefix(key, tashnet.KeyPrefix)) {
		t.Error("Redacted exposed the Tashnet key")
	}
	if cfg.Tashnet.Key != key {
		t.Error("Redacted mutated the original config")
	}
	if !red.HasTashnetKey() {
		t.Error("redacted config should still report that a key is set")
	}
}

func TestPlansFor(t *testing.T) {
	mgr, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	jellyfin, _ := mgr.Get("jellyfin")
	plans := plansFor(jellyfin)
	for _, goos := range []string{"windows", "darwin", "linux"} {
		if len(plans[goos]) != 1 || !strings.Contains(plans[goos][0], "tash-jellyfin") || !strings.Contains(plans[goos][0], "docker compose") {
			t.Errorf("docker plan for %s = %v", goos, plans[goos])
		}
	}
	ts, _ := mgr.Get("tailscale")
	tsPlans := plansFor(ts)
	for _, goos := range []string{"windows", "darwin", "linux"} {
		want := ts.Install[goos]
		if len(tsPlans[goos]) != len(want) || len(want) == 0 {
			t.Errorf("system plan for %s = %v, want %v", goos, tsPlans[goos], want)
		}
	}
}

func TestFormattingHelpers(t *testing.T) {
	bytesCases := map[uint64]string{
		0:       "0 B",
		512:     "512 B",
		1023:    "1023 B",
		1024:    "1.0 KiB",
		1536:    "1.5 KiB",
		1 << 20: "1.0 MiB",
		5 << 30: "5.0 GiB",
	}
	for in, want := range bytesCases {
		if got := fmtBytes(in); got != want {
			t.Errorf("fmtBytes(%d) = %q, want %q", in, got, want)
		}
	}

	upCases := map[uint64]string{
		0:                        "0m 0s",
		59:                       "0m 59s",
		61:                       "1m 1s",
		3600:                     "1h 0m",
		3*3600 + 7*60 + 5:        "3h 7m",
		3*86400 + 7*3600 + 22*60: "3d 7h 22m",
	}
	for in, want := range upCases {
		if got := fmtUptime(in); got != want {
			t.Errorf("fmtUptime(%d) = %q, want %q", in, got, want)
		}
	}

	if minInt(2, 5) != 2 || minInt(5, 2) != 2 || minInt(3, 3) != 3 {
		t.Error("minInt is wrong")
	}
	if got := padCol("ab", 5); got != "ab   " {
		t.Errorf("padCol = %q", got)
	}
	if got := padCol("abcdef", 3); got != "abcdef " {
		t.Errorf("padCol long = %q", got)
	}
}

func TestParseFlagsAcceptsInterspersedFlags(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	yes := fs.Bool("yes", false, "")
	port := fs.Int("port", 0, "")
	name := fs.String("name", "", "")
	verbose := fs.Bool("v", false, "")

	args := []string{"app-id", "--yes", "--port", "9000", "extra", "--name=hello", "-v"}
	if err := parseFlags(fs, args); err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if !*yes || *port != 9000 || *name != "hello" || !*verbose {
		t.Fatalf("flags not parsed: yes=%v port=%d name=%q v=%v", *yes, *port, *name, *verbose)
	}
	if fs.NArg() != 2 || fs.Arg(0) != "app-id" || fs.Arg(1) != "extra" {
		t.Fatalf("positional args = %v", fs.Args())
	}

	// "--" stops flag parsing; everything after it is positional.
	fs2 := flag.NewFlagSet("test2", flag.ContinueOnError)
	fs2.SetOutput(io.Discard)
	yes2 := fs2.Bool("yes", false, "")
	if err := parseFlags(fs2, []string{"--yes", "--", "--not-a-flag", "x"}); err != nil {
		t.Fatalf("parseFlags with --: %v", err)
	}
	if !*yes2 || fs2.NArg() != 2 || fs2.Arg(0) != "--not-a-flag" {
		t.Fatalf("unexpected result: yes=%v args=%v", *yes2, fs2.Args())
	}

	// Unknown flags still produce an error.
	fs3 := flag.NewFlagSet("test3", flag.ContinueOnError)
	fs3.SetOutput(io.Discard)
	if err := parseFlags(fs3, []string{"x", "--bogus"}); err == nil {
		t.Fatal("expected an error for an unknown flag")
	}

	// -h / --help yields flag.ErrHelp so callers can exit 0.
	fs4 := flag.NewFlagSet("test4", flag.ContinueOnError)
	fs4.SetOutput(io.Discard)
	if err := parseFlags(fs4, []string{"x", "--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("expected flag.ErrHelp, got %v", err)
	}
	if code := flagExit(nil); code != 2 {
		t.Errorf("flagExit(nil) = %d, want 2", code)
	}
}

func TestVersionFlagHelpers(t *testing.T) {
	if validThemeName("") {
		t.Error("empty theme name should not be valid")
	}
	for _, name := range config.Themes {
		if !validThemeName(name) {
			t.Errorf("theme %q should be valid", name)
		}
	}
}

func TestCustomThemeAcceptedByOverrides(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	if validThemeName("ocean-test") {
		t.Fatal("unsaved custom theme should not be valid")
	}
	if _, err := config.SaveCustomTheme("ocean-test", "#1188CC", nil); err != nil {
		t.Fatalf("SaveCustomTheme: %v", err)
	}
	if !validThemeName("ocean-test") {
		t.Fatal("saved custom theme should be valid")
	}
	found := false
	for _, name := range availableThemes() {
		if name == "ocean-test" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("availableThemes() = %v, missing saved custom theme", availableThemes())
	}
	cfg := config.Default()
	if err := applyOverrides(&cfg, "Ocean-Test", false, false, false); err != nil {
		t.Fatalf("applyOverrides custom theme: %v", err)
	}
	if cfg.Theme != "ocean-test" {
		t.Errorf("cfg.Theme = %q, want ocean-test", cfg.Theme)
	}
	if err := applyOverrides(&cfg, "missing-theme", false, false, false); err == nil {
		t.Error("unknown theme override should fail")
	}
	// A theme file that fails validation must not be accepted.
	dir, err := config.ThemesDir()
	if err != nil {
		t.Fatalf("ThemesDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte(`{"name":"broken","accent":"not-a-color"}`), 0o600); err != nil {
		t.Fatalf("write broken theme: %v", err)
	}
	if validThemeName("broken") {
		t.Error("invalid custom theme file should not be accepted")
	}
}
