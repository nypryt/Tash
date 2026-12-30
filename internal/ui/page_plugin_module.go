package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/plugins"
)

// moduleTabsFor returns the plugin's tabs that belong to this module page.
// Tabs without a Module apply to every module contributed by that plugin.
func (a *App) moduleTabsFor(m plugins.ExtensionModule) []plugins.ExtensionTab {
	ext := a.pluginExtensions()
	var out []plugins.ExtensionTab
	for _, t := range ext.Tabs {
		if t.PluginID != m.PluginID || !t.Enabled {
			continue
		}
		if t.Module == "" || t.Module == m.ID {
			out = append(out, t)
		}
	}
	return out
}

func moduleTabKey(m plugins.ExtensionModule) string {
	return m.PluginID + ":" + m.ID
}

func (a *App) moduleTabIndex(m plugins.ExtensionModule, tabs []plugins.ExtensionTab) int {
	if len(tabs) == 0 {
		return 0
	}
	idx := a.pluginModuleTab[moduleTabKey(m)]
	return clampInt(idx, 0, len(tabs)-1)
}

func (a *App) selectedModuleTab(m plugins.ExtensionModule) (plugins.ExtensionTab, bool) {
	tabs := a.moduleTabsFor(m)
	if len(tabs) == 0 {
		return plugins.ExtensionTab{}, false
	}
	return tabs[a.moduleTabIndex(m, tabs)], true
}

func (a *App) pluginStatusByID(id string) (plugins.PluginStatus, bool) {
	for _, st := range a.pluginStatuses() {
		if st.ID == id {
			return st, true
		}
	}
	return plugins.PluginStatus{}, false
}

func (a *App) updatePluginModule(msg tea.KeyMsg, m plugins.ExtensionModule) tea.Cmd {
	key := msg.String()
	tabs := a.moduleTabsFor(m)
	switch key {
	case "left", "h", "shift+tab":
		if len(tabs) > 0 {
			idx := a.moduleTabIndex(m, tabs)
			a.pluginModuleTab[moduleTabKey(m)] = (idx - 1 + len(tabs)) % len(tabs)
			a.pluginModuleScroll = 0
		}
		return nil
	case "right", "l", "tab":
		if len(tabs) > 0 {
			idx := a.moduleTabIndex(m, tabs)
			a.pluginModuleTab[moduleTabKey(m)] = (idx + 1) % len(tabs)
			a.pluginModuleScroll = 0
		}
		return nil
	case "up", "k":
		a.pluginModuleScroll = maxInt(0, a.pluginModuleScroll-1)
		return nil
	case "down", "j":
		a.pluginModuleScroll++
		return nil
	case "pgup":
		a.pluginModuleScroll = maxInt(0, a.pluginModuleScroll-maxInt(4, a.contentHeight()/2))
		return nil
	case "pgdown":
		a.pluginModuleScroll += maxInt(4, a.contentHeight()/2)
		return nil
	case "g", "home":
		a.pluginModuleScroll = 0
		return nil
	case "o":
		if st, ok := a.pluginStatusByID(m.PluginID); ok {
			return a.runPluginStatus(st)
		}
		return nil
	case "esc":
		return a.gotoPage(PagePlugins)
	}
	return nil
}

func (a *App) viewPluginModule(m plugins.ExtensionModule, width, height int) []string {
	p := a.palette()
	inner := a.boxInnerW(width)
	bodyH := maxInt(1, height-a.boxChromeH())
	var body []string

	title := m.Icon
	if strings.TrimSpace(title) == "" {
		title = a.sym("◆", "*")
	}
	body = append(body, boldFG(p.Primary).Render(title+" "+m.Name))
	sub := "Module " + m.ID + " · plugin " + m.PluginID
	body = append(body, fg(p.Faint).Render(a.trunc(sub, inner)))
	if m.Description != "" {
		for _, l := range wrapText(m.Description, maxInt(8, inner)) {
			body = append(body, fg(p.Muted).Render(l))
		}
	}
	body = append(body, "")

	st, ok := a.pluginStatusByID(m.PluginID)
	if !ok || st.Broken || !st.Enabled {
		body = append(body, a.styleWarn("Plugin "+m.PluginID+" is disabled or unavailable — enable it on the Plugins page."))
		return a.box(m.Name, "plugin module", width, true, fitLines(body, bodyH), bodyH)
	}
	word, status := a.pluginStateInfo(st)
	statusLine := a.statusPill(word, status)
	if !st.Last.At.IsZero() {
		statusLine += fg(p.Muted).Render(" · " + relTime(st.Last.At, a.now))
	}
	body = append(body, statusLine)

	tabs := a.moduleTabsFor(m)
	tabIdx := -1
	if len(tabs) > 0 {
		tabIdx = a.moduleTabIndex(m, tabs)
		var bar []string
		for i, t := range tabs {
			label := t.Name
			if label == "" {
				label = t.ID
			}
			if i == tabIdx {
				bar = append(bar, boldFG(p.Primary).Render(a.sym("▸ ", "> ")+label))
			} else {
				bar = append(bar, fg(p.Muted).Render("  "+label))
			}
		}
		body = append(body, fg(p.Faint).Render(a.trunc(strings.Join(bar, "   "), inner)))
	}
	body = append(body, "")

	// Collect the widget lines for the selected tab (or all widgets when the
	// plugin declares no tabs). Tabs also let plugins group widgets that are
	// matched by Tab id or display name.
	var widgets []plugins.Widget
	selectedID, selectedName := "", ""
	if tabIdx >= 0 {
		tab := tabs[tabIdx]
		selectedID, selectedName = tab.ID, tab.Name
		for _, wd := range st.Last.Widgets {
			if strings.EqualFold(strings.TrimSpace(wd.Tab), selectedID) ||
				(selectedName != "" && strings.EqualFold(strings.TrimSpace(wd.Tab), selectedName)) {
				widgets = append(widgets, wd)
			}
		}
		if tab.Description != "" {
			for _, l := range wrapText(tab.Description, maxInt(8, inner)) {
				body = append(body, fg(p.Muted).Render(l))
			}
			body = append(body, "")
		}
	} else {
		widgets = st.Last.Widgets
	}

	if st.Last.Error != "" {
		for _, l := range wrapText("Error: "+st.Last.Error, maxInt(8, inner)) {
			body = append(body, a.styleBad(l))
		}
		body = append(body, "")
	}
	if len(widgets) == 0 {
		msg := "No widgets yet — press o to run this plugin."
		if len(tabs) > 0 {
			msg = "No widgets report to this tab yet — press o to run this plugin."
		}
		body = append(body, fg(p.Muted).Render(a.trunc(msg, inner)))
	} else {
		for _, wd := range widgets {
			body = append(body, a.pluginModuleWidgetLines(wd, inner)...)
			body = append(body, "")
		}
	}

	// Scroll the widget content below the fixed header rows.
	contentY := 0
	for contentY < len(body) && contentY < 6 {
		contentY++
	}
	maxScroll := maxInt(0, len(body)-bodyH)
	a.pluginModuleScroll = clampInt(a.pluginModuleScroll, 0, maxScroll)
	visible := body
	if contentY < len(body) {
		head := body[:contentY]
		tail := body[contentY:]
		if a.pluginModuleScroll > 0 {
			if a.pluginModuleScroll >= len(tail) {
				tail = nil
			} else {
				tail = tail[a.pluginModuleScroll:]
			}
		}
		visible = append(append([]string{}, head...), tail...)
	}
	meta := "plugin module"
	if len(tabs) > 1 {
		meta = fmt.Sprintf("tab %d/%d · ← → switch", tabIdx+1, len(tabs))
	}
	return a.box(m.Name, meta, width, true, fitLines(visible, bodyH), bodyH)
}

func (a *App) pluginModuleWidgetLines(wd plugins.Widget, inner int) []string {
	p := a.palette()
	col := a.statusColor(wd.Status)
	var out []string
	titleW := maxInt(6, inner/2)
	left := fg(col).Render(a.sym("◆", "*")) + " " + boldFG(p.Text).Render(a.trunc(wd.Title, titleW))
	right := boldFG(col).Render(a.trunc(wd.Value, maxInt(4, inner/2)))
	if ansi.StringWidth(left)+ansi.StringWidth(right)+1 <= inner {
		out = append(out, alignLR(left, right, inner))
	} else {
		out = append(out, left+" "+right)
	}
	if wd.Detail != "" {
		for _, l := range wrapText(a.txt(wd.Detail), maxInt(8, inner-2)) {
			out = append(out, "  "+fg(p.Muted).Render(l))
		}
	}
	if len(wd.Spark) > 0 && inner >= 16 {
		out = append(out, "  "+a.sparkline(wd.Spark, clampInt(inner-4, 8, 32), col))
	}
	return out
}
