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

func TestGradientEditorWheelRGBAndResetKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	forceTrueColor(t)
	cfg := demoCfg()
	cfgPath := filepath.Join(home, "config.json")
	app := NewApp(cfg, cfgPath, true)
	app.width, app.height = 120, 36

	pal := app.palette()
	app.openGradientEditor()
	if app.overlay != overlayGradientEditor {
		t.Fatalf("openGradientEditor did not open overlay")
	}
	g := &app.gradientEdit
	if g.Active != 0 || !g.Reset {
		t.Fatalf("fresh gradient editor Active=%d Reset=%v, want 0/true", g.Active, g.Reset)
	}
	if g.fromHex() != pal.Primary || g.toHex() != pal.Secondary {
		t.Errorf("initial stops = %s -> %s, want %s -> %s", g.fromHex(), g.toHex(), pal.Primary, pal.Secondary)
	}

	raw := app.View()
	checkFrame(t, "gradient editor wheel", raw, 120, 36)
	plain := ansi.Strip(raw)
	for _, want := range []string{
		"Gradient Editor", "Start", "End", "live preview", "MODE WHEEL",
		"hue", "saturation", "brightness", "RGB channels",
		"s / [ ] or 1-2", "reset to theme colors",
		"Using theme gradient colors", "Enter: apply and save", "Esc: cancel",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("gradient editor missing %q:\n%s", want, plain)
		}
	}
	if !strings.Contains(raw, "48;2;") {
		t.Errorf("gradient editor wheel/preview is not rendered with 24-bit background colors")
	}

	// Wheel mode edits only the active stop and marks the draft as custom.
	h0 := g.stop().H
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyRight})
	if g.stop().H == h0 {
		t.Errorf("right arrow did not move hue of the active stop")
	}
	if g.Reset {
		t.Errorf("editing a stop should clear the theme-reset state")
	}
	startAfterHue := g.fromHex()
	endBefore := g.toHex()

	// s, [, ] and 1/2 choose between Start and End.
	step := func(key string) {
		t.Helper()
		app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	}
	step("2")
	if g.Active != 1 {
		t.Fatalf("2 did not select End stop: Active=%d", g.Active)
	}
	step("s")
	if g.Active != 0 {
		t.Fatalf("s did not wrap from End to Start: Active=%d", g.Active)
	}
	step("[")
	if g.Active != 1 {
		t.Fatalf("[ did not wrap from Start to End: Active=%d", g.Active)
	}
	step("]")
	if g.Active != 0 {
		t.Fatalf("] did not wrap from End to Start: Active=%d", g.Active)
	}
	step("2")

	// Tab enables 8-bit RGB channel editing for the End stop only.
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyTab})
	if g.stop().Mode != 1 || g.Stops[0].Mode != 0 {
		t.Fatalf("Tab did not switch only the active stop to RGB mode")
	}
	g.stop().setRGB(10, 20, 30)
	step("K") // R +16
	if g.stop().R != 26 {
		t.Errorf("K should add 16 to R, got R=%d", g.stop().R)
	}
	step("J") // R -16
	if g.stop().R != 10 {
		t.Errorf("J should subtract 16 from R, got R=%d", g.stop().R)
	}
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyRight}) // channel G
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyUp})    // G +1
	if g.stop().Channel != 1 || g.stop().G != 21 {
		t.Errorf("RGB channel editing failed: channel=%d G=%d", g.stop().Channel, g.stop().G)
	}
	step("-")
	if g.stop().G != 20 {
		t.Errorf("'-' should subtract 1 from G, got %d", g.stop().G)
	}
	if g.fromHex() != startAfterHue {
		t.Errorf("editing End changed Start: %s -> %s", startAfterHue, g.fromHex())
	}

	rawRGB := app.View()
	checkFrame(t, "gradient editor rgb", rawRGB, 120, 36)
	plainRGB := ansi.Strip(rawRGB)
	if !strings.Contains(plainRGB, "MODE RGB") {
		t.Errorf("RGB mode not shown in gradient editor overlay")
	}
	if g.toHex() == endBefore {
		t.Errorf("End stop was not changed in RGB mode")
	}

	// r restores both stops to the active theme's colors and marks Reset.
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if !g.Reset || g.Active != 0 {
		t.Errorf("r should reset stops and select Start: Active=%d Reset=%v", g.Active, g.Reset)
	}
	if g.fromHex() != pal.Primary || g.toHex() != pal.Secondary {
		t.Errorf("r stops = %s -> %s, want %s -> %s", g.fromHex(), g.toHex(), pal.Primary, pal.Secondary)
	}
	if plainAfterReset := ansi.Strip(app.View()); !strings.Contains(plainAfterReset, "Using theme gradient colors") {
		t.Errorf("reset warning missing after r:\n%s", plainAfterReset)
	}

	// Esc closes without saving anything.
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyEsc})
	if app.overlay != overlayNone {
		t.Errorf("Esc did not close gradient editor")
	}
	if app.cfg.GradientFrom != "" || app.cfg.GradientTo != "" {
		t.Errorf("cancelled gradient editor modified config: %q -> %q", app.cfg.GradientFrom, app.cfg.GradientTo)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("cancelled gradient editor wrote config file: %v", err)
	}
}

func TestGradientEditorAppliesPersistsAndResets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	forceTrueColor(t)
	cfg := demoCfg()
	cfgPath := filepath.Join(home, "config.json")
	app := NewApp(cfg, cfgPath, true)
	app.width, app.height = 120, 36

	// Enter without any edit keeps the theme-derived gradient unset.
	app.openGradientEditor()
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyEnter})
	if app.overlay != overlayNone {
		t.Fatalf("Enter did not close gradient editor")
	}
	if !strings.Contains(strings.ToLower(app.toast), "theme colors") {
		t.Errorf("default Enter toast = %q, want theme colors notice", app.toast)
	}
	if app.cfg.GradientFrom != "" || app.cfg.GradientTo != "" {
		t.Errorf("default Enter wrote gradient stops: %q -> %q", app.cfg.GradientFrom, app.cfg.GradientTo)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("default Enter unexpectedly wrote config: %v", err)
	}

	// Edit both stops: Start #FF0000, End #00FF00. A real key press first
	// marks the draft dirty; then exact RGB values are set for both stops.
	app.openGradientEditor()
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyRight})
	app.gradientEdit.Stops[0].setRGB(255, 0, 0)
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	app.gradientEdit.Stops[1].setRGB(0, 255, 0)
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyEnter})

	if app.overlay != overlayNone {
		t.Fatalf("Enter did not close gradient editor after edits")
	}
	if app.cfg.GradientFrom != "#FF0000" || app.cfg.GradientTo != "#00FF00" {
		t.Fatalf("applied gradient = %q -> %q, want #FF0000 -> #00FF00", app.cfg.GradientFrom, app.cfg.GradientTo)
	}
	if app.cfg.Theme != "aurora" || app.cfg.ShowGradient != true {
		t.Errorf("applying gradient unexpectedly changed other config: theme=%q gradient=%v", app.cfg.Theme, app.cfg.ShowGradient)
	}
	if !strings.Contains(app.toast, "#FF0000") || !strings.Contains(app.toast, "#00FF00") {
		t.Errorf("gradient toast = %q, want both stops", app.toast)
	}
	loaded, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load persisted config: %v", err)
	}
	if loaded.GradientFrom != "#FF0000" || loaded.GradientTo != "#00FF00" {
		t.Errorf("persisted gradient = %q -> %q", loaded.GradientFrom, loaded.GradientTo)
	}
	disk, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	if !strings.Contains(string(disk), `"gradient_from": "#FF0000"`) && !strings.Contains(string(disk), `"gradient_from":"#FF0000"`) {
		t.Errorf("config.json missing gradient_from: %s", disk)
	}
	if !strings.Contains(string(disk), `"gradient_to": "#00FF00"`) && !strings.Contains(string(disk), `"gradient_to":"#00FF00"`) {
		t.Errorf("config.json missing gradient_to: %s", disk)
	}

	// Header, About banner, Terms header and Settings preview all render the
	// configured gradient endpoints.
	app.active = PageDeck
	header := strings.Split(app.View(), "\n")[0]
	if !strings.Contains(header, "38;2;255;0;0") || !strings.Contains(header, "38;2;0;255;0") {
		t.Errorf("header did not use custom gradient endpoints:\n%q", header)
	}
	banner := strings.Join(app.aboutBanner(60), "\n")
	if !strings.Contains(banner, "38;2;255;0;0") || !strings.Contains(banner, "38;2;0;255;0") {
		t.Errorf("About banner did not use custom gradient endpoints")
	}
	app.active = PageAbout
	checkFrame(t, "about custom gradient", app.View(), 120, 36)

	terms := newTermsModel(app.cfg, "")
	terms.width, terms.height = 100, 32
	terms.reflow()
	termsRaw := terms.View()
	checkFrame(t, "terms custom gradient", termsRaw, 100, 32)
	termsHeader := strings.Split(termsRaw, "\n")[0]
	if !strings.Contains(termsHeader, "38;2;255;0;0") || !strings.Contains(termsHeader, "38;2;0;255;0") {
		t.Errorf("Terms header did not use custom gradient endpoints: %q", ansi.Strip(termsHeader))
	}

	if got := app.gradientSummary(); got != "custom #FF0000 -> #00FF00" {
		t.Errorf("gradientSummary = %q", got)
	}
	rows := app.settingItems()
	var gradientRow *settingItem
	for i := range rows {
		if rows[i].id == "gradient_editor" {
			gradientRow = &rows[i]
		}
	}
	if gradientRow == nil {
		t.Fatal("settings missing gradient_editor row")
	}
	if !strings.Contains(gradientRow.desc, "Current: custom #FF0000 -> #00FF00") {
		t.Errorf("gradient settings description = %q", gradientRow.desc)
	}
	sel := app.settingSelectableIndices(rows)
	for i, ri := range sel {
		if rows[ri].id == "gradient_editor" {
			app.settingsCursor = i
		}
	}
	app.active = PageSettings
	settingsRaw := app.View()
	checkFrame(t, "settings gradient preview", settingsRaw, 120, 36)
	settingsPlain := ansi.Strip(settingsRaw)
	for _, want := range []string{"GRADIENT PREVIEW", "#FF0000", "#00FF00"} {
		if !strings.Contains(settingsPlain, want) {
			t.Errorf("settings gradient preview missing %q", want)
		}
	}
	if !strings.Contains(settingsRaw, "48;2;255;0;0") || !strings.Contains(settingsRaw, "48;2;0;255;0") {
		t.Errorf("settings gradient preview bar is not rendered in true color")
	}

	// Reopening loads the custom stops, and r + Enter clears them so the
	// gradient follows the active theme again.
	app.active = PageDeck
	app.openGradientEditor()
	g := &app.gradientEdit
	if g.fromHex() != "#FF0000" || g.toHex() != "#00FF00" || g.Reset {
		t.Fatalf("reopened stops = %s -> %s Reset=%v", g.fromHex(), g.toHex(), g.Reset)
	}
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	pal := app.palette()
	if g.fromHex() != pal.Primary || g.toHex() != pal.Secondary || !g.Reset {
		t.Fatalf("r did not restore theme stops: %s -> %s Reset=%v", g.fromHex(), g.toHex(), g.Reset)
	}
	resetPlain := ansi.Strip(app.View())
	if !strings.Contains(resetPlain, pal.Primary) || !strings.Contains(resetPlain, pal.Secondary) {
		t.Errorf("reset editor preview missing theme stops %s/%s:\n%s", pal.Primary, pal.Secondary, resetPlain)
	}
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyEnter})
	if app.overlay != overlayNone {
		t.Fatalf("Enter after r did not close gradient editor")
	}
	if app.cfg.GradientFrom != "" || app.cfg.GradientTo != "" {
		t.Errorf("reset did not clear gradient config: %q -> %q", app.cfg.GradientFrom, app.cfg.GradientTo)
	}
	if !strings.Contains(strings.ToLower(app.toast), "reset") {
		t.Errorf("reset toast = %q, want reset notice", app.toast)
	}
	loaded, _, err = config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load after reset: %v", err)
	}
	if loaded.GradientFrom != "" || loaded.GradientTo != "" {
		t.Errorf("reset gradient still persisted: %q -> %q", loaded.GradientFrom, loaded.GradientTo)
	}
	disk, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.json after reset: %v", err)
	}
	if strings.Contains(string(disk), "gradient_from") || strings.Contains(string(disk), "gradient_to") {
		t.Errorf("reset config.json still contains gradient keys: %s", disk)
	}

	// Theme gradient colors are back on the header (termenv may round a
	// converted stop by one channel, so match the start exactly and the end
	// prefix rather than requiring bit-identical decimal values).
	header = strings.Split(app.View(), "\n")[0]
	if !strings.Contains(header, "38;2;139;123;255") || !strings.Contains(header, "38;2;94;234;2") {
		t.Errorf("header did not revert to theme gradient endpoints:\n%q", header)
	}
	if strings.Contains(header, "38;2;255;0;0") || strings.Contains(header, "38;2;0;255;0") {
		t.Errorf("header still paints the cleared custom gradient:\n%q", header)
	}
	if got := app.gradientSummary(); got != "theme colors (#8B7BFF -> #5EEAD4)" {
		t.Errorf("reset gradientSummary = %q", got)
	}
}

func TestGradientEditorCancelPreviewWhenDisabled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	forceTrueColor(t)
	cfg := demoCfg()
	cfg.GradientFrom = "#112233"
	cfg.GradientTo = "#AABBCC"
	cfg.ShowGradient = false
	cfg.Validate()
	cfgPath := filepath.Join(home, "config.json")
	app := NewApp(cfg, cfgPath, true)
	app.width, app.height = 120, 36

	app.openGradientEditor()
	g := &app.gradientEdit
	if g.fromHex() != "#112233" || g.toHex() != "#AABBCC" || g.Reset {
		t.Fatalf("configured stops = %s -> %s Reset=%v", g.fromHex(), g.toHex(), g.Reset)
	}
	g.stop().setRGB(0x44, 0x55, 0x66)
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyEsc})
	if app.overlay != overlayNone {
		t.Errorf("Esc did not close gradient editor")
	}
	if app.cfg.GradientFrom != "#112233" || app.cfg.GradientTo != "#AABBCC" {
		t.Errorf("Esc changed configured gradient: %q -> %q", app.cfg.GradientFrom, app.cfg.GradientTo)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("Esc wrote config file: %v", err)
	}

	// With gradient accents disabled the header and About banner stay flat
	// even when custom gradient colors are configured.
	header := strings.Split(app.View(), "\n")[0]
	if !strings.Contains(header, "TASH") {
		t.Errorf("ShowGradient=false header should be flat contiguous text: %q", ansi.Strip(header))
	}
	if strings.Contains(header, "38;2;17;34;51") || strings.Contains(header, "38;2;170;187;204") {
		t.Errorf("ShowGradient=false header still painted custom gradient: %q", header)
	}
	banner := strings.Join(app.aboutBanner(60), "\n")
	if strings.Contains(banner, "38;2;17;34;51") || strings.Contains(banner, "38;2;170;187;204") || strings.Contains(banner, "\x1b[") {
		t.Errorf("ShowGradient=false About banner should render flat without ANSI styles")
	}
	if strings.TrimSpace(ansi.Strip(banner)) == "" {
		t.Errorf("About banner missing flat art")
	}
	// Terms keep their gradient header regardless of ShowGradient, and honor
	// the configured stop colors.
	terms := newTermsModel(app.cfg, "")
	terms.width, terms.height = 100, 32
	terms.reflow()
	termsHeader := strings.Split(terms.View(), "\n")[0]
	if !strings.Contains(termsHeader, "38;2;17;34;51") || !strings.Contains(termsHeader, "38;2;170;187;204") {
		t.Errorf("Terms header should honor configured stops even with ShowGradient=false: %q", ansi.Strip(termsHeader))
	}

	// The gradient editor preview stays full color and warns that gradient
	// accents are off.
	app.openGradientEditor()
	raw := app.View()
	checkFrame(t, "gradient editor disabled preview", raw, 120, 36)
	plain := ansi.Strip(raw)
	for _, want := range []string{
		"Gradient accents are Off in Settings", "preview is shown at full color",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("disabled-gradient preview missing %q:\n%s", want, plain)
		}
	}
	if !strings.Contains(plain, "live preview") {
		t.Errorf("disabled-gradient editor lost live preview")
	}
	if !strings.Contains(raw, "38;2;17;34;51") || !strings.Contains(raw, "48;2;17;34;51") || !strings.Contains(raw, "48;2;170;187;204") {
		t.Errorf("disabled-gradient editor preview is not rendered at full color")
	}
	app.updateGradientEditor(tea.KeyMsg{Type: tea.KeyEsc})

	// Settings preview for the gradient rows shows the full-color bar while
	// clearly marking that gradient accents are off.
	app.active = PageSettings
	rows := app.settingItems()
	sel := app.settingSelectableIndices(rows)
	for i, ri := range sel {
		if rows[ri].id == "gradient_editor" {
			app.settingsCursor = i
		}
	}
	settingsRaw := app.View()
	checkFrame(t, "settings gradient disabled preview", settingsRaw, 120, 36)
	settingsPlain := ansi.Strip(settingsRaw)
	if !strings.Contains(settingsPlain, "GRADIENT PREVIEW") || !strings.Contains(settingsPlain, "gradient accents off") {
		t.Errorf("settings preview missing disabled-gradient notice:\n%s", settingsPlain)
	}
	if !strings.Contains(settingsRaw, "48;2;17;34;51") || !strings.Contains(settingsRaw, "48;2;170;187;204") {
		t.Errorf("settings gradient bar did not stay full color when gradient accents are off")
	}
}

func TestGradientEndpointDefaultsAndPartialOverrides(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	cfg.GradientFrom = " #112233 "
	cfg.GradientTo = "not-a-color"
	app := NewApp(cfg, "", true)

	from, to := app.gradientEndpoints("#AABBCC", "#DDEEFF")
	if from != "#112233" || to != "#DDEEFF" {
		t.Errorf("partial invalid endpoints = %s -> %s, want #112233 -> #DDEEFF", from, to)
	}
	app.cfg.GradientFrom = ""
	app.cfg.GradientTo = "#00ff00"
	from, to = app.gradientEndpoints("#AABBCC", "#DDEEFF")
	if from != "#AABBCC" || to != "#00FF00" {
		t.Errorf("end-only override = %s -> %s, want #AABBCC -> #00FF00", from, to)
	}
	app.cfg.GradientFrom = "nope"
	app.cfg.GradientTo = "also-nope"
	from, to = app.gradientEndpoints("#AABBCC", "#DDEEFF")
	if from != "#AABBCC" || to != "#DDEEFF" {
		t.Errorf("invalid overrides = %s -> %s, want supplied defaults", from, to)
	}
	from, to = app.gradientEndpoints("bad", "bad")
	if from != "#8B7BFF" || to != "#5EEAD4" {
		t.Errorf("invalid defaults = %s -> %s, want aurora fallback", from, to)
	}
	app.cfg.GradientFrom = ""
	app.cfg.GradientTo = ""
	pal := app.palette()
	from, to = app.gradientEndpoints(pal.Primary, pal.Secondary)
	if from != pal.Primary || to != pal.Secondary {
		t.Errorf("theme endpoints = %s -> %s, want %s -> %s", from, to, pal.Primary, pal.Secondary)
	}

	wantSummary := []struct {
		from, to string
		want     string
	}{
		{"#112233", "#445566", "custom #112233 -> #445566"},
		{"#112233", "", "custom start #112233, end follows theme (" + pal.Secondary + ")"},
		{"", "#445566", "start follows theme (" + pal.Primary + "), custom end #445566"},
		{"bad", "bad", "theme colors (" + pal.Primary + " -> " + pal.Secondary + ")"},
		{"", "", "theme colors (" + pal.Primary + " -> " + pal.Secondary + ")"},
	}
	for _, tc := range wantSummary {
		app.cfg.GradientFrom, app.cfg.GradientTo = tc.from, tc.to
		if got := app.gradientSummary(); got != tc.want {
			t.Errorf("gradientSummary(%q, %q) = %q, want %q", tc.from, tc.to, got, tc.want)
		}
	}

	if got, ok := normalizeHexColor(" #abc123 "); !ok || got != "#ABC123" {
		t.Errorf("normalizeHexColor = %q, %v", got, ok)
	}
	if _, ok := normalizeHexColor("#12345"); ok {
		t.Errorf("short hex should be rejected")
	}
	if paletteSlotHex(pal, "unknown") != "" {
		t.Errorf("unknown palette slot should return empty string")
	}
}

func TestGradientEditorOverlayASCIIAndSmallSizes(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	cfg.UseUnicode = false
	app := NewApp(cfg, "", true)
	app.openGradientEditor()
	if app.overlay != overlayGradientEditor {
		t.Fatalf("gradient editor did not open")
	}

	sizes := [][2]int{{64, 16}, {80, 24}, {100, 30}, {120, 36}, {160, 48}}
	for _, disabled := range []bool{false, true} {
		app.cfg.ShowGradient = !disabled
		for _, mode := range []int{0, 1} {
			for _, s := range []int{0, 1} {
				app.gradientEdit.Stops[s].Mode = mode
			}
			for _, sz := range sizes {
				app.width, app.height = sz[0], sz[1]
				label := "gradient editor ascii"
				if disabled {
					label += " disabled"
				}
				raw := app.View()
				checkFrame(t, label, raw, sz[0], sz[1])
				assertASCII(t, label, raw)
				if ansi.Strip(raw) == "" {
					t.Errorf("%s at %dx%d rendered an empty frame", label, sz[0], sz[1])
				}
			}
		}
	}

	// The editor opens from the palette command, palette suggestions and the
	// Settings action.
	app.overlay = overlayNone
	app.runCommand("gradient editor")
	if app.overlay != overlayGradientEditor {
		t.Errorf("palette command did not open gradient editor")
	}
	app.overlay = overlayNone
	app.runSettingAction("gradient_editor")
	if app.overlay != overlayGradientEditor {
		t.Errorf("settings action did not open gradient editor")
	}
	app.overlay = overlayNone
	app.paletteInput = "gradient"
	found := false
	for _, c := range app.paletteSuggestions() {
		if c.ID == "gradient editor" {
			found = true
		}
	}
	if !found {
		t.Errorf("palette suggestions missing gradient editor command")
	}
}
