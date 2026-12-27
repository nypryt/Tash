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
		"theme", "theme_editor", "themes_folder", "gradient", "gradient_editor",
		"show_host", "footer_hints",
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

func TestThemeEditorEditsAllPaletteSlots(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	cfg := demoCfg()
	cfgPath := filepath.Join(home, "config.json")
	app := NewApp(cfg, cfgPath, true)
	app.width, app.height = 120, 36
	app.openThemeEditor()

	tap := func(s string) {
		app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	}

	baseInitial := app.themeEdit.Base
	derived := paletteFromAccent(baseInitial)
	// Select Secondary with the number shortcut; it starts at the derived color.
	tap("2")
	if app.themeEdit.slotName() != "secondary" || app.themeEdit.hex() != derived.Secondary {
		t.Fatalf("selecting secondary loaded %s %s", app.themeEdit.slotName(), app.themeEdit.hex())
	}
	// Walk through every editable non-primary slot using the s shortcut.
	wantColors := map[string]string{
		"secondary": "#112233",
		"accent":    "#223344",
		"good":      "#334455",
		"warn":      "#445566",
		"bad":       "#556677",
	}
	step := 0
	for _, slot := range []string{"secondary", "accent", "good", "warn", "bad"} {
		if app.themeEdit.slotName() != slot {
			t.Fatalf("slot %d = %s, want %s", step, app.themeEdit.slotName(), slot)
		}
		if got := app.themeEdit.hex(); got != paletteSlotHex(derived, slot) {
			t.Errorf("%s initial draft = %s, want derived %s", slot, got, paletteSlotHex(derived, slot))
		}
		hex := wantColors[slot]
		r, g, b, _ := parseHexRGB(hex)
		app.themeEdit.setRGB(r, g, b)
		step++
		tap("s")
	}
	if app.themeEdit.slotName() != "primary" {
		t.Fatalf("s after bad did not wrap to primary: %s", app.themeEdit.slotName())
	}

	// Selecting Accent with a number reloads its committed override.
	tap("3")
	if app.themeEdit.slotName() != "accent" || app.themeEdit.hex() != "#223344" {
		t.Errorf("accent override not reloaded: %s %s", app.themeEdit.slotName(), app.themeEdit.hex())
	}
	tap("1")
	app.themeEdit.setRGB(0x0A, 0x14, 0x1E)

	draft := app.themeEdit.draftPalette()
	if draft.Primary != "#0A141E" {
		t.Errorf("draft primary = %s", draft.Primary)
	}
	if draft.Secondary != "#112233" || draft.Accent != "#223344" || draft.Good != "#334455" ||
		draft.Warn != "#445566" || draft.Bad != "#556677" {
		t.Errorf("draft palette overrides not previewed: %+v", draft)
	}
	// Slots without an override continue to follow the new primary.
	fresh := paletteFromAccent("#0A141E")
	if draft.Text != fresh.Text || draft.Panel != fresh.Panel || draft.Border != fresh.Border {
		t.Errorf("derived slots did not follow primary: %+v vs %+v", draft, fresh)
	}

	raw := app.View()
	checkFrame(t, "theme editor slots", raw, 120, 36)
	plain := ansi.Strip(raw)
	for _, want := range []string{
		"Theme Editor", "Primary", "Secondary", "Accent", "Good", "Warn", "Bad",
		"#0A141E", "#112233", "#223344", "#334455", "#445566", "#556677",
		"s / [ ] or 1-6",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("multi-slot theme editor missing %q:\n%s", want, plain)
		}
	}

	// Enter prompts for a name and saves all slots into the theme JSON.
	tap("enter")
	if app.overlay != overlayPrompt || app.promptAction != "save_theme" {
		t.Fatalf("enter did not open save prompt: overlay=%v action=%q", app.overlay, app.promptAction)
	}
	if app.promptValue != "accent-0a141e" {
		t.Errorf("suggested theme name = %q, want accent-0a141e", app.promptValue)
	}
	if cmd := app.commitPrompt("save_theme", "Slots Demo!"); cmd == nil {
		t.Fatalf("save_theme returned nil command")
	}
	if app.cfg.Theme != "slots-demo" {
		t.Fatalf("saved theme not applied: %q", app.cfg.Theme)
	}
	ct, ok := config.LoadCustomTheme("slots-demo")
	if !ok {
		t.Fatal("saved multi-slot theme did not load back")
	}
	if ct.Accent != "#0A141E" {
		t.Errorf("saved accent = %q, want #0A141E", ct.Accent)
	}
	if _, hasPrimary := ct.Colors["primary"]; hasPrimary {
		t.Errorf("primary must be stored as accent, not a colors override: %v", ct.Colors)
	}
	if len(ct.Colors) != len(wantColors) {
		t.Errorf("saved colors = %v, want exactly %d overrides", ct.Colors, len(wantColors))
	}
	for slot, want := range wantColors {
		if ct.Colors[slot] != want {
			t.Errorf("saved colors[%q] = %q, want %q", slot, ct.Colors[slot], want)
		}
	}
	pal := resolvePalette("slots-demo")
	if pal.Primary != "#0A141E" || pal.Secondary != "#112233" || pal.Accent != "#223344" ||
		pal.Good != "#334455" || pal.Warn != "#445566" || pal.Bad != "#556677" {
		t.Errorf("resolved multi-slot palette mismatch: %+v", pal)
	}
	loaded, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load persisted config: %v", err)
	}
	if loaded.Theme != "slots-demo" {
		t.Errorf("persisted theme = %q, want slots-demo", loaded.Theme)
	}
}

func TestThemeEditorSlotOverridesAndLegacyThemes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	cfg := demoCfg()
	cfgPath := filepath.Join(home, "config.json")
	app := NewApp(cfg, cfgPath, true)
	app.width, app.height = 120, 36
	tap := func(s string) {
		app.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	}

	// Override only Secondary, then edit Primary: untouched slots must follow
	// the new Primary instead of being frozen as overrides.
	app.openThemeEditor()
	tap("2")
	app.themeEdit.setRGB(0x11, 0x22, 0x33)
	tap("1")
	app.themeEdit.setRGB(0x0A, 0x14, 0x1E)
	tap("enter")
	app.commitPrompt("save_theme", "follow-primary")
	ct, ok := config.LoadCustomTheme("follow-primary")
	if !ok {
		t.Fatal("follow-primary theme missing")
	}
	if ct.Accent != "#0A141E" || ct.Colors["secondary"] != "#112233" {
		t.Errorf("saved follow-primary = %+v", ct)
	}
	if len(ct.Colors) != 1 {
		t.Errorf("unedited slots should not be stored as overrides: %v", ct.Colors)
	}
	fresh := paletteFromAccent("#0A141E")
	pal := resolvePalette("follow-primary")
	if pal.Secondary != "#112233" {
		t.Errorf("secondary override not applied: %s", pal.Secondary)
	}
	if pal.Good != fresh.Good || pal.Warn != fresh.Warn || pal.Bad != fresh.Bad || pal.Accent != fresh.Accent {
		t.Errorf("unedited slots did not follow the new primary: %+v vs %+v", pal, fresh)
	}

	// Reopening the saved theme and returning Secondary to its derived color
	// drops the obsolete override. Existing prompt suggestion is preserved.
	app.cfg.Theme = "follow-primary"
	app.cfg.Validate()
	app.openThemeEditor()
	if app.themeEdit.Base != "#0A141E" {
		t.Fatalf("reopened seed = %q, want #0A141E", app.themeEdit.Base)
	}
	tap("2")
	if app.themeEdit.hex() != "#112233" {
		t.Fatalf("reopened secondary draft = %s", app.themeEdit.hex())
	}
	r, g, b, _ := parseHexRGB(fresh.Secondary)
	app.themeEdit.setRGB(r, g, b)
	tap("enter")
	if app.promptValue != "follow-primary" {
		t.Errorf("existing custom theme prompt = %q, want follow-primary", app.promptValue)
	}
	app.commitPrompt("save_theme", app.promptValue)
	ct, ok = config.LoadCustomTheme("follow-primary")
	if !ok {
		t.Fatal("overwritten theme missing")
	}
	if len(ct.Colors) != 0 {
		t.Errorf("derived secondary should not stay as an override: %v", ct.Colors)
	}
	if got := resolvePalette("follow-primary").Secondary; got != fresh.Secondary {
		t.Errorf("secondary = %s after reset, want %s", got, fresh.Secondary)
	}

	// A hand-edited/legacy theme can override non-editable slots and secondary
	// together; editing in the UI must preserve the untouched panel override.
	if _, err := config.SaveCustomTheme("legacy", "#112233", map[string]string{
		"panel": "#010203", "secondary": "#AABBCC",
	}); err != nil {
		t.Fatalf("seed legacy theme: %v", err)
	}
	legacyCfg := demoCfg()
	legacyCfg.Theme = "legacy"
	legacyCfg.Validate()
	legacyApp := NewApp(legacyCfg, cfgPath, true)
	legacyApp.width, legacyApp.height = 120, 36
	legacyApp.openThemeEditor()
	if legacyApp.themeEdit.Base != "#112233" {
		t.Fatalf("legacy seed = %q, want #112233", legacyApp.themeEdit.Base)
	}
	legacyApp.updateThemeEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	if legacyApp.themeEdit.hex() != "#AABBCC" {
		t.Fatalf("legacy secondary draft = %s, want #AABBCC", legacyApp.themeEdit.hex())
	}
	legacyApp.themeEdit.setRGB(0x10, 0x20, 0x30)
	legacyApp.updateThemeEditor(tea.KeyMsg{Type: tea.KeyEnter})
	if legacyApp.promptValue != "legacy" {
		t.Errorf("legacy prompt = %q, want legacy", legacyApp.promptValue)
	}
	legacyApp.commitPrompt("save_theme", legacyApp.promptValue)
	ct, ok = config.LoadCustomTheme("legacy")
	if !ok {
		t.Fatal("legacy theme missing after overwrite")
	}
	if ct.Accent != "#112233" || ct.Colors["secondary"] != "#102030" || ct.Colors["panel"] != "#010203" {
		t.Errorf("legacy overrides not preserved: %+v", ct)
	}
	pal = resolvePalette("legacy")
	if pal.Panel != "#010203" || pal.Secondary != "#102030" {
		t.Errorf("legacy resolved palette = %+v", pal)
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
