package ui

import (
	"fmt"
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/config"
)

// themeEditorState is the live true-color accent being edited in the theme
// editor overlay. Hue/saturation/value and 8-bit RGB channels are kept in
// sync; RGB mode exposes every one of the 16,777,216 possible accents.
type themeEditorState struct {
	H, S, V float64 // hue 0..360, saturation 0..1, value 0..1
	R, G, B int     // 0..255 channels
	Mode    int     // 0 = hue color wheel, 1 = RGB channel editor
	Channel int     // 0=R, 1=G, 2=B in RGB mode
}

// hex returns the current draft accent as #RRGGBB.
func (e *themeEditorState) hex() string { return rgbToHex(e.R, e.G, e.B) }

// setRGB sets the draft from 8-bit channels and updates HSV.
func (e *themeEditorState) setRGB(r, g, b int) {
	e.R, e.G, e.B = clampInt(r, 0, 255), clampInt(g, 0, 255), clampInt(b, 0, 255)
	e.H, e.S, e.V = rgbToHSV(e.R, e.G, e.B)
}

// setHSV sets the draft from hue/saturation/value and updates RGB.
func (e *themeEditorState) setHSV(h, s, v float64) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	e.H = h
	e.S = clampF(s, 0, 1)
	e.V = clampF(v, 0, 1)
	e.R, e.G, e.B = hsvToRGB(e.H, e.S, e.V)
}

func (e *themeEditorState) channel() *int {
	switch e.Channel {
	case 1:
		return &e.G
	case 2:
		return &e.B
	}
	return &e.R
}

func (e *themeEditorState) adjustChannel(delta int) {
	c := e.channel()
	*c = clampInt(*c+delta, 0, 255)
	r, g, b := e.R, e.G, e.B
	e.setRGB(r, g, b)
}

// applyKey mutates the draft editor for one key press. It returns true when
// the key was handled. Enter and esc are handled by the overlay dispatcher.
func (e *themeEditorState) applyKey(key string) bool {
	switch key {
	case "tab":
		if e.Mode == 0 {
			e.Mode = 1
		} else {
			e.Mode = 0
		}
		return true
	}
	if e.Mode == 1 {
		switch key {
		case "left", "h":
			e.Channel = (e.Channel + 2) % 3
		case "right", "l":
			e.Channel = (e.Channel + 1) % 3
		case "up", "k":
			e.adjustChannel(1)
		case "down", "j":
			e.adjustChannel(-1)
		case "K", "shift+up":
			e.adjustChannel(16)
		case "J", "shift+down":
			e.adjustChannel(-16)
		case "+", "=":
			e.adjustChannel(1)
		case "-", "_":
			e.adjustChannel(-1)
		default:
			return false
		}
		return true
	}
	switch key {
	case "left", "h":
		e.setHSV(e.H-4, e.S, e.V)
	case "right", "l":
		e.setHSV(e.H+4, e.S, e.V)
	case "up", "k":
		e.setHSV(e.H, e.S-0.06, e.V)
	case "down", "j":
		e.setHSV(e.H, e.S+0.06, e.V)
	case "-", "_":
		e.setHSV(e.H, e.S, e.V-0.05)
	case "+", "=", "]":
		e.setHSV(e.H, e.S, e.V+0.05)
	default:
		return false
	}
	return true
}

// openThemeEditor seeds the editor from the active theme's primary/accent
// color and opens the overlay.
func (a *App) openThemeEditor() tea.Cmd {
	seed := a.palette().Accent
	if ct, ok := config.LoadCustomTheme(a.cfg.Theme); ok && strings.TrimSpace(ct.Accent) != "" {
		seed = ct.Accent
	}
	r, g, b, ok := parseHexRGB(seed)
	if !ok {
		r, g, b = 139, 123, 255
	}
	ed := themeEditorState{}
	ed.setRGB(r, g, b)
	a.themeEdit = ed
	a.overlay = overlayThemeEditor
	return nil
}

// updateThemeEditor handles keys while the editor overlay is open.
func (a *App) updateThemeEditor(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "esc":
		a.overlay = overlayNone
		return nil
	case "enter":
		suggest := strings.ToLower(a.cfg.Theme)
		if !config.ValidThemeSlug(suggest) || isBuiltinTheme(suggest) {
			suggest = "accent-" + strings.ToLower(strings.TrimPrefix(a.themeEdit.hex(), "#"))
		}
		a.overlay = overlayNone
		a.openPrompt("Save Custom Theme",
			"Name for this theme (1–32 characters: lowercase letters, digits, - or _). It is exported as <name>.json in the themes folder and applied immediately.",
			suggest, "save_theme")
		return nil
	}
	if a.themeEdit.applyKey(key) {
		return nil
	}
	return nil
}

func isBuiltinTheme(name string) bool {
	for _, t := range config.Themes {
		if t == name {
			return true
		}
	}
	return false
}

// normalizeThemeName turns free-form input into a safe theme slug.
func normalizeThemeName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == ' ' || r == '.':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 32 {
		out = strings.Trim(out[:32], "-")
	}
	return out
}

// themeEditorBoxLines renders the true-color accent editor overlay.
func (a *App) themeEditorBoxLines(mainW, mainH int) []string {
	w := minInt(76, maxInt(34, mainW-2))
	inner := a.boxInnerW(w)
	bodyH := maxInt(6, mainH-a.boxChromeH())

	ed := &a.themeEdit
	hex := ed.hex()
	r, g, b, _ := parseHexRGB(hex)
	draft := paletteFromAccent(hex)
	p := draft

	// Right-hand preview block.
	var right []string
	right = append(right, boldFG(hex).Render(hex)+fg(p.Muted).Render(fmt.Sprintf("  rgb %d,%d,%d", r, g, b)))
	right = append(right, fg(p.Muted).Render(fmt.Sprintf("HSV %.0f° %.0f%% %.0f%%", ed.H, ed.S*100, ed.V*100)))
	swatches := [][2]string{
		{"Primary", draft.Primary}, {"Secondary", draft.Secondary}, {"Accent", draft.Accent},
		{"Good", draft.Good}, {"Warn", draft.Warn}, {"Bad", draft.Bad},
	}
	for _, sw := range swatches {
		right = append(right, bgFg(sw[1], "#0B0D14").Render("  ")+" "+
			fg(p.Text).Render(padRight(sw[0], 10))+fg(p.Muted).Render(sw[1]))
	}
	// Live sample strip rendered with the drafted palette.
	sample := bgFg(draft.Panel, draft.Text).Render(" Tash ") + " " +
		bgFg(draft.Primary, "#0B0D14").Bold(true).Render(" Primary ") + " " +
		fg(draft.Secondary).Render("Secondary") + " " + fg(draft.Accent).Render("Accent")
	right = append(right, sample)
	if ed.Mode == 0 {
		right = append(right, boldFG(p.Primary).Render("MODE WHEEL")+fg(p.Muted).Render("  hue × saturation"))
	} else {
		chNames := []string{"R", "G", "B"}
		vals := []int{ed.R, ed.G, ed.B}
		cur := chNames[ed.Channel]
		right = append(right, boldFG(p.Primary).Render("MODE RGB")+fg(p.Muted).Render(fmt.Sprintf("  %s=%d", cur, vals[ed.Channel])))
	}

	// Hue × saturation wheel at the current brightness. Each cell is one
	// character with a 24-bit truecolor background.
	wheelW := 28
	wheelH := 12
	if inner < wheelW+2+30 {
		wheelW = 22
	}
	wheelH = clampInt(minInt(wheelH, bodyH-4), 5, 12)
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
	themesDir, err := config.ThemesDir()
	if err != nil || themesDir == "" {
		themesDir = "themes folder"
	}
	saveHint := "Enter: name and save to " + themesDir + " · Esc: cancel"
	for _, l := range wrapText(a.txt(saveHint), maxInt(10, inner-1)) {
		lines = append(lines, fg(p.Faint).Render(l))
	}
	meta := "24-bit RGB · 16.7M accents"
	fitH := clampInt(len(lines), 6, maxInt(6, bodyH))
	// Draw the modal chrome with the draft palette too, so every key press
	// recolors the whole overlay as a live preview.
	oldCache, oldName, oldSet := a.palCache, a.palCacheName, a.palCacheSet
	a.palCache, a.palCacheName, a.palCacheSet = draft, "__theme_editor_draft__", true
	boxed := a.box("Theme Editor", meta, w, true, lines, fitH)
	a.palCache, a.palCacheName, a.palCacheSet = oldCache, oldName, oldSet
	return boxed
}

// themeWheelLines builds the hue × saturation wheel. The hue runs around the
// circle (red at the right edge, rotating counter-clockwise on screen) and
// saturation grows from the pale center to the vivid rim; brightness scales
// every cell.
func (a *App) themeWheelLines(ed *themeEditorState, w, h int) []string {
	if w < 4 || h < 3 {
		return nil
	}
	cx := float64(w-1) / 2
	cy := float64(h-1) / 2
	marker := "◆"
	if !a.cfg.UseUnicode {
		marker = "X"
	}
	selX := int(math.Round(cx + math.Cos(ed.H*math.Pi/180)*cx*ed.S))
	selY := int(math.Round(cy - math.Sin(ed.H*math.Pi/180)*cy*ed.S))
	selX = clampInt(selX, 0, w-1)
	selY = clampInt(selY, 0, h-1)
	var sb strings.Builder
	for y := 0; y < h; y++ {
		if y > 0 {
			sb.WriteByte('\n')
		}
		for x := 0; x < w; x++ {
			dx := 0.0
			if cx > 0 {
				dx = (float64(x) - cx) / cx
			}
			dy := 0.0
			if cy > 0 {
				dy = (float64(y) - cy) / cy
			}
			rad := math.Hypot(dx, dy)
			hue := math.Atan2(-dy, dx) * 180 / math.Pi
			if hue < 0 {
				hue += 360
			}
			sat := math.Min(1, rad)
			r, g, b := hsvToRGB(hue, sat, ed.V)
			if x == selX && y == selY {
				// Contrasting marker keeps the cursor visible on any color.
				luma := 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)
				fgCol := "255;255;255"
				if luma > 140 {
					fgCol = "0;0;0"
				}
				sb.WriteString(fmt.Sprintf("\x1b[1;38;2;%s;48;2;%d;%d;%dm%s\x1b[0m", fgCol, r, g, b, marker))
				continue
			}
			sb.WriteString(fmt.Sprintf("\x1b[48;2;%d;%d;%dm \x1b[0m", r, g, b))
		}
	}
	return strings.Split(sb.String(), "\n")
}

