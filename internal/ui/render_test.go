package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/demo"
	"tash.dev/tash/internal/version"
)

func demoCfg() config.Config {
	cfg := config.Default()
	cfg.Validate()
	return cfg
}

func checkFrame(t *testing.T, label, out string, width, height int) []string {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != height {
		t.Errorf("%s: got %d lines, want %d", label, len(lines), height)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > width {
			t.Errorf("%s: line %d is %d cells wide > %d: %q", label, i, w, width, ansi.Strip(l))
		}
	}
	return lines
}

func TestRenderEveryPageAcrossSizes(t *testing.T) {
	cfg := demoCfg()
	pages := PageList()
	if len(pages) != 10 {
		t.Fatalf("expected 10 pages, got %v", pages)
	}
	sizes := [][2]int{
		{20, 8}, {34, 10}, {50, 12}, {63, 15}, {64, 16}, {70, 20}, {80, 24},
		{91, 24}, {92, 24}, {100, 30}, {104, 30}, {120, 36}, {160, 48}, {200, 60},
	}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		for _, page := range pages {
			out := RenderDemo(cfg, page, w, h)
			checkFrame(t, page+" "+itoa(w)+"x"+itoa(h), out, w, h)
			if strings.TrimSpace(ansi.Strip(out)) == "" {
				t.Errorf("%s at %dx%d rendered nothing", page, w, h)
			}
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func TestRenderThemesAndDisplayModes(t *testing.T) {
	// Isolate custom theme discovery from themes saved in the developer's real
	// Tash config directory.
	t.Setenv("TASH_HOME", t.TempDir())
	// Tests run without a TTY, so force TrueColor (exactly like `tash render`)
	// before checking that themes actually emit ANSI styling.
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)

	pages := PageList()
	for _, theme := range ThemeNames() {
		cfg := demoCfg()
		cfg.Theme = theme
		for _, page := range pages {
			out := RenderDemo(cfg, page, 120, 36)
			checkFrame(t, theme+"/"+page, out, 120, 36)
			if !strings.Contains(out, "\x1b[") {
				t.Errorf("%s/%s: expected ANSI styling in colored output", theme, page)
			}
		}
	}

	// Different themes must produce different color sequences.
	if RenderDemo(withTheme(demoCfg(), "nord"), "deck", 120, 36) == RenderDemo(withTheme(demoCfg(), "dracula"), "deck", 120, 36) {
		t.Error("nord and dracula rendered identically in color mode")
	}

	modes := []struct {
		name string
		mod  func(*config.Config)
	}{
		{"ascii", func(c *config.Config) { c.UseUnicode = false }},
		{"no-borders", func(c *config.Config) { c.ShowBorders = false }},
		{"compact", func(c *config.Config) { c.Compact = true }},
		{"no-clock", func(c *config.Config) { c.ShowClock = false }},
		{"all-modes", func(c *config.Config) {
			c.UseUnicode = false
			c.ShowBorders = false
			c.Compact = true
			c.ShowClock = false
			c.Animations = false
		}},
	}
	for _, mode := range modes {
		for _, page := range pages {
			cfg := demoCfg()
			mode.mod(&cfg)
			cfg.Validate()
			for _, sz := range [][2]int{{64, 16}, {80, 24}, {120, 36}, {160, 44}} {
				out := RenderDemo(cfg, page, sz[0], sz[1])
				checkFrame(t, mode.name+"/"+page, out, sz[0], sz[1])
				plain := ansi.Strip(out)
				if !strings.Contains(plain, "TASH") {
					t.Errorf("%s/%s at %dx%d: header branding missing", mode.name, page, sz[0], sz[1])
				}
				if !cfg.UseUnicode {
					assertASCII(t, mode.name+"/"+page+" "+itoa(sz[0])+"x"+itoa(sz[1]), out)
				}
				// No raw template artefacts should ever leak to the screen.
				if strings.Contains(plain, "{{") || strings.Contains(plain, "%!") || strings.Contains(plain, "<nil>") {
					t.Errorf("%s/%s at %dx%d: suspicious formatting in output", mode.name, page, sz[0], sz[1])
				}
			}
		}
	}

	// ASCII mode must never emit a non-ASCII rune, including punctuation and
	// demo data such as "São Paulo" or "18°C".
	cfg := demoCfg()
	cfg.UseUnicode = false
	cfg.Theme = "mono"
	for _, mode := range []struct {
		name string
		mod  func(*config.Config)
	}{
		{"ascii", func(c *config.Config) {}},
		{"ascii-all-modes", func(c *config.Config) {
			c.ShowBorders = false
			c.Compact = true
			c.ShowClock = false
			c.Animations = false
		}},
	} {
		for _, page := range pages {
			c := cfg
			mode.mod(&c)
			c.Validate()
			for _, sz := range [][2]int{{64, 16}, {80, 24}, {120, 36}, {160, 44}} {
				out := RenderDemo(c, page, sz[0], sz[1])
				assertASCII(t, mode.name+"/"+page+" "+itoa(sz[0])+"x"+itoa(sz[1]), out)
			}
		}
	}
	assertASCII(t, "ascii too-small", RenderDemo(cfg, "deck", 50, 10))

	// Overlays (palette, help, confirm, prompt and detail views) must stay
	// strictly ASCII as well, even when they carry punctuation or accented data.
	a := NewApp(cfg, "", true)
	a.snap = demo.Snapshot(time.Now())
	a.now = a.snap.At
	overlays := []struct {
		name string
		open func()
	}{
		{"palette", func() { a.openPalette() }},
		{"help", func() { a.openHelp() }},
		{"confirm", func() {
			a.openConfirm("Remove container — demo", "This stops and removes the container · volumes are kept.", "remove")
		}},
		{"prompt", func() {
			a.openPrompt("Send message — atlas", "Type a message…", "Hello — café · 18°C", "send")
		}},
		{"detail", func() {
			a.openDetail("Detail — São Paulo", []string{
				"Line one · with a middle dot and an ellipsis…",
				"A long line that has to wrap because it is much wider than the overlay — with an em dash.",
				version.Copyright,
			})
		}},
	}
	for _, sz := range [][2]int{{64, 16}, {80, 24}, {120, 36}} {
		a.width, a.height = sz[0], sz[1]
		for _, ov := range overlays {
			ov.open()
			out := a.View()
			assertASCII(t, "ascii overlay "+ov.name+" "+itoa(sz[0])+"x"+itoa(sz[1]), out)
			for i, l := range strings.Split(out, "\n") {
				if w := ansi.StringWidth(l); w > sz[0] {
					t.Errorf("ascii overlay %s line %d is %d cells wide > %d: %q", ov.name, i, w, sz[0], ansi.Strip(l))
				}
			}
		}
	}
}

// assertASCII fails the test when the stripped frame contains any rune above
// U+007F. Escape sequences are removed first so styled frames can be checked.
func assertASCII(t *testing.T, label, out string) {
	t.Helper()
	plain := ansi.Strip(out)
	for _, r := range plain {
		if r > 0x7f {
			t.Errorf("%s: non-ASCII rune %q (%U)", label, r, r)
			return
		}
	}
}

func withTheme(cfg config.Config, theme string) config.Config {
	cfg.Theme = theme
	cfg.Validate()
	return cfg
}

func TestRenderPageContent(t *testing.T) {
	cfg := demoCfg()
	expect := map[string][]string{
		"deck":     {"Deck", "DEMO", "aurora-node", "Quick Actions", "Plugin Widgets", "Tashnet", "Docker"},
		"network":  {"Network", "Tailscale", "Tashnet", "aurora-node", "Network tn-"},
		"docker":   {"Docker", "Docker Engine", "Containers", "Stacks", "Images"},
		"catalog":  {"Catalog", "42 of 42 apps", "Tailscale", "Jellyfin", "Pi-hole"},
		"map":      {"Map", "Device Map", "zoom", "Map Points"},
		"nas":      {"NAS", "Tashnet NAS", "SHARED SPACE", "Local NAS", "backups", "home-backup.tar.gz", "used of", "Quota"},
		"plugins":  {"Plugins", "Plugin"},
		"settings": {"Settings", "APPEARANCE", "Theme"},
		"about":    {"About", "Copyright", "Nypr Studioz", "Opencode", "Nypr", "PolyForm Noncommercial", "Terms", "All rights", "reserved.", version.Short(), version.License, "TASH"},
	}
	for _, page := range PageList() {
		out := ansi.Strip(RenderDemo(cfg, page, 120, 36))
		for _, want := range expect[page] {
			if !strings.Contains(out, want) {
				t.Errorf("page %s at 120x36 missing %q", page, want)
			}
		}
	}

	// About keeps the copyright and license visible at the wide, two-column
	// layout as well as the stacked narrow layout.
	for _, size := range [][2]int{{120, 36}, {92, 30}, {80, 24}, {64, 16}} {
		out := ansi.Strip(RenderDemo(cfg, "about", size[0], size[1]))
		if !strings.Contains(out, "Nypr Studioz") && !strings.Contains(out, "Copyright") {
			t.Errorf("about at %dx%d lost its copyright notice", size[0], size[1])
		}
	}
}

func TestRenderTooSmallAndTinyTerminals(t *testing.T) {
	cfg := demoCfg()
	out := ansi.Strip(RenderDemo(cfg, "deck", 50, 10))
	checkFrame(t, "too-small 50x10", RenderDemo(cfg, "deck", 50, 10), 50, 10)
	if !strings.Contains(out, "too small") || !strings.Contains(out, "64×16") {
		t.Errorf("too-small screen should explain the minimum size, got:\n%s", out)
	}

	// Very small terminals must still produce a frame that never exceeds them.
	for _, sz := range [][2]int{{1, 1}, {10, 4}, {20, 8}, {33, 9}, {40, 12}, {63, 15}} {
		for _, page := range PageList() {
			raw := RenderDemo(cfg, page, sz[0], sz[1])
			checkFrame(t, "tiny "+itoa(sz[0])+"x"+itoa(sz[1]), raw, sz[0], sz[1])
		}
	}
}

func TestHiddenModuleFallsBackToDeck(t *testing.T) {
	cfg := demoCfg()
	cfg.Modules.Catalog = false
	cfg.Modules.Docker = false
	out := ansi.Strip(RenderDemo(cfg, "catalog", 120, 36))
	if strings.Contains(out, "42 of 42 apps") {
		t.Error("hidden catalog page should not be rendered")
	}
	if !strings.Contains(out, "Deck") || !strings.Contains(out, "Quick Actions") {
		t.Error("hidden page should fall back to the Deck")
	}
}

func TestRenderLayoutModesAndStaticAPI(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	pages := PageList()
	// Wide layout uses the sidebar; narrow layout switches to the nav strip.
	wide := ansi.Strip(RenderDemo(cfg, "deck", 120, 36))
	if !strings.Contains(wide, "Navigation") {
		t.Error("wide layout should show the Navigation sidebar")
	}
	narrowRaw := RenderDemo(cfg, "deck", 80, 24)
	narrow := ansi.Strip(narrowRaw)
	if strings.Contains(narrow, "Navigation") {
		t.Error("narrow layout should not render the sidebar")
	}
	// Compact nav falls back to icon+number for inactive items; the active
	// page keeps its full label.
	if !strings.Contains(narrow, "Deck") {
		t.Errorf("narrow nav strip should label the active page:\n%s", narrow)
	}
	checkFrame(t, "narrow", narrowRaw, 80, 24)

	// The static Render API must accept the same page names as RenderDemo.
	for _, page := range pages {
		if RenderDemo(cfg, page, 100, 30) == "" {
			t.Errorf("RenderDemo(%q) returned nothing", page)
		}
	}

	if got := PageByName("map"); got != PageMap {
		t.Errorf("PageByName(map) = %v", got)
	}
	if got := PageByName("no-such-page"); got != PageDeck {
		t.Errorf("unknown page should map to Deck, got %v", got)
	}
	names := ThemeNames()
	if len(names) != len(config.Themes) {
		t.Errorf("ThemeNames() = %v", names)
	}
	for i, name := range config.Themes {
		if names[i] != name {
			t.Errorf("ThemeNames()[%d] = %q, want %q", i, names[i], name)
		}
	}
}
