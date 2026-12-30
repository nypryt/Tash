package ui

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/plugins"
)

// Seams used by tests to replace the remote Tash-Plugins catalog.
var (
	pluginCatalogFetch = func(ctx context.Context, m *plugins.Manager) ([]plugins.CatalogEntry, error) {
		return m.FetchCatalog(ctx)
	}
	pluginCatalogInstall = func(ctx context.Context, m *plugins.Manager, id string) (plugins.Manifest, error) {
		return m.InstallFromCatalog(ctx, id)
	}
)

func demoPluginCatalog(statuses []plugins.PluginStatus) []plugins.CatalogEntry {
	installed := map[string]plugins.PluginStatus{}
	for _, st := range statuses {
		installed[st.ID] = st
	}
	entries := []plugins.CatalogEntry{
		{ID: "network-monitor", Name: "Network Monitor", Version: "1.0.0", Entry: "network.ps1", Interval: 900, Timeout: 30,
			Description: "Watches local network interfaces and reports latency and packet counters as Deck widgets.", Author: "nypryt"},
		{ID: "disk-guard", Name: "Disk Guard", Version: "1.0.0", Entry: "disk.sh", Interval: 600, Timeout: 20,
			Description: "Reports SMART status and free space trends for every mounted disk.", Author: "nypryt"},
		{ID: "service-pulse", Name: "Service Pulse", Version: "1.2.0", Entry: "pulse.py", Interval: 300, Timeout: 15,
			Description: "Checks HTTP health endpoints and adds a compact status widget for each service.", Author: "nypryt"},
	}
	for i := range entries {
		if st, ok := installed[entries[i].ID]; ok {
			entries[i].Installed = true
			switch {
			case st.Broken:
				entries[i].LocalState = "broken"
			case !st.Enabled:
				entries[i].LocalState = "disabled"
			default:
				entries[i].LocalState = "enabled"
			}
		}
		entries[i].Dir = entries[i].ID
	}
	return entries
}

func (a *App) refreshPluginCatalog() tea.Cmd {
	if a.pluginCatalogBusy {
		return a.setToast("Plugin catalog is already loading")
	}
	if a.demo {
		a.pluginCatalog = demoPluginCatalog(a.pluginStatuses())
		a.pluginCatalogLoaded = true
		a.pluginCatalogErr = ""
		a.clampCursors()
		return a.setToast("Plugin catalog (demo) — valid plugins from github.com/" + plugins.CatalogRepo)
	}
	if a.plugins == nil {
		return a.setToast("Plugin manager is not available")
	}
	a.pluginCatalogBusy = true
	a.pluginCatalogErr = ""
	ctx := a.ctx
	m := a.plugins
	toast := a.setToast("Loading plugin catalog from github.com/" + plugins.CatalogRepo + "…")
	run := func() tea.Msg {
		entries, err := pluginCatalogFetch(ctx, m)
		return pluginCatalogMsg{entries: entries, err: err}
	}
	return tea.Batch(toast, run)
}

func (a *App) togglePluginCatalogMode() tea.Cmd {
	a.pluginCatalogMode = !a.pluginCatalogMode
	a.clampCursors()
	if !a.pluginCatalogMode {
		return a.setToast("Showing local plugins — press c for the downloadable plugin catalog")
	}
	if a.demo && !a.pluginCatalogLoaded {
		a.pluginCatalog = demoPluginCatalog(a.pluginStatuses())
		a.pluginCatalogLoaded = true
		return a.setToast("Plugin catalog — downloadable from github.com/" + plugins.CatalogRepo)
	}
	if !a.pluginCatalogLoaded && !a.pluginCatalogBusy {
		return a.refreshPluginCatalog()
	}
	return a.setToast("Plugin catalog — downloadable from github.com/" + plugins.CatalogRepo)
}

func (a *App) installCatalogSelected() tea.Cmd {
	if len(a.pluginCatalog) == 0 {
		return a.setToast("No catalog plugin selected — press R to load the plugin catalog")
	}
	cur := clampInt(a.pluginCatalogCursor, 0, len(a.pluginCatalog)-1)
	entry := a.pluginCatalog[cur]
	if a.pluginCatalogInstall[entry.ID] || a.pluginBusy[entry.ID] {
		return a.setToast("Plugin " + entry.ID + " is already installing")
	}
	if a.demo {
		a.pluginCatalogInstall[entry.ID] = true
		id, name := entry.ID, entry.Name
		toast := a.setToast("Installing plugin " + name + "… (demo)")
		done := tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg {
			return pluginCatalogInstallMsg{id: id, mf: plugins.Manifest{ID: id, Name: name}}
		})
		return tea.Batch(toast, done)
	}
	if a.plugins == nil {
		return a.setToast("Plugin manager is not available")
	}
	a.pluginCatalogInstall[entry.ID] = true
	ctx := a.ctx
	m := a.plugins
	toast := a.setToast("Installing " + entry.Name + " from github.com/" + plugins.CatalogRepo + "…")
	run := func() tea.Msg {
		mf, err := pluginCatalogInstall(ctx, m, entry.ID)
		return pluginCatalogInstallMsg{id: entry.ID, mf: mf, err: err}
	}
	return tea.Batch(toast, run)
}

func (a *App) removePlugin(id string) tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — plugin folders are not removed")
	}
	if a.plugins == nil {
		return a.setToast("Plugin manager is not available")
	}
	m := a.plugins
	return func() tea.Msg {
		return pluginRemoveMsg{id: id, err: m.Remove(id)}
	}
}

func (a *App) updatePluginCatalog(key string) tea.Cmd {
	n := len(a.pluginCatalog)
	switch key {
	case "up", "k":
		if n > 0 {
			a.pluginCatalogCursor = (clampInt(a.pluginCatalogCursor, 0, n-1) - 1 + n) % n
		}
		return nil
	case "down", "j":
		if n > 0 {
			a.pluginCatalogCursor = (clampInt(a.pluginCatalogCursor, 0, n-1) + 1) % n
		}
		return nil
	case "home":
		a.pluginCatalogCursor = 0
		return nil
	case "end":
		a.pluginCatalogCursor = maxInt(0, n-1)
		return nil
	case "c", "esc", "tab":
		return a.togglePluginCatalogMode()
	case "R":
		return a.refreshPluginCatalog()
	case "n":
		return a.createSamplePlugin()
	case "i", "enter", " ":
		return a.installCatalogSelected()
	case "x", "d":
		if n == 0 {
			return nil
		}
		entry := a.pluginCatalog[clampInt(a.pluginCatalogCursor, 0, n-1)]
		if !entry.Installed {
			return a.setToast("Plugin " + entry.ID + " is not installed")
		}
		return a.removePlugin(entry.ID)
	}
	return nil
}

func (a *App) pluginCatalogRow(e plugins.CatalogEntry, inner int, selected bool) string {
	p := a.palette()
	nameW := maxInt(6, inner-18)
	name := a.trunc(e.Name, nameW)
	if name == "" {
		name = e.ID
	}
	state := "download"
	col := p.Secondary
	switch {
	case a.pluginCatalogInstall[e.ID]:
		state, col = "installing…", p.Warn
	case e.Installed && e.LocalState == "broken":
		state, col = "installed · invalid", p.Bad
	case e.Installed && e.LocalState == "disabled":
		state, col = "installed · off", p.Faint
	case e.Installed:
		state, col = "installed", p.Good
	}
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	plain := pointer + a.sym("↓ ", "v ") + padRight(name, maxInt(4, inner-16)) + " " + state
	plain = a.trunc(plain, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	return padRight(hardClip(fg(p.Faint).Render(pointer)+a.sym("↓ ", "v ")+boldFG(p.Text).Render(padRight(name, maxInt(4, inner-16)))+" "+fg(col).Render(state), inner), inner)
}

func (a *App) pluginCatalogPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	var body []string
	body = append(body, fg(p.Faint).Render(a.trunc("github.com/"+plugins.CatalogRepo+" · only valid plugin.json folders are listed", inner)))
	body = append(body, "")
	if a.pluginCatalogBusy {
		body = append(body, " "+a.spinner()+" "+fg(p.Muted).Render("Fetching valid plugins from the catalog…"))
		return a.box("Plugin Catalog", "loading", w, true, fitLines(body, bodyH), bodyH)
	}
	if a.pluginCatalogErr != "" {
		body = append(body, fg(p.Bad).Render(a.trunc("Catalog error: "+a.pluginCatalogErr, inner)))
		body = append(body, "", fg(p.Muted).Render("Check your internet connection and press R to retry."))
		return a.box("Plugin Catalog", "error", w, true, fitLines(body, bodyH), bodyH)
	}
	if len(a.pluginCatalog) == 0 {
		body = append(body, boldFG(p.Text).Render("No valid downloadable plugins were found."))
		body = append(body, "")
		for _, l := range wrapText("The catalog only shows folders in github.com/"+plugins.CatalogRepo+" that contain a valid plugin.json manifest. Invalid or placeholder folders are skipped.", maxInt(10, inner-2)) {
			body = append(body, fg(p.Muted).Render(l))
		}
		body = append(body, "")
		body = append(body, fg(p.Faint).Render("Press R to refresh · c back to local plugins"))
		return a.box("Plugin Catalog", "0 plugins", w, true, fitLines(body, bodyH), bodyH)
	}
	cur := clampInt(a.pluginCatalogCursor, 0, len(a.pluginCatalog)-1)
	a.pluginCatalogCursor = cur
	rowsH := maxInt(1, bodyH-len(body))
	start := windowAround(cur, len(a.pluginCatalog), rowsH)
	end := minInt(len(a.pluginCatalog), start+rowsH)
	for i := start; i < end; i++ {
		body = append(body, a.pluginCatalogRow(a.pluginCatalog[i], inner, i == cur))
	}
	installed := 0
	for _, e := range a.pluginCatalog {
		if e.Installed {
			installed++
		}
	}
	meta := fmt.Sprintf("%s · %d installed", plural(len(a.pluginCatalog), "valid plugin", "valid plugins"), installed)
	return a.box("Plugin Catalog", meta, w, true, fitLines(body, bodyH), bodyH)
}

func (a *App) pluginCatalogSide(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	if len(a.pluginCatalog) == 0 {
		body := []string{"", " " + fg(p.Muted).Render("Select a downloadable plugin to preview it."), "", " " + fg(p.Faint).Render("Press R to refresh the catalog.")}
		return a.box("Catalog Preview", "", w, false, fitLines(body, bodyH), bodyH)
	}
	e := a.pluginCatalog[clampInt(a.pluginCatalogCursor, 0, len(a.pluginCatalog)-1)]
	var body []string
	body = append(body, boldFG(p.Text).Render(a.trunc(e.Name, inner)))
	sub := e.ID
	if e.Version != "" {
		sub += " · v" + e.Version
	}
	if e.Author != "" {
		sub += " · " + e.Author
	}
	body = append(body, fg(p.Faint).Render(a.trunc(sub, inner)))
	if e.Description != "" {
		body = append(body, "")
		for _, l := range wrapText(e.Description, inner) {
			body = append(body, fg(p.Muted).Render(l))
		}
	}
	body = append(body, "")
	if e.Installed {
		body = append(body, a.statusPill("Installed", "ok")+fg(p.Muted).Render(" · "+e.LocalState))
	} else {
		body = append(body, a.statusPill("Downloadable", "info"))
	}
	body = append(body, "")
	body = append(body, fg(p.Faint).Render(a.trunc(fmt.Sprintf("Entry %s · every %s · timeout %ds", e.Entry, humanInterval(e.Interval), e.Timeout), inner)))
	body = append(body, fg(p.Faint).Render(a.trunc("Source "+plugins.CatalogRepo+"/"+e.Dir, inner)))
	body = append(body, "")
	if e.Installed {
		body = append(body, fg(p.Muted).Render("i update / reinstall · x remove"))
	} else {
		body = append(body, fg(p.Muted).Render("i install · c back to local plugins"))
	}
	return a.box("Catalog Preview", e.ID, w, false, fitLines(body, bodyH), bodyH)
}

func (a *App) viewPluginCatalog(width, height int) []string {
	sideW := 0
	listW := width
	if width >= 96 {
		sideW = clampInt(width*36/100, 32, 46)
		listW = width - sideW - 1
	}
	list := a.pluginCatalogPanel(listW, height)
	if sideW == 0 {
		return list
	}
	return hjoin(1, list, a.pluginCatalogSide(sideW, height))
}

// pluginTabTitle returns the box title used on the Plugins page so the local
// and downloadable catalog views are clearly labelled.
func pluginTabTitle(mode bool, title string) string {
	if mode {
		return title + " · Catalog (downloadable from github.com/" + plugins.CatalogRepo + ")"
	}
	return title + " · Local"
}
