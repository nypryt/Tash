package ui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/demo"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/version"
)

const sidebarWidth = 22

// View implements tea.Model.
func (a *App) View() string {
	frame := a.view()
	if !a.cfg.UseUnicode {
		frame = asciiOnlyFrame(frame)
	}
	// Belt and braces: no line may ever reach the terminal's final column
	// (see layoutWidth). The layout already fits within width-1, so this is a
	// no-op unless a view forgets to size itself.
	if a.width > 1 && os.Getenv("TASH_DBG_FULLWIDTH") != "1" {
		parts := strings.Split(frame, "\n")
		for i, l := range parts {
			if ansi.StringWidth(l) > a.width-1 {
				parts[i] = ansi.Truncate(l, a.width-1, "")
			}
		}
		frame = strings.Join(parts, "\n")
	}
	return frame
}

// layoutWidth is the number of columns the UI draws into. The terminal's last
// column is deliberately left untouched: a rendered line that fills the final
// cell leaves many terminals (notably Windows Terminal / ConPTY) in a
// pending-wrap state, and when Bubble Tea's renderer skips unchanged lines with
// a bare cursor-down escape the cursor drifts, shifting the frame up and
// leaving stale rows from the previous page behind.
func (a *App) layoutWidth() int {
	if os.Getenv("TASH_DBG_FULLWIDTH") == "1" {
		return maxInt(1, a.width)
	}
	if a.width <= 1 {
		return maxInt(1, a.width)
	}
	return a.width - 1
}

func (a *App) view() string {
	if a.width <= 0 || a.height <= 0 {
		a.width, a.height = 120, 36
	}
	if a.width < 64 || a.height < 16 {
		return a.renderTooSmall()
	}
	w := a.layoutWidth()
	narrow := w < 92
	header := a.renderHeader(w)
	footer := a.renderFooter(w)
	navBar := 0
	if narrow {
		navBar = 1
	}
	contentH := a.height - 2 - navBar
	if contentH < 4 {
		contentH = 4
	}
	var body []string
	if narrow {
		body = append(body, padRight(hardClip(a.renderNavStrip(w), w), w))
		body = append(body, fitViewLines(a.renderMain(w, contentH), w, contentH)...)
	} else {
		mainW := w - sidebarWidth - 1
		side := a.renderSidebar(sidebarWidth, contentH)
		main := a.renderMain(mainW, contentH)
		joined := hjoin(1, side, main)
		body = fitViewLines(joined, w, contentH)
	}
	lines := make([]string, 0, a.height)
	lines = append(lines, padRight(hardClip(header, w), w))
	lines = append(lines, body...)
	lines = append(lines, padRight(hardClip(footer, w), w))
	return strings.Join(fitViewLines(lines, w, a.height), "\n")
}

func (a *App) renderTooSmall() string {
	p := a.palette()
	lw, h := a.layoutWidth(), maxInt(1, a.height)
	textW := maxInt(4, minInt(lw-2, 70))
	lines := []string{
		centerText(boldFG(p.Primary).Render("TASH"), lw),
		"",
	}
	for _, l := range wrapText("The terminal is a little too small.", textW) {
		lines = append(lines, centerText(fg(p.Text).Render(l), lw))
	}
	for _, l := range wrapText(a.txt(fmt.Sprintf("Current %d×%d — please resize to at least 64×16.", maxInt(1, a.width), h)), textW) {
		lines = append(lines, centerText(fg(p.Muted).Render(l), lw))
	}
	// Center vertically inside the available height and clip any overflow so
	// the frame always fits the terminal (important for Bubble Tea's alt screen).
	if len(lines) > h {
		lines = lines[:h]
	}
	top := (h - len(lines)) / 2
	out := make([]string, 0, h)
	for i := 0; i < top; i++ {
		out = append(out, padRight("", lw))
	}
	out = append(out, lines...)
	return strings.Join(fitViewLines(out, lw, h), "\n")
}

func hardClip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "")
}

// Header ---------------------------------------------------------------------

func (a *App) renderHeader(width int) string {
	p := a.palette()
	logoPlain := a.sym("◆ TASH", "TASH")
	logo := gradientText(logoPlain, p.Primary, p.Secondary, true)
	crumb := boldFG(p.Text).Render(pageTitles[a.active])
	left := " " + logo + "  " + fg(p.Faint).Render(a.sym("›", ">")) + "  " + crumb
	leftW := ansi.StringWidth(left)

	var rightParts []string
	if a.demo {
		rightParts = append(rightParts, a.modeBadge())
	}
	rightParts = append(rightParts, a.refreshIndicator())
	if a.cfg.ShowClock {
		rightParts = append(rightParts, boldFG(p.Text).Render(a.now.Format("Mon 15:04:05")))
	}
	host := a.headerHost()
	if host != "" && width >= 118 {
		rightParts = append(rightParts, fg(p.Muted).Render(a.sym("⌂", "@")+" "+host))
	}
	right := strings.Join(rightParts, fg(p.Faint).Render(a.sym("  ·  ", "  |  ")))
	rightW := ansi.StringWidth(right)

	avail := width - rightW - 2
	if avail < leftW {
		// Drop the breadcrumb first, then trim the right side.
		left = " " + logo
		leftW = ansi.StringWidth(left)
	}
	if avail < leftW {
		// Keep the logo and whatever status fits.
		left = " " + logoPlain
		leftW = ansi.StringWidth(left)
	}
	if rightW+leftW+2 > width {
		right = hardClip(right, maxInt(0, width-leftW-2))
		rightW = ansi.StringWidth(right)
	}
	gap := width - leftW - rightW - 1
	if gap < 1 {
		return hardClip(left+" "+right, width)
	}
	return left + strings.Repeat(" ", gap) + right + " "
}

// Navigation strip (narrow terminals) ----------------------------------------

func (a *App) renderNavStrip(width int) string {
	p := a.palette()
	items := a.navItems()
	build := func(compact bool) string {
		var parts []string
		for _, n := range items {
			label := fmt.Sprintf("%s %s", n.Icon, n.Label)
			if compact && n.Page != a.active {
				label = fmt.Sprintf("%s%d", n.Icon, n.Num)
			}
			// The number is always reachable via the keyboard; show it for the
			// active item on narrower screens so the strip stays glanceable.
			if n.Page == a.active {
				parts = append(parts, bgFg(p.Primary, "#0B0D14").Bold(true).Render(" "+label+" "))
			} else {
				parts = append(parts, fg(p.Muted).Render(" "+label+" "))
			}
		}
		return " " + strings.Join(parts, fg(p.Faint).Render(" "))
	}
	line := build(false)
	if ansi.StringWidth(line) > width {
		line = build(true)
	}
	return hardClip(line, width)
}

// Sidebar --------------------------------------------------------------------

func (a *App) renderSidebar(width, height int) []string {
	p := a.palette()
	inner := a.boxInnerW(width)
	bodyH := maxInt(1, height-a.boxChromeH())
	var body []string
	for _, n := range a.navItems() {
		selected := n.Page == a.active
		num := fmt.Sprintf("%d", n.Num)
		labelW := inner - 3 - 2 - ansi.StringWidth(num) - 1 // leading space + icon + space + trailing
		text := fmt.Sprintf(" %s %s %s", n.Icon, padRight(a.trunc(n.Label, labelW), labelW), num)
		body = append(body, a.selectedRow(text, inner, selected, true))
	}
	body = append(body, "")
	ruleLabel := " " + a.sym("─ STATUS", "- STATUS") + " "
	ruleW := maxInt(0, inner-ansi.StringWidth(ruleLabel))
	body = append(body, fg(p.Faint).Render(ruleLabel+strings.Repeat(a.sym("─", "-"), ruleW)))

	addStatus := func(label, value, status string) {
		col := a.statusColor(status)
		dot := fg(col).Render(a.sym("●", "*"))
		left := " " + dot + " " + fg(p.Muted).Render(label)
		val := fg(col).Render(a.trunc(value, maxInt(3, inner-ansi.StringWidth(" ● "+label+" "))))
		pad := inner - ansi.StringWidth(left) - ansi.StringWidth(val) - 1
		if pad < 1 {
			body = append(body, a.trunc(left+" "+val, inner))
			return
		}
		body = append(body, left+strings.Repeat(" ", pad)+val+" ")
	}

	if a.cfg.Modules.Tailscale {
		st := a.snap.Tailscale
		val, status := "off", "muted"
		if st.Installed {
			val = st.StateLabel()
			switch {
			case st.Running:
				status = "ok"
			case st.Err != "":
				status = "warn"
			default:
				status = "warn"
			}
		} else {
			status = "err"
		}
		addStatus("Tailscale", val, status)
	}
	if a.cfg.Modules.Tashnet {
		tn := a.snap.Tashnet
		val, status := "no key", "muted"
		switch {
		case tn.KeySet && tn.AgentRunning:
			val, status = fmt.Sprintf("on · %d peers", tn.SameNetworkPeers()), "ok"
		case tn.KeySet && tn.Err != "":
			val, status = "check config", "warn"
		case tn.KeySet:
			val, status = "agent off", "warn"
		}
		addStatus("Tashnet", val, status)
	}
	if a.cfg.Modules.Docker {
		ds := a.snap.Docker
		val, status := "not installed", "err"
		if ds.Installed && ds.Daemon {
			val, status = fmt.Sprintf("%d/%d up", ds.RunningCount(), len(ds.Containers)), "ok"
		} else if ds.Installed {
			val, status = "daemon down", "warn"
		}
		addStatus("Docker", val, status)
	}
	if a.cfg.Modules.Plugins {
		enabled, broken := 0, 0
		for _, st := range a.pluginStatuses() {
			if st.Broken {
				broken++
			} else if st.Enabled {
				enabled++
			}
		}
		val, status := fmt.Sprintf("%d active", enabled), "ok"
		if broken > 0 {
			val, status = fmt.Sprintf("%d active, %d bad", enabled, broken), "warn"
		}
		if enabled == 0 && broken == 0 {
			val, status = "none installed", "muted"
		}
		addStatus("Plugins", val, status)
	}
	if a.catalog != nil {
		addStatus("Catalog", fmt.Sprintf("%d apps", len(a.catalog.Apps)), "ok")
	}

	body = fitLines(body, bodyH)
	if bodyH >= 8 {
		foot := " " + version.AppName + " " + version.Version + " " + a.sym("©", "(c)") + " " + version.Company
		body[bodyH-1] = fg(p.Faint).Render(a.trunc(foot, inner))
	}
	return a.box("Navigation", "", width, false, body, bodyH)
}

// Footer ---------------------------------------------------------------------

func (a *App) renderFooter(width int) string {
	p := a.palette()
	var hints string
	switch a.overlay {
	case overlayPalette:
		hints = a.keyHints("↑↓", "select", "enter", "run", "tab", "complete", "esc", "close")
	case overlayPrompt:
		hints = a.keyHints("enter", "confirm", "esc", "cancel")
	case overlayConfirm:
		hints = a.keyHints("y", "confirm", "n / esc", "cancel")
	case overlayDetail:
		hints = a.keyHints("↑↓ j/k", "scroll", "pgup/pgdn", "page", "esc", "close")
	default:
		hints = a.pageHints()
	}
	if a.toast != "" && a.overlay == overlayNone {
		toast := boldFG(p.Accent).Render(a.sym("✦ ", "* ") + a.toast)
		if width >= 96 && ansi.StringWidth(hints)+ansi.StringWidth(toast)+4 <= width {
			gap := width - ansi.StringWidth(hints) - ansi.StringWidth(toast) - 2
			return " " + hints + strings.Repeat(" ", gap) + toast + " "
		}
		return " " + hardClip(toast, width-2)
	}
	return " " + hardClip(hints, width-2)
}

func (a *App) pageHints() string {
	switch a.active {
	case PageDeck:
		return a.keyHints("c", "catalog", "d", "docker", "n", "network", "m", "map", ":", "commands", "?", "help")
	case PageNetwork:
		return a.keyHints("↑↓", "select", "p", "ping", "s", "message", "f", "send file", "a", "agent", "g", "new key", "k", "key")
	case PageDocker:
		return a.keyHints("↑↓", "select", "[ ]", "tabs", "s", "start/stop", "R", "restart", "l", "logs", "d", "remove", "c", "catalog")
	case PageCatalog:
		return a.keyHints("/", "search", "c", "category", "i", "install", "u", "uninstall", "o", "open", "enter", "details")
	case PageMap:
		return a.keyHints("←↑↓→", "pan", "+/-", "zoom", "a", "fit", "n/p", "point", "g", "relays", "L", "labels", "enter", "details")
	case PageNAS:
		return a.keyHints("↑↓", "select", "enter", "open", "u", "upload", "n", "folder", "d", "delete", "q", "quota", "p", "device")
	case PagePlugins:
		return a.keyHints("↑↓", "select", "space", "enable", "o", "run now", "n", "sample", "R", "reload", "enter", "details")
	case PageSettings:
		return a.keyHints("↑↓", "move", "←→", "change", "enter/space", "toggle", "t", "theme", "esc", "back")
	case PageAbout:
		return a.keyHints("o", "website", "d", "docs", "l", "terms", "?", "help", ":", "commands")
	}
	return ""
}

// Main region ----------------------------------------------------------------

func (a *App) renderMain(width, height int) []string {
	if a.overlay != overlayNone {
		return a.renderOverlayView(width, height)
	}
	var lines []string
	switch a.active {
	case PageDeck:
		lines = a.viewDeck(width, height)
	case PageNetwork:
		lines = a.viewNetwork(width, height)
	case PageDocker:
		lines = a.viewDocker(width, height)
	case PageCatalog:
		lines = a.viewCatalog(width, height)
	case PageMap:
		lines = a.viewMap(width, height)
	case PageNAS:
		lines = a.viewNAS(width, height)
	case PagePlugins:
		lines = a.viewPlugins(width, height)
	case PageSettings:
		lines = a.viewSettings(width, height)
	case PageAbout:
		lines = a.viewAbout(width, height)
	}
	return fitViewLines(lines, width, height)
}

func fitViewLines(lines []string, width, height int) []string {
	out := make([]string, 0, height)
	for i := 0; i < height; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out = append(out, padRight(hardClip(line, width), width))
	}
	return out
}

// Render builds a single static frame (used by `tash render` and tests).
// Pages that are hidden by config fall back to the Deck.
func Render(cfg config.Config, snap snapshot.Snapshot, page string, width, height int) string {
	cfg.Validate()
	a := NewApp(cfg, "", true)
	a.width, a.height = width, height
	a.snap = snap
	if snap.At.IsZero() {
		a.snap.At = time.Now()
	}
	a.now = a.snap.At
	a.active = PageByName(page)
	if !a.navHas(a.active) {
		a.active = PageDeck
	}
	a.mapInit = false
	a.mapManual = false
	a.detailScroll = 0
	a.ensureActive()
	a.clampCursors()
	a.overlay = overlayNone
	a.toast = ""
	return a.View()
}

// PageByName maps a CLI page name to its Page.
func PageByName(name string) Page {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "network", "tailscale", "tashnet":
		return PageNetwork
	case "docker", "containers":
		return PageDocker
	case "catalog", "apps", "store":
		return PageCatalog
	case "map", "world":
		return PageMap
	case "nas", "storage", "files":
		return PageNAS
	case "plugins", "plugin":
		return PagePlugins
	case "settings", "preferences":
		return PageSettings
	case "about", "info":
		return PageAbout
	default:
		return PageDeck
	}
}

// RenderDemo renders the demo dashboard for a page.
func RenderDemo(cfg config.Config, page string, width, height int) string {
	now := time.Now()
	return Render(cfg, demo.Snapshot(now), page, width, height)
}

// PageList returns the canonical page order for CLI help/tests.
func PageList() []string {
	return []string{"deck", "network", "docker", "catalog", "map", "nas", "plugins", "settings", "about"}
}
