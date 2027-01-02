package ui

import (
	"fmt"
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
	// Privacy redaction is ANSI-aware and width-preserving. Run it before the
	// ASCII pass so literals harvested from the snapshot (which may contain
	// accented characters such as "São Paulo") still match, and before the
	// final width clamp so any pathological width change is still bounded.
	frame = a.privacyFrame(frame)
	if !a.cfg.UseUnicode {
		frame = asciiOnlyFrame(frame)
	}
	// Belt and braces: no line may ever reach the terminal's final column
	// (see layoutWidth). The layout already fits within width-1, so this is a
	// no-op unless a view forgets to size itself.
	if a.width > 1 {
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
	if a.active == PageAbout && a.aboutLogo && a.overlay == overlayNone {
		// Full-screen About Logo view: cmatrix-style themed rain plus TASH art.
		w := a.layoutWidth()
		return strings.Join(a.aboutLogoLines(w, a.height), "\n")
	}
	w := a.layoutWidth()
	header := a.renderHeader(w)
	footerLines := a.renderFooterLines(w)
	footerH := len(footerLines)

	pos := a.cfg.Nav.Position
	horizontal := pos == "top" || pos == "bottom"
	if w < 92 && !horizontal {
		// Narrow terminals keep a horizontal strip so the content area
		// stays usable; the top/bottom preference is still respected.
		horizontal = true
		if pos != "bottom" {
			pos = "top"
		}
	}
	navH := 0
	if horizontal {
		navH = 1
	}
	contentH := a.height - 1 - footerH - navH
	if contentH < 4 {
		contentH = 4
	}
	var body []string
	if horizontal {
		navLine := padRight(hardClip(a.renderNavStrip(w), w), w)
		mainLines := fitViewLines(a.renderMain(w, contentH), w, contentH)
		if pos == "bottom" {
			body = append(body, mainLines...)
			body = append(body, navLine)
		} else {
			body = append(body, navLine)
			body = append(body, mainLines...)
		}
	} else {
		sideW := a.sidebarWidthFor(w)
		mainW := w - sideW - 1
		side := a.renderSidebar(sideW, contentH)
		main := a.renderMain(mainW, contentH)
		var joined []string
		if pos == "right" {
			joined = hjoin(1, main, side)
		} else {
			joined = hjoin(1, side, main)
		}
		body = fitViewLines(joined, w, contentH)
	}
	lines := make([]string, 0, a.height+footerH)
	lines = append(lines, padRight(hardClip(header, w), w))
	lines = append(lines, body...)
	for _, fl := range footerLines {
		lines = append(lines, padRight(hardClip(fl, w), w))
	}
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
	logo := a.gradientText(logoPlain, p.Primary, p.Secondary)
	if !a.cfg.ShowGradient {
		logo = boldFG(p.Primary).Render(logoPlain)
	}
	crumb := boldFG(p.Text).Render(pageTitles[a.active])
	left := " " + logo + "  " + fg(p.Faint).Render(a.sym("›", ">")) + "  " + crumb
	leftW := ansi.StringWidth(left)

	var rightParts []string
	// Keep the privacy badge first so right-side trimming can never clip it;
	// it is the strongest signal that sensitive values on screen are masked.
	if a.cfg.Privacy.Enabled {
		rightParts = append(rightParts, a.privacyBadge())
	}
	if a.demo {
		rightParts = append(rightParts, a.modeBadge())
	}
	rightParts = append(rightParts, a.refreshIndicator())
	if a.cfg.ShowClock {
		rightParts = append(rightParts, boldFG(p.Text).Render(a.cfg.FormatClock(a.now)))
	}
	host := a.headerHost()
	if a.cfg.ShowHost && host != "" && width >= 118 {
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
				label = fmt.Sprintf("%s%s", n.Icon, navKeyLabel(n.Num))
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
		num := navKeyLabel(n.Num)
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

// footerHintPairs returns the key/label pairs shown in the footer for the
// current overlay or page.
func (a *App) footerHintPairs() []string {
	switch a.overlay {
	case overlayPalette:
		return []string{"↑↓", "select", "enter", "run", "tab", "complete", "esc", "close"}
	case overlayPrompt:
		return []string{"enter", "confirm", "esc", "cancel"}
	case overlayConfirm:
		return []string{"y", "confirm", "n / esc", "cancel"}
	case overlayDetail:
		return []string{"↑↓ j/k", "scroll", "pgup/pgdn", "page", "g/G", "start/end", "esc", "close"}
	case overlayThemeEditor:
		// One concise footer row; the full key reference lives inside the box.
		return []string{"↑↓←→", "color", "tab", "RGB", "s", "slot", "enter", "save", "esc", "cancel"}
	case overlayGradientEditor:
		return []string{"↑↓←→", "color", "tab", "RGB", "s", "stop", "r", "reset", "enter", "apply", "esc", "cancel"}
	case overlaySearch:
		return []string{"↑↓", "select", "enter", "open", "type", "filter", "esc", "close"}
	}
	return a.pageHintPairs()
}

func (a *App) pageHintPairs() []string {
	key := func(action string) string { return config.KeyLabel(a.cfg.Key(action)) }
	if m, ok := a.pluginModuleAt(a.active); ok {
		tabs := a.moduleTabsFor(m)
		if len(tabs) > 1 {
			return []string{
				key("plugin_module_tab_prev") + "/" + key("plugin_module_tab_next"), "tabs", "↑↓", "scroll",
				key("plugin_module_run"), "run plugin", key("plugin_module_back"), "plugins", key("help"), "help",
			}
		}
		return []string{
			"↑↓", "scroll", key("plugin_module_run"), "run plugin",
			key("plugin_module_back"), "plugins", key("help"), "help",
		}
	}
	switch a.active {
	case PageDeck:
		return []string{
			key("deck_catalog"), "catalog", key("deck_docker"), "docker", key("deck_network"), "network", key("deck_map"), "map",
			key("deck_settings"), "settings", key("deck_plugins"), "plugins", key("alerts"), "alerts / status", key("palette"), "commands", key("help"), "help",
		}
	case PageNetwork:
		return []string{
			"↑↓", "select", key("network_details"), "details", key("network_ping"), "ping", key("network_message"), "message",
			key("network_file"), "send file", key("network_agent"), "agent", key("network_newkey"), "new key", key("network_key"), "key",
			key("network_catalog"), "catalog",
		}
	case PageDocker:
		return []string{
			"↑↓", "select", key("docker_prev_tab") + "/" + key("docker_next_tab"), "tabs", key("docker_details"), "details",
			key("docker_toggle"), "start/stop", key("docker_restart"), "restart",
			key("docker_logs"), "logs", key("docker_remove"), "remove", key("docker_catalog"), "catalog",
		}
	case PagePiHole:
		return []string{
			key("pihole_refresh"), "refresh", key("pihole_toggle"), "blocking",
			key("pihole_open"), "admin", key("search"), "search", key("help"), "help",
		}
	case PageCatalog:
		return []string{
			"↑↓", "select", key("catalog_prev_category") + "/" + key("catalog_next_category"), "category",
			key("catalog_search"), "search", key("catalog_details"), "details",
			key("catalog_install"), "install", key("catalog_uninstall"), "uninstall", key("catalog_open"), "open", "esc", "clear search",
		}
	case PageMap:
		return []string{
			"←↑↓→", "pan", key("map_zoom_in") + "/" + key("map_zoom_out"), "zoom", key("map_fit"), "fit", key("map_next") + "/" + key("map_prev"), "point",
			key("map_relays"), "relays", key("map_labels"), "labels", key("map_details"), "details",
		}
	case PageNAS:
		return []string{
			"↑↓", "select", "enter", "open", "backspace", "up",
			key("nas_upload"), "upload", key("nas_newdir"), "folder",
			key("nas_open"), "preview", key("nas_download"), "download", key("nas_delete"), "delete",
			key("nas_backup"), "backup", key("nas_verify"), "verify", key("nas_website"), "website",
			key("nas_device"), "device", key("nas_quota"), "quota",
			key("nas_toggle"), "enable / disable",
		}
	case PagePlugins:
		if a.pluginCatalogMode {
			return []string{
				"↑↓", "select", key("plugins_catalog") + " / " + key("plugins_catalog_back"), "local plugins", key("plugins_catalog_install"), "install / update",
				key("plugins_catalog_remove"), "remove", key("plugins_reload"), "refresh catalog", key("plugins_sample"), "sample",
			}
		}
		return []string{
			"↑↓", "select", "space / " + key("plugins_toggle"), "enable", key("plugins_run"), "run now",
			key("plugins_catalog"), "plugin catalog", key("plugins_remove"), "remove", key("plugins_sample"), "sample", key("plugins_reload"), "reload", key("plugins_details"), "details",
		}
	case PageSettings:
		return []string{
			"↑↓", "move", "←→", "change", "enter", "toggle / run",
			key("settings_card_up") + "/" + key("settings_card_down"), "move deck card", key("theme"), "theme", key("refresh"), "refresh",
		}
	case PageAbout:
		return []string{
			key("about_website"), "website", key("about_source"), "site source", key("about_docs"), "docs",
			key("about_issues"), "issues", key("about_terms"), "terms", key("about_logo"), "Logo", key("help"), "help",
		}
	}
	return nil
}

// renderFooterLines wraps the footer hints to the available width and keeps
// every line within width-1 columns. At most three hint lines are produced.
func (a *App) renderFooterLines(width int) []string {
	p := a.palette()
	if width <= 4 {
		return []string{""}
	}
	// One leading space plus a reserved trailing column.
	maxContent := maxInt(8, width-2)
	if !a.cfg.ShowFooterHints {
		// Keep a single footer row so the content height never jumps when the
		// hints are hidden, and still surface an active toast.
		if a.toast != "" && a.overlay == overlayNone {
			toast := boldFG(p.Accent).Render(a.sym("✦ ", "* ") + a.toast)
			return []string{" " + hardClip(toast, maxContent)}
		}
		return []string{""}
	}
	sep := a.sym("  ·  ", "  |  ")
	sepW := ansi.StringWidth(sep)

	pairs := a.footerHintPairs()
	var segs []string
	for i := 0; i+1 < len(pairs); i += 2 {
		k := boldFG(p.Primary).Render(a.arrowsText(pairs[i]))
		l := fg(p.Muted).Render(a.txt(pairs[i+1]))
		segs = append(segs, k+" "+l)
	}

	maxLines := 3
	if a.overlay == overlayThemeEditor || a.overlay == overlayGradientEditor {
		// The theme and gradient pickers intentionally show a single footer
		// row; detailed help is rendered inside the editor box.
		maxLines = 1
	}
	var lines []string
	cur := ""
	curW := 0
	for _, seg := range segs {
		sw := ansi.StringWidth(seg)
		if sw > maxContent {
			seg = hardClip(seg, maxContent)
			sw = maxContent
		}
		if cur == "" {
			cur, curW = seg, sw
			continue
		}
		if curW+sepW+sw > maxContent {
			lines = append(lines, cur)
			if len(lines) >= maxLines {
				break
			}
			cur, curW = seg, sw
			continue
		}
		cur += fg(p.Faint).Render(sep) + seg
		curW += sepW + sw
	}
	if cur != "" && len(lines) < maxLines {
		lines = append(lines, cur)
	}
	if len(lines) == 0 {
		lines = []string{""}
	}

	if a.toast != "" && a.overlay == overlayNone {
		toast := boldFG(p.Accent).Render(a.sym("✦ ", "* ") + a.toast)
		tw := ansi.StringWidth(toast)
		if tw+ansi.StringWidth(lines[0])+4 <= maxContent {
			gap := maxContent - ansi.StringWidth(lines[0]) - tw
			lines[0] += strings.Repeat(" ", gap) + toast
		} else {
			// Temporarily show the toast in place of the first hint line so
			// the footer height never jumps while a toast is visible.
			lines[0] = hardClip(toast, maxContent)
		}
	}

	for i := range lines {
		lines[i] = " " + lines[i]
	}
	return lines
}

// Main region ----------------------------------------------------------------

func (a *App) renderMain(width, height int) []string {
	if a.overlay != overlayNone {
		return a.renderOverlayView(width, height)
	}
	if m, ok := a.pluginModuleAt(a.active); ok {
		return fitViewLines(a.viewPluginModule(m, width, height), width, height)
	}
	var lines []string
	switch a.active {
	case PageDeck:
		lines = a.viewDeck(width, height)
	case PageNetwork:
		lines = a.viewNetwork(width, height)
	case PageDocker:
		lines = a.viewDocker(width, height)
	case PagePiHole:
		lines = a.viewPiHole(width, height)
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
	case "pihole", "pi-hole", "dns":
		return PagePiHole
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
	return []string{"deck", "network", "docker", "pihole", "catalog", "map", "nas", "plugins", "settings", "about"}
}
