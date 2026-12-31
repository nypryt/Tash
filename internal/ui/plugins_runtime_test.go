package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/plugins"
)

func runtimeExtensionApp(t *testing.T) (*App, plugins.PluginStatus) {
	t.Helper()
	cfg := config.Default()
	cfg.Theme = "aurora"
	cfg.Deck.ShowStatus = true
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)
	st := plugins.PluginStatus{
		Manifest: plugins.Manifest{
			ID: "ext-demo", Name: "Ext Demo", Version: "1.0.0",
			Modules: []plugins.ModuleSpec{{ID: "weather", Name: "Weather", Description: "Forecast module"}},
			Settings: []plugins.SettingSpec{
				{ID: "city", Name: "City", Type: "text", Default: "Paris"},
				{ID: "units", Name: "Units", Type: "choice", Options: []string{"c", "f"}, Default: "c"},
				{ID: "refresh", Name: "Refresh", Type: "number", Default: float64(5)},
				{ID: "enabled", Name: "Enabled", Type: "bool", Default: true},
			},
			Tabs: []plugins.TabSpec{
				{ID: "now", Name: "Now", Module: "weather"},
				{ID: "week", Name: "Week", Module: "weather"},
			},
			Cards: []plugins.CardSpec{{ID: "now", Title: "Weather Now", Description: "Current conditions"}},
			CatalogApps: []plugins.CatalogAppSpec{{
				ID: "demo-plugin-app", Name: "Plugin App", Description: "Added by a plugin",
				Category: "Tools", Kind: "system", Install: map[string][]string{"linux": {"echo install"}},
				Detect: []string{"sh"},
			}},
			RenameModules:  map[string]string{"docker": "Containers"},
			RemoveSettings: []string{"compact"},
		},
		Enabled: true,
		Last: plugins.Result{
			At: time.Now(), DurationMS: 12,
			Widgets: []plugins.Widget{
				{Title: "Temperature", Value: "21°C", Detail: "Clear sky", Status: "ok", Tab: "now"},
				{Title: "Monday", Value: "24°C", Detail: "Sunny", Status: "warn", Tab: "week"},
			},
		},
	}
	a.snap.PluginStatuses = []plugins.PluginStatus{st}
	a.syncPluginCatalogApps()
	a.width, a.height = 130, 40
	return a, st
}

func TestPluginModulePageTabsAndNav(t *testing.T) {
	a, _ := runtimeExtensionApp(t)
	items := a.navItems()
	page := Page(0)
	for _, it := range items {
		if it.Label == "Weather" {
			page = it.Page
		}
	}
	if page != PagePluginModuleBase {
		t.Fatalf("plugin module not in navigation: page=%d items=%+v", page, items)
	}
	m, ok := a.pluginModuleAt(page)
	if !ok || m.ID != "weather" || m.PluginID != "ext-demo" {
		t.Fatalf("pluginModuleAt(%d) = %+v, %v", page, m, ok)
	}
	a.active = page
	out := ansi.Strip(strings.Join(a.viewPluginModule(m, 120, 30), "\n"))
	for _, want := range []string{"Weather", "Forecast module", "Now", "Week", "Temperature", "21°C"} {
		if !strings.Contains(out, want) {
			t.Errorf("module view missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Monday") {
		t.Errorf("second tab widget should not appear on first tab:\n%s", out)
	}
	for _, unwanted := range []string{"plugin ext-demo", "plugin module", "Module weather"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("module view still shows plugin metadata %q:\n%s", unwanted, out)
		}
	}
	if cmd := a.updatePluginModule(tea.KeyMsg{Type: tea.KeyRight}, m); cmd != nil {
		t.Fatalf("tab switch returned unexpected command")
	}
	out = ansi.Strip(strings.Join(a.viewPluginModule(m, 120, 30), "\n"))
	if !strings.Contains(out, "Monday") || strings.Contains(out, "Temperature") {
		t.Errorf("tab switch did not change widgets:\n%s", out)
	}
}

func TestPluginModuleShowsUntabbedWidgets(t *testing.T) {
	a, st := runtimeExtensionApp(t)
	st.Last.Widgets = append(st.Last.Widgets, plugins.Widget{
		Title: "Alert", Value: "none", Status: "ok", Tab: "",
	})
	a.snap.PluginStatuses = []plugins.PluginStatus{st}
	m, ok := a.pluginModuleAt(PagePluginModuleBase)
	if !ok {
		t.Fatal("plugin module page not found")
	}
	out := ansi.Strip(strings.Join(a.viewPluginModule(m, 100, 24), "\n"))
	for _, want := range []string{"Temperature", "21°C", "Alert", "none"} {
		if !strings.Contains(out, want) {
			t.Errorf("module view missing %q:\n%s", want, out)
		}
	}
}

func TestPluginDeckCardSettingsAndCatalog(t *testing.T) {
	a, _ := runtimeExtensionApp(t)

	// Deck appends the plugin card and renders its widget output.
	cards := a.visibleDeckCards()
	foundCard := false
	for _, id := range cards {
		if id == "plugin:ext-demo:now" {
			foundCard = true
		}
	}
	if !foundCard {
		t.Fatalf("plugin deck card missing from %v", cards)
	}
	title, meta, body := a.deckCardContent("plugin:ext-demo:now", 50)
	if !strings.Contains(ansi.Strip(title), "Weather Now") {
		t.Errorf("card title = %q", ansi.Strip(title))
	}
	if strings.TrimSpace(ansi.Strip(meta)) != "" {
		t.Errorf("plugin card still shows plugin metadata %q", ansi.Strip(meta))
	}
	if !strings.Contains(ansi.Strip(strings.Join(body, "\n")), "21°C") {
		t.Errorf("plugin card body missing widget value: %v", body)
	}

	// Settings exposes plugin settings, plugin card toggle, and applies
	// module/setting rename/removal plus module rename.
	rows := a.settingItems()
	byID := map[string]settingItem{}
	for _, r := range rows {
		byID[r.id] = r
	}
	for _, id := range []string{"plugin:ext-demo:city", "plugin:ext-demo:units", "plugin:ext-demo:refresh", "plugin:ext-demo:enabled", "card_plugin:ext-demo:now", "mod_docker"} {
		if _, ok := byID[id]; !ok {
			t.Errorf("settings missing row %q", id)
		}
	}
	if _, ok := byID["compact"]; ok {
		t.Errorf("remove_settings did not hide compact")
	}
	if byID["mod_docker"].label != "Containers" {
		t.Errorf("renamed module row label = %q", byID["mod_docker"].label)
	}
	if desc := byID["card_plugin:ext-demo:now"].desc; strings.Contains(desc, "Ext Demo") || strings.Contains(desc, "plugin") {
		t.Errorf("plugin card setting still shows plugin metadata: %q", desc)
	}
	for _, id := range []string{"plugin:ext-demo:city", "plugin:ext-demo:units"} {
		if desc := byID[id].desc; strings.Contains(desc, "Ext Demo") || strings.Contains(desc, "plugin") {
			t.Errorf("%s setting still shows plugin metadata: %q", id, desc)
		}
	}

	// Toggle bool setting and choice/number adjustments persist into PluginConfig.
	a.toggleSetting("plugin:ext-demo:enabled")
	if got := a.cfg.PluginConfig["ext-demo"]["enabled"]; got != false {
		t.Errorf("bool setting toggle = %#v", got)
	}
	a.chooseSetting("plugin:ext-demo:units", 1)
	if got := a.cfg.PluginConfig["ext-demo"]["units"]; got != "f" {
		t.Errorf("choice setting = %#v", got)
	}
	a.adjustSettingNumber("plugin:ext-demo:refresh", 1)
	if got := a.cfg.PluginConfig["ext-demo"]["refresh"]; got != float64(6) {
		t.Errorf("number setting = %#v", got)
	}
	a.commitPrompt("plugin_setting:plugin:ext-demo:city", "Tokyo")
	if got := a.cfg.PluginConfig["ext-demo"]["city"]; got != "Tokyo" {
		t.Errorf("text setting = %#v", got)
	}
	if ext := a.pluginExtensions(); len(ext.Settings) == 0 || ext.Settings[0].Value == nil {
		t.Errorf("extensions not reflecting saved setting: %+v", ext.Settings)
	}

	// Card toggle updates hidden override and removes the card from the Deck.
	a.toggleSetting("card_plugin:ext-demo:now")
	if !plugins.CardHidden(a.cfg, "ext-demo", "now") {
		t.Errorf("card hidden override not saved")
	}
	for _, id := range a.visibleDeckCards() {
		if id == "plugin:ext-demo:now" {
			t.Errorf("hidden plugin card still visible")
		}
	}
	a.toggleSetting("card_plugin:ext-demo:now")
	if plugins.CardHidden(a.cfg, "ext-demo", "now") {
		t.Errorf("card hidden override not cleared")
	}

	// Catalog contains the plugin-provided app, searchable by name.
	a.catQuery = "Plugin App"
	results := a.catalogResults()
	foundApp := false
	for _, app := range results {
		if app.ID == "demo-plugin-app" {
			foundApp = true
		}
	}
	if !foundApp {
		t.Fatalf("plugin catalog app not searchable: %+v", results)
	}
	if _, ok := a.catalog.Get("demo-plugin-app"); !ok {
		t.Errorf("plugin catalog app not resolvable by ID")
	}
}

func TestPluginDetailShowsExtensions(t *testing.T) {
	a, st := runtimeExtensionApp(t)
	a.openPluginDetail(st)
	if a.overlay != overlayDetail {
		t.Fatalf("detail overlay not open: %v", a.overlay)
	}
	joined := ansi.Strip(strings.Join(a.detailLines, "\n"))
	for _, want := range []string{"EXTENSIONS", "Weather (weather)", "Weather Now (now)", "Plugin App (demo-plugin-app)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("plugin detail missing %q:\n%s", want, joined)
		}
	}
}

func TestSetPluginDirPromptUpdatesConfig(t *testing.T) {
	a, _ := runtimeExtensionApp(t)
	dir := t.TempDir()
	a.commitPrompt("set_plugin_dir", dir)
	if a.cfg.Plugins.Directory != dir {
		t.Fatalf("plugin dir = %q, want %q", a.cfg.Plugins.Directory, dir)
	}
}
