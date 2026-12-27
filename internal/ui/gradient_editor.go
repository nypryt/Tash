package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// gradientEditorState edits the two stops of the Tash gradient. Each stop
// reuses the true-color hue wheel / 8-bit RGB editor so any 24-bit color pair
// is reachable, with a live blended preview.
type gradientEditorState struct {
	Stops  [2]themeEditorState
	Active int
	// Reset is true when the draft matches theme-derived colors and Enter
	// should restore the theme default (or keep using it).
	Reset bool
}

func (g *gradientEditorState) stop() *themeEditorState {
	return &g.Stops[clampInt(g.Active, 0, 1)]
}

func (g *gradientEditorState) fromHex() string {
	return rgbToHex(g.Stops[0].R, g.Stops[0].G, g.Stops[0].B)
}

func (g *gradientEditorState) toHex() string {
	return rgbToHex(g.Stops[1].R, g.Stops[1].G, g.Stops[1].B)
}

func (g *gradientEditorState) selectStop(i int) {
	i = ((i % 2) + 2) % 2
	g.Active = i
}

// applyKey mutates one gradient stop for one key press. Enter, esc and reset
// are handled by the overlay dispatcher.
func (g *gradientEditorState) applyKey(key string) bool {
	switch key {
	case "s", "S", "]", "shift+tab":
		g.selectStop(g.Active + 1)
		return true
	case "[":
		g.selectStop(g.Active - 1)
		return true
	case "1":
		g.selectStop(0)
		return true
	case "2":
		g.selectStop(1)
		return true
	case "3", "4", "5", "6":
		return true
	}
	return g.stop().applyKey(key)
}

func setGradientStopHex(ed *themeEditorState, hex string) {
	ed.Slot = 0
	if r, g, b, ok := parseHexRGB(hex); ok {
		ed.setRGB(r, g, b)
		return
	}
	ed.setRGB(139, 123, 255)
}

// openGradientEditor seeds the two stops from the configured gradient colors,
// or the active theme's Primary/Secondary gradient when unset.
func (a *App) openGradientEditor() tea.Cmd {
	p := a.palette()
	from, to := p.Primary, p.Secondary
	if h, ok := normalizeHexColor(a.cfg.GradientFrom); ok {
		from = h
	}
	if h, ok := normalizeHexColor(a.cfg.GradientTo); ok {
		to = h
	}
	var g gradientEditorState
	setGradientStopHex(&g.Stops[0], from)
	setGradientStopHex(&g.Stops[1], to)
	g.Active = 0
	_, fromSet := normalizeHexColor(a.cfg.GradientFrom)
	_, toSet := normalizeHexColor(a.cfg.GradientTo)
	g.Reset = !fromSet && !toSet
	a.gradientEdit = g
	a.overlay = overlayGradientEditor
	return nil
}

// gradientSummary describes the active gradient colors for Settings copy.
func (a *App) gradientSummary() string {
	p := a.palette()
	from, to := a.gradientEndpoints(p.Primary, p.Secondary)
	_, fromSet := normalizeHexColor(a.cfg.GradientFrom)
	_, toSet := normalizeHexColor(a.cfg.GradientTo)
	switch {
	case fromSet && toSet:
		return "custom " + from + " -> " + to
	case fromSet:
		return "custom start " + from + ", end follows theme (" + to + ")"
	case toSet:
		return "start follows theme (" + from + "), custom end " + to
	default:
		return "theme colors (" + from + " -> " + to + ")"
	}
}

// updateGradientEditor handles keys while the gradient editor is open.
func (a *App) updateGradientEditor(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	g := &a.gradientEdit
	switch key {
	case "esc":
		a.overlay = overlayNone
		return nil
	case "enter":
		a.overlay = overlayNone
		if g.Reset {
			_, fromSet := normalizeHexColor(a.cfg.GradientFrom)
			_, toSet := normalizeHexColor(a.cfg.GradientTo)
			if !fromSet && !toSet {
				return a.setToast("Gradient uses theme colors")
			}
			a.cfg.GradientFrom, a.cfg.GradientTo = "", ""
			return a.settingsChanged("Gradient reset to theme colors")
		}
		from, to := g.fromHex(), g.toHex()
		a.cfg.GradientFrom, a.cfg.GradientTo = from, to
		return a.settingsChanged("Gradient colors " + from + " " + a.sym("→", "->") + " " + to)
	case "r", "R":
		p := a.palette()
		setGradientStopHex(&g.Stops[0], p.Primary)
		setGradientStopHex(&g.Stops[1], p.Secondary)
		g.Active = 0
		g.Reset = true
		return nil
	}
	before := g.fromHex() + g.toHex()
	if g.applyKey(key) {
		if before != g.fromHex()+g.toHex() {
			g.Reset = false
		}
		return nil
	}
	return nil
}

func gradientBar(from, to string, w int) string {
	if w < 1 {
		w = 1
	}
	var sb strings.Builder
	for i := 0; i < w; i++ {
		t := 0.0
		if w > 1 {
			t = float64(i) / float64(w-1)
		}
		col := blendHex(from, to, t)
		sb.WriteString(bgFg(col, "#0B0D14").Render(" "))
	}
	return sb.String()
}

func gradientStopSwatch(a *App, p Palette, label, hex string, active bool) string {
	mark := "  "
	style := fg(p.Text)
	if active {
		mark = a.sym("▸ ", "> ")
		style = boldFG(p.Text)
	}
	return bgFg(hex, "#0B0D14").Render("  ") + " " + mark +
		style.Render(padRight(label, 5)) + " " + fg(p.Muted).Render(hex)
}

// gradientEditorBoxLines renders the live gradient color editor overlay.
func (a *App) gradientEditorBoxLines(mainW, mainH int) []string {
	w := minInt(76, maxInt(34, mainW-2))
	inner := a.boxInnerW(w)
	bodyH := maxInt(6, mainH-a.boxChromeH())

	g := &a.gradientEdit
	ed := g.stop()
	p := a.palette()
	from, to := g.fromHex(), g.toHex()
	r, gr, b, _ := parseHexRGB(ed.hex())
	stopName := "Start"
	if g.Active == 1 {
		stopName = "End"
	}

	// Right-hand controls and live preview.
	var right []string
	right = append(right, boldFG(ed.hex()).Render(ed.hex())+fg(p.Muted).Render(fmt.Sprintf("  rgb %d,%d,%d", r, gr, b)))
	right = append(right, fg(p.Muted).Render(fmt.Sprintf("HSV %.0f° %.0f%% %.0f%%", ed.H, ed.S*100, ed.V*100)))
	right = append(right, fg(p.Muted).Render("Editing ")+boldFG(p.Text).Render(a.txt(a.sym("▸ ", "> ")+stopName))+fg(p.Muted).Render(fmt.Sprintf("  stop %d/2", g.Active+1)))
	right = append(right, gradientStopSwatch(a, p, "Start", from, g.Active == 0))
	right = append(right, gradientStopSwatch(a, p, "End", to, g.Active == 1))
	barW := 28
	if inner < 64 {
		barW = 22
	}
	right = append(right, gradientBar(from, to, barW))
	previewWord := a.sym("◆ TASH", "TASH")
	right = append(right, " "+gradientText(previewWord, from, to, true)+fg(p.Muted).Render("  live preview"))
	if ed.Mode == 0 {
		right = append(right, boldFG(p.Primary).Render("MODE WHEEL")+fg(p.Muted).Render("  hue × saturation · "+strings.ToUpper(stopName)))
	} else {
		chNames := []string{"R", "G", "B"}
		vals := []int{ed.R, ed.G, ed.B}
		cur := chNames[ed.Channel]
		right = append(right, boldFG(p.Primary).Render("MODE RGB")+fg(p.Muted).Render(fmt.Sprintf("  %s=%d · %s", cur, vals[ed.Channel], strings.ToUpper(stopName))))
	}

	// Hue × saturation wheel for the active stop.
	wheelW := 28
	wheelH := 12
	if inner < wheelW+2+30 {
		wheelW = 22
	}
	wheelH = clampInt(minInt(wheelH, bodyH-8), 5, 12)
	wheelW = clampInt(wheelW, 16, maxInt(16, inner-2))
	wheel := a.themeWheelLines(ed, wheelW, wheelH)

	var lines []string
	sideBySide := inner >= wheelW+3+30
	if sideBySide {
		n := maxInt(len(wheel), len(right))
		for i := 0; i < n; i++ {
			l := strings.Repeat(" ", wheelW)
			if i < len(wheel) {
				l = padRight(wheel[i], wheelW)
			}
			rr := ""
			if i < len(right) {
				rr = right[i]
			}
			lines = append(lines, l+"   "+rr)
		}
	} else {
		lines = append(lines, wheel...)
		lines = append(lines, right...)
	}
	lines = append(lines, "")

	var help string
	if ed.Mode == 0 {
		help = "Arrows / h j k l: hue (←→) and saturation (↑↓) · - / +: brightness · Tab: RGB channels"
	} else {
		help = "←→ or h l: pick channel · ↑↓ or j k: ±1 · J / K: ±16 · - / +: ±1 · Tab: wheel"
	}
	for _, l := range wrapText(a.txt(help), maxInt(10, inner-1)) {
		lines = append(lines, fg(p.Muted).Render(l))
	}
	stopHelp := "s / [ ] or 1-2: edit Start or End stop · r: reset to theme colors"
	for _, l := range wrapText(a.txt(stopHelp), maxInt(10, inner-1)) {
		lines = append(lines, fg(p.Primary).Render(l))
	}
	if g.Reset {
		for _, l := range wrapText(a.txt("Using theme gradient colors — edit a stop to save custom colors, or press Enter to keep the theme default."), maxInt(10, inner-1)) {
			lines = append(lines, fg(p.Muted).Render(l))
		}
	}
	if !a.cfg.ShowGradient {
		for _, l := range wrapText(a.txt("Gradient accents are Off in Settings — preview is shown at full color."), maxInt(10, inner-1)) {
			lines = append(lines, fg(p.Warn).Render(l))
		}
	}
	applyHint := "Enter: apply and save to config.json · Esc: cancel"
	for _, l := range wrapText(a.txt(applyHint), maxInt(10, inner-1)) {
		lines = append(lines, fg(p.Faint).Render(l))
	}

	meta := "24-bit RGB · Start → End"
	fitH := clampInt(len(lines), 6, maxInt(6, bodyH))
	return a.box("Gradient Editor", meta, w, true, lines, fitH)
}
