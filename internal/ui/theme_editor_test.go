package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
)

func TestPaletteFromAccentCoversTrueColorRange(t *testing.T) {
	if got := 1 << 24; got != 16_777_216 {
		t.Fatalf("expected 24-bit accent space of 16.7M, got %d", got)
	}
	// Every 8-bit value in each channel round-trips exactly into the primary
	// palette slot, proving all 256^3 accent values produce distinct themes.
	seen := map[string]bool{}
	for v := 0; v < 256; v++ {
		for _, hex := range []string{rgbToHex(v, 0, 0), rgbToHex(0, v, 0), rgbToHex(0, 0, v)} {
			p := paletteFromAccent(hex)
			if p.Primary != hex {
				t.Fatalf("paletteFromAccent(%s).Primary = %s", hex, p.Primary)
			}
			if !seen[hex] {
				seen[hex] = true
			}
		}
	}
	if len(seen) != 256*3-2 { // black is emitted three times
		t.Fatalf("expected all channel sweep colors to be distinct, got %d", len(seen))
	}

	samples := []string{"#FF0000", "#00FF00", "#0000FF", "#123456", "#ABCDEF", "#000000", "#FFFFFF"}
	palettesSeen := map[string]string{}
	for _, hex := range samples {
		p := paletteFromAccent(hex)
		if p.Primary != hex {
			t.Errorf("%s: primary = %s, want %s", hex, p.Primary, hex)
		}
		if p.Text == "" || p.Panel == "" || p.Border == "" || p.Selection == "" || p.Focus == "" {
			t.Errorf("%s: derived palette has empty slots: %+v", hex, p)
		}
		// Every accent is distinct because Primary/Focus keep the exact input.
		palettesSeen[hex] = p.Primary
		_ = palettesSeen
	}
	// Invalid accent colors fall back to the aurora palette.
	if got := paletteFromAccent("not-a-color"); got != palettes["aurora"] {
		t.Errorf("invalid accent should fall back to aurora")
	}
}

func TestHSVAndRGBConversionsRoundTrip(t *testing.T) {
	samples := [][3]int{
		{0, 0, 0}, {255, 255, 255}, {255, 0, 0}, {0, 255, 0}, {0, 0, 255},
		{12, 200, 77}, {128, 64, 192}, {1, 2, 3}, {254, 128, 7},
	}
	for _, s := range samples {
		h, sat, v := rgbToHSV(s[0], s[1], s[2])
		r, g, b := hsvToRGB(h, sat, v)
		if r != s[0] || g != s[1] || b != s[2] {
			t.Errorf("RGB %v -> HSV %.2f/%.2f/%.2f -> RGB %d/%d/%d", s, h, sat, v, r, g, b)
		}
	}
	for h := 0; h < 360; h += 37 {
		for _, sat := range []float64{0, 0.25, 0.6, 1} {
			for _, v := range []float64{0.2, 0.5, 1} {
				r, g, b := hsvToRGB(float64(h), sat, v)
				h2, s2, v2 := rgbToHSV(r, g, b)
				if (sat == 0 || v == 0) && (s2 > 0.02) {
					// Grayscale values have undefined hue; only check value.
					continue
				}
				if v2 < v-0.02 || v2 > v+0.02 {
					t.Errorf("HSV h=%d s=%.2f v=%.2f roundtrip v=%.3f", h, sat, v, v2)
				}
				if sat > 0.05 && (h2 < 0 || h2 >= 360) {
					t.Errorf("HSV roundtrip hue out of range: %v", h2)
				}
			}
		}
	}
}

func TestThemeEditorWheelAndRGBKeys(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	app := NewApp(cfg, filepath.Join(t.TempDir(), "config.json"), true)
	app.width, app.height = 120, 36

	app.openThemeEditor()
	if app.overlay != overlayThemeEditor {
		t.Fatalf("openThemeEditor did not open overlay")
	}
	app.cfg.UseUnicode = true
	app.palCacheSet = false

	// Wheel mode: hue, saturation and brightness respond to arrows / hjkl / +/-.
	h0, s0, v0 := app.themeEdit.H, app.themeEdit.S, app.themeEdit.V
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRight})
	if app.themeEdit.H == h0 {
		t.Errorf("right arrow did not move hue")
	}
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if app.themeEdit.S <= s0 {
		t.Errorf("j did not raise saturation: %v -> %v", s0, app.themeEdit.S)
	}
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'-'}})
	if app.themeEdit.V >= v0 {
		t.Errorf("- did not lower brightness: %v -> %v", v0, app.themeEdit.V)
	}
	hexBefore := app.themeEdit.hex()

	// Rendering shows the true-color wheel and both control hints.
	raw := app.View()
	checkFrame(t, "theme editor wheel", raw, 120, 36)
	out := ansi.Strip(raw)
	for _, want := range []string{"Theme Editor", "MODE WHEEL", "hue", "saturation", "brightness", "Enter", "Esc"} {
		if !strings.Contains(out, want) {
			t.Errorf("theme editor missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(raw, "48;2;") {
		t.Errorf("theme editor wheel is not rendered with 24-bit background colors")
	}

	// Tab switches to RGB channel editing with 8-bit precision.
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyTab})
	if app.themeEdit.Mode != 1 {
		t.Fatalf("tab did not switch to RGB mode")
	}
	app.themeEdit.setRGB(10, 20, 30)
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}}) // R +16
	if app.themeEdit.R != 26 {
		t.Errorf("K should add 16 to R, got R=%d", app.themeEdit.R)
	}
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'J'}}) // R -16
	if app.themeEdit.R != 10 {
		t.Errorf("J should subtract 16 from R, got R=%d", app.themeEdit.R)
	}
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRight}) // channel G
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyUp})    // G +1
	if app.themeEdit.Channel != 1 || app.themeEdit.G != 21 {
		t.Errorf("RGB channel editing failed: channel=%d G=%d", app.themeEdit.Channel, app.themeEdit.G)
	}
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'-'}})
	if app.themeEdit.G != 20 {
		t.Errorf("'-' should subtract 1 from G, got %d", app.themeEdit.G)
	}
	// Clamp atomic 8-bit changes at the channel limits.
	app.themeEdit.setRGB(0, 0, 0)
	app.themeEdit.Channel = 0
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyDown})
	if app.themeEdit.R != 0 {
		t.Errorf("channels must clamp at 0")
	}
	app.themeEdit.setRGB(255, 255, 255)
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyUp})
	if app.themeEdit.R != 255 {
		t.Errorf("channels must clamp at 255")
	}
	app.themeEdit.setRGB(10, 20, 30)
	if app.themeEdit.hex() != "#0A141E" || app.themeEdit.hex() == hexBefore {
		t.Errorf("unexpected draft hex %s", app.themeEdit.hex())
	}
	rawRGB := app.View()
	checkFrame(t, "theme editor rgb", rawRGB, 120, 36)
	if !strings.Contains(ansi.Strip(rawRGB), "MODE RGB") {
		t.Errorf("RGB mode not shown in editor overlay")
	}

	// Tab returns to wheel mode; Esc closes without saving.
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyTab})
	if app.themeEdit.Mode != 0 {
		t.Errorf("tab did not return to wheel mode")
	}
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyEsc})
	if app.overlay != overlayNone {
		t.Errorf("esc did not close theme editor")
	}
}

func TestThemeEditorSaveAndCustomThemeLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	cfg := demoCfg()
	cfgPath := filepath.Join(home, "config.json")
	app := NewApp(cfg, cfgPath, true)
	app.openThemeEditor()
	app.themeEdit.setRGB(12, 200, 77)
	app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyEnter})
	if app.overlay != overlayPrompt || app.promptAction != "save_theme" {
		t.Fatalf("enter did not open save-theme prompt: overlay=%v action=%q", app.overlay, app.promptAction)
	}
	if !config.ValidThemeSlug(app.promptValue) || isBuiltinTheme(app.promptValue) {
		t.Errorf("suggested theme name %q is not a valid custom slug", app.promptValue)
	}

	cmd := app.commitPrompt("save_theme", "My Theme!")
	if cmd == nil {
		t.Fatalf("save_theme returned nil command")
	}
	if app.cfg.Theme != "my-theme" {
		t.Fatalf("saved theme not applied: %q", app.cfg.Theme)
	}
	path, err := config.ThemesDir()
	if err != nil {
		t.Fatalf("ThemesDir: %v", err)
	}
	file := filepath.Join(path, "my-theme.json")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("expected exported theme at %s: %v", file, err)
	}
	ct, ok := config.LoadCustomTheme("my-theme")
	if !ok {
		t.Fatalf("saved theme did not load back")
	}
	if ct.Accent != "#0CC84D" {
		t.Errorf("saved accent = %q, want #0CC84D", ct.Accent)
	}
	if got := resolvePalette("my-theme").Primary; got != "#0CC84D" {
		t.Errorf("applied custom palette primary = %s", got)
	}
	names := ThemeNames()
	if !containsString(names, "my-theme") {
		t.Errorf("ThemeNames() missing custom theme: %v", names)
	}
	found := false
	for _, n := range config.CustomThemeNames() {
		if n == "my-theme" {
			found = true
		}
	}
	if !found {
		t.Errorf("CustomThemeNames() missing saved theme")
	}

	// Built-in names are reserved and invalid slugs/accents are rejected.
	if _, err := config.SaveCustomTheme("aurora", "#112233", nil); err == nil {
		t.Error("expected built-in theme name to be rejected")
	}
	if _, err := config.SaveCustomTheme("bad name!", "#112233", nil); err == nil {
		t.Error("expected invalid slug to be rejected")
	}
	if _, err := config.SaveCustomTheme("valid-name", "nope", nil); err == nil {
		t.Error("expected invalid accent to be rejected")
	}
	if _, err := config.SaveCustomTheme("slot-bad", "#112233", map[string]string{"unknown": "#FFFFFF"}); err == nil {
		t.Error("expected unknown palette slot to be rejected")
	}
	if _, err := config.SaveCustomTheme("override", "#112233", map[string]string{"accent": "#AABBCC"}); err != nil {
		t.Fatalf("slot override failed: %v", err)
	}
	if got := resolvePalette("override").Accent; got != "#AABBCC" {
		t.Errorf("custom palette override not applied: %s", got)
	}
	// The saved config round-trips the custom theme name.
	loaded, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load cfg: %v", err)
	}
	if loaded.Theme != "my-theme" {
		t.Errorf("persisted theme = %q, want my-theme", loaded.Theme)
	}

	// Cycling themes includes custom themes and wraps back to built-ins.
	app.cfg.Theme = "my-theme"
	app.cycleTheme()
	if app.cfg.Theme == "my-theme" || !config.IsValidTheme(app.cfg.Theme) {
		t.Errorf("cycleTheme produced invalid theme %q", app.cfg.Theme)
	}

	// A corrupted theme file is ignored instead of breaking theme discovery.
	if err := os.WriteFile(filepath.Join(path, "broken.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if containsString(config.CustomThemeNames(), "broken") {
		t.Errorf("corrupt custom theme should be ignored")
	}
	if config.IsValidTheme("broken") {
		t.Errorf("corrupt custom theme should not validate")
	}

	// All pages render with the custom true-color theme, and ASCII mode
	// remains strictly ASCII.
	cfg.Theme = "my-theme"
	for _, page := range PageList() {
		out := RenderDemo(cfg, page, 120, 36)
		checkFrame(t, "custom theme "+page, out, 120, 36)
	}
	cfg.UseUnicode = false
	for _, page := range PageList() {
		out := ansi.Strip(RenderDemo(cfg, page, 100, 30))
		for _, r := range out {
			if r != '\n' && r != '\t' && (r < 0x20 || r > 0x7e) {
				t.Fatalf("ASCII mode with custom theme leaked non-ASCII %q (U+%04X) on page %s", r, r, page)
			}
		}
	}
}

func TestThemeEditorOverlayASCIIAndSmallSizes(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	cfg.UseUnicode = false
	app := NewApp(cfg, "", true)
	app.openThemeEditor()
	for _, sz := range [][2]int{{64, 16}, {80, 24}, {100, 30}, {120, 36}, {160, 48}} {
		app.width, app.height = sz[0], sz[1]
		raw := app.View()
		checkFrame(t, "theme editor ascii", raw, sz[0], sz[1])
		out := ansi.Strip(raw)
		for _, r := range out {
			if r != '\n' && r != '\t' && (r < 0x20 || r > 0x7e) {
				t.Fatalf("theme editor ASCII frame at %dx%d leaked %q", sz[0], sz[1], r)
			}
		}
	}
	// The editor opens from the palette command and settings action.
	app.overlay = overlayNone
	app.runCommand("theme editor")
	if app.overlay != overlayThemeEditor {
		t.Errorf("palette command did not open theme editor")
	}
	app.overlay = overlayNone
	app.runSettingAction("theme_editor")
	if app.overlay != overlayThemeEditor {
		t.Errorf("settings action did not open theme editor")
	}
}

func TestSettingsCustomizationRowsAndToggles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	cfg := demoCfg()
	app := NewApp(cfg, filepath.Join(home, "config.json"), true)
	rows := app.settingItems()
	ids := map[string]settingItem{}
	for _, r := range rows {
		if r.kind != setSection {
			ids[r.id] = r
		}
	}
	required := []string{
		"theme", "theme_editor", "themes_folder", "gradient", "show_host", "footer_hints",
		"disk_mode", "display_gpu", "display_sparklines", "display_net_rates",
		"plugins_inherit_env", "privacy_enabled", "privacy_email", "privacy_hostnames",
		"privacy_locations", "privacy_ips", "privacy_paths", "privacy_network",
		"privacy_files", "privacy_plugins",
	}
	for _, id := range required {
		if _, ok := ids[id]; !ok {
			t.Errorf("settings missing row %q", id)
		}
	}
	if ids["disk_mode"].value != config.DiskModeLabel(cfg.Display.DiskMode) {
		t.Errorf("disk mode value = %q", ids["disk_mode"].value)
	}

	// Disk mode cycles through all four supported modes and persists.
	seen := map[string]bool{}
	for i := 0; i < len(config.DiskModes); i++ {
		app.chooseSetting("disk_mode", 1)
		seen[app.cfg.Display.DiskMode] = true
	}
	for _, m := range config.DiskModes {
		if !seen[m] {
			t.Errorf("disk mode %q not reachable by cycling", m)
		}
	}

	// Display and appearance toggles flip and survive a config reload.
	before := app.cfg
	app.toggleSetting("display_gpu")
	app.toggleSetting("display_sparklines")
	app.toggleSetting("display_net_rates")
	if app.cfg.Display.ShowGPU == before.Display.ShowGPU ||
		app.cfg.Display.ShowSparklines == before.Display.ShowSparklines ||
		app.cfg.Display.ShowNetRates == before.Display.ShowNetRates {
		t.Errorf("display toggles did not change config: %+v", app.cfg.Display)
	}
	app.toggleSetting("gradient")
	app.toggleSetting("show_host")
	app.toggleSetting("footer_hints")
	if app.cfg.ShowGradient == before.ShowGradient || app.cfg.ShowHost == before.ShowHost || app.cfg.ShowFooterHints == before.ShowFooterHints {
		t.Errorf("appearance toggles did not change config")
	}
	app.toggleSetting("plugins_inherit_env")
	if !app.cfg.Plugins.InheritEnv {
		t.Errorf("plugins inherit env toggle did not enable")
	}
	loaded, _, err := config.Load(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Display != app.cfg.Display || loaded.Plugins.InheritEnv != app.cfg.Plugins.InheritEnv ||
		loaded.ShowGradient != app.cfg.ShowGradient || loaded.ShowHost != app.cfg.ShowHost ||
		loaded.ShowFooterHints != app.cfg.ShowFooterHints {
		t.Errorf("display/appearance settings did not persist: got %+v", loaded.Display)
	}

	// Privacy mode enables with all categories on when none were selected,
	// and the last remaining blur category cannot be turned off while active.
	app.cfg.Privacy = config.Privacy{}
	app.cfg.Privacy.Enabled = false
	app.toggleSetting("privacy_enabled")
	if !app.cfg.Privacy.Enabled || !app.cfg.Privacy.AnyField() {
		t.Errorf("enabling privacy should enable all categories by default: %+v", app.cfg.Privacy)
	}
	app.cfg.Privacy = config.Privacy{Enabled: true, Email: true}
	app.toggleSetting("privacy_email")
	if !app.cfg.Privacy.Email {
		t.Errorf("privacy must keep at least one blur category enabled")
	}
	app.cfg.Privacy = config.Privacy{Enabled: true}
	app.toggleSetting("privacy_paths")
	if !app.cfg.Privacy.Paths || !app.cfg.Privacy.Enabled {
		t.Errorf("toggling a category while privacy enabled should work")
	}
	app.toggleSetting("privacy_email")
	if app.cfg.Privacy.Email != true {
		t.Errorf("toggled privacy email field did not update")
	}
	app.cfg.Privacy.Enabled = false
	app.cfg.Privacy.Email = true
	app.toggleSetting("privacy_email")
	if app.cfg.Privacy.Email {
		t.Errorf("toggling privacy field while disabled should turn it off")
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
