package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/config"
)

func keyTestApp(t *testing.T, configure func(*config.Config)) *App {
	t.Helper()
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	cfg.TermsAccepted = true
	if configure != nil {
		configure(&cfg)
	}
	a := NewApp(cfg, "", true)
	if got := a.cfg.Keymap; got == nil {
		t.Fatal("NewApp left Keymap nil")
	}
	return a
}

func pressKey(a *App, msg tea.KeyMsg) tea.Cmd {
	_, cmd := a.handleKey(msg)
	return cmd
}

func TestEveryKeyActionCanUseExtendedKeys(t *testing.T) {
	keys := map[string]string{
		"quit":           "0",
		"help":           "1",
		"palette":        "2",
		"search":         "3",
		"catalog_search": "4",
		"refresh":        "5",
		"theme":          "6",
		"nav_next":       "7",
		"nav_prev":       "8",
		"nas_quota":      "9",
		"nas_upload":     "f1",
		"nas_newdir":     "f12",
		"nas_delete":     "f20",
		"nas_open":       "up",
		"nas_device":     "alt+a",
		"nas_toggle":     "ctrl+k",
		"pihole_refresh": "shift+right",
		"pihole_toggle":  "ctrl+home",
		"pihole_open":    " ",
	}
	a := keyTestApp(t, func(c *config.Config) {
		c.Keymap = map[string]string{}
		for k, v := range keys {
			c.Keymap[k] = v
		}
	})
	for action, want := range keys {
		if got := a.cfg.Key(action); got != want {
			t.Errorf("Key(%q) = %q, want %q", action, got, want)
		}
	}
}

func TestGlobalBindingsWinOnEveryPageKey(t *testing.T) {
	a := keyTestApp(t, func(c *config.Config) {
		c.Keymap = map[string]string{
			"help":     "f5",
			"palette":  "up",
			"search":   "0", // digit would normally jump to the 10th page
			"refresh":  "ctrl+k",
			"theme":    "alt+t",
			"nav_next": "shift+right",
			"nav_prev": "ctrl+left",
			"quit":     "alt+q",
		}
	})
	a.demo = false
	a.collecting = false
	a.cfgPath = ""

	pressKey(a, tea.KeyMsg{Type: tea.KeyF5})
	if a.overlay != overlayDetail || a.detailTitle != "Help" {
		t.Errorf("f5 help: overlay=%v title=%q", a.overlay, a.detailTitle)
	}
	a.overlay = overlayNone

	pressKey(a, tea.KeyMsg{Type: tea.KeyUp})
	if a.overlay != overlayPalette {
		t.Errorf("up palette: overlay=%v, want palette", a.overlay)
	}
	a.overlay = overlayNone

	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'0'}})
	if a.overlay != overlaySearch {
		t.Errorf("0 search: overlay=%v, want search (digit page jump must lose)", a.overlay)
	}
	a.overlay = overlayNone

	beforeTheme := a.cfg.Theme
	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}, Alt: true})
	if a.cfg.Theme == beforeTheme {
		t.Errorf("alt+t did not cycle theme from %q", beforeTheme)
	}

	pressKey(a, tea.KeyMsg{Type: tea.KeyCtrlK})
	if !a.collecting {
		t.Error("ctrl+k did not trigger refresh")
	}
	a.collecting = false

	a.active = PageDeck
	pressKey(a, tea.KeyMsg{Type: tea.KeyShiftRight})
	if a.active != PageNetwork {
		t.Errorf("shift+right nav_next: active=%v, want network", a.active)
	}
	pressKey(a, tea.KeyMsg{Type: tea.KeyCtrlLeft})
	if a.active != PageDeck {
		t.Errorf("ctrl+left nav_prev: active=%v, want deck", a.active)
	}

	a.quitting = false
	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}, Alt: true})
	if !a.quitting {
		t.Error("alt+q did not quit")
	}
}

func TestSpaceCanBeBound(t *testing.T) {
	a := keyTestApp(t, func(c *config.Config) {
		c.Keymap = map[string]string{"search": "space"}
	})
	if got := a.cfg.Key("search"); got != " " {
		t.Fatalf("search key = %q, want space", got)
	}
	pressKey(a, tea.KeyMsg{Type: tea.KeySpace})
	if a.overlay != overlaySearch {
		t.Fatalf("space binding did not open search: overlay=%v", a.overlay)
	}
}

func TestPageScopedBindingsOverridePageNavigation(t *testing.T) {
	a := keyTestApp(t, func(c *config.Config) {
		c.Keymap = map[string]string{
			"catalog_search": "up",
			"pihole_toggle":  "down",
		}
	})
	a.active = PageCatalog
	a.catCursor = 2
	pressKey(a, tea.KeyMsg{Type: tea.KeyUp})
	if a.overlay != overlayPrompt || a.promptAction != "catalog_search" {
		t.Errorf("catalog up: overlay=%v action=%q, want prompt catalog_search", a.overlay, a.promptAction)
	}
	if a.catCursor != 2 {
		t.Errorf("catalog cursor moved even though search binding should win: %d", a.catCursor)
	}
	a.overlay = overlayNone

	a.active = PagePiHole
	before := a.snap.PiHole.Blocking
	pressKey(a, tea.KeyMsg{Type: tea.KeyDown})
	if a.snap.PiHole.Blocking == before {
		t.Error("pihole down binding did not toggle blocking in demo mode")
	}

	// On a page without that action's scope, the same key navigates as usual.
	a.active = PageCatalog
	a.overlay = overlayNone
	a.overlay = overlayNone
	a.catCursor = 1
	pressKey(a, tea.KeyMsg{Type: tea.KeyDown})
	if a.catCursor != 2 {
		t.Errorf("down on catalog moved cursor to %d, want 2", a.catCursor)
	}
}

func TestNavNumberingAndDigitZero(t *testing.T) {
	a := keyTestApp(t, nil)
	items := a.navItems()
	if len(items) != 10 {
		t.Fatalf("all modules enabled: got %d nav items, want 10", len(items))
	}
	for i, it := range items {
		if it.Num != i+1 {
			t.Errorf("nav item %v Num=%d, want %d", it.Page, it.Num, i+1)
		}
	}
	if items[9].Page != PageAbout || navKeyLabel(items[9].Num) != "0" {
		t.Errorf("10th page = %v label %q, want About via 0", items[9].Page, navKeyLabel(items[9].Num))
	}
	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'0'}})
	if a.active != PageAbout {
		t.Errorf("pressing 0: active=%v, want About", a.active)
	}
	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'9'}})
	if a.active != PageSettings {
		t.Errorf("pressing 9: active=%v, want Settings", a.active)
	}
	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	if a.active != PagePiHole {
		t.Errorf("pressing 4: active=%v, want Pi-hole", a.active)
	}

	// Hiding Docker shifts every later page up: Pi-hole moves to 3 and About
	// becomes page 9. Digit 0 no longer has a target.
	b := keyTestApp(t, func(c *config.Config) { c.Modules.Docker = false })
	items = b.navItems()
	if len(items) != 9 {
		t.Fatalf("docker hidden: got %d nav items, want 9", len(items))
	}
	nums := map[Page]int{}
	for _, it := range items {
		nums[it.Page] = it.Num
	}
	if nums[PagePiHole] != 3 || nums[PageCatalog] != 4 || nums[PageSettings] != 8 || nums[PageAbout] != 9 {
		t.Errorf("docker hidden numbering = %+v", nums)
	}
	b.active = PageDeck
	pressKey(b, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	if b.active != PagePiHole {
		t.Errorf("docker hidden: pressing 3 gave %v, want Pi-hole", b.active)
	}
	pressKey(b, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'9'}})
	if b.active != PageAbout {
		t.Errorf("docker hidden: pressing 9 gave %v, want About", b.active)
	}
	pressKey(b, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'0'}})
	if b.active != PageAbout {
		t.Errorf("docker hidden: pressing 0 should not jump pages, active=%v", b.active)
	}
}
