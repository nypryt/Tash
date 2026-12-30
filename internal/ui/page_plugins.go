package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/plugins"
)

// pluginStatuses returns the current plugin list. In demo mode the statuses
// embedded in the demo snapshot are used, with enable/disable flags synced to
// the live config so toggling feels real. For live runs the plugin manager is
// the source of truth.
func (a *App) pluginStatuses() []plugins.PluginStatus {
	var src []plugins.PluginStatus
	switch {
	case a.demo:
		src = a.snap.PluginStatuses
	case a.plugins != nil:
		src = a.plugins.Statuses()
	default:
		src = a.snap.PluginStatuses
	}
	out := make([]plugins.PluginStatus, len(src))
	copy(out, src)
	for i := range out {
		if !out[i].Broken {
			out[i].Enabled = !a.cfg.IsPluginDisabled(out[i].ID)
		}
	}
	return out
}

func (a *App) selectedPlugin() (plugins.PluginStatus, bool) {
	statuses := a.pluginStatuses()
	if len(statuses) == 0 {
		return plugins.PluginStatus{}, false
	}
	return statuses[clampInt(a.pluginCursor, 0, len(statuses)-1)], true
}

func humanInterval(sec int) string {
	if sec <= 0 {
		return "—"
	}
	switch {
	case sec%3600 == 0:
		return fmt.Sprintf("%dh", sec/3600)
	case sec%60 == 0:
		return fmt.Sprintf("%dm", sec/60)
	default:
		return fmt.Sprintf("%ds", sec)
	}
}

func (a *App) pluginStateInfo(st plugins.PluginStatus) (word, status string) {
	switch {
	case st.Broken:
		return "Invalid", "err"
	case a.pluginBusy[st.ID]:
		return "Running", "warn"
	case !st.Enabled:
		return "Disabled", "muted"
	case st.Last.Error != "":
		return "Enabled", "err"
	default:
		return "Enabled", "ok"
	}
}

func (a *App) pluginRowRight(st plugins.PluginStatus) string {
	switch {
	case st.Broken:
		return "invalid"
	case a.pluginBusy[st.ID]:
		return "running" + a.ellipsis()
	case !st.Enabled:
		return "disabled"
	case st.Last.Error != "":
		return "failed"
	case st.Last.At.IsZero():
		return "not run"
	default:
		return relTime(st.Last.At, a.now)
	}
}

// Updating -------------------------------------------------------------------

func (a *App) updatePlugins(key string) tea.Cmd {
	if a.pluginCatalogMode {
		return a.updatePluginCatalog(key)
	}
	statuses := a.pluginStatuses()
	n := len(statuses)
	switch key {
	case "c":
		return a.togglePluginCatalogMode()
	case "up", "k":
		if n > 0 {
			a.pluginCursor = (clampInt(a.pluginCursor, 0, n-1) - 1 + n) % n
		}
		return nil
	case "down", "j":
		if n > 0 {
			a.pluginCursor = (clampInt(a.pluginCursor, 0, n-1) + 1) % n
		}
		return nil
	case "home":
		a.pluginCursor = 0
		return nil
	case "end":
		a.pluginCursor = maxInt(0, n-1)
		return nil
	}
	if n == 0 {
		switch key {
		case "n":
			return a.createSamplePlugin()
		case "R":
			return a.reloadPlugins()
		}
		return nil
	}
	a.pluginCursor = clampInt(a.pluginCursor, 0, n-1)
	st := statuses[a.pluginCursor]
	switch key {
	case " ":
		if st.Broken {
			return a.setToast("Cannot enable " + st.ID + " — fix its plugin.json first")
		}
		return a.togglePlugin(st.ID)
	case "e":
		if st.Broken {
			return a.setToast("Cannot toggle " + st.ID + " — fix its plugin.json first")
		}
		return a.togglePlugin(st.ID)
	case "o":
		return a.runSelectedPlugin()
	case "n":
		return a.createSamplePlugin()
	case "R":
		cmd := a.reloadPlugins()
		if a.pluginCatalogLoaded {
			return tea.Batch(cmd, a.refreshPluginCatalog())
		}
		return cmd
	case "x":
		return a.removePlugin(st.ID)
	case "enter":
		a.openPluginDetail(st)
		return nil
	}
	return nil
}

func (a *App) togglePlugin(id string) tea.Cmd {
	enable := a.cfg.IsPluginDisabled(id)
	a.cfg.SetPluginEnabled(id, enable)
	a.applyConfig()
	word := "disabled"
	if enable {
		word = "enabled"
	}
	text := a.setToast("Plugin " + id + " " + word)
	cmds := []tea.Cmd{text}
	if err := a.saveConfig(); err != nil {
		cmds = append(cmds, a.setToast("Plugin "+id+" "+word+" (not saved: "+err.Error()+")"))
	}
	cmds = append(cmds, a.requestRefresh(false))
	return tea.Batch(cmds...)
}

func (a *App) runSelectedPlugin() tea.Cmd {
	st, ok := a.selectedPlugin()
	if !ok {
		return a.setToast("No plugin selected — press n to create a sample plugin")
	}
	return a.runPluginStatus(st)
}

func (a *App) runPluginStatus(st plugins.PluginStatus) tea.Cmd {
	if st.Broken {
		return a.setToast("Plugin " + st.ID + " is invalid — " + st.Last.Error)
	}
	if !st.Enabled {
		return a.setToast("Plugin " + st.ID + " is disabled — press space to enable it")
	}
	if a.pluginBusy[st.ID] {
		return a.setToast("Plugin " + st.ID + " is already running")
	}
	if a.demo {
		a.pluginBusy[st.ID] = true
		id, name := st.ID, st.Name
		res := st.Last
		res.Widgets = append([]plugins.Widget(nil), st.Last.Widgets...)
		toast := a.setToast("Running plugin " + name + "… (demo)")
		done := tea.Tick(450*time.Millisecond, func(time.Time) tea.Msg {
			if len(res.Widgets) == 0 {
				res.Widgets = []plugins.Widget{{
					Title: name, Value: "ok",
					Detail: "Simulated plugin output in demo mode.", Status: "ok",
				}}
			}
			res.Error = ""
			res.At = time.Now()
			res.DurationMS = 128
			return pluginRunMsg{id: id, res: res}
		})
		return tea.Batch(toast, done)
	}
	if a.plugins == nil {
		return a.setToast("Plugin manager is not available")
	}
	a.pluginBusy[st.ID] = true
	id, name := st.ID, st.Name
	ctx := a.ctx
	m := a.plugins
	a.syncPluginCatalogApps()
	toast := a.setToast("Running plugin " + name + "…")
	run := func() tea.Msg {
		res, err := m.RunNow(ctx, id)
		return pluginRunMsg{id: id, res: res, err: err}
	}
	return tea.Batch(toast, run)
}

func (a *App) createSamplePlugin() tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — the sample plugin would be created in " + a.cfg.PluginDir())
	}
	if a.plugins == nil {
		return a.setToast("Plugin manager is not available")
	}
	m := a.plugins
	return func() tea.Msg {
		dir, created, err := m.CreateSample()
		return pluginSampleMsg{dir: dir, created: created, err: err}
	}
}

func (a *App) reloadPlugins() tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — the plugins folder was not rescanned")
	}
	if a.plugins == nil {
		return a.setToast("Plugin manager is not available")
	}
	if err := a.plugins.Reload(); err != nil {
		return a.setToast("Reload failed: " + err.Error())
	}
	a.syncPluginCatalogApps()
	a.clampCursors()
	n := len(a.pluginStatuses())
	text := a.setToast(fmt.Sprintf("Plugins rescanned — %s found", plural(n, "plugin", "plugins")))
	return tea.Batch(text, a.requestRefresh(false))
}

// View -----------------------------------------------------------------------

type pluginCols struct{ name, interval, last int }

func pluginColWidths(inner int) pluginCols {
	switch {
	case inner >= 64:
		return pluginCols{name: inner - 4 - 1 - 7 - 1 - 12, interval: 7, last: 12}
	case inner >= 46:
		return pluginCols{name: inner - 4 - 1 - 11, last: 11}
	default:
		return pluginCols{name: maxInt(3, inner-4)}
	}
}

func (a *App) pluginTableHeader(inner int) string {
	p := a.palette()
	cols := pluginColWidths(inner)
	head := "    " + padRight("PLUGIN", cols.name)
	if cols.interval > 0 {
		head += " " + padRight("EVERY", cols.interval)
	}
	if cols.last > 0 {
		head += " " + padRight("LAST RUN", cols.last)
	}
	return fg(p.Faint).Render(padRight(a.trunc(head, inner), inner))
}

func (a *App) pluginRow(st plugins.PluginStatus, inner int, selected bool) string {
	p := a.palette()
	cols := pluginColWidths(inner)
	name := st.Name
	if name == "" {
		name = st.ID
	}
	dot := a.sym("●", "*")
	col := p.Good
	switch {
	case st.Broken:
		dot, col = a.sym("✗", "x"), p.Bad
	case a.pluginBusy[st.ID]:
		dot, col = a.spinner(), p.Warn
	case !st.Enabled:
		dot, col = a.sym("○", "o"), p.Faint
	case st.Last.Error != "":
		col = p.Bad
	}
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	shownName := padRight(a.trunc(name, maxInt(3, cols.name)), maxInt(3, cols.name))
	plain := pointer + dot + " " + shownName
	if cols.interval > 0 {
		plain += " " + padRight(humanInterval(st.Interval), cols.interval)
	}
	if cols.last > 0 {
		plain += " " + padRight(a.pluginRowRight(st), cols.last)
	}
	plain = a.trunc(plain, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	var sb strings.Builder
	sb.WriteString(fg(p.Faint).Render(pointer))
	sb.WriteString(fg(col).Render(dot))
	sb.WriteString(" ")
	sb.WriteString(boldFG(p.Text).Render(shownName))
	if cols.interval > 0 {
		sb.WriteString(" " + fg(p.Muted).Render(padRight(humanInterval(st.Interval), cols.interval)))
	}
	if cols.last > 0 {
		lastCol := p.Muted
		switch {
		case st.Broken || st.Last.Error != "":
			lastCol = p.Bad
		case a.pluginBusy[st.ID]:
			lastCol = p.Warn
		case !st.Enabled:
			lastCol = p.Faint
		}
		sb.WriteString(" " + fg(lastCol).Render(padRight(a.trunc(a.pluginRowRight(st), cols.last), cols.last)))
	}
	return padRight(hardClip(sb.String(), inner), inner)
}

func (a *App) pluginListPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	statuses := a.pluginStatuses()

	meta := "0 plugins"
	if len(statuses) > 0 {
		active, disabled, broken := 0, 0, 0
		for _, st := range statuses {
			switch {
			case st.Broken:
				broken++
			case !st.Enabled:
				disabled++
			default:
				active++
			}
		}
		parts := []string{fmt.Sprintf("%d active", active)}
		if disabled > 0 {
			parts = append(parts, fmt.Sprintf("%d off", disabled))
		}
		if broken > 0 {
			parts = append(parts, fmt.Sprintf("%d invalid", broken))
		}
		meta = strings.Join(parts, " · ")
	}

	if len(statuses) == 0 {
		var body []string
		body = append(body, boldFG(p.Text).Render(a.sym("✦ ", "* ")+"No plugins found yet."))
		body = append(body, "")
		for _, l := range wrapText("Tash looks for folders that contain a plugin.json manifest inside:", maxInt(10, inner-2)) {
			body = append(body, fg(p.Muted).Render(l))
		}
		for _, l := range wrapText(a.cfg.PluginDir(), maxInt(10, inner-2)) {
			body = append(body, "  "+boldFG(p.Secondary).Render(l))
		}
		body = append(body, "")
		for _, l := range wrapText("Press n to create a working sample plugin, or drop in your own script folder and press R to rescan. Plugins read JSON from stdin and return widgets as JSON on stdout.", maxInt(10, inner-2)) {
			body = append(body, fg(p.Muted).Render(l))
		}
		body = append(body, "")
		body = append(body, boldFG(p.Secondary).Render("Looking for the plugin catalog?")+" "+fg(p.Text).Render("Press c to browse downloadable plugins from github.com/"+plugins.CatalogRepo+" (only valid plugin.json entries are shown)."))
		body = append(body, "")
		body = append(body, a.dotLine("ok", "The sample shows the current time and is a good starting point."))
		return a.box("Plugins · Local", "none installed · c for catalog", w, true, fitLines(body, bodyH), bodyH)
	}

	// Prefix: folder + table header when there is room.
	var prefix []string
	if bodyH >= 12 {
		prefix = append(prefix, " "+fg(p.Faint).Render(a.trunc("Folder  "+a.cfg.PluginDir(), inner-1)))
	}
	if bodyH >= 6 {
		prefix = append(prefix, a.pluginTableHeader(inner))
	}
	rowsH := bodyH - len(prefix)
	cur := clampInt(a.pluginCursor, 0, len(statuses)-1)
	a.pluginCursor = cur
	start := windowAround(cur, len(statuses), rowsH)
	end := minInt(len(statuses), start+rowsH)

	body := append([]string{}, prefix...)
	for i := start; i < end; i++ {
		body = append(body, a.pluginRow(statuses[i], inner, i == cur))
	}
	return a.box("Plugins · Local", meta+" · c catalog", w, true, fitLines(body, bodyH), bodyH)
}

func (a *App) pluginSidePanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	st, ok := a.selectedPlugin()
	if !ok {
		body := []string{"", " " + fg(p.Muted).Render("Select a plugin to preview its widgets."), "", " " + fg(p.Faint).Render("Press n to create a starter plugin.")}
		return a.box("Plugin Preview", "", w, false, fitLines(body, bodyH), bodyH)
	}
	var body []string
	if st.Broken {
		body = append(body, boldFG(p.Text).Render(a.trunc(st.Name, inner)))
		body = append(body, fg(p.Faint).Render(a.trunc(st.ID, inner)))
		body = append(body, "")
		body = append(body, a.statusPill("Invalid plugin", "err"))
		body = append(body, "")
		for _, l := range wrapText(st.Last.Error, inner) {
			body = append(body, fg(p.Warn).Render(l))
		}
		body = append(body, "", fg(p.Muted).Render("Fix plugin.json or the entry file in:"))
		for _, l := range wrapText(st.Dir, inner) {
			body = append(body, fg(p.Faint).Render(l))
		}
		body = append(body, "", fg(p.Faint).Render("Press R to rescan after fixing."))
		return a.box("Plugin Preview", st.ID, w, false, fitLines(body, bodyH), bodyH)
	}

	body = append(body, boldFG(p.Text).Render(a.trunc(st.Name, inner)))
	sub := st.ID
	if st.Version != "" {
		sub += " · v" + st.Version
	}
	if st.Author != "" {
		sub += " · " + st.Author
	}
	body = append(body, fg(p.Faint).Render(a.trunc(sub, inner)))
	if st.Description != "" {
		body = append(body, "")
		for _, l := range wrapText(st.Description, inner) {
			body = append(body, fg(p.Muted).Render(l))
		}
	}
	body = append(body, "")
	word, status := a.pluginStateInfo(st)
	stateLine := a.statusPill(word, status)
	var detail string
	switch {
	case a.pluginBusy[st.ID]:
		detail = " running now" + a.ellipsis()
	case st.Last.Error != "":
		detail = " last run failed"
	case !st.Enabled:
		detail = " enable with space"
	case !st.Last.At.IsZero():
		detail = fmt.Sprintf(" · ran %s in %d ms", relTime(st.Last.At, a.now), st.Last.DurationMS)
	}
	if detail != "" && ansi.StringWidth(stateLine)+ansi.StringWidth(detail)+1 <= inner {
		stateLine += fg(p.Muted).Render(detail)
	}
	body = append(body, stateLine)

	if len(st.Last.Widgets) > 0 || st.Last.Error != "" {
		body = append(body, "")
		body = append(body, a.sectionRule("WIDGET OUTPUT", len(st.Last.Widgets), inner))
		if st.Last.Error != "" {
			for _, l := range wrapText("Error: "+st.Last.Error, maxInt(6, inner)) {
				body = append(body, fg(p.Bad).Render(l))
			}
		}
		for wi, wd := range st.Last.Widgets {
			if wi >= 3 {
				break
			}
			col := a.statusColor(wd.Status)
			left := fg(col).Render(a.sym("◆", "*")) + " " + boldFG(p.Text).Render(a.trunc(wd.Title, maxInt(4, inner-10)))
			val := boldFG(col).Render(a.trunc(wd.Value, maxInt(4, inner/2)))
			body = append(body, alignLR(left, val, inner))
			if wd.Detail != "" {
				for _, l := range wrapText(wd.Detail, maxInt(6, inner-2)) {
					body = append(body, "  "+fg(p.Muted).Render(l))
				}
			}
			if len(wd.Spark) > 0 && inner >= 16 {
				body = append(body, "  "+a.sparkline(wd.Spark, clampInt(inner-2, 8, 24), col))
			}
		}
		if extra := len(st.Last.Widgets) - 3; extra > 0 {
			body = append(body, fg(p.Faint).Render(fmt.Sprintf("+ %d more widgets — enter for details", extra)))
		}
	} else {
		body = append(body, "")
		for _, l := range wrapText("No output yet. Press o to run this plugin now.", maxInt(8, inner)) {
			body = append(body, fg(p.Muted).Render(l))
		}
	}

	body = append(body, "")
	body = append(body, fg(p.Faint).Render(a.trunc(fmt.Sprintf("Entry %s · every %s · timeout %ds", st.Entry, humanInterval(st.Interval), st.Timeout), inner)))
	return a.box("Plugin Preview", st.ID, w, false, fitLines(body, bodyH), bodyH)
}

func (a *App) viewPlugins(width, height int) []string {
	if a.pluginCatalogMode {
		return a.viewPluginCatalog(width, height)
	}
	sideW := 0
	listW := width
	if width >= 96 {
		sideW = clampInt(width*36/100, 32, 46)
		listW = width - sideW - 1
	}
	list := a.pluginListPanel(listW, height)
	if sideW == 0 {
		return list
	}
	return hjoin(1, list, a.pluginSidePanel(sideW, height))
}

// Detail overlay -------------------------------------------------------------

func (a *App) openPluginDetail(st plugins.PluginStatus) {
	p := a.palette()
	inner := a.overlayInnerWidth(86)
	wrapW := maxInt(10, inner-16)
	var lines []string
	add := func(s string) { lines = append(lines, s) }
	kv := func(label, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		for i, l := range wrapText(value, wrapW) {
			if i == 0 {
				add("  " + boldFG(p.Secondary).Render(padRight(label, 13)) + " " + fg(p.Text).Render(l))
			} else {
				add("  " + strings.Repeat(" ", 14) + fg(p.Text).Render(l))
			}
		}
	}
	section := func(s string) {
		add("")
		add(boldFG(p.Primary).Render(s))
	}

	add(boldFG(p.Primary).Render(st.Name) + fg(p.Faint).Render("   "+st.ID))
	if st.Description != "" {
		for _, l := range wrapText(st.Description, inner) {
			add(fg(p.Secondary).Render(l))
		}
	}

	section("STATUS")
	word, status := a.pluginStateInfo(st)
	statusLine := "  " + a.statusPill(word, status)
	if a.pluginBusy[st.ID] {
		statusLine += fg(p.Muted).Render("  running now" + a.ellipsis())
	} else if !st.Last.At.IsZero() && !st.Broken {
		statusLine += fg(p.Muted).Render(fmt.Sprintf("  last run %s in %d ms", relTime(st.Last.At, a.now), st.Last.DurationMS))
	}
	add(statusLine)

	if extLines := extensionSummaryLines(st, inner); len(extLines) > 0 {
		section("EXTENSIONS")
		for _, line := range extLines {
			for _, wl := range wrapText(line, maxInt(10, inner-4)) {
				add("  " + fg(p.Text).Render(wl))
			}
		}
	}

	section("MANIFEST")
	kv("ID", st.ID)
	kv("Name", st.Name)
	kv("Version", st.Version)
	kv("Author", st.Author)
	kv("Entry", st.Entry)
	if len(st.Args) > 0 {
		kv("Arguments", strings.Join(st.Args, " "))
	}
	if !st.Broken {
		kv("Interval", fmt.Sprintf("every %s (%ds)", humanInterval(st.Interval), st.Interval))
		kv("Timeout", fmt.Sprintf("%ds", st.Timeout))
	}
	kv("Folder", st.Dir)
	if len(st.Env) > 0 {
		keys := make([]string, 0, len(st.Env))
		for k := range st.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+st.Env[k])
		}
		kv("Environment", strings.Join(parts, ", "))
	}

	if st.Broken {
		section("ERROR")
		for _, l := range wrapText(st.Last.Error, maxInt(10, inner-2)) {
			add(fg(p.Bad).Render(l))
		}
		add("")
		add(fg(p.Muted).Render("Fix plugin.json and the entry file, then press R on the Plugins page to rescan."))
		a.openDetail("Plugin — "+st.Name, lines)
		return
	}

	section("LAST RUN")
	if st.Last.At.IsZero() {
		add("  " + fg(p.Muted).Render("This plugin has not run yet. Press o on the Plugins page to run it now."))
	} else {
		kv("When", st.Last.At.Format("2006-01-02 15:04:05")+" ("+relTime(st.Last.At, a.now)+")")
		kv("Duration", fmt.Sprintf("%d ms", st.Last.DurationMS))
	}
	if st.Last.Error != "" {
		kv("Error", st.Last.Error)
	}
	if len(st.Last.Widgets) > 0 {
		section("WIDGETS")
		for _, wd := range st.Last.Widgets {
			col := a.statusColor(wd.Status)
			add("  " + fg(col).Render(a.sym("◆", "*")) + " " + boldFG(p.Text).Render(wd.Title) + fg(p.Faint).Render("   ") + boldFG(col).Render(wd.Value))
			if wd.Detail != "" {
				for _, l := range wrapText(wd.Detail, maxInt(8, inner-6)) {
					add("    " + fg(p.Muted).Render(l))
				}
			}
			if len(wd.Spark) > 0 {
				add("    " + a.sparkline(wd.Spark, clampInt(inner-6, 10, 36), col))
			}
		}
	}
	add("")
	add(fg(p.Faint).Render("esc close · space toggle enable · o run now · R rescan the plugins folder"))
	a.openDetail("Plugin — "+st.Name, lines)
}
