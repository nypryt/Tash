// Package ui implements Tash's Bubble Tea interface: the Deck, Network,
// Docker, Catalog, Map, Plugins, Settings and About pages.
package ui

import (
	"strings"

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
}

func (a *App) palette() Palette {
	if p, ok := palettes[a.cfg.Theme]; ok {
		return p
	}
	return palettes["aurora"]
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

// ThemeNames exposes the built-in theme list to the CLI.
func ThemeNames() []string { return append([]string{}, config.Themes...) }
