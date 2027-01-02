package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/pihole"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/sysinfo"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

func TestResolutionScaleSettingAndLayoutMetrics(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	cfg.UIScale = 100
	app := NewApp(cfg, "", true)
	t.Cleanup(app.cancel)
	app.width, app.height = 120, 36

	foundRow := false
	for _, row := range app.settingItems() {
		if row.id == "ui_scale" {
			foundRow = true
			if row.label != "Resolution scale" || row.value != "100%" {
				t.Errorf("ui_scale row = %q / %q", row.label, row.value)
			}
		}
	}
	if !foundRow {
		t.Fatal("Settings is missing the resolution scale row")
	}

	baseMetric := app.scaleMetric(20)
	baseSidebar := app.sidebarWidthFor(120)
	for _, preset := range config.UIScalePresets {
		app.cfg.UIScale = preset
		app.applyConfig()
		if app.uiScale() != preset {
			t.Errorf("uiScale = %d, want %d", app.uiScale(), preset)
		}
		wantMetric := maxInt(1, (20*preset+50)/100)
		if got := app.scaleMetric(20); got != wantMetric {
			t.Errorf("scaleMetric(20) at %d%% = %d, want %d", preset, got, wantMetric)
		}
		wantPad := 1
		if preset < 100 {
			wantPad = 0
		} else if preset >= 150 {
			wantPad = 2
		}
		if got := app.boxPad(); got != wantPad {
			t.Errorf("boxPad at %d%% = %d, want %d", preset, got, wantPad)
		}
		side := app.sidebarWidthFor(120)
		if side < 12 || side > 40 {
			t.Errorf("sidebarWidthFor(120) at %d%% = %d, out of usable range", preset, side)
		}
	}
	app.cfg.UIScale = 200
	app.applyConfig()
	if app.sidebarWidthFor(120) <= baseSidebar || app.scaleMetric(20) <= baseMetric {
		t.Errorf("higher scale did not enlarge metrics: sidebar %d -> %d", baseSidebar, app.sidebarWidthFor(120))
	}
	app.cfg.UIScale = 75
	app.applyConfig()
	if app.sidebarWidthFor(120) > baseSidebar {
		t.Errorf("lower scale widened sidebar: %d -> %d", baseSidebar, app.sidebarWidthFor(120))
	}

	// Settings arrow stepping walks presets and clamps at both ends.
	app.cfg.UIScale = 100
	app.applyConfig()
	app.chooseSetting("ui_scale", 1)
	if app.cfg.UIScale != 110 {
		t.Errorf("step up from 100 = %d, want 110", app.cfg.UIScale)
	}
	app.chooseSetting("ui_scale", -1)
	if app.cfg.UIScale != 100 {
		t.Errorf("step down from 110 = %d, want 100", app.cfg.UIScale)
	}
	app.chooseSetting("ui_scale", -1)
	if app.cfg.UIScale != 90 {
		t.Errorf("step down from 100 = %d, want 90", app.cfg.UIScale)
	}
	app.cfg.UIScale = config.MaxUIScale
	app.chooseSetting("ui_scale", 1)
	if app.cfg.UIScale != config.MaxUIScale {
		t.Errorf("step up at max = %d, want %d", app.cfg.UIScale, config.MaxUIScale)
	}
	app.cfg.UIScale = config.MinUIScale
	app.chooseSetting("ui_scale", -1)
	if app.cfg.UIScale != config.MinUIScale {
		t.Errorf("step down at min = %d, want %d", app.cfg.UIScale, config.MinUIScale)
	}

	// Unclamped helper behavior for out-of-range config values.
	app.cfg.UIScale = 10
	if got := app.uiScale(); got != config.MinUIScale {
		t.Errorf("uiScale low clamp = %d, want %d", got, config.MinUIScale)
	}
	app.cfg.UIScale = 999
	if got := app.uiScale(); got != config.MaxUIScale {
		t.Errorf("uiScale high clamp = %d, want %d", got, config.MaxUIScale)
	}
}

func TestResolutionScaleRendersAllPagesWithinFrame(t *testing.T) {
	for _, scale := range []int{75, 100, 120, 150, 200} {
		cfg := demoCfg()
		cfg.UIScale = scale
		cfg.Validate()
		for _, page := range PageList() {
			out := RenderDemo(cfg, page, 120, 36)
			checkFrame(t, page+" scale "+itoa(scale), out, 120, 36)
			if strings.TrimSpace(ansi.Strip(out)) == "" {
				t.Errorf("%s at scale %d rendered nothing", page, scale)
			}
		}
		for _, page := range PageList() {
			out := RenderDemo(cfg, page, 64, 16)
			checkFrame(t, page+" narrow scale "+itoa(scale), out, 64, 16)
		}
	}
}

func TestAlertsKeyShowsFullServicesAndPorts(t *testing.T) {
	a := keyTestApp(t, func(c *config.Config) {
		c.Modules.NAS = true
		c.NAS.Enabled = true
		c.WebTerm.Enabled = true
		c.WebTerm.Port = 9090
		c.Tashnet.Port = 47821
	})
	a.width, a.height = 120, 36
	a.snap.At = a.now
	a.snap.Alerts = []snapshot.Alert{{
		ID: "alert-1", Severity: "warn", Title: "NAS checksum mismatch",
		Detail: "demo alert detail", Source: "nas", At: a.now.Add(-time.Minute),
	}}
	a.snap.Tailscale = tailscale.Status{
		Installed: true, Running: true, BackendState: "Running",
		Self: &tailscale.Device{Host: "node", IPs: []string{"100.64.0.10"}},
	}
	a.snap.Docker = docker.Status{
		Installed: true, Daemon: true,
		Containers: []docker.Container{{Name: "web", Running: true}, {Name: "db", Running: true}},
	}
	a.snap.PiHole = pihole.Status{Configured: true, Reachable: true, URL: "http://pihole.local"}
	a.snap.Tashnet = tashnet.Status{KeySet: true, AgentRunning: true, Port: 47821}
	a.snap.Sys.Listening = []sysinfo.PortInfo{
		{Port: 22, Proto: "tcp", Address: "0.0.0.0", Process: "sshd", PID: 101},
		{Port: 53, Proto: "udp", Process: "pihole-FTL", PID: 202},
		{Port: 2375, Proto: "tcp", Address: "127.0.0.1", Process: "docker", PID: 303},
	}

	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'!'}})
	if a.overlay != overlayDetail {
		t.Fatalf("pressing ! opened overlay %v, want detail", a.overlay)
	}
	if !strings.HasPrefix(a.detailTitle, "Alerts") {
		t.Errorf("alerts detail title = %q", a.detailTitle)
	}
	var plain []string
	for _, l := range a.detailLines {
		plain = append(plain, ansi.Strip(l))
	}
	body := strings.Join(plain, "\n")
	for _, want := range []string{
		"NAS checksum mismatch", "demo alert detail", "source: nas",
		"SERVICES & PORTS", "Tailscale", "100.64.0.10", "Connected",
		"Docker", "2 running", "Pi-hole", "http://pihole.local",
		"Tashnet", ":47821", "NAS", "Web terminal", ":9090",
		"sshd", ":22/tcp", "pid 101",
		"pihole-FTL", ":53/udp", "pid 202",
		"docker", "127.0.0.1:2375/tcp", "pid 303",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("alerts/services overlay missing %q:\n%s", want, body)
		}
	}
	if out := a.View(); out == "" {
		t.Error("alerts overlay rendered nothing")
	} else {
		checkFrame(t, "alerts services overlay", out, 120, 36)
	}
}

func TestThemeAndGradientEditorFootersUseOneLine(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	forceTrueColor(t)
	cfg := demoCfg()
	cfg.ShowFooterHints = true
	app := NewApp(cfg, "", true)
	t.Cleanup(app.cancel)
	app.width, app.height = 120, 36

	editors := []struct {
		name string
		open func()
	}{
		{"theme", func() { app.openThemeEditor() }},
		{"gradient", func() { app.openGradientEditor() }},
	}
	for _, ed := range editors {
		ed.open()
		for _, width := range []int{32, 48, 64, 80, 100, 120, 160, 220} {
			lines := app.renderFooterLines(width)
			if len(lines) != 1 {
				t.Errorf("%s editor footer at width %d has %d lines, want 1: %q", ed.name, width, len(lines), lines)
				continue
			}
			if w := ansi.StringWidth(lines[0]); w > width {
				t.Errorf("%s editor footer at width %d is %d cells wide", ed.name, width, w)
			}
		}
		if out := app.View(); out == "" {
			t.Errorf("%s editor rendered nothing", ed.name)
		} else {
			checkFrame(t, ed.name+" editor one-line footer", out, 120, 36)
		}
		app.overlay = overlayNone
	}
}

func TestPluginCatalogBackIsRebindableAndScoped(t *testing.T) {
	a := keyTestApp(t, func(c *config.Config) {
		c.Keymap = map[string]string{
			"plugins_catalog_back": "b",
		}
	})
	a.width, a.height = 120, 36
	a.active = PagePlugins
	a.pluginCatalogMode = true

	// The default Esc no longer closes the catalog once back is rebound.
	pressKey(a, tea.KeyMsg{Type: tea.KeyEsc})
	if !a.pluginCatalogMode {
		t.Fatal("Esc closed plugin catalog even though back was rebound to b")
	}
	// The rebound key works.
	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if a.pluginCatalogMode {
		t.Fatal("b did not return to local plugins")
	}
	// Footer advertises the rebound key rather than Esc.
	a.pluginCatalogMode = true
	a.toast = ""
	footer := ansi.Strip(strings.Join(a.renderFooterLines(120), "\n"))
	if !strings.Contains(footer, "c / b") {
		t.Errorf("plugin catalog footer missing rebound back key:\n%s", footer)
	}
	// The global quit key still wins over any page action.
	pressKey(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if !a.quitting {
		t.Error("q did not quit even while plugin catalog was open")
	}
	a.quitting = false
}

func TestEveryPageActionIsRebindable(t *testing.T) {
	a := keyTestApp(t, nil)
	defaults := config.DefaultKeymap()
	scopes := map[string]bool{}
	for _, id := range defaults {
		_ = id
	}
	check := func(page Page, actions []string) {
		for _, id := range actions {
			if _, ok := defaults[id]; !ok {
				t.Errorf("page %v action %q has no default key binding", page, id)
			}
			if _, ok := config.KeyActionByID(id); !ok {
				t.Errorf("page %v action %q has no KeyActions metadata", page, id)
			}
			scopes[config.KeyActionScope(id)] = true
		}
	}
	for _, page := range []Page{PageDeck, PageNetwork, PageDocker, PageCatalog, PageMap, PageNAS, PagePlugins, PagePiHole, PageAbout, PageSettings} {
		a.active = page
		a.pluginCatalogMode = false
		check(page, a.pageActionIDs())
	}
	a.active = PagePlugins
	a.pluginCatalogMode = true
	check(PagePlugins, a.pageActionIDs())
	for _, scope := range []string{"deck", "network", "docker", "catalog", "map", "nas", "plugins", "pihole", "about", "settings"} {
		if !scopes[scope] {
			t.Errorf("no page actions found for scope %q", scope)
		}
	}
}

func TestRemoteNASDemoSwitchAndDisabledPeer(t *testing.T) {
	a := keyTestApp(t, nil)
	a.width, a.height = 120, 36
	a.active = PageNAS
	peers := a.nasPeers()
	if len(peers) < 2 {
		t.Fatalf("demo snapshot has %d same-network peers, need at least 2", len(peers))
	}

	// Switch to the first remote peer and browse its simulated NAS.
	a.nasSwitchTarget(1)
	if a.nasTarget != 1 {
		t.Fatalf("nasTarget = %d, want 1", a.nasTarget)
	}
	if _, ok := a.nasTargetPeer(); !ok {
		t.Fatal("target 1 did not select a remote peer")
	}
	if entries := a.nasEntries(); len(entries) == 0 {
		t.Fatal("remote demo NAS has no entries")
	}
	info := a.nasInfoView()
	if !info.Enabled || info.QuotaBytes <= 0 {
		t.Errorf("remote demo NAS info = %+v, want enabled quota", info)
	}
	if out := a.View(); out == "" {
		t.Fatal("remote NAS view rendered nothing")
	} else {
		checkFrame(t, "remote demo NAS", out, 120, 36)
	}

	// A peer with NAS disabled shows its state instead of local files.
	disabledIdx := -1
	for i, peer := range peers {
		if peer.NAS != nil && !peer.NAS.Enabled {
			disabledIdx = i + 1
			break
		}
	}
	if disabledIdx < 0 {
		t.Fatal("demo peers have no disabled NAS peer")
	}
	a.nasSwitchTarget(disabledIdx)
	if a.nasErr == "" || !strings.Contains(strings.ToLower(a.nasErr), "disabled") {
		t.Errorf("disabled remote peer err = %q, want disabled notice", a.nasErr)
	}
	if entries := a.nasEntries(); len(entries) != 0 {
		t.Errorf("disabled remote peer exposed %d entries", len(entries))
	}
	if a.nasInfoView().Enabled {
		t.Error("disabled remote peer reported NAS enabled")
	}
}

func TestRemoteNASBrowsingIgnoresLocalDisabledState(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	cfg.TermsAccepted = true
	cfg.Modules.NAS = true
	cfg.NAS.Enabled = false
	cfg.NAS.Directory = filepath.Join(t.TempDir(), "local-nas")
	a := NewApp(cfg, "", false)
	t.Cleanup(a.cancel)
	a.width, a.height = 120, 36
	a.active = PageNAS
	a.demo = false
	peerNAS := &tashnet.NASInfo{Enabled: true, QuotaBytes: 1 << 30, UsedBytes: 1 << 20, FreeBytes: (1 << 30) - (1 << 20), Files: 1}
	a.snap.Tashnet = tashnet.Status{Peers: []tashnet.Peer{{
		Name: "atlas", IP: "100.64.0.9", Port: 47821, SameNetwork: true, NAS: peerNAS,
	}}}
	a.nasTarget = 1
	a.nasDir = "/"
	a.nasList = demoNASList("/")
	a.nasInfo = *peerNAS
	a.nasPeerKey = a.nasTargetKey()
	a.nasLoaded = true

	plain := ansi.Strip(strings.Join(a.viewNAS(120, 30), "\n"))
	for _, want := range []string{"atlas's NAS", "Enabled", "100.64.0.9"} {
		if !strings.Contains(plain, want) {
			t.Errorf("remote NAS view with local disabled missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "NAS is disabled on this device") {
		t.Errorf("remote NAS view wrongly shows local disabled notice:\n%s", plain)
	}

	// Local-only quota/toggle keys do not mutate this device while a remote
	// NAS is selected.
	a.runNASAction("nas_toggle")
	if a.cfg.NAS.Enabled {
		t.Error("nas_toggle enabled the local NAS while browsing a remote peer")
	}
	if !strings.Contains(a.toast, "atlas") {
		t.Errorf("nas_toggle toast = %q, want remote peer notice", a.toast)
	}
	a.runNASAction("nas_quota")
	if a.overlay == overlayPrompt {
		t.Error("nas_quota opened the local quota prompt while browsing a remote peer")
	}
	if !strings.Contains(a.toast, "atlas") {
		t.Errorf("nas_quota toast = %q, want remote peer notice", a.toast)
	}
}
