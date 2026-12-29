// Package ui implements Tash's Bubble Tea interface: the Deck, Network,
// Docker, Catalog, Map, Plugins, Settings and About pages.
package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"tash.dev/tash/internal/config"
)

// Palette is the full set of colors a Tash theme defines.
type Palette struct {
	Primary, Secondary, Accent string
	Good, Warn, Bad            string
	Text, Muted, Faint         string
	Border, Focus              string
	Selection, OnSelection     string
	Panel, PanelAlt            string
	Land, Ocean, Grid, Relay   string
	Track                      string
}

var palettes = map[string]Palette{
	"aurora": {
		Primary: "#8B7BFF", Secondary: "#5EEAD4", Accent: "#F472B6",
		Good: "#4ADE80", Warn: "#FBBF24", Bad: "#FB7185",
		Text: "#E6E8F0", Muted: "#9AA3B2", Faint: "#5B6475",
		Border: "#30384D", Focus: "#8B7BFF", Selection: "#2D2C62", OnSelection: "#FFFFFF",
		Panel: "#151A28", PanelAlt: "#1C2333",
		Land: "#5B8DEF", Ocean: "#131A2A", Grid: "#253047", Relay: "#FBBF24", Track: "#2A3245",
	},
	"nord": {
		Primary: "#88C0D0", Secondary: "#81A1C1", Accent: "#B48EAD",
		Good: "#A3BE8C", Warn: "#EBCB8B", Bad: "#BF616A",
		Text: "#ECEFF4", Muted: "#9AA7B8", Faint: "#5C6A7E",
		Border: "#3B4252", Focus: "#88C0D0", Selection: "#3B4C66", OnSelection: "#ECEFF4",
		Panel: "#2E3440", PanelAlt: "#3B4252",
		Land: "#5E81AC", Ocean: "#242933", Grid: "#3B4252", Relay: "#EBCB8B", Track: "#434C5E",
	},
	"gruvbox": {
		Primary: "#FABD2F", Secondary: "#83A598", Accent: "#D3869B",
		Good: "#B8BB26", Warn: "#FE8019", Bad: "#FB4934",
		Text: "#EBDBB2", Muted: "#A89984", Faint: "#7C6F64",
		Border: "#504945", Focus: "#FABD2F", Selection: "#504945", OnSelection: "#FBF1C7",
		Panel: "#282828", PanelAlt: "#32302F",
		Land: "#D79921", Ocean: "#1D2021", Grid: "#3C3836", Relay: "#FE8019", Track: "#3C3836",
	},
	"dracula": {
		Primary: "#BD93F9", Secondary: "#8BE9FD", Accent: "#FF79C6",
		Good: "#50FA7B", Warn: "#F1FA8C", Bad: "#FF5555",
		Text: "#F8F8F2", Muted: "#B0B0C8", Faint: "#6272A4",
		Border: "#44475A", Focus: "#BD93F9", Selection: "#44475A", OnSelection: "#FFFFFF",
		Panel: "#282A36", PanelAlt: "#313342",
		Land: "#6272A4", Ocean: "#1E1F29", Grid: "#343746", Relay: "#FFB86C", Track: "#44475A",
	},
	"solarized": {
		Primary: "#268BD2", Secondary: "#2AA198", Accent: "#D33682",
		Good: "#859900", Warn: "#B58900", Bad: "#DC322F",
		Text: "#EEE8D5", Muted: "#93A1A1", Faint: "#657B83",
		Border: "#0D4A5A", Focus: "#268BD2", Selection: "#0A4A5C", OnSelection: "#FDF6E3",
		Panel: "#073642", PanelAlt: "#0B3F4D",
		Land: "#B58900", Ocean: "#002B36", Grid: "#0D4655", Relay: "#CB4B16", Track: "#0F4A5A",
	},
	"mono": {
		Primary: "#FFFFFF", Secondary: "#D4D4D4", Accent: "#A3A3A3",
		Good: "#FFFFFF", Warn: "#D4D4D4", Bad: "#FFFFFF",
		Text: "#F5F5F5", Muted: "#A3A3A3", Faint: "#737373",
		Border: "#404040", Focus: "#FFFFFF", Selection: "#3A3A3A", OnSelection: "#FFFFFF",
		Panel: "#1A1A1A", PanelAlt: "#242424",
		Land: "#8A8A8A", Ocean: "#111111", Grid: "#2A2A2A", Relay: "#D4D4D4", Track: "#333333",
	},
	"rainbow": rainbowPalette(0),
}

// rainbowPalette derives a vivid full palette from a hue phase (degrees).
// With animations enabled the App shifts the phase over time so every slot
// flows through the rainbow while keeping the same contrast relationships.
func rainbowPalette(phase float64) Palette {
	p := func(offset, sat, light float64) string {
		return hslHex(phase+offset, sat, light)
	}
	return Palette{
		Primary: p(0, 0.95, 0.68), Secondary: p(60, 0.92, 0.66), Accent: p(300, 0.92, 0.72),
		Good: p(130, 0.85, 0.62), Warn: p(45, 0.96, 0.62), Bad: p(345, 0.95, 0.68),
		Text: "#F4F5FA", Muted: "#B4BCCB", Faint: "#6F7B90",
		Border: p(230, 0.45, 0.38), Focus: p(0, 0.95, 0.68),
		Selection: p(250, 0.55, 0.32), OnSelection: "#FFFFFF",
		Panel: p(240, 0.35, 0.11), PanelAlt: p(240, 0.35, 0.15),
		Land: p(190, 0.72, 0.62), Ocean: p(235, 0.40, 0.09),
		Grid: p(240, 0.35, 0.21), Relay: p(45, 0.96, 0.62), Track: p(240, 0.32, 0.23),
	}
}

func (a *App) palette() Palette {
	if a.cfg.Theme == "rainbow" {
		phase := 0.0
		if a.cfg.Animations {
			// One animation step per clock tick; the wall clock in live mode
			// also keeps the flow moving between snapshots.
			phase = float64(a.frame)*14 + float64((a.now.UnixNano()/int64(150*time.Millisecond))%360)
			if a.demo {
				phase = float64(a.frame) * 14
			}
		}
		return rainbowPalette(phase)
	}
	if a.palCacheSet && a.palCacheName == a.cfg.Theme {
		return a.palCache
	}
	p := resolvePalette(a.cfg.Theme)
	a.palCache = p
	a.palCacheName = a.cfg.Theme
	a.palCacheSet = true
	return p
}

// resolvePalette returns the built-in palette, a custom theme derived from its
// accent (and optional slot overrides), or aurora as the safe fallback.
func resolvePalette(name string) Palette {
	name = strings.ToLower(strings.TrimSpace(name))
	if p, ok := palettes[name]; ok {
		return p
	}
	if ct, ok := config.LoadCustomTheme(name); ok {
		return customPalette(ct)
	}
	return palettes["aurora"]
}

// customPalette builds a full 20-slot palette from a custom theme file.
func customPalette(ct config.CustomTheme) Palette {
	var p Palette
	if strings.TrimSpace(ct.Accent) != "" {
		p = paletteFromAccent(ct.Accent)
	} else {
		p = palettes["aurora"]
	}
	for slot, hex := range ct.Colors {
		applyPaletteSlot(&p, slot, hex)
	}
	return p
}

// applyPaletteSlot sets one named palette slot. Unknown slots are ignored;
// config validation rejects them before they reach the UI.
func applyPaletteSlot(p *Palette, slot, hex string) {
	switch strings.ToLower(strings.TrimSpace(slot)) {
	case "primary":
		p.Primary = hex
	case "secondary":
		p.Secondary = hex
	case "accent":
		p.Accent = hex
	case "good":
		p.Good = hex
	case "warn":
		p.Warn = hex
	case "bad":
		p.Bad = hex
	case "text":
		p.Text = hex
	case "muted":
		p.Muted = hex
	case "faint":
		p.Faint = hex
	case "border":
		p.Border = hex
	case "focus":
		p.Focus = hex
	case "selection":
		p.Selection = hex
	case "on_selection":
		p.OnSelection = hex
	case "panel":
		p.Panel = hex
	case "panel_alt":
		p.PanelAlt = hex
	case "land":
		p.Land = hex
	case "ocean":
		p.Ocean = hex
	case "grid":
		p.Grid = hex
	case "relay":
		p.Relay = hex
	case "track":
		p.Track = hex
	}
}

// paletteSlotHex reads one named palette slot. Unknown slots return "".
func paletteSlotHex(p Palette, slot string) string {
	switch strings.ToLower(strings.TrimSpace(slot)) {
	case "primary":
		return p.Primary
	case "secondary":
		return p.Secondary
	case "accent":
		return p.Accent
	case "good":
		return p.Good
	case "warn":
		return p.Warn
	case "bad":
		return p.Bad
	}
	return ""
}

// normalizeHexColor canonicalizes a #RRGGBB color to upper case. Empty or
// malformed values report false so callers can fall back safely.
func normalizeHexColor(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 7 || s[0] != '#' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'F')) {
			return "", false
		}
	}
	return s, true
}

// gradientEndpoints resolves the configured gradient colors, falling back to
// the supplied theme defaults for any unset or invalid endpoint.
func (a *App) gradientEndpoints(defFrom, defTo string) (string, string) {
	from, to := defFrom, defTo
	if h, ok := normalizeHexColor(a.cfg.GradientFrom); ok {
		from = h
	}
	if h, ok := normalizeHexColor(a.cfg.GradientTo); ok {
		to = h
	}
	if h, ok := normalizeHexColor(from); ok {
		from = h
	} else {
		from = "#8B7BFF"
	}
	if h, ok := normalizeHexColor(to); ok {
		to = h
	} else {
		to = "#5EEAD4"
	}
	return from, to
}

// gradientText renders s with the active custom gradient endpoints (or the
// caller's theme defaults) and the ShowGradient appearance toggle.
func (a *App) gradientText(s, defFrom, defTo string) string {
	from, to := a.gradientEndpoints(defFrom, defTo)
	return gradientText(s, from, to, a.cfg.ShowGradient)
}

// paletteFromAccent derives every palette slot deterministically from one
// 24-bit RGB accent color, so all 16.7M accent variants produce a complete,
// harmonious theme.
func paletteFromAccent(accent string) Palette {
	r, g, b, ok := parseHexRGB(accent)
	if !ok {
		return palettes["aurora"]
	}
	h, s, _ := rgbToHSL(r, g, b)
	primary := rgbToHex(r, g, b)
	secondary := hslHex(h+155, clampF(maxF(s, 0.45)*0.85, 0.45, 0.85), 0.68)
	accentCol := hslHex(h+42, clampF(maxF(s, 0.5)*0.9, 0.5, 0.9), 0.70)
	text := hslHex(h, 0.22, 0.92)
	muted := hslHex(h, 0.16, 0.66)
	faint := hslHex(h, 0.16, 0.44)
	border := hslHex(h, clampF(maxF(s, 0.3)*0.45, 0.12, 0.40), 0.25)
	selection := hslHex(h, 0.42, 0.30)
	panel := hslHex(h, clampF(maxF(s, 0.3)*0.45, 0.18, 0.45), 0.10)
	panelAlt := hslHex(h, clampF(maxF(s, 0.3)*0.45, 0.20, 0.48), 0.14)
	ocean := hslHex(h, clampF(maxF(s, 0.3)*0.4, 0.20, 0.45), 0.085)
	grid := hslHex(h, clampF(maxF(s, 0.3)*0.35, 0.18, 0.40), 0.20)
	track := hslHex(h, clampF(maxF(s, 0.3)*0.32, 0.15, 0.38), 0.22)
	return Palette{
		Primary: primary, Secondary: secondary, Accent: accentCol,
		Good: hslHex(142, 0.69, 0.58), Warn: hslHex(43, 0.96, 0.56), Bad: hslHex(350, 0.95, 0.68),
		Text: text, Muted: muted, Faint: faint,
		Border: border, Focus: primary, Selection: selection, OnSelection: "#FFFFFF",
		Panel: panel, PanelAlt: panelAlt,
		Land: hslHex(h+20, 0.62, 0.62), Ocean: ocean, Grid: grid, Relay: hslHex(43, 0.96, 0.56), Track: track,
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// parseHexRGB parses #RRGGBB into 0-255 channels.
func parseHexRGB(hex string) (int, int, int, bool) {
	hex = strings.TrimSpace(hex)
	if len(hex) != 7 || hex[0] != '#' {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v>>16) & 0xFF, int(v>>8) & 0xFF, int(v) & 0xFF, true
}

func rgbToHex(r, g, b int) string {
	r, g, b = clampInt(r, 0, 255), clampInt(g, 0, 255), clampInt(b, 0, 255)
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}

// rgbToHSL converts 8-bit RGB to hue (0-360), saturation (0-1) and lightness (0-1).
func rgbToHSL(r, g, b int) (float64, float64, float64) {
	rf, gf, bf := float64(r)/255, float64(g)/255, float64(b)/255
	maxC, minC := math.Max(rf, math.Max(gf, bf)), math.Min(rf, math.Min(gf, bf))
	l := (maxC + minC) / 2
	d := maxC - minC
	if d == 0 {
		return 0, 0, l
	}
	s := d / (1 - math.Abs(2*l-1))
	var h float64
	switch maxC {
	case rf:
		h = math.Mod((gf-bf)/d, 6)
	case gf:
		h = (bf-rf)/d + 2
	default:
		h = (rf-gf)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, s, l
}

func hue2rgb(p, q, t float64) float64 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	switch {
	case t < 1.0/6.0:
		return p + (q-p)*6*t
	case t < 0.5:
		return q
	case t < 2.0/3.0:
		return p + (q-p)*(2.0/3.0-t)*6
	}
	return p
}

func hslToRGB(h, s, l float64) (int, int, int) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s = clampF(s, 0, 1)
	l = clampF(l, 0, 1)
	if s == 0 {
		v := int(math.Round(l * 255))
		return v, v, v
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	hk := h / 360
	return int(math.Round(hue2rgb(p, q, hk+1.0/3.0) * 255)),
		int(math.Round(hue2rgb(p, q, hk) * 255)),
		int(math.Round(hue2rgb(p, q, hk-1.0/3.0) * 255))
}

func hslHex(h, s, l float64) string {
	r, g, b := hslToRGB(h, s, l)
	return rgbToHex(r, g, b)
}

// hsvToRGB converts hue (0-360), saturation and value (0-1) to 8-bit RGB.
// It backs the hue color wheel and brightness control in the theme editor.
func hsvToRGB(h, s, v float64) (int, int, int) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s = clampF(s, 0, 1)
	v = clampF(v, 0, 1)
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := v - c
	var r1, g1, b1 float64
	switch {
	case h < 60:
		r1, g1, b1 = c, x, 0
	case h < 120:
		r1, g1, b1 = x, c, 0
	case h < 180:
		r1, g1, b1 = 0, c, x
	case h < 240:
		r1, g1, b1 = 0, x, c
	case h < 300:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return int(math.Round((r1 + m) * 255)), int(math.Round((g1 + m) * 255)), int(math.Round((b1 + m) * 255))
}

// rgbToHSV is the inverse of hsvToRGB.
func rgbToHSV(r, g, b int) (float64, float64, float64) {
	rf, gf, bf := float64(r)/255, float64(g)/255, float64(b)/255
	maxC, minC := math.Max(rf, math.Max(gf, bf)), math.Min(rf, math.Min(gf, bf))
	d := maxC - minC
	v := maxC
	s := 0.0
	if maxC > 0 {
		s = d / maxC
	}
	if d == 0 {
		return 0, 0, v
	}
	var h float64
	switch maxC {
	case rf:
		h = math.Mod((gf-bf)/d, 6)
	case gf:
		h = (bf-rf)/d + 2
	default:
		h = (rf-gf)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, s, v
}

// style helpers -------------------------------------------------------------

func fg(c string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c))
}

func boldFG(c string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Bold(true)
}

func bgFg(bg, c string) lipgloss.Style {
	return lipgloss.NewStyle().Background(lipgloss.Color(bg)).Foreground(lipgloss.Color(c))
}

func (a *App) styleBadge(text, bg, fgCol string) string {
	return bgFg(bg, fgCol).Bold(true).Padding(0, 1).Render(text)
}

func (a *App) styleMuted(s string) string { return fg(a.palette().Muted).Render(s) }
func (a *App) styleFaint(s string) string { return fg(a.palette().Faint).Render(s) }
func (a *App) styleText(s string) string  { return fg(a.palette().Text).Render(s) }
func (a *App) stylePrimary(s string) string {
	return boldFG(a.palette().Primary).Render(s)
}
func (a *App) styleAccent(s string) string { return boldFG(a.palette().Accent).Render(s) }
func (a *App) styleGood(s string) string   { return boldFG(a.palette().Good).Render(s) }
func (a *App) styleWarn(s string) string   { return fg(a.palette().Warn).Render(s) }
func (a *App) styleBad(s string) string    { return boldFG(a.palette().Bad).Render(s) }

func (a *App) statusColor(status string) string {
	switch strings.ToLower(status) {
	case "ok", "running", "online", "connected", "passing", "good", "healthy", "active":
		return a.palette().Good
	case "warn", "warning", "degraded", "starting", "pending", "paused", "restarting":
		return a.palette().Warn
	case "err", "error", "offline", "exited", "failed", "dead", "stopped", "not installed":
		return a.palette().Bad
	default:
		return a.palette().Muted
	}
}

func (a *App) statusDot(status string) string {
	return fg(a.statusColor(status)).Render(a.sym("●", "*"))
}

// statusPill renders a colored status label, e.g. "● Running".
func (a *App) statusPill(label, status string) string {
	return fg(a.statusColor(status)).Render(a.sym("●", "*") + " " + label)
}

// sym picks the Unicode glyph or its ASCII fallback.
func (a *App) sym(unicode, ascii string) string {
	if a.cfg.UseUnicode {
		return unicode
	}
	return ascii
}

func (a *App) ellipsis() string {
	if a.cfg.UseUnicode {
		return "…"
	}
	return "..."
}

// ThemeNames exposes the built-in and stored custom theme names to the CLI.
func ThemeNames() []string {
	out := append([]string{}, config.Themes...)
	out = append(out, config.CustomThemeNames()...)
	return out
}
