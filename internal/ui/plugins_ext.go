package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/catalog"
	"tash.dev/tash/internal/plugins"
)

// PagePluginModuleBase is the first dynamic page ID reserved for modules
// contributed by plugins. Module pages occupy Base+i where i is the module's
// position in pluginExtensions().Modules (non-builtin entries).
const PagePluginModuleBase Page = 100

// pluginExtensions computes the aggregated extension set for the current
// plugin statuses and configuration.
func (a *App) pluginExtensions() plugins.ExtensionSet {
	return plugins.BuildExtensions(a.pluginStatuses(), a.cfg)
}

func (a *App) pluginModules() []plugins.ExtensionModule {
	ext := a.pluginExtensions()
	var out []plugins.ExtensionModule
	for _, m := range ext.Modules {
		if !m.Builtin && m.Enabled {
			out = append(out, m)
		}
	}
	return out
}

func (a *App) pluginModuleAt(p Page) (plugins.ExtensionModule, bool) {
	if p < PagePluginModuleBase {
		return plugins.ExtensionModule{}, false
	}
	mods := a.pluginModules()
	idx := int(p - PagePluginModuleBase)
	if idx < 0 || idx >= len(mods) {
		return plugins.ExtensionModule{}, false
	}
	return mods[idx], true
}

func (a *App) pluginModulePage(m plugins.ExtensionModule) Page {
	mods := a.pluginModules()
	for i, cand := range mods {
		if cand.PluginID == m.PluginID && cand.ID == m.ID {
			return PagePluginModuleBase + Page(i)
		}
	}
	return PageDeck
}

func (a *App) moduleRemoved(id string) bool {
	ext := a.pluginExtensions()
	for _, r := range ext.RemovedModules {
		if r == id {
			return true
		}
	}
	return false
}

func (a *App) moduleLabel(id, fallback string) string {
	ext := a.pluginExtensions()
	if n := strings.TrimSpace(ext.ModuleRenames[id]); n != "" {
		return n
	}
	return fallback
}

func (a *App) settingRemoved(id string) bool {
	ext := a.pluginExtensions()
	for _, r := range ext.RemovedSettings {
		if r == id {
			return true
		}
	}
	return false
}

func (a *App) settingLabel(id, fallback string) string {
	ext := a.pluginExtensions()
	if n := strings.TrimSpace(ext.SettingRenames[id]); n != "" {
		return n
	}
	return fallback
}

func pageBuiltinModule(p Page) string {
	switch p {
	case PageNetwork:
		return "tashnet"
	case PageDocker:
		return "docker"
	case PagePiHole:
		return "pihole"
	case PageCatalog:
		return "catalog"
	case PageMap:
		return "map"
	case PageNAS:
		return "nas"
	case PagePlugins:
		return "plugins"
	}
	return ""
}

// pageTitleFor returns the display title for a page, honoring plugin module
// renames and dynamic plugin module pages.
func (a *App) pageTitleFor(p Page) string {
	if m, ok := a.pluginModuleAt(p); ok {
		return m.Name
	}
	title := pageTitles[p]
	if p == PageNetwork {
		// Network hosts Tailscale and Tashnet; use whichever rename applies.
		ext := a.pluginExtensions()
		for _, id := range []string{"tailscale", "tashnet"} {
			if n := strings.TrimSpace(ext.ModuleRenames[id]); n != "" {
				return n
			}
		}
		return title
	}
	if id := pageBuiltinModule(p); id != "" {
		return a.moduleLabel(id, title)
	}
	return title
}

func parsePluginSettingID(id string) (pluginID, settingID string, ok bool) {
	if !strings.HasPrefix(id, "plugin:") {
		return "", "", false
	}
	parts := strings.Split(id, ":")
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func pluginSettingID(pluginID, settingID string) string {
	return "plugin:" + pluginID + ":" + settingID
}

func (a *App) pluginSettingSpec(pluginID, settingID string) (plugins.SettingSpec, plugins.Manifest, bool) {
	for _, st := range a.pluginStatuses() {
		if st.Broken || st.ID != pluginID {
			continue
		}
		for _, s := range st.Settings {
			if s.ID == settingID {
				return s, st.Manifest, true
			}
		}
	}
	return plugins.SettingSpec{}, plugins.Manifest{}, false
}

func (a *App) pluginSettingValue(pluginID, settingID string) (any, bool) {
	ext := a.pluginExtensions()
	for _, s := range ext.Settings {
		if s.PluginID == pluginID && s.ID == settingID {
			return s.Value, true
		}
	}
	return nil, false
}

// syncPluginCatalogApps merges apps contributed by enabled plugins into the
// Catalog manager. Built-in catalog apps always take precedence.
func (a *App) syncPluginCatalogApps() {
	if a.catalog == nil {
		return
	}
	ext := a.pluginExtensions()
	var extra []catalog.App
	for _, ca := range ext.CatalogApps {
		if ca.Enabled {
			extra = append(extra, catalogAppFromSpec(ca.App))
		}
	}
	a.catalog.SetPluginApps(extra)
}

func catalogAppFromSpec(s plugins.CatalogAppSpec) catalog.App {
	ports := make([]catalog.Port, 0, len(s.Ports))
	for _, p := range s.Ports {
		ports = append(ports, catalog.Port{Key: p.Key, Label: p.Label, Port: p.Port, Proto: p.Proto})
	}
	app := catalog.App{
		ID:          s.ID,
		Name:        s.Name,
		Icon:        s.Icon,
		Tagline:     s.Tagline,
		Description: s.Description,
		Category:    s.Category,
		Tags:        append([]string(nil), s.Tags...),
		Homepage:    s.Homepage,
		Kind:        s.Kind,
		Popular:     s.Popular,
		Ports:       ports,
		WebUI:       s.WebUI,
		Notes:       append([]string(nil), s.Notes...),
		Requires:    append([]string(nil), s.Requires...),
		Detect:      append([]string(nil), s.Detect...),
		Compose:     s.Compose,
	}
	app.Install = map[string][]string{}
	for k, v := range s.Install {
		app.Install[k] = append([]string(nil), v...)
	}
	if len(app.Install) == 0 {
		app.Install = nil
	}
	app.Uninstall = map[string][]string{}
	for k, v := range s.Uninstall {
		app.Uninstall[k] = append([]string(nil), v...)
	}
	if len(app.Uninstall) == 0 {
		app.Uninstall = nil
	}
	return app
}

func extensionCardID(pluginID, cardID string) string {
	return "plugin:" + pluginID + ":" + cardID
}

func parseExtensionCardID(id string) (pluginID, cardID string, ok bool) {
	if !strings.HasPrefix(id, "plugin:") {
		return "", "", false
	}
	parts := strings.Split(id, ":")
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func (a *App) extensionCard(id string) (plugins.ExtensionCard, bool) {
	pid, cid, ok := parseExtensionCardID(id)
	if !ok {
		return plugins.ExtensionCard{}, false
	}
	for _, c := range a.pluginExtensions().Cards {
		if c.PluginID == pid && c.ID == cid {
			return c, true
		}
	}
	return plugins.ExtensionCard{}, false
}

func (a *App) pluginCardContent(id string, w int) (title, meta string, body []string) {
	p := a.palette()
	card, ok := a.extensionCard(id)
	if !ok {
		return a.sym("◆", "*") + " Plugin card", "unavailable", []string{a.styleMuted("This plugin card is no longer provided by an enabled plugin.")}
	}
	title = a.sym("◆", "*") + " " + card.Title
	var b []string
	// Locate the plugin's latest output and pick the widget named by the card
	// (matching title or id), otherwise the first widget.
	var st plugins.PluginStatus
	found := false
	for _, cand := range a.pluginStatuses() {
		if cand.ID == card.PluginID {
			st, found = cand, true
			break
		}
	}
	if !found || !st.Enabled || st.Broken {
		return title, meta, []string{a.styleMuted("Plugin is disabled or unavailable.")}
	}
	if st.Last.Error != "" {
		return title, meta, []string{a.styleBad(a.trunc("Plugin error: "+st.Last.Error, maxInt(6, w)))}
	}
	var widget *plugins.Widget
	for i := range st.Last.Widgets {
		wd := &st.Last.Widgets[i]
		if card.Widget == "" || strings.EqualFold(wd.Title, card.Widget) {
			widget = wd
			break
		}
	}
	if widget == nil && len(st.Last.Widgets) > 0 {
		widget = &st.Last.Widgets[0]
	}
	if widget == nil {
		if card.Description != "" {
			for _, l := range wrapText(card.Description, maxInt(6, w)) {
				b = append(b, fg(p.Muted).Render(l))
			}
		}
		b = append(b, fg(p.Faint).Render("No output yet — run the plugin from the Plugins page."))
		return title, meta, b
	}
	col := a.statusColor(widget.Status)
	if widget.Title != "" {
		val := a.trunc(widget.Value, maxInt(4, w))
		title := a.trunc(widget.Title, maxInt(4, w))
		if ansi.StringWidth(title)+ansi.StringWidth(val)+1 <= w {
			b = append(b, alignLR(
				boldFG(p.Text).Render(title),
				boldFG(col).Render(val), w))
		} else {
			b = append(b, boldFG(p.Text).Render(title))
			if val != "" {
				b = append(b, boldFG(col).Render(val))
			}
		}
	} else {
		b = append(b, boldFG(col).Render(a.trunc(widget.Value, maxInt(4, w))))
	}
	if widget.Detail != "" {
		for _, l := range wrapText(a.txt(widget.Detail), maxInt(6, w)) {
			b = append(b, fg(p.Muted).Render(l))
		}
	}
	if len(widget.Spark) > 0 {
		b = append(b, a.sparkline(widget.Spark, clampInt(w-2, 8, 28), col))
	}
	if card.Description != "" && len(b) < 4 {
		for _, l := range wrapText(card.Description, maxInt(6, w)) {
			b = append(b, fg(p.Faint).Render(l))
		}
	}
	return title, meta, b
}

// extensionSettingsSummary lists manifest extensions for the detail panel.
func extensionSummaryLines(st plugins.PluginStatus, inner int) []string {
	if st.Broken {
		return nil
	}
	var out []string
	add := func(label string, items []string) {
		if len(items) == 0 {
			return
		}
		out = append(out, label+": "+strings.Join(items, ", "))
	}
	var mods, sets, tabs, cards, apps []string
	for _, m := range st.Modules {
		mods = append(mods, m.Name+" ("+m.ID+")")
	}
	for _, s := range st.Settings {
		sets = append(sets, s.DisplayName()+" ("+s.Type+")")
	}
	for _, t := range st.Tabs {
		tabs = append(tabs, t.Name+" ("+t.ID+")")
	}
	for _, c := range st.Cards {
		cards = append(cards, c.Title+" ("+c.ID+")")
	}
	for _, a := range st.CatalogApps {
		apps = append(apps, a.Name+" ("+a.ID+")")
	}
	add("Modules", mods)
	add("Settings", sets)
	add("Tabs", tabs)
	add("Deck cards", cards)
	add("Catalog apps", apps)
	if len(st.Permissions) > 0 {
		add("Permissions", st.Permissions)
	}
	if len(st.RenameModules) > 0 {
		var r []string
		for k, v := range st.RenameModules {
			r = append(r, k+" → "+v)
		}
		add("Rename modules", r)
	}
	if len(st.RemoveModules) > 0 {
		add("Remove modules", st.RemoveModules)
	}
	if len(st.RenameSettings) > 0 {
		var r []string
		for k, v := range st.RenameSettings {
			r = append(r, k+" → "+v)
		}
		add("Rename settings", r)
	}
	if len(st.RemoveSettings) > 0 {
		add("Remove settings", st.RemoveSettings)
	}
	if st.Concurrency > 1 {
		add("Concurrency", []string{fmt.Sprintf("%d workers", st.Concurrency)})
	}
	return out
}
