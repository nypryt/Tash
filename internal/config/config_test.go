package config

import (
	"os"
	"path/filepath"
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
		"ctrl+i":        "",
		"ctrl+m":        "",
		"ctrl+ab":       "",
		"x":             "x",
		"not-a-key":     "",
		"   ":           "",
		"ctrl+1":        "",
		"pgup":          "pgup",
		"light":         "",
		"shift+tab+alt": "",
	}
	for in, want := range cases {
		if got := NormalizeKey(in); got != want {
			t.Errorf("NormalizeKey(%q) = %q, want %q", in, got, want)
		}
	}
	for _, k := range []string{"", "ctrl+c", "up", "down", "left", "right", "enter", "esc", "backspace", "delete", "pgup", "pgdown", "home", "end", " ", "0", "5", "9", "j", "k", "h", "l", "g", "G"} {
		if !ReservedKey(k) {
			t.Errorf("ReservedKey(%q) = false, want true", k)
		}
	}
	for _, k := range []string{"q", "?", ":", "r", "t", "x", "ctrl+k", "tab", "shift+tab", "nas"} {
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
		"quit":      "x",
		"help":      "x",      // duplicate of quit -> default ?
		"palette":   "up",     // reserved -> default :
		"refresh":   "ctrl+c", // hard-wired quit -> default r
		"theme":     "f",      // valid custom binding
		"nas_quota": "q",      // valid now (not reserved); quit was moved to x
		"unknown":   "z",      // ignored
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
	if got := c.Key("palette"); got != ":" {
		t.Errorf("reserved palette = %q, want default :", got)
	}
	if got := c.Key("refresh"); got != "r" {
		t.Errorf("refresh = %q, want default r", got)
	}
	if got := c.Key("theme"); got != "f" {
		t.Errorf("theme = %q, want f", got)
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
