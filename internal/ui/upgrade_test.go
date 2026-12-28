package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tashnet"
)

func checkWidthMinusOne(t *testing.T, label, out string, width, height int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != height {
		t.Errorf("%s: got %d lines, want %d", label, len(lines), height)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > width-1 {
			t.Errorf("%s: line %d is %d cells wide > %d: %q", label, i, w, width-1, ansi.Strip(l))
		}
	}
}

func TestFramesNeverReachLastColumn(t *testing.T) {
	cfg := demoCfg()
	for _, page := range PageList() {
		for _, sz := range [][2]int{{64, 16}, {80, 24}, {100, 30}, {120, 36}, {160, 48}} {
			out := RenderDemo(cfg, page, sz[0], sz[1])
			checkWidthMinusOne(t, page+" "+itoa(sz[0])+"x"+itoa(sz[1]), out, sz[0], sz[1])
		}
	}
}

func TestNavNumbersContiguousWhenModulesHidden(t *testing.T) {
	cfg := demoCfg()
	cfg.Modules.Docker = false
	cfg.Modules.Map = false
	cfg.Modules.NAS = false
	a := NewApp(cfg, "", true)
	items := a.navItems()
	if len(items) == 0 {
		t.Fatal("no nav items")
	}
	for i, it := range items {
		if it.Num != i+1 {
			t.Errorf("nav item %s has number %d, want %d", it.Label, it.Num, i+1)
		}
		if it.Page == PageDocker || it.Page == PageMap || it.Page == PageNAS {
			t.Errorf("hidden page %s still in navigation", it.Label)
		}
	}
	// Digit keys resolve to the renumbered visible pages.
	for i, it := range items {
		p, ok := a.navByNum(i + 1)
		if !ok || p != it.Page {
			t.Errorf("navByNum(%d) = %v,%v; want %v", i+1, p, ok, it.Page)
		}
	}
	if _, ok := a.navByNum(len(items) + 1); ok {
		t.Error("navByNum accepted an out-of-range number")
	}
}

func TestNavBarPositions(t *testing.T) {
	for _, pos := range config.NavPositions {
		cfg := demoCfg()
		cfg.Nav.Position = pos
		out := RenderDemo(cfg, "deck", 120, 32)
		checkWidthMinusOne(t, "nav "+pos, out, 120, 32)
		if !strings.Contains(ansi.Strip(out), "Deck") {
			t.Errorf("nav position %s: Deck missing from frame", pos)
		}
		if !strings.Contains(ansi.Strip(out), "Settings") {
			t.Errorf("nav position %s: navigation missing from frame", pos)
		}
	}
}

func TestFooterWrapsWithoutOverflow(t *testing.T) {
	cfg := demoCfg()
	want := map[string][]string{
		"nas":      {"select", "upload", "quota", "device"},
		"catalog":  {"select", "category", "install"},
		"settings": {"move", "change", "toggle"},
		"deck":     {"catalog", "commands", "help"},
	}
	for _, page := range []string{"nas", "catalog", "settings", "deck"} {
		out := RenderDemo(cfg, page, 64, 20)
		checkWidthMinusOne(t, page, out, 64, 20)
		lines := strings.Split(ansi.Strip(out), "\n")
		footer := strings.Join(lines[len(lines)-3:], "\n")
		for _, word := range want[page] {
			if !strings.Contains(footer, word) {
				t.Errorf("%s: footer hint %q missing from wrapped footer", page, word)
			}
		}
		// Wrapping must actually spread long footers over more than one row.
		if page == "nas" && !strings.Contains(strings.Join(lines[len(lines)-2:], "\n"), "quota") {
			t.Errorf("nas: hints were not wrapped onto a later footer row")
		}
	}
}

func TestCatalogArrowsCycleCategories(t *testing.T) {
	cfg := demoCfg()
	a := NewApp(cfg, "", true)
	a.active = PageCatalog
	if a.catalog == nil {
		t.Skip("catalog unavailable")
	}
	n := len(a.catalog.Categories())
	if n < 2 {
		t.Fatal("expected at least two categories")
	}
	start := a.catCat
	a.updateCatalog(tea.KeyMsg{Type: tea.KeyRight})
	if a.catCat != (start+1)%n {
		t.Errorf("right arrow: catCat = %d, want %d", a.catCat, (start+1)%n)
	}
	a.updateCatalog(tea.KeyMsg{Type: tea.KeyLeft})
	if a.catCat != start {
		t.Errorf("left arrow: catCat = %d, want %d", a.catCat, start)
	}
}

func TestNASLoadedMessageKeepsListing(t *testing.T) {
	cfg := demoCfg()
	cfg.NAS.Enabled = true
	a := NewApp(cfg, "", true)
	a.demo = false
	list := &tashnet.NASList{
		Path:    "/",
		Entries: []tashnet.NASEntry{{Name: "notes.txt", Path: "/notes.txt", Size: 12}},
	}
	msg := nasLoadedMsg{key: "local", dir: a.nasDir, list: list, info: list.Info}
	a.Update(msg)
	entries := a.nasEntries()
	if len(entries) != 1 || entries[0].Name != "notes.txt" {
		t.Fatalf("nasEntries() = %+v, want the loaded listing", entries)
	}
	// A listing for another target must still be rejected.
	a.Update(nasLoadedMsg{key: "peer:100.64.0.9:47821", dir: "/", list: list})
	if entries := a.nasEntries(); len(entries) != 1 {
		t.Fatalf("stale listing replaced current entries: %+v", entries)
	}
}

func TestNASQuotaKeyDefaultsAwayFromQuit(t *testing.T) {
	cfg := demoCfg()
	if got := cfg.Key("nas_quota"); got == "q" || got == "" {
		t.Fatalf("default NAS quota key = %q, must not conflict with quit (q)", got)
	}
	if cfg.Key("quit") == cfg.Key("nas_quota") {
		t.Fatal("NAS quota key conflicts with quit key")
	}
}

func TestRebindingKeys(t *testing.T) {
	cfg := demoCfg()
	a := NewApp(cfg, "", true)
	a.commitPrompt("set_key:nas_quota", "x")
	if got := a.cfg.Key("nas_quota"); got != "x" {
		t.Fatalf("nas_quota = %q, want x", got)
	}
	// Reserved keys and duplicates are rejected.
	a.commitPrompt("set_key:nas_quota", "ctrl+c")
	if got := a.cfg.Key("nas_quota"); got != "x" {
		t.Errorf("reserved ctrl+c was accepted: %q", got)
	}
	a.commitPrompt("set_key:nas_quota", "tab")
	if got := a.cfg.Key("nas_quota"); got != "x" {
		t.Errorf("reserved key was accepted: %q", got)
	}
	a.commitPrompt("set_key:nas_quota", "q")
	if got := a.cfg.Key("nas_quota"); got != "x" {
		t.Errorf("duplicate of quit key was accepted: %q", got)
	}
}

func TestClockConfigControlsHeader(t *testing.T) {
	cfg := demoCfg()
	cfg.ClockTimezone = "UTC"
	cfg.ClockFormat = "2006-01-02 15:04"
	a := NewApp(cfg, "", true)
	a.width, a.height = 120, 30
	a.now = a.now.UTC()
	if got := a.cfg.FormatClock(a.now); got != a.now.UTC().Format("2006-01-02 15:04") {
		t.Fatalf("FormatClock = %q", got)
	}
}

func TestRebindingKeyPromptCapturesSpecialKeys(t *testing.T) {
	cfg := demoCfg()
	cfg.TermsAccepted = true
	a := NewApp(cfg, "", true)
	a.openPrompt("Rebind", "Press a key", "", "set_key:help")
	a.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	if a.promptValue != "ctrl+k" {
		t.Fatalf("prompt captured %q, want ctrl+k", a.promptValue)
	}
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := a.cfg.Key("help"); got != "ctrl+k" {
		t.Fatalf("help key = %q, want ctrl+k", got)
	}
	if !a.cfg.TermsAccepted {
		t.Fatal("config save dropped terms acceptance")
	}
}

func TestResetSettingsKeepsTermsAndIdentity(t *testing.T) {
	cfg := demoCfg()
	cfg.TermsAccepted = true
	cfg.TermsVersion = "1.0"
	cfg.Tashnet.Key = "tsk_demo_key"
	cfg.Tashnet.Name = "my-device"
	cfg.ClockTimezone = "Europe/Stockholm"
	cfg.Nav.Position = "bottom"
	cfg.Keymap["help"] = "f"
	cfg.GradientFrom = "#112233"
	cfg.GradientTo = "#445566"
	a := NewApp(cfg, "", true)
	_ = a.runConfirm("reset_settings")
	if !a.cfg.TermsAccepted || a.cfg.TermsVersion != "1.0" {
		t.Fatal("reset settings dropped Terms acceptance")
	}
	if a.cfg.Tashnet.Key != "tsk_demo_key" || a.cfg.Tashnet.Name != "my-device" {
		t.Fatal("reset settings dropped Tashnet identity")
	}
	if a.cfg.ClockTimezone != "" || a.cfg.Nav.Position != "left" || a.cfg.Key("help") != "?" {
		t.Errorf("reset settings did not restore defaults: tz=%q nav=%q help=%q", a.cfg.ClockTimezone, a.cfg.Nav.Position, a.cfg.Key("help"))
	}
	if a.cfg.GradientFrom != "" || a.cfg.GradientTo != "" {
		t.Errorf("reset settings kept custom gradient: %q -> %q", a.cfg.GradientFrom, a.cfg.GradientTo)
	}
}

// keep snapshot import exercised if future tests need it
var _ = snapshot.Snapshot{}
