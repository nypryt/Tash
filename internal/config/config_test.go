package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tash.dev/tash/internal/geo"
)

func TestValidateNormalizesLocations(t *testing.T) {
	c := Default()
	c.Locations = map[string]geo.Location{
		"Atlas":                {Lat: 51.5074, Lon: -0.1278, City: "London"},
		"kite.example.ts.net.": {Lat: 35.6762, Lon: 139.6503, City: "Tokyo"},
		"zero":                 {},
		"bad":                  {Lat: 200, Lon: 10},
		"  spaced.example.  ":  {Lat: -33.8688, Lon: 151.2093, City: "Sydney"},
		"":                     {Lat: 1, Lon: 2},
	}
	c.Validate()

	if _, ok := c.Locations["zero"]; ok {
		t.Error("zero location should be dropped")
	}
	if _, ok := c.Locations["bad"]; ok {
		t.Error("invalid location should be dropped")
	}
	if _, ok := c.Locations[""]; ok {
		t.Error("empty key should be dropped")
	}
	if len(c.Locations) != 3 {
		t.Fatalf("expected 3 normalized locations, got %d: %#v", len(c.Locations), c.Locations)
	}
	if loc, ok := c.FindLocation("ATLAS"); !ok || loc.City != "London" {
		t.Errorf("expected case-insensitive lookup for atlas, got %#v ok=%v", loc, ok)
	}
	if loc, ok := c.FindLocation("KITE.EXAMPLE.TS.NET."); !ok || loc.City != "Tokyo" {
		t.Errorf("expected trailing-dot lookup for kite, got %#v ok=%v", loc, ok)
	}
	if loc, ok := c.FindLocation("spaced.example"); !ok || loc.City != "Sydney" {
		t.Errorf("expected trimmed lookup for spaced, got %#v ok=%v", loc, ok)
	}
}

func TestValidateClampsAndRepairs(t *testing.T) {
	c := Config{
		Version:        0,
		Theme:          "neon",
		RefreshSeconds: 1,
		Deck:           Deck{Order: []string{"docker", "docker", "bogus", "system"}},
		Network:        Network{ProbeTimeoutMS: 1, DiscoveryTTLSeconds: 9999, PingTimeoutSeconds: 1},
		Tashnet:        Tashnet{Port: 80},
		Plugins:        Plugins{TimeoutSeconds: 999},
	}
	c.Validate()

	if c.Version != SchemaVersion {
		t.Errorf("version = %d, want %d", c.Version, SchemaVersion)
	}
	if c.Theme != "aurora" {
		t.Errorf("theme = %q, want aurora", c.Theme)
	}
	if c.RefreshSeconds != 2 {
		t.Errorf("refresh = %d, want 2", c.RefreshSeconds)
	}
	if c.Network.ProbeTimeoutMS != 200 || c.Network.DiscoveryTTLSeconds != 600 || c.Network.PingTimeoutSeconds != 2 {
		t.Errorf("network clamps wrong: %+v", c.Network)
	}
	if c.Tashnet.Port != 1024 {
		t.Errorf("tashnet port = %d, want 1024", c.Tashnet.Port)
	}
	if c.Plugins.TimeoutSeconds != 120 {
		t.Errorf("plugins timeout = %d, want 120", c.Plugins.TimeoutSeconds)
	}
	if c.Tashnet.AgentID == "" {
		t.Error("agent id should be generated")
	}
	if c.Tashnet.Name == "" {
		t.Error("device name should fall back to hostname")
	}
	if len(c.Deck.Order) != len(deckCards) {
		t.Fatalf("deck order = %v, want all %d cards", c.Deck.Order, len(deckCards))
	}
	if c.Deck.Order[0] != "docker" || c.Deck.Order[1] != "system" {
		t.Errorf("deck order should keep valid entries first: %v", c.Deck.Order)
	}
	if c.ClockFormat != DefaultClockFormat {
		t.Errorf("clock format = %q, want default %q", c.ClockFormat, DefaultClockFormat)
	}
	if c.Nav.Position != "left" {
		t.Errorf("nav position = %q, want left", c.Nav.Position)
	}
	if c.NAS.QuotaBytes != DefaultNASQuotaBytes {
		t.Errorf("NAS quota = %d, want default %d", c.NAS.QuotaBytes, DefaultNASQuotaBytes)
	}
	if len(c.Keymap) != len(KeyActions) {
		t.Errorf("keymap has %d entries, want %d", len(c.Keymap), len(KeyActions))
	}
}

func TestNormalizeAndReservedKeys(t *testing.T) {
	cases := map[string]string{
		" ":             " ",
		"space":         " ",
		"Space":         " ",
		"escape":        "esc",
		"return":        "enter",
		"del":           "delete",
		"tab":           "tab",
		"shift+tab":     "shift+tab",
		"ctrl+k":        "ctrl+k",
		"Ctrl+Z":        "ctrl+z",
		"ctrl+c":        "",
		"ctrl+i":        "tab",
		"ctrl+m":        "enter",
		"ctrl+h":        "backspace",
		"ctrl+t":        "ctrl+t",
		"ctrl+ab":       "",
		"x":             "x",
		"not-a-key":     "",
		"   ":           "",
		"ctrl+1":        "",
		"pgup":          "pgup",
		"light":         "",
		"shift+tab+alt": "",
		"alt+A":         "alt+a",
		"alt+x":         "alt+x",
		"alt+ ":         "",
		"f12":           "f12",
		"insert":        "insert",
		"ctrl+home":     "ctrl+home",
	}
	for in, want := range cases {
		if got := NormalizeKey(in); got != want {
			t.Errorf("NormalizeKey(%q) = %q, want %q", in, got, want)
		}
	}
	for _, k := range []string{"", "ctrl+c"} {
		if !ReservedKey(k) {
			t.Errorf("ReservedKey(%q) = false, want true", k)
		}
	}
	for _, k := range []string{"q", "?", ":", "r", "t", "x", "ctrl+k", "tab", "shift+tab", "nas",
		"up", "down", "left", "right", "enter", "esc", "backspace", "delete", "pgup", "pgdown",
		"home", "end", " ", "0", "5", "9", "j", "k", "h", "l", "g", "G", "f1", "alt+a"} {
		if ReservedKey(k) {
			t.Errorf("ReservedKey(%q) = true, want false", k)
		}
	}
}

func TestValidateClockNavKeymapAndNAS(t *testing.T) {
	c := Default()
	c.ClockFormat = "   "
	c.ClockTimezone = "Not/AZone"
	c.Nav.Position = "diagonal"
	c.NAS.QuotaBytes = 1
	c.Keymap = map[string]string{
		"quit":           "x",
		"help":           "x",      // duplicate of quit -> default ?
		"palette":        "up",     // valid now (every key except ctrl+c is free)
		"refresh":        "ctrl+c", // hard-wired quit -> default r
		"theme":          "f",      // valid because catalog_search moves off f first
		"catalog_search": "y",      // valid custom binding
		"nas_quota":      "q",      // valid now; quit was moved to x
		"unknown":        "z",      // ignored
	}
	c.Validate()
	if c.ClockFormat != DefaultClockFormat {
		t.Errorf("clock format = %q, want default", c.ClockFormat)
	}
	if c.ClockTimezone != "" {
		t.Errorf("invalid timezone survived: %q", c.ClockTimezone)
	}
	if c.Nav.Position != "left" {
		t.Errorf("nav position = %q, want left", c.Nav.Position)
	}
	if c.NAS.QuotaBytes != MinNASQuotaBytes {
		t.Errorf("NAS quota = %d, want min %d", c.NAS.QuotaBytes, MinNASQuotaBytes)
	}
	if got := c.Key("quit"); got != "x" {
		t.Errorf("quit = %q, want x", got)
	}
	if got := c.Key("help"); got != "?" {
		t.Errorf("duplicate help = %q, want default ?", got)
	}
	if got := c.Key("palette"); got != "up" {
		t.Errorf("palette = %q, want up", got)
	}
	if got := c.Key("refresh"); got != "r" {
		t.Errorf("refresh = %q, want default r", got)
	}
	if got := c.Key("theme"); got != "f" {
		t.Errorf("theme = %q, want f", got)
	}
	if got := c.Key("catalog_search"); got != "y" {
		t.Errorf("catalog_search = %q, want y", got)
	}
	if got := c.Key("nas_quota"); got != "q" {
		t.Errorf("nas_quota = %q, want q", got)
	}
	if got := c.Key("nav_next"); got != "tab" || c.Key("nav_prev") != "shift+tab" {
		t.Errorf("missing actions not filled with defaults: next=%q prev=%q", c.Key("nav_next"), c.Key("nav_prev"))
	}
	if _, ok := c.Keymap["unknown"]; ok {
		t.Error("unknown keymap action should be dropped")
	}

	c.ClockFormat = "15:04:05"
	c.ClockTimezone = "Europe/Stockholm"
	c.Nav.Position = "bottom"
	c.NAS.QuotaBytes = MaxNASQuotaBytes * 2
	c.Validate()
	if c.ClockFormat != "15:04:05" || c.Nav.Position != "bottom" {
		t.Errorf("valid clock/nav settings were changed: %q / %q", c.ClockFormat, c.Nav.Position)
	}
	if c.NAS.QuotaBytes != MaxNASQuotaBytes {
		t.Errorf("NAS quota = %d, want max %d", c.NAS.QuotaBytes, MaxNASQuotaBytes)
	}
	if loc := c.ClockLocation(); loc == nil || loc.String() != "Europe/Stockholm" {
		t.Errorf("ClockLocation = %v, want Europe/Stockholm", loc)
	}
	ts := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	stamp := c.FormatClock(ts)
	loc, _ := time.LoadLocation("Europe/Stockholm")
	if want := ts.In(loc).Format("15:04:05"); stamp != want {
		t.Errorf("FormatClock = %q, want %q", stamp, want)
	}
}

func TestValidateMigratesV1ToV2AndKeepsNASVisible(t *testing.T) {
	c := Config{Version: 1, Modules: Modules{Docker: true, Tailscale: true}}
	c.Validate()
	if c.Version != SchemaVersion {
		t.Errorf("version = %d, want %d", c.Version, SchemaVersion)
	}
	if !c.Modules.NAS {
		t.Error("v1 config should gain the NAS module on migration")
	}
}

func TestLoadToleratesUTF8BOM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := []byte{0xEF, 0xBB, 0xBF}
	body = append(body, []byte(`{"version":1,"theme":"nord"}`)...)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load with BOM: %v", err)
	}
	if cfg.Theme != "nord" || cfg.Version != SchemaVersion || !cfg.Modules.NAS {
		t.Errorf("unexpected config: theme=%q version=%d nas=%v", cfg.Theme, cfg.Version, cfg.Modules.NAS)
	}
}

func TestFormatClockFallsBackToSystemForBadZone(t *testing.T) {
	c := Default()
	c.ClockFormat = "15:04"
	c.ClockTimezone = "Not/AZone"
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got, want := c.FormatClock(ts), ts.Local().Format("15:04"); got != want {
		t.Errorf("FormatClock with invalid zone = %q, want local %q", got, want)
	}
}

func TestValidateDisplayAndPrivacy(t *testing.T) {
	c := Default()
	for _, mode := range DiskModes {
		c.Display.DiskMode = mode
		c.Validate()
		if c.Display.DiskMode != mode {
			t.Errorf("valid disk mode %q rewritten to %q", mode, c.Display.DiskMode)
		}
		if DiskModeLabel(mode) == "" {
			t.Errorf("disk mode %q has no label", mode)
		}
	}
	c.Display.DiskMode = "bogus"
	c.Validate()
	if c.Display.DiskMode != DefaultDiskMode {
		t.Errorf("invalid disk mode = %q, want %q", c.Display.DiskMode, DefaultDiskMode)
	}

	// Privacy enabled with no categories selected must fail safe to all on.
	c = Default()
	c.Privacy = Privacy{Enabled: true}
	c.Validate()
	if !c.Privacy.Enabled {
		t.Error("validate should keep privacy enabled")
	}
	if c.Privacy != (Privacy{
		Enabled: true, Email: true, Hostnames: true, Locations: true, IPs: true,
		Paths: true, Network: true, Files: true, Plugins: true,
	}) {
		t.Errorf("privacy fail-safe did not enable every category: %+v", c.Privacy)
	}
	// A partial selection is preserved.
	c = Default()
	c.Privacy = Privacy{Enabled: true, IPs: true, Email: true}
	c.Validate()
	if !c.Privacy.IPs || !c.Privacy.Email || c.Privacy.Paths || c.Privacy.Hostnames {
		t.Errorf("privacy field selection changed unexpectedly: %+v", c.Privacy)
	}
	// Disabled privacy with no categories is valid (categories can be chosen later).
	c = Default()
	c.Privacy = Privacy{}
	c.Validate()
	if c.Privacy.Enabled || c.Privacy.AnyField() {
		t.Errorf("disabled privacy should stay empty: %+v", c.Privacy)
	}
}

func TestPrivacyJSONFieldNamesRoundTrip(t *testing.T) {
	c := Default()
	c.Privacy = Privacy{Enabled: true, Email: true, Locations: true, Paths: true, Files: true}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatalf("decode marshaled config: %v", err)
	}
	var got map[string]bool
	if err := json.Unmarshal(top["privacy"], &got); err != nil {
		t.Fatalf("decode marshaled privacy: %v", err)
	}
	want := map[string]bool{
		"enabled": true, "email": true, "hostnames": false, "locations": true,
		"ips": false, "paths": true, "network": false, "files": true, "plugins": false,
	}
	if len(got) != len(want) {
		t.Errorf("privacy JSON keys = %v, want %v", got, want)
	}
	for k, v := range want {
		if gotVal, ok := got[k]; !ok || gotVal != v {
			t.Errorf("privacy JSON[%q] = %v (present %v), want %v", k, gotVal, ok, v)
		}
	}
	// The documented JSON field names must load back into the struct fields.
	var loaded Config
	if err := json.Unmarshal([]byte(`{"privacy":{"enabled":true,"email":true,"hostnames":false,"locations":true,"ips":false,"paths":true,"network":false,"files":true,"plugins":false}}`), &loaded); err != nil {
		t.Fatalf("unmarshal documented privacy JSON: %v", err)
	}
	if loaded.Privacy != c.Privacy {
		t.Errorf("privacy round-trip = %+v, want %+v", loaded.Privacy, c.Privacy)
	}
}

func TestCustomThemeStorageValidation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)

	path, err := SaveCustomTheme("Ocean_Blue-1", "#12ab34", nil)
	if err != nil {
		t.Fatalf("SaveCustomTheme: %v", err)
	}
	dir, err := ThemesDir()
	if err != nil {
		t.Fatalf("ThemesDir: %v", err)
	}
	if filepath.Dir(path) != dir {
		t.Errorf("theme saved outside themes dir: %s vs %s", path, dir)
	}
	if filepath.Base(path) != "ocean_blue-1.json" {
		t.Errorf("unexpected theme filename %q", filepath.Base(path))
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read theme: %v", err)
	}
	if !strings.Contains(string(raw), `"accent": "#12AB34"`) {
		t.Errorf("accent not normalized to uppercase in file: %s", raw)
	}
	ct, ok := LoadCustomTheme("OCEAN_BLUE-1")
	if !ok || ct.Name != "ocean_blue-1" || ct.Accent != "#12AB34" {
		t.Fatalf("LoadCustomTheme = %+v ok=%v", ct, ok)
	}
	if !IsValidTheme("ocean_blue-1") || !IsValidTheme(" Ocean_Blue-1 ") {
		t.Error("saved custom theme should validate")
	}
	if names := CustomThemeNames(); len(names) != 1 || names[0] != "ocean_blue-1" {
		t.Errorf("CustomThemeNames = %v", names)
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
			t.Errorf("theme file permissions too open: %o", st.Mode().Perm())
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".theme-") {
			t.Errorf("leftover temp file %s", e.Name())
		}
	}

	// Overrides round-trip and reject unknown slots or bad colors.
	if _, err := SaveCustomTheme("override", "#112233", map[string]string{"accent": "#aabbcc", "panel": "#010203"}); err != nil {
		t.Fatalf("override save: %v", err)
	}
	ct, ok = LoadCustomTheme("override")
	if !ok || ct.Colors["accent"] != "#AABBCC" || ct.Colors["panel"] != "#010203" {
		t.Errorf("override theme round-trip failed: %+v ok=%v", ct, ok)
	}
	for _, bad := range []struct {
		name   string
		accent string
		colors map[string]string
	}{
		{"aurora", "#112233", nil}, // built-in reserved
		{"bad name", "#112233", nil},
		{"-leading", "#112233", nil},
		{"../escape", "#112233", nil},
		{strings.Repeat("a", 33), "#112233", nil},
		{"valid", "112233", nil},
		{"valid", "#12345", nil},
		{"valid", "#GGGGGG", nil},
		{"valid", "#112233", map[string]string{"accent": "#12345"}},
		{"valid", "#112233", map[string]string{"nope": "#AABBCC"}},
	} {
		if _, err := SaveCustomTheme(bad.name, bad.accent, bad.colors); err == nil {
			t.Errorf("SaveCustomTheme(%q,%q,%v) should fail", bad.name, bad.accent, bad.colors)
		}
	}
	// Custom names never shadow built-ins.
	if !IsValidTheme("aurora") || IsValidTheme("neon") {
		t.Error("theme validity mismatch for built-in/unknown themes")
	}

	// Corrupt, mismatched and empty theme files are ignored.
	if err := os.WriteFile(filepath.Join(dir, "corrupt.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mismatch.json"), []byte(`{"name":"other","accent":"#112233"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "empty.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	names := CustomThemeNames()
	for _, unwanted := range []string{"corrupt", "mismatch", "empty"} {
		for _, n := range names {
			if n == unwanted {
				t.Errorf("invalid theme %q should be ignored, got %v", unwanted, names)
			}
		}
		if IsValidTheme(unwanted) {
			t.Errorf("invalid theme %q should not validate", unwanted)
		}
	}

	// Custom themes survive config validation, and unknown themes still fall back.
	c := Default()
	c.Theme = "ocean_blue-1"
	c.Validate()
	if c.Theme != "ocean_blue-1" {
		t.Errorf("Validate dropped valid custom theme: %q", c.Theme)
	}
	c.Theme = "neon"
	c.Validate()
	if c.Theme != "aurora" {
		t.Errorf("unknown theme = %q, want aurora", c.Theme)
	}
}

func TestValidateGradientColors(t *testing.T) {
	// Optional gradient stops are absent by default so old configs keep using
	// the active theme's colors and serialize without extra keys.
	c := Default()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("marshal default config: %v", err)
	}
	if strings.Contains(string(b), "gradient_from") || strings.Contains(string(b), "gradient_to") {
		t.Errorf("default config should omit unset gradient stops: %s", b)
	}

	// Valid stops are trimmed and normalized to upper-case #RRGGBB.
	c.GradientFrom = "  #a1b2c3 "
	c.GradientTo = " #d4e5f6"
	c.Validate()
	if c.GradientFrom != "#A1B2C3" || c.GradientTo != "#D4E5F6" {
		t.Errorf("gradient normalization = %q / %q", c.GradientFrom, c.GradientTo)
	}
	b, err = json.Marshal(c)
	if err != nil {
		t.Fatalf("marshal custom gradient: %v", err)
	}
	if !strings.Contains(string(b), `"gradient_from":"#A1B2C3"`) || !strings.Contains(string(b), `"gradient_to":"#D4E5F6"`) {
		t.Errorf("custom gradient stops missing from JSON: %s", b)
	}
	var loaded Config
	if err := json.Unmarshal(b, &loaded); err != nil {
		t.Fatalf("unmarshal custom gradient: %v", err)
	}
	loaded.Validate()
	if loaded.GradientFrom != c.GradientFrom || loaded.GradientTo != c.GradientTo {
		t.Errorf("gradient round-trip = %q / %q, want %q / %q",
			loaded.GradientFrom, loaded.GradientTo, c.GradientFrom, c.GradientTo)
	}

	// Invalid or partial stops are cleared independently so the theme default
	// fills only the invalid endpoint.
	c.GradientFrom = "nope"
	c.GradientTo = "#00ff00"
	c.Validate()
	if c.GradientFrom != "" || c.GradientTo != "#00FF00" {
		t.Errorf("partial gradient validation = %q / %q", c.GradientFrom, c.GradientTo)
	}
	for _, bad := range []string{"#12345", "#GGGGGG", "112233", "#11223344"} {
		c.GradientFrom, c.GradientTo = bad, bad
		c.Validate()
		if c.GradientFrom != "" || c.GradientTo != "" {
			t.Errorf("invalid gradient %q survived validation: %q / %q", bad, c.GradientFrom, c.GradientTo)
		}
	}
}

func TestNormalizeKeyExtendedKeys(t *testing.T) {
	cases := map[string]string{
		"alt+up":              "alt+up",
		"alt+enter":           "alt+enter",
		"alt+esc":             "alt+esc",
		"alt+tab":             "alt+tab",
		"alt+space":           "alt+ ",
		"alt+f5":              "alt+f5",
		"alt+ctrl+up":         "alt+ctrl+up",
		"alt+shift+up":        "alt+shift+up",
		"alt+ctrl+shift+left": "alt+ctrl+shift+left",
		"alt+ctrl+i":          "alt+tab",
		"alt+ctrl+m":          "alt+enter",
		"alt+ctrl+h":          "alt+ctrl+h",
		"alt+ctrl+c":          "",
		"alt+ctrl+a":          "alt+ctrl+a",
		"ctrl+space":          "ctrl+@",
		"alt+ctrl+space":      "alt+ctrl+@",
		"pageup":              "pgup",
		"pagedown":            "pgdown",
		"pgdn":                "pgdown",
		"f20":                 "f20",
		"alt+å":               "alt+å",
		"å":                   "å",
		"+":                   "+",
		"a":                   "a",
		"A":                   "A",
		"alt+plus+key":        "",
	}
	for in, want := range cases {
		if got := NormalizeKey(in); got != want {
			t.Errorf("NormalizeKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateMigratesV2ToPiHoleAndBetaDefaults(t *testing.T) {
	// v2 configs predate the Pi-hole module; enabling it keeps existing
	// installs from silently losing the new page. Beta starts off.
	c := Default()
	c.Version = 2
	c.Modules.PiHole = false
	c.BetaRelease = false
	c.Validate()
	if !c.Modules.PiHole {
		t.Error("v2 migration should enable Pi-hole module")
	}
	if c.BetaRelease {
		t.Error("beta release should default off")
	}
	if c.PiHole.TimeoutSeconds != 4 {
		t.Errorf("Pi-hole timeout default = %d, want 4", c.PiHole.TimeoutSeconds)
	}
	// A current-version config preserves an explicit Pi-hole off.
	c.Version = SchemaVersion
	c.Modules.PiHole = false
	c.Validate()
	if c.Modules.PiHole {
		t.Error("current config should preserve Pi-hole disabled")
	}
}

func TestValidatePiHoleAndRedaction(t *testing.T) {
	c := Default()
	c.PiHole.URL = "  HTTP://Pi.Hole:8089/admin/?x=1#frag  "
	c.PiHole.APIToken = "  tok-secret  "
	c.PiHole.Password = "  pw-secret  "
	c.PiHole.TimeoutSeconds = 0
	c.Validate()
	if c.PiHole.URL != "http://pi.hole:8089/admin" {
		t.Errorf("Pi-hole URL normalization = %q", c.PiHole.URL)
	}
	if c.PiHole.APIToken != "tok-secret" || c.PiHole.Password != "pw-secret" {
		t.Errorf("Pi-hole secrets not trimmed: %q / %q", c.PiHole.APIToken, c.PiHole.Password)
	}
	if c.PiHole.TimeoutSeconds != 4 {
		t.Errorf("Pi-hole timeout = %d, want 4", c.PiHole.TimeoutSeconds)
	}
	if strings.HasSuffix(c.PiHole.URL, "/") {
		t.Errorf("Pi-hole URL kept trailing slash: %q", c.PiHole.URL)
	}
	for _, raw := range []string{"pi.hole", "ftp://pi.hole", "http://", "javascript:alert(1)", "://bad"} {
		c.PiHole.URL = raw
		c.Validate()
		if c.PiHole.URL != "" {
			t.Errorf("invalid Pi-hole URL %q survived as %q", raw, c.PiHole.URL)
		}
	}
	c.PiHole.URL = "https://example.test/"
	c.PiHole.TimeoutSeconds = 99
	c.Validate()
	if c.PiHole.URL != "https://example.test" || c.PiHole.TimeoutSeconds != 30 {
		t.Errorf("Pi-hole clamp = %q / %d", c.PiHole.URL, c.PiHole.TimeoutSeconds)
	}
	c.PiHole.TimeoutSeconds = 1
	c.Validate()
	c.PiHole.TimeoutSeconds = 0
	c.Validate()
	if c.PiHole.TimeoutSeconds != 4 {
		t.Errorf("zero timeout reset = %d, want 4", c.PiHole.TimeoutSeconds)
	}

	red := Redacted(c)
	if red.PiHole.Password == "pw-secret" || !strings.Contains(red.PiHole.Password, "•") {
		t.Errorf("password not redacted: %q", red.PiHole.Password)
	}
	if red.PiHole.APIToken == "tok-secret" || !strings.Contains(red.PiHole.APIToken, "•") {
		t.Errorf("token not redacted: %q", red.PiHole.APIToken)
	}
	if c.PiHole.Password != "pw-secret" || c.PiHole.APIToken != "tok-secret" {
		t.Error("Redacted mutated the original config")
	}
	if red.PiHole.URL != c.PiHole.URL {
		t.Errorf("URL should stay readable: %q", red.PiHole.URL)
	}
	if red.Tashnet.Key != "" && !strings.Contains(red.Tashnet.Key, "•") {
		t.Errorf("Tashnet key not redacted: %q", red.Tashnet.Key)
	}
}

func TestLoadRecoversFromCorruptConfigBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Older valid backup, newer corrupt backup: recovery must skip the broken
	// one and load the latest parseable backup.
	older := Default()
	older.Theme = "nord"
	older.Tashnet.Name = "recovered-old"
	olderB, _ := json.Marshal(older)
	if err := os.WriteFile(filepath.Join(dir, "config.backup-20260101-000000.json"), olderB, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.backup-20260201-000000.json"), []byte("{also broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load with valid backup failed: %v", err)
	}
	if got.Theme != "nord" || got.Tashnet.Name != "recovered-old" {
		t.Errorf("recovered config = theme %q name %q", got.Theme, got.Tashnet.Name)
	}

	newer := Default()
	newer.Theme = "dracula"
	newer.Tashnet.Name = "recovered-new"
	newerB, _ := json.Marshal(newer)
	if err := os.WriteFile(filepath.Join(dir, "config.backup-20260301-000000.json"), newerB, 0o600); err != nil {
		t.Fatal(err)
	}
	got, _, err = Load(path)
	if err != nil {
		t.Fatalf("Load with newer backup failed: %v", err)
	}
	if got.Theme != "dracula" || got.Tashnet.Name != "recovered-new" {
		t.Errorf("latest backup not chosen: theme %q name %q", got.Theme, got.Tashnet.Name)
	}

	// Without any parseable backup the parse error surfaces.
	empty := t.TempDir()
	badPath := filepath.Join(empty, "config.json")
	if err := os.WriteFile(badPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(badPath); err == nil {
		t.Error("Load should fail when no backup is usable")
	}
}

func TestValidateKeymapCanonicalAliases(t *testing.T) {
	c := Default()
	c.Keymap = map[string]string{
		"quit": "ctrl+i", // canonicalizes to tab, owned by nav_next
		"help": "ctrl+h", // canonicalizes to backspace, free
	}
	c.Validate()
	if got := c.Key("quit"); got != "q" {
		t.Errorf("quit took conflicting tab alias: %q", got)
	}
	if got := c.Key("help"); got != "backspace" {
		t.Errorf("help = %q, want backspace", got)
	}
	c.Keymap = map[string]string{
		"quit":   "alt+up",
		"search": "/",
		"theme":  "ctrl+c",
	}
	c.Validate()
	if got := c.Key("quit"); got != "alt+up" {
		t.Errorf("quit alt+up = %q", got)
	}
	if got := c.Key("theme"); got != "t" {
		t.Errorf("ctrl+c should be rejected, theme = %q", got)
	}
}

func TestFutureConfigFieldsSurviveDowngradeSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	future := `{
  "version": 99,
  "theme": "rainbow",
  "future_top": {"keep": [1, 2, 3]},
  "deck": {"order": ["system"], "show_status": true, "future_card": "yes"},
  "tashnet": {"port": 47821, "future_transport": "quic"},
  "web_term": {"enabled": false, "port": 9090, "future_tls": true}
}`
	if err := os.WriteFile(path, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != 99 {
		t.Fatalf("future schema version was lowered to %d", cfg.Version)
	}
	cfg.Theme = "nord"
	if err := SaveTo(path, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if v, ok := got["future_top"]; !ok || v == nil {
		t.Fatalf("unknown top-level field lost: %s", raw)
	}
	if got["version"].(float64) != 99 || got["theme"] != "nord" {
		t.Fatalf("known values not preserved/updated: %s", raw)
	}
	if deck, ok := got["deck"].(map[string]any); !ok || deck["future_card"] != "yes" || deck["show_status"] != true {
		t.Fatalf("unknown deck field lost: %s", raw)
	}
	if tn, ok := got["tashnet"].(map[string]any); !ok || tn["future_transport"] != "quic" {
		t.Fatalf("unknown tashnet field lost: %s", raw)
	}
	if wt, ok := got["web_term"].(map[string]any); !ok || wt["future_tls"] != true {
		t.Fatalf("unknown web_term field lost: %s", raw)
	}
	// A known omitted field must not be resurrected from the old file.
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "clock_timezone") {
		t.Fatalf("unexpected stale field: %s", data)
	}
}

func TestWebTermAndStatusDefaults(t *testing.T) {
	c := Default()
	c.Validate()
	if c.WebTerm.Port != DefaultWebTermPort || c.WebTerm.Enabled {
		t.Fatalf("unexpected webterm defaults: %+v", c.WebTerm)
	}
	if !c.CardEnabled("status") || !c.Deck.ShowStatus {
		t.Fatal("status deck card should be enabled by default")
	}
	if c.WebTerm.Port == 0 {
		t.Fatal("webterm port must default")
	}
}
