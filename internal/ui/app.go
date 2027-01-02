package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/catalog"
	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/demo"
	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/plugins"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/version"
)

// Page identifies one of Tash's main screens.
type Page int

const (
	PageDeck Page = iota
	PageNetwork
	PageDocker
	PagePiHole
	PageCatalog
	PageMap
	PageNAS
	PagePlugins
	PageSettings
	PageAbout
)

var pageTitles = map[Page]string{
	PageDeck: "Deck", PageNetwork: "Network", PageDocker: "Docker", PagePiHole: "Pi-hole",
	PageCatalog: "Catalog", PageMap: "Map", PageNAS: "NAS", PagePlugins: "Plugins",
	PageSettings: "Settings", PageAbout: "About",
}

var pageIcons = map[Page][2]string{
	PageDeck:     {"◈", "*"},
	PageNetwork:  {"⇄", "~"},
	PageDocker:   {"▣", "#"},
	PagePiHole:   {"⊘", "P"},
	PageCatalog:  {"▤", "+"},
	PageMap:      {"◎", "@"},
	PageNAS:      {"▦", "N"},
	PagePlugins:  {"✦", "*"},
	PageSettings: {"⚙", "%"},
	PageAbout:    {"ⓘ", "i"},
}

// NavItem is an entry in the navigation sidebar.
type NavItem struct {
	Page  Page
	Label string
	Icon  string
	Num   int
}

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayPalette
	overlayConfirm
	overlayPrompt
	overlayDetail
	overlayThemeEditor
	overlayGradientEditor
	overlaySearch
)

// installState tracks a catalog operation in flight.
type installState struct {
	Action string // "Installing" or "Removing"
	Log    string
}

// App is the single Bubble Tea model behind the Tash TUI.
type App struct {
	cfg     config.Config
	cfgPath string
	demo    bool

	width, height  int
	active         Page
	snap           snapshot.Snapshot
	hist           snapshot.History
	now            time.Time
	frame          int
	collecting     bool
	dirty          bool
	lastCollect    time.Time
	collector      *snapshot.Collector
	plugins        *plugins.Manager
	agent          *tashnet.Controller
	agentBusy      bool
	agentAutoTried bool
	webterm        *webtermController
	ctx            context.Context
	cancel         context.CancelFunc

	catalog     *catalog.Manager
	catQuery    string
	catCat      int
	catCursor   int
	installs    map[string]installState
	demoInstall map[string]bool
	pluginBusy  map[string]bool

	dockerTab    int
	dockerCursor int

	netCursor int

	mapView   geo.View
	mapCursor int
	mapInit   bool
	mapManual bool
	mapSig    string
	mapFitW   int
	mapFitH   int

	nasCursor  int
	nasDir     string
	nasList    *tashnet.NASList
	nasInfo    tashnet.NASInfo
	nasLoaded  bool
	nasBusy    bool
	nasReqSeq  uint64
	nasErr     string
	nasTarget  int
	nasPeerKey string

	pluginCursor       int
	pluginModuleTab    map[string]int
	pluginModuleScroll int

	pluginCatalogMode    bool
	pluginCatalog        []plugins.CatalogEntry
	pluginCatalogLoaded  bool
	pluginCatalogBusy    bool
	pluginCatalogErr     string
	pluginCatalogCursor  int
	pluginCatalogInstall map[string]bool

	// extraAlerts retains out-of-band alerts (NAS integrity failures, service
	// shutdown transitions) between snapshot refreshes.
	extraAlerts []snapshot.Alert

	settingsCursor int

	overlay       overlayKind
	palCache      Palette
	palCacheName  string
	palCacheSet   bool
	themeEdit     themeEditorState
	gradientEdit  gradientEditorState
	paletteInput  string
	paletteCursor int
	searchInput   string
	searchCursor  int
	updateBusy    bool
	updateNotice  string
	promptTitle   string
	promptHint    string
	promptValue   string
	promptAction  string
	confirmTitle  string
	confirmBody   string
	confirmAction string
	detailTitle   string
	detailLines   []string
	detailScroll  int
	detailDim     bool

	aboutLogo bool

	toast    string
	toastSeq int
	quitting bool
}

// NewApp builds the TUI application. When demo is true no collectors,
// commands, agents or network calls are used.
func NewApp(cfg config.Config, cfgPath string, demoMode bool) *App {
	cfg.Validate()
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{
		cfg: cfg, cfgPath: cfgPath, demo: demoMode,
		width: 120, height: 36,
		active: PageDeck,
		ctx:    ctx, cancel: cancel,
		installs:             map[string]installState{},
		demoInstall:          map[string]bool{},
		pluginBusy:           map[string]bool{},
		pluginModuleTab:      map[string]int{},
		pluginCatalogInstall: map[string]bool{},
		now:                  time.Now(),
	}
	a.catalog, _ = catalog.Load()
	a.plugins = plugins.NewManager(cfg)
	a.syncPluginCatalogApps()
	a.agent = tashnet.NewController()
	a.webterm = newWebtermController()
	a.collector = &snapshot.Collector{Cfg: cfg, Plugins: a.plugins, Agent: a.agent}
	if a.demo {
		a.snap = demo.Snapshot(a.now)
		a.snap.Alerts = snapshot.CurrentAlerts(a.snap)
		a.seedDemoHistory()
	} else {
		a.collecting = true
	}
	a.ensureActive()
	return a
}

// Run launches the interactive TUI. The Tashnet agent is stopped on exit.
func Run(cfg config.Config, cfgPath string, demoMode bool) error {
	a := NewApp(cfg, cfgPath, demoMode)
	defer func() {
		if a.webterm != nil {
			_ = a.webterm.Stop()
		}
		if a.agent != nil && a.agent.Running() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = a.agent.Stop(ctx)
			cancel()
		}
	}()
	prog := tea.NewProgram(a, tea.WithAltScreen())
	_, err := prog.Run()
	a.cancel()
	if a.agent != nil && a.agent.Running() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = a.agent.Stop(ctx)
		cancel()
	}
	return err
}

func (a *App) seedDemoHistory() {
	n := 60
	a.hist = snapshot.History{MaxPoints: n}
	for i := 0; i < n; i++ {
		t := a.now.Add(-time.Duration(n-i) * 5 * time.Second)
		s := demo.Snapshot(t)
		a.hist.Push(s)
	}
}

// Navigation -----------------------------------------------------------------

func (a *App) navItems() []NavItem {
	var out []NavItem
	ext := a.pluginExtensions()
	removed := map[string]bool{}
	for _, id := range ext.RemovedModules {
		removed[id] = true
	}
	if removed["tailscale"] && removed["tashnet"] {
		removed["network"] = true
	}
	// Renames for the built-in modules are looked up from the extension set.
	label := func(p Page, module string) string {
		if module != "" {
			if n := strings.TrimSpace(ext.ModuleRenames[module]); n != "" {
				return n
			}
		}
		return pageTitles[p]
	}
	add := func(p Page) {
		icon := pageIcons[p][0]
		if !a.cfg.UseUnicode {
			icon = pageIcons[p][1]
		}
		// Numbers are contiguous across the pages that are actually visible,
		// so disabling a module renumbers the navigation (and digit keys) to
		// match what is on screen.
		out = append(out, NavItem{Page: p, Label: a.pageTitleFor(p), Icon: icon, Num: len(out) + 1})
	}
	add(PageDeck)
	if (a.cfg.Modules.Tailscale || a.cfg.Modules.Tashnet) && !removed["network"] && !(removed["tailscale"] && removed["tashnet"]) {
		out = append(out, NavItem{Page: PageNetwork, Label: label(PageNetwork, "tailscale"), Icon: func() string {
			if a.cfg.UseUnicode {
				return pageIcons[PageNetwork][0]
			}
			return pageIcons[PageNetwork][1]
		}(), Num: len(out) + 1})
	}
	if a.cfg.Modules.Docker && !removed["docker"] {
		add(PageDocker)
	}
	if a.cfg.Modules.PiHole && !removed["pihole"] {
		add(PagePiHole)
	}
	if a.cfg.Modules.Catalog && !removed["catalog"] {
		add(PageCatalog)
	}
	if a.cfg.Modules.Map && a.cfg.Modules.Tailscale && !removed["map"] {
		add(PageMap)
	}
	if a.cfg.Modules.NAS && !removed["nas"] {
		add(PageNAS)
	}
	if a.cfg.Modules.Plugins && !removed["plugins"] {
		add(PagePlugins)
	}
	// Modules added by plugins become extra navigation pages. The page ID is
	// based on the module's index among plugin modules, matching pluginModuleAt.
	for i, m := range a.pluginModules() {
		icon := strings.TrimSpace(m.Icon)
		if icon == "" {
			if a.cfg.UseUnicode {
				icon = "◆"
			} else {
				icon = "*"
			}
		}
		out = append(out, NavItem{
			Page:  PagePluginModuleBase + Page(i),
			Label: m.Name,
			Icon:  icon,
			Num:   len(out) + 1,
		})
	}
	add(PageSettings)
	add(PageAbout)
	return out
}

// navByNum returns the visible page numbered n, or false.
func (a *App) navByNum(n int) (Page, bool) {
	for _, it := range a.navItems() {
		if it.Num == n {
			return it.Page, true
		}
	}
	return PageDeck, false
}

// navKeyLabel renders a page number as the key that jumps to it. The tenth
// page is reached with 0 so every page stays a single key press.
func navKeyLabel(n int) string {
	if n == 10 {
		return "0"
	}
	return strconv.Itoa(n)
}

func (a *App) navHas(p Page) bool {
	for _, n := range a.navItems() {
		if n.Page == p {
			return true
		}
	}
	return false
}

func (a *App) ensureActive() {
	if !a.navHas(a.active) {
		a.active = PageDeck
	}
}

func (a *App) gotoPage(p Page) tea.Cmd {
	if !a.navHas(p) {
		return a.setToast(pageTitles[p] + " is hidden — enable it in Settings")
	}
	if a.active != p {
		a.pluginModuleScroll = 0
	}
	a.active = p
	if p != PageAbout {
		a.aboutLogo = false
	}
	if p == PageMap {
		a.mapManual = false
	}
	a.clampCursors()
	if p == PageNAS {
		return a.ensureNASLoaded()
	}
	return nil
}

func (a *App) cyclePage(dir int) tea.Cmd {
	items := a.navItems()
	if len(items) == 0 {
		return nil
	}
	idx := 0
	for i, n := range items {
		if n.Page == a.active {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(items)) % len(items)
	return a.gotoPage(items[idx].Page)
}

// Configuration -------------------------------------------------------------

func (a *App) applyConfig() {
	a.cfg.Validate()
	a.palCacheSet = false
	a.collector.Cfg = a.cfg
	if a.plugins != nil {
		a.plugins.SetConfig(a.cfg)
	}
	a.syncPluginCatalogApps()
	a.ensureActive()
	a.clampCursors()
}

func (a *App) saveConfig() error {
	if a.cfgPath == "" {
		return nil
	}
	if err := config.SaveTo(a.cfgPath, a.cfg); err != nil {
		return err
	}
	return nil
}

func (a *App) commitConfig() tea.Cmd {
	a.applyConfig()
	if err := a.saveConfig(); err != nil {
		return a.setToast("Could not save settings: " + err.Error())
	}
	return nil
}

func (a *App) setToast(text string) tea.Cmd {
	a.toast = a.txt(text)
	a.toastSeq++
	seq := a.toastSeq
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return toastExpireMsg{seq: seq} })
}

// Messages -------------------------------------------------------------------

type clockMsg time.Time
type toastExpireMsg struct{ seq int }
type snapshotMsg struct{ snap snapshot.Snapshot }
type installDoneMsg struct {
	appID  string
	action string
	system bool
	err    error
	log    string
}
type actionDoneMsg struct {
	what   string
	target string
	err    error
	output string
}
type logsMsg struct {
	title  string
	output string
	err    error
}
type pingDoneMsg struct {
	host    string
	output  string
	latency float64
	err     error
}
type tashnetPingDoneMsg struct {
	name    string
	host    string
	latency time.Duration
	err     error
}
type sshDoneMsg struct {
	name     string
	command  string
	stdout   string
	stderr   string
	exitCode int
	duration int64
	err      error
}
type pluginRunMsg struct {
	id  string
	res plugins.Result
	err error
}
type pluginSampleMsg struct {
	dir     string
	created bool
	err     error
}
type pluginCatalogMsg struct {
	entries []plugins.CatalogEntry
	err     error
}
type pluginCatalogInstallMsg struct {
	id  string
	mf  plugins.Manifest
	err error
}
type pluginRemoveMsg struct {
	id  string
	err error
}
type sendDoneMsg struct {
	kind   string
	target string
	detail string
	err    error
}
type agentDoneMsg struct {
	action string
	addr   string
	err    error
}
type openErrMsg struct{ err error }
type tickMsg time.Time

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{a.tickCmd()}
	if !a.demo {
		a.collecting = true
		cmds = append(cmds, a.collectCmd())
	}
	if cmd := a.webtermAutoStart(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

func (a *App) tickCmd() tea.Cmd {
	delay := time.Second
	if a.active == PageAbout && a.aboutLogo && a.cfg.Animations {
		delay = 90 * time.Millisecond
	}
	return tea.Tick(delay, func(t time.Time) tea.Msg { return clockMsg(t) })
}

func (a *App) collectCmd() tea.Cmd {
	ctx := a.ctx
	c := a.collector
	return func() tea.Msg {
		return snapshotMsg{snap: c.Collect(ctx)}
	}
}

func (a *App) requestRefresh(force bool) tea.Cmd {
	if a.demo {
		a.now = time.Now()
		prevPlugins := a.snap.PluginStatuses
		a.snap = demo.Snapshot(a.now)
		if len(prevPlugins) > 0 {
			a.snap.PluginStatuses = prevPlugins
		}
		a.hist.Push(a.snap)
		return nil
	}
	if a.collecting {
		a.dirty = true
		if force {
			return a.setToast("Refresh already in progress")
		}
		return nil
	}
	a.collecting = true
	return a.collectCmd()
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		return a, nil

	case clockMsg:
		t := time.Time(msg)
		a.now = t
		a.frame++
		if a.demo {
			prevAlerts := a.snap.Alerts
			prevPlugins := a.snap.PluginStatuses
			a.snap = demo.Snapshot(t)
			if len(prevPlugins) > 0 {
				a.snap.PluginStatuses = prevPlugins
			}
			a.snap.Alerts = snapshot.MergeAlerts(snapshot.CurrentAlerts(a.snap), prevAlerts, 16)
			a.hist.Push(a.snap)
			return a, a.tickCmd()
		}
		var cmds []tea.Cmd
		if !a.collecting && time.Since(a.lastCollect) >= time.Duration(a.cfg.RefreshSeconds)*time.Second {
			a.collecting = true
			cmds = append(cmds, a.collectCmd())
		}
		cmds = append(cmds, a.tickCmd())
		return a, tea.Batch(cmds...)

	case toastExpireMsg:
		if msg.seq == a.toastSeq {
			a.toast = ""
		}
		return a, nil

	case snapshotMsg:
		prev := a.snap
		transitions := snapshot.DetectAlerts(prev, msg.snap, a.cfg)
		a.snap = msg.snap
		a.hist.Push(a.snap)
		a.collecting = false
		a.lastCollect = time.Now()
		if a.snap.At.IsZero() {
			a.snap.At = a.now
		}
		// Keep NAS/other out-of-band alerts alongside fresh snapshot alerts.
		combined := snapshot.MergeAlerts(append(append([]snapshot.Alert(nil), a.snap.Alerts...), transitions...), a.extraAlerts, 24)
		a.snap.Alerts = combined
		a.extraAlerts = combined
		a.clampCursors()
		var cmds []tea.Cmd
		for _, al := range transitions {
			if al.Severity == "err" {
				cmds = append(cmds, a.setToast("Alert: "+al.Title))
				break
			}
		}
		if a.dirty {
			a.dirty = false
			a.collecting = true
			cmds = append(cmds, a.collectCmd())
		}
		if !a.demo && a.cfg.Modules.Tashnet && !a.agentAutoTried && tashnet.ValidateKey(a.cfg.Tashnet.Key) == nil && a.snap.Tailscale.Running && !a.agentBusy {
			a.agentAutoTried = true
			a.agentBusy = true
			cmds = append(cmds, a.startAgentCmd())
		}
		return a, tea.Batch(cmds...)

	case installDoneMsg:
		delete(a.installs, msg.appID)
		if a.demo && msg.err == nil {
			if a.demoInstall == nil {
				a.demoInstall = map[string]bool{}
			}
			a.demoInstall[msg.appID] = msg.action != "uninstall"
		}
		if msg.err != nil {
			title := "Install failed"
			if msg.action == "uninstall" {
				title = "Uninstall failed"
			}
			if app, ok := a.catalog.Get(msg.appID); ok {
				title += " — " + app.Name
			}
			var lines []string
			lines = append(lines, a.styleBad(msg.err.Error()))
			for _, l := range strings.Split(strings.TrimSpace(msg.log), "\n") {
				if strings.TrimSpace(l) != "" {
					lines = append(lines, l)
				}
			}
			a.openDetail(title, wrapText(strings.Join(lines, "\n"), maxInt(20, a.overlayInnerWidth(88))))
			// The detail was built with ANSI codes from styleBad; wrapText is
			// ANSI-unaware, so fall back to raw lines when styled.
			a.detailLines = append([]string{a.styleBad(msg.err.Error())}, plainLines(msg.log)...)
			return a, a.requestRefresh(false)
		}
		text := "Installed"
		if msg.action == "uninstall" {
			text = "Removed"
		}
		if app, ok := a.catalog.Get(msg.appID); ok {
			text += " " + app.Name
		}
		cmds := []tea.Cmd{a.setToast(text)}
		cmds = append(cmds, a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case actionDoneMsg:
		var cmds []tea.Cmd
		if msg.err != nil {
			cmds = append(cmds, a.setToast(fmt.Sprintf("%s failed: %s", msg.what, msg.err)))
		} else {
			cmds = append(cmds, a.setToast(msg.what+" — "+msg.target))
		}
		cmds = append(cmds, a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case logsMsg:
		if msg.err != nil && strings.TrimSpace(msg.output) == "" {
			return a, a.setToast("Logs failed: " + msg.err.Error())
		}
		lines := strings.Split(strings.TrimRight(msg.output, "\r\n"), "\n")
		if len(lines) == 0 || (len(lines) == 1 && lines[0] == "") {
			lines = []string{"(no log output)"}
		}
		a.openDetailStyled(msg.title, lines, true)
		return a, nil

	case pingDoneMsg:
		title := "Ping — " + msg.host
		var lines []string
		if msg.err != nil {
			lines = append(lines, a.styleBad("Ping failed: "+msg.err.Error()))
		} else if msg.latency > 0 {
			lines = append(lines, a.styleGood(fmt.Sprintf("Reply via Tailscale in %.1f ms", msg.latency)))
		} else {
			lines = append(lines, a.styleGood("Reply via Tailscale"))
		}
		lines = append(lines, "")
		lines = append(lines, plainStyled(msg.output)...)
		a.openDetailStyled(title, lines, false)
		return a, nil

	case tashnetPingDoneMsg:
		title := "Tashnet ping — " + msg.name
		var lines []string
		if msg.err != nil {
			lines = append(lines, a.styleBad("Tashnet ping failed: "+msg.err.Error()))
		} else {
			lines = append(lines, a.styleGood(fmt.Sprintf("Tashnet agent at %s replied in %.1f ms", msg.host, float64(msg.latency.Microseconds())/1000.0)))
		}
		a.openDetailStyled(title, lines, false)
		return a, nil

	case sshDoneMsg:
		title := "SSH — " + msg.name
		var lines []string
		if msg.err != nil {
			lines = append(lines, a.styleBad("SSH failed: "+msg.err.Error()))
		} else {
			status := "ok"
			if msg.exitCode != 0 {
				status = fmt.Sprintf("exit code %d", msg.exitCode)
			}
			lines = append(lines, a.styleAccent("$ ")+msg.command)
			lines = append(lines, fg(a.palette().Muted).Render(fmt.Sprintf("%s · %d ms", status, msg.duration)))
		}
		if strings.TrimSpace(msg.stdout) != "" {
			lines = append(lines, "")
			lines = append(lines, plainStyled(strings.TrimRight(msg.stdout, "\r\n"))...)
		}
		if strings.TrimSpace(msg.stderr) != "" {
			lines = append(lines, "")
			for _, l := range strings.Split(strings.TrimRight(msg.stderr, "\r\n"), "\n") {
				lines = append(lines, a.styleWarn(l))
			}
		}
		a.openDetailStyled(title, lines, false)
		return a, nil

	case pluginRunMsg:
		delete(a.pluginBusy, msg.id)
		if msg.err != nil {
			return a, a.setToast("Plugin failed: " + msg.err.Error())
		}
		if msg.res.Error != "" {
			return a, a.setToast("Plugin error: " + msg.res.Error)
		}
		a.syncPluginCatalogApps()
		cmds := []tea.Cmd{a.setToast(fmt.Sprintf("Ran plugin %s (%d ms)", msg.id, msg.res.DurationMS))}
		cmds = append(cmds, a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case pluginSampleMsg:
		if msg.err != nil {
			return a, a.setToast("Could not create sample: " + msg.err.Error())
		}
		if !msg.created {
			return a, a.setToast("Sample plugin already exists at " + msg.dir)
		}
		a.syncPluginCatalogApps()
		cmds := []tea.Cmd{a.setToast("Sample plugin created in " + msg.dir)}
		cmds = append(cmds, a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case pluginCatalogMsg:
		a.pluginCatalogBusy = false
		a.pluginCatalogLoaded = msg.err == nil
		a.pluginCatalogErr = ""
		if msg.err != nil {
			a.pluginCatalogErr = msg.err.Error()
			return a, a.setToast("Plugin catalog failed: " + msg.err.Error())
		}
		a.pluginCatalog = msg.entries
		a.clampCursors()
		if len(msg.entries) == 0 {
			return a, a.setToast("Plugin catalog has no valid downloadable plugins yet")
		}
		return a, a.setToast(fmt.Sprintf("Plugin catalog: %s from github.com/%s", plural(len(msg.entries), "valid plugin", "valid plugins"), plugins.CatalogRepo))

	case pluginCatalogInstallMsg:
		delete(a.pluginCatalogInstall, msg.id)
		if msg.err != nil {
			return a, a.setToast("Install failed: " + msg.err.Error())
		}
		a.syncPluginCatalogApps()
		cmds := []tea.Cmd{a.setToast("Installed plugin " + msg.mf.Name + " (" + msg.mf.ID + ")")}
		cmds = append(cmds, a.refreshPluginCatalog(), a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case pluginRemoveMsg:
		if msg.err != nil {
			return a, a.setToast("Remove failed: " + msg.err.Error())
		}
		a.syncPluginCatalogApps()
		a.ensureActive()
		a.clampCursors()
		cmds := []tea.Cmd{a.setToast("Removed plugin " + msg.id)}
		cmds = append(cmds, a.requestRefresh(false))
		if a.pluginCatalogMode {
			cmds = append(cmds, a.refreshPluginCatalog())
		}
		return a, tea.Batch(cmds...)

	case sendDoneMsg:
		if msg.err != nil {
			return a, a.setToast(msg.kind + " failed: " + msg.err.Error())
		}
		cmds := []tea.Cmd{a.setToast(msg.detail)}
		cmds = append(cmds, a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case agentDoneMsg:
		a.agentBusy = false
		if msg.err != nil {
			return a, a.setToast("Tashnet agent: " + msg.err.Error())
		}
		if msg.action == "start" {
			addr := msg.addr
			if addr == "" && a.agent != nil {
				addr = a.agent.Addr()
			}
			cmds := []tea.Cmd{a.setToast("Tashnet agent listening on " + addr)}
			cmds = append(cmds, a.requestRefresh(false))
			return a, tea.Batch(cmds...)
		}
		cmds := []tea.Cmd{a.setToast("Tashnet agent stopped")}
		cmds = append(cmds, a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case webtermDoneMsg:
		return a, a.updateWebTerm(msg)

	case nasLoadedMsg:
		// A response for an older request must not clear the busy flag of a
		// newer load or overwrite its listing. seq 0 is accepted for manually
		// constructed messages in tests.
		if msg.seq != 0 && msg.seq != a.nasReqSeq {
			return a, nil
		}
		a.nasBusy = false
		if msg.key != a.nasTargetKey() || msg.dir != a.nasDir {
			return a, nil // stale response for a folder we already left
		}
		a.nasInfo = msg.info
		a.nasErr = ""
		// Remember which target this listing belongs to. Without this the
		// live NAS browser treated every response as belonging to another
		// device and showed an empty folder even when files existed.
		a.nasPeerKey = msg.key
		if msg.err != nil {
			a.nasList = nil
			a.nasErr = msg.err.Error()
			a.nasLoaded = true
			if msg.info.Enabled || msg.info.QuotaBytes > 0 {
				a.nasInfo = msg.info
			}
			return a, nil
		}
		a.nasList = msg.list
		a.nasLoaded = true
		if msg.list != nil {
			a.nasInfo = msg.list.Info
		}
		a.nasCursor = clampInt(a.nasCursor, 0, maxInt(0, len(a.nasEntries())-1))
		return a, nil

	case nasActionMsg:
		if msg.err != nil {
			return a, a.setToast(msg.what + " failed: " + nasErrText(msg.err))
		}
		cmds := []tea.Cmd{a.setToast(msg.detail)}
		if msg.reload {
			if cmd := a.ensureNASLoaded(); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		return a, tea.Batch(cmds...)

	case piholeActionMsg:
		if msg.err != nil {
			return a, a.setToast("Pi-hole: " + msg.err.Error())
		}
		state := "enabled"
		if !msg.enabled {
			state = "disabled"
		}
		cmds := []tea.Cmd{a.setToast("Pi-hole blocking " + state)}
		cmds = append(cmds, a.requestRefresh(false))
		return a, tea.Batch(cmds...)

	case nasPreviewMsg:
		if msg.err != nil {
			return a, a.setToast("Preview failed: " + msg.err.Error())
		}
		if msg.path != "" {
			if cmd := a.previewLocalNASFile(msg.path); cmd != nil {
				return a, cmd
			}
		}
		return a, nil

	case nasBackupDoneMsg:
		return a, a.handleNASBackupDone(msg)

	case nasVerifyDoneMsg:
		return a, a.handleNASVerifyDone(msg)

	case nasWebsiteDoneMsg:
		return a, a.handleNASWebsiteDone(msg)

	case updateCheckMsg:
		return a, a.handleUpdateCheck(msg)
	case updateTargetMsg:
		return a, a.handleUpdateTarget(msg)

	case openErrMsg:
		if msg.err != nil {
			return a, a.setToast("Could not open: " + msg.err.Error())
		}
		return a, nil

	case tea.KeyMsg:
		return a.handleKey(msg)
	}
	return a, nil
}

func plainLines(s string) []string {
	s = strings.TrimRight(s, "\r\n")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func plainStyled(s string) []string {
	s = strings.TrimRight(s, "\r\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func (a *App) clampCursors() {
	if a.catalog != nil {
		n := len(a.catalogResults())
		a.catCursor = clampInt(a.catCursor, 0, maxInt(0, n-1))
		cats := a.catalog.Categories()
		if len(cats) > 0 {
			a.catCat = clampInt(a.catCat, 0, len(cats)-1)
		}
	}
	a.dockerCursor = clampInt(a.dockerCursor, 0, maxInt(0, a.dockerListLen()-1))
	a.netCursor = clampInt(a.netCursor, 0, maxInt(0, len(a.netEntries())-1))
	a.mapCursor = clampInt(a.mapCursor, -1, maxInt(-1, len(a.mapPoints())-1))
	a.nasClamp()
	statuses := a.pluginStatuses()
	a.pluginCursor = clampInt(a.pluginCursor, 0, maxInt(0, len(statuses)-1))
	a.pluginCatalogCursor = clampInt(a.pluginCatalogCursor, 0, maxInt(0, len(a.pluginCatalog)-1))
	rows := a.settingItems()
	sel := a.settingSelectableIndices(rows)
	a.settingsCursor = clampInt(a.settingsCursor, 0, maxInt(0, len(sel)-1))
}

// Key handling ---------------------------------------------------------------

func (a *App) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		a.quitting = true
		a.cancel()
		if a.agent != nil && a.agent.Running() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = a.agent.Stop(ctx)
			cancel()
		}
		return a, tea.Quit
	}
	if a.overlay != overlayNone {
		return a.handleOverlayKey(msg)
	}

	// Global actions always win so every rebindable key works everywhere,
	// including digits, arrows and keys that pages also use.
	globalActions := []string{"quit", "help", "palette", "search", "alerts", "refresh", "theme", "nav_next", "nav_prev"}
	for _, id := range globalActions {
		if keyMatches(a.cfg.Key(id), key) {
			return a, a.runGlobalAction(id)
		}
	}
	// Page-scoped bindings take priority over that page's fixed navigation and
	// editing keys (for example rebinding NAS open to "up" still opens files).
	if id := a.pageActionForKey(key); id != "" {
		return a, a.runPageAction(id)
	}
	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
		n := int(key[0] - '0')
		if n == 0 {
			n = 10
		}
		if p, ok := a.navByNum(n); ok {
			return a, a.gotoPage(p)
		}
		return a, nil
	}
	switch key {
	case "esc":
		if a.active == PageCatalog && a.catQuery != "" {
			a.catQuery = ""
			a.catCursor = 0
			return a, a.setToast("Search cleared")
		}
		return a, nil
	}

	var cmd tea.Cmd
	if m, ok := a.pluginModuleAt(a.active); ok {
		return a, a.updatePluginModule(msg, m)
	}
	switch a.active {
	case PageDeck:
		cmd = a.updateDeck(key)
	case PageNetwork:
		cmd = a.updateNetwork(msg)
	case PageDocker:
		cmd = a.updateDocker(key)
	case PageCatalog:
		cmd = a.updateCatalog(msg)
	case PageMap:
		cmd = a.updateMap(msg)
	case PageNAS:
		cmd = a.updateNAS(msg)
	case PagePlugins:
		cmd = a.updatePlugins(key)
	case PageSettings:
		cmd = a.updateSettings(msg)
	case PageAbout:
		cmd = a.updateAbout(key)
	case PagePiHole:
		cmd = a.updatePiHole(key)
	}
	return a, cmd
}

// keyMatches reports whether a key event satisfies a normalized binding.
// Both sides are normalized so aliases reported by Bubble Tea (for example
// ctrl+h for the backspace control code) still trigger the bound action.
func keyMatches(bound, actual string) bool {
	if bound == "" || actual == "" {
		return false
	}
	if actual == bound {
		return true
	}
	if n := config.NormalizeKey(actual); n != "" && n == bound {
		return true
	}
	return config.NormalizeKey(bound) == actual
}

// runGlobalAction executes one of the always-available KeyActions.
func (a *App) runGlobalAction(id string) tea.Cmd {
	switch id {
	case "quit":
		a.quitting = true
		a.cancel()
		if a.agent != nil && a.agent.Running() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = a.agent.Stop(ctx)
			cancel()
		}
		return tea.Quit
	case "help":
		a.openHelp()
		return nil
	case "palette":
		a.openPalette()
		return nil
	case "search":
		a.openSearch()
		return nil
	case "alerts":
		a.openAlerts()
		return nil
	case "refresh":
		return a.requestRefresh(true)
	case "theme":
		return a.cycleTheme()
	case "nav_next":
		return a.cyclePage(1)
	case "nav_prev":
		return a.cyclePage(-1)
	}
	return nil
}

// pageActionIDs returns every rebindable action scoped to the active page.
func (a *App) pageActionIDs() []string {
	if _, ok := a.pluginModuleAt(a.active); ok {
		return []string{"plugin_module_run", "plugin_module_tab_prev", "plugin_module_tab_next", "plugin_module_back"}
	}
	switch a.active {
	case PageDeck:
		return []string{"deck_catalog", "deck_docker", "deck_network", "deck_map", "deck_settings", "deck_plugins"}
	case PageNetwork:
		return []string{"network_ping", "network_message", "network_file", "network_agent", "network_newkey", "network_key", "network_catalog", "network_tashnet_ping", "network_ssh", "network_details"}
	case PageDocker:
		return []string{"docker_prev_tab", "docker_next_tab", "docker_details", "docker_toggle", "docker_restart", "docker_logs", "docker_remove", "docker_catalog"}
	case PageCatalog:
		return []string{"catalog_search", "catalog_prev_category", "catalog_next_category", "catalog_details", "catalog_install", "catalog_uninstall", "catalog_open"}
	case PageMap:
		return []string{"map_fit", "map_relays", "map_labels", "map_zoom_in", "map_zoom_out", "map_next", "map_prev", "map_details"}
	case PageNAS:
		return []string{"nas_quota", "nas_upload", "nas_newdir", "nas_delete", "nas_open", "nas_download", "nas_device", "nas_toggle", "nas_backup", "nas_verify", "nas_website"}
	case PagePlugins:
		if a.pluginCatalogMode {
			return []string{"plugins_catalog_install", "plugins_catalog_remove", "plugins_reload", "plugins_sample", "plugins_catalog", "plugins_catalog_back"}
		}
		return []string{"plugins_toggle", "plugins_run", "plugins_sample", "plugins_reload", "plugins_remove", "plugins_catalog", "plugins_details"}
	case PagePiHole:
		return []string{"pihole_refresh", "pihole_toggle", "pihole_open"}
	case PageAbout:
		return []string{"about_website", "about_source", "about_docs", "about_issues", "about_terms", "about_logo"}
	case PageSettings:
		return []string{"settings_card_up", "settings_card_down"}
	}
	return nil
}

// pageActionForKey returns the page-scoped action bound to key on the active
// page, if any.
func (a *App) pageActionForKey(key string) string {
	for _, id := range a.pageActionIDs() {
		if keyMatches(a.cfg.Key(id), key) {
			return id
		}
	}
	return ""
}

// keyMsgNamed builds a synthetic key event for dispatching a page action's
// canonical key into the page's existing key handler.
func keyMsgNamed(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case " ", "space":
		return tea.KeyMsg{Type: tea.KeySpace}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

// runPageAction executes a page-scoped bound action by its action ID.
func (a *App) runPageAction(id string) tea.Cmd {
	switch id {
	case "catalog_search":
		a.openPrompt("Search Catalog", "Type part of an app name, tagline, tag or description. Leave empty to show every app.", a.catQuery, "catalog_search")
		return nil
	case "nas_quota", "nas_upload", "nas_newdir", "nas_delete", "nas_open", "nas_download", "nas_device", "nas_toggle", "nas_backup", "nas_verify", "nas_website":
		return a.runNASAction(id)
	case "pihole_refresh", "pihole_toggle", "pihole_open":
		return a.runPiHoleAction(id)
	}
	canonical := config.DefaultKeymap()[id]
	if m, ok := a.pluginModuleAt(a.active); ok {
		switch id {
		case "plugin_module_run", "plugin_module_tab_prev", "plugin_module_tab_next", "plugin_module_back":
			return a.updatePluginModule(keyMsgNamed(canonical), m)
		}
	}
	switch a.active {
	case PageDeck:
		return a.updateDeck(canonical)
	case PageNetwork:
		return a.updateNetwork(keyMsgNamed(canonical))
	case PageDocker:
		return a.updateDocker(canonical)
	case PageCatalog:
		return a.updateCatalog(keyMsgNamed(canonical))
	case PageMap:
		return a.updateMap(keyMsgNamed(canonical))
	case PagePlugins:
		return a.updatePlugins(canonical)
	case PageAbout:
		return a.updateAbout(canonical)
	case PageSettings:
		return a.updateSettings(keyMsgNamed(canonical))
	}
	return nil
}

func (a *App) handleOverlayKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch a.overlay {
	case overlayPalette:
		switch msg.Type {
		case tea.KeyEsc:
			a.overlay = overlayNone
		case tea.KeyEnter:
			items := a.paletteSuggestions()
			a.overlay = overlayNone
			if len(items) > 0 {
				return a, a.runCommand(items[clampInt(a.paletteCursor, 0, len(items)-1)].ID)
			}
		case tea.KeyUp:
			items := a.paletteSuggestions()
			if len(items) > 0 {
				a.paletteCursor = (a.paletteCursor - 1 + len(items)) % len(items)
			}
		case tea.KeyDown:
			items := a.paletteSuggestions()
			if len(items) > 0 {
				a.paletteCursor = (a.paletteCursor + 1) % len(items)
			}
		case tea.KeyTab:
			items := a.paletteSuggestions()
			if len(items) > 0 {
				a.paletteInput = items[clampInt(a.paletteCursor, 0, len(items)-1)].ID
				a.paletteCursor = 0
			}
		default:
			a.paletteInput, _ = editText(a.paletteInput, msg)
			a.paletteCursor = 0
		}
	case overlayPrompt:
		switch msg.Type {
		case tea.KeyEsc:
			a.overlay = overlayNone
		case tea.KeyEnter:
			raw := a.promptValue
			action := a.promptAction
			a.overlay = overlayNone
			val := strings.TrimSpace(raw)
			if strings.HasPrefix(action, "set_key:") {
				// Keep a literal space binding intact.
				val = raw
			}
			return a, a.commitPrompt(action, val)
		default:
			if strings.HasPrefix(a.promptAction, "set_key:") {
				switch msg.Type {
				case tea.KeyRunes:
					a.promptValue += string(msg.Runes)
				case tea.KeySpace:
					a.promptValue += " "
				case tea.KeyBackspace, tea.KeyCtrlU, tea.KeyCtrlW:
					a.promptValue, _ = editText(a.promptValue, msg)
				default:
					// A special or modified key (ctrl+k, tab, F-keys…)
					// is captured by name instead of typed text.
					if name := msg.String(); name != "" {
						a.promptValue = name
					}
				}
			} else {
				a.promptValue, _ = editText(a.promptValue, msg)
			}
		}
	case overlayConfirm:
		switch key {
		case "y", "Y", "enter":
			action := a.confirmAction
			a.overlay = overlayNone
			return a, a.runConfirm(action)
		case "n", "N", "esc", "q":
			a.overlay = overlayNone
		}
	case overlayDetail:
		switch key {
		case "esc", "q", "enter":
			a.overlay = overlayNone
		case "up", "k":
			a.detailScroll--
		case "down", "j":
			a.detailScroll++
		case "pgup", "b":
			a.detailScroll -= a.detailViewport() - 1
		case "pgdown", " ", "f":
			a.detailScroll += a.detailViewport() - 1
		case "g", "home":
			a.detailScroll = 0
		case "G", "end":
			a.detailScroll = math.MaxInt32
		}
		maxScroll := maxInt(0, len(a.detailLines)-a.detailViewport())
		a.detailScroll = clampInt(a.detailScroll, 0, maxScroll)
	case overlayThemeEditor:
		return a, a.updateThemeEditor(msg)
	case overlayGradientEditor:
		return a, a.updateGradientEditor(msg)
	case overlaySearch:
		return a, a.updateSearchKey(msg)
	}
	return a, nil
}

// editText applies a key to a single-line text input.
func editText(value string, msg tea.KeyMsg) (string, bool) {
	switch msg.Type {
	case tea.KeyRunes:
		return value + string(msg.Runes), true
	case tea.KeySpace:
		return value + " ", true
	case tea.KeyBackspace:
		r := []rune(value)
		if len(r) > 0 {
			r = r[:len(r)-1]
		}
		return string(r), true
	case tea.KeyCtrlU:
		return "", true
	case tea.KeyCtrlW:
		s := strings.TrimRight(value, " ")
		if i := strings.LastIndexAny(s, " /\\"); i >= 0 {
			return s[:i+1], true
		}
		return "", true
	}
	return value, false
}

// Overlay openers ------------------------------------------------------------

func (a *App) overlayMainWidth() int {
	w := a.width
	if a.width <= 0 {
		w = 120
	}
	if w >= 92 {
		w -= a.sidebarWidthFor(w) + 1
	}
	return maxInt(20, w)
}

func (a *App) overlayMainHeight() int {
	h := a.height
	if h <= 0 {
		h = 36
	}
	if a.width < 92 {
		h--
	}
	return maxInt(6, h-2)
}

func (a *App) overlayBoxWidth(preferred int) int {
	mw := a.overlayMainWidth()
	return maxInt(24, minInt(preferred, mw-2))
}

func (a *App) overlayInnerWidth(preferred int) int {
	return maxInt(12, a.boxInnerW(a.overlayBoxWidth(preferred)))
}

func (a *App) detailViewport() int {
	vh := a.overlayMainHeight() - a.boxChromeH() - 2
	return maxInt(3, vh)
}

func (a *App) openDetail(title string, lines []string) {
	a.overlay = overlayDetail
	a.detailTitle = title
	a.detailLines = append([]string{}, lines...)
	a.detailScroll = 0
	a.detailDim = false
}

func (a *App) openDetailStyled(title string, lines []string, dim bool) {
	// Wrap plain lines; pre-styled lines are preserved verbatim.
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if ansi.StringWidth(l) > a.overlayInnerWidth(88) {
			for _, w := range wrapText(l, a.overlayInnerWidth(88)) {
				out = append(out, w)
			}
		} else {
			out = append(out, l)
		}
	}
	a.openDetail(title, out)
	a.detailDim = dim
}

func (a *App) openConfirm(title, body, action string) {
	a.overlay = overlayConfirm
	a.confirmTitle = title
	a.confirmBody = body
	a.confirmAction = action
}

func (a *App) openPrompt(title, hint, initial, action string) {
	a.overlay = overlayPrompt
	a.promptTitle = title
	a.promptHint = hint
	a.promptValue = initial
	a.promptAction = action
}

func (a *App) openPalette() {
	a.overlay = overlayPalette
	a.paletteInput = ""
	a.paletteCursor = 0
}

// Commands -------------------------------------------------------------------

type commandItem struct {
	ID      string
	Summary string
}

var paletteCommands = []commandItem{
	{"deck", "Open the Deck"}, {"network", "Open Network (Tailscale & Tashnet)"},
	{"docker", "Open Docker"}, {"pihole", "Open Pi-hole DNS stats and blocking controls"},
	{"catalog", "Open App Catalog"},
	{"map", "Open the world Device Map"},
	{"nas", "Open the Tashnet NAS (shared storage)"},
	{"plugins", "Open Plugins"},
	{"settings", "Open Settings"}, {"about", "Open About"},
	{"refresh", "Refresh all data now"}, {"theme", "Cycle color themes"},
	{"theme editor", "Create a custom true-color theme in the color wheel editor"},
	{"gradient editor", "Customize the Tash gradient colors with a live preview"},
	{"themes", "Open the custom themes folder"},
	{"privacy", "Toggle privacy mode (blur sensitive info)"},
	{"disk c", "Deck disk meter: C: only"},
	{"disk d", "Deck disk meter: D: only"},
	{"disk combined", "Deck disk meter: C: and D: combined"},
	{"disk separate", "Deck disk meter: C: and D: separate"},
	{"gpu", "Toggle the Deck GPU meter"},
	{"agent", "Start or stop the local Tashnet agent"},
	{"key", "Show or generate the Tashnet network key"},
	{"plugin run", "Run the selected plugin now"},
	{"plugin sample", "Create the sample plugin"},
	{"plugin reload", "Rescan the plugins folder"},
	{"alerts", "Show alerts and recent failures"},
	{"check update", "Check GitHub for the latest Tash version and install it"},
	{"beta release", "Toggle the beta release channel (preview branch)"},
	{"help", "Show keyboard shortcuts and help"},
	{"quit", "Quit Tash"},
}

func (a *App) paletteSuggestions() []commandItem {
	q := strings.ToLower(strings.TrimSpace(a.paletteInput))
	// Prefix matches first, then substring matches.
	var prefix, contains []commandItem
	for _, c := range paletteCommands {
		if q == "" {
			prefix = append(prefix, c)
			continue
		}
		if strings.HasPrefix(c.ID, q) {
			prefix = append(prefix, c)
		} else if strings.Contains(c.ID+" "+c.Summary, q) {
			contains = append(contains, c)
		}
	}
	return append(prefix, contains...)
}

func (a *App) runCommand(id string) tea.Cmd {
	switch id {
	case "deck":
		return a.gotoPage(PageDeck)
	case "network":
		return a.gotoPage(PageNetwork)
	case "docker":
		return a.gotoPage(PageDocker)
	case "catalog":
		return a.gotoPage(PageCatalog)
	case "map":
		return a.gotoPage(PageMap)
	case "nas":
		return a.gotoPage(PageNAS)
	case "plugins":
		return a.gotoPage(PagePlugins)
	case "settings":
		return a.gotoPage(PageSettings)
	case "about":
		return a.gotoPage(PageAbout)
	case "pihole":
		return a.gotoPage(PagePiHole)
	case "refresh":
		return a.requestRefresh(true)
	case "theme":
		return a.cycleTheme()
	case "theme editor":
		return a.openThemeEditor()
	case "gradient editor":
		return a.openGradientEditor()
	case "themes":
		dir, err := config.ThemesDir()
		if err != nil {
			return a.setToast("Themes folder is not available: " + err.Error())
		}
		return a.openFolder(dir)
	case "disk c", "disk d", "disk combined", "disk separate":
		mode := strings.TrimPrefix(id, "disk ")
		a.cfg.Display.DiskMode = mode
		return a.settingsChanged("Disk display: " + config.DiskModeLabel(mode))
	case "gpu":
		return a.toggleSetting("display_gpu")
	case "privacy":
		a.cfg.Privacy.Enabled = !a.cfg.Privacy.Enabled
		if a.cfg.Privacy.Enabled && !a.cfg.Privacy.AnyField() {
			a.cfg.Privacy = config.DefaultPrivacy()
			a.cfg.Privacy.Enabled = true
		}
		if a.cfg.Privacy.Enabled {
			return a.settingsChanged("Privacy mode On — sensitive info blurred")
		}
		return a.settingsChanged("Privacy mode Off")
	case "agent":
		return a.toggleAgent()
	case "key":
		return a.showKeyDetail()
	case "plugin run":
		if a.active != PagePlugins {
			a.active = PagePlugins
		}
		return a.runSelectedPlugin()
	case "plugin sample":
		return a.createSamplePlugin()
	case "plugin reload":
		return a.reloadPlugins()
	case "alerts":
		a.openAlerts()
		return nil
	case "check update":
		return a.checkForUpdate()
	case "beta release":
		return a.toggleSetting("beta_release")
	case "help":
		a.openHelp()
		return nil
	case "quit":
		a.quitting = true
		a.cancel()
		return tea.Quit
	}
	return nil
}

func (a *App) cycleTheme() tea.Cmd {
	themes := ThemeNames()
	idx := 0
	for i, t := range themes {
		if t == a.cfg.Theme {
			idx = i
			break
		}
	}
	a.cfg.Theme = ""
	if len(themes) > 0 {
		a.cfg.Theme = themes[(idx+1)%len(themes)]
	}
	if a.cfg.Theme == "" {
		a.cfg.Theme = "aurora"
	}
	a.applyConfig()
	if err := a.saveConfig(); err != nil {
		return a.setToast("Theme: " + a.cfg.Theme + " (not saved: " + err.Error() + ")")
	}
	return a.setToast("Theme: " + titleCase(a.cfg.Theme))
}

// reservedBinding reports whether a key is used by fixed page navigation or
// editing keys and therefore cannot be assigned to a rebindable action.
func reservedBinding(k string) bool {
	return config.ReservedKey(k)
}

func (a *App) commitPrompt(action, value string) tea.Cmd {
	switch {
	case action == "save_theme":
		name := normalizeThemeName(value)
		if name == "" {
			return a.setToast("Theme name is empty — use lowercase letters, digits, - or _")
		}
		if isBuiltinTheme(name) {
			return a.setToast("Theme name \"" + name + "\" is reserved for a built-in theme")
		}
		accent, colors := a.themeEdit.saved()
		path, err := config.SaveCustomTheme(name, accent, colors)
		if err != nil {
			return a.setToast("Could not save theme: " + err.Error())
		}
		a.cfg.Theme = name
		a.palCacheSet = false
		cmd := a.settingsChanged("Theme saved: " + name + " → " + path)
		return cmd
	case action == "set_clock_timezone":
		tz := strings.TrimSpace(value)
		if strings.EqualFold(tz, "system") || strings.EqualFold(tz, "local") {
			tz = ""
		}
		if tz != "" {
			if _, err := time.LoadLocation(tz); err != nil {
				return a.setToast("Unknown timezone: " + tz)
			}
		}
		a.cfg.ClockTimezone = tz
		label := tz
		if label == "" {
			label = "system"
		}
		return a.settingsChanged("Clock timezone: " + label)
	case action == "download_version":
		return a.downloadVersion(value)
	case action == "set_plugin_dir":
		dir := strings.TrimSpace(value)
		dir = strings.Trim(dir, `"'`)
		if a.cfg.Plugins.Directory == dir {
			return a.setToast("Plugins folder unchanged")
		}
		a.cfg.Plugins.Directory = dir
		a.applyConfig()
		a.clampCursors()
		label := dir
		if label == "" {
			label = "default"
		}
		cmd := a.settingsChanged("Plugins folder: " + label)
		if a.cfg.Modules.Plugins {
			cmd = tea.Batch(cmd, a.requestRefresh(false))
		}
		return cmd
	case strings.HasPrefix(action, "plugin_setting:"):
		id := strings.TrimPrefix(action, "plugin_setting:")
		pid, sid, ok := parsePluginSettingID(id)
		if !ok {
			return nil
		}
		spec, _, found := a.pluginSettingSpec(pid, sid)
		if !found {
			return a.setToast("This plugin setting is no longer available")
		}
		raw, err := plugins.ParseSettingValue(spec, value)
		if err != nil {
			return a.setToast("Invalid " + spec.DisplayName() + ": " + err.Error())
		}
		if err := plugins.SetPluginSetting(&a.cfg, pid, spec, raw); err != nil {
			return a.setToast(err.Error())
		}
		label := "cleared"
		if spec.Type != "password" {
			label = formatPluginSettingValue(raw)
		} else if s, _ := raw.(string); s != "" {
			label = "updated"
		}
		return tea.Batch(a.settingsChanged(spec.DisplayName()+": "+label), a.requestRefresh(false))
	case strings.HasPrefix(action, "set_key:"):
		id := strings.TrimPrefix(action, "set_key:")
		ka, ok := config.KeyActionByID(id)
		if !ok {
			return nil
		}
		k := config.NormalizeKey(value)
		if k == "" {
			return a.setToast("That key cannot be used")
		}
		if reservedBinding(k) {
			return a.setToast("Key \"" + config.KeyLabel(k) + "\" is reserved — Ctrl+C always quits")
		}
		if other, conflict := config.KeyBindingConflict(id, k, a.cfg.Keymap); conflict {
			label := other
			if oka, ok := config.KeyActionByID(other); ok {
				label = oka.Label
			}
			return a.setToast("Key \"" + config.KeyLabel(k) + "\" is already bound to " + label)
		}
		if a.cfg.Keymap == nil {
			a.cfg.Keymap = config.DefaultKeymap()
		}
		a.cfg.Keymap[id] = k
		return a.settingsChanged(ka.Label + " key set to " + config.KeyLabel(k))
	case action == "catalog_search":
		a.catQuery = value
		a.catCursor = 0
		if value == "" {
			return a.setToast("Search cleared")
		}
		return a.setToast(fmt.Sprintf("Filtering catalog by %q (%d matches)", value, len(a.catalogResults())))
	case action == "set_tashnet_key":
		if err := tashnet.ValidateKey(value); err != nil {
			return a.setToast("Invalid network key: " + err.Error())
		}
		a.cfg.Tashnet.Key = value
		cmd := a.commitConfig()
		restart := a.restartAgentIfRunning()
		text := a.setToast("Tashnet network key updated")
		return tea.Batch(cmd, restart, text)
	case action == "set_tashnet_name":
		if value == "" {
			return a.setToast("Device name cannot be empty")
		}
		a.cfg.Tashnet.Name = value
		cmd := a.commitConfig()
		restart := a.restartAgentIfRunning()
		text := a.setToast("Tashnet device name set to " + value)
		return tea.Batch(cmd, restart, text)
	case action == "set_pihole_url":
		raw := strings.TrimSpace(value)
		tmp := a.cfg
		tmp.PiHole.URL = raw
		tmp.Validate()
		if raw != "" && tmp.PiHole.URL == "" {
			return a.setToast("Invalid Pi-hole URL — use http:// or https:// with a host name or IP")
		}
		a.cfg.PiHole.URL = tmp.PiHole.URL
		label := "cleared"
		if a.cfg.PiHole.URL != "" {
			label = a.cfg.PiHole.URL
		}
		return tea.Batch(a.settingsChanged("Pi-hole URL: "+label), a.requestRefresh(true))
	case action == "set_pihole_token":
		a.cfg.PiHole.APIToken = strings.TrimSpace(value)
		label := "cleared"
		if a.cfg.PiHole.APIToken != "" {
			label = "updated"
		}
		return tea.Batch(a.settingsChanged("Pi-hole API token "+label), a.requestRefresh(true))
	case action == "set_pihole_password":
		a.cfg.PiHole.Password = strings.TrimSpace(value)
		label := "cleared"
		if a.cfg.PiHole.Password != "" {
			label = "updated"
		}
		return tea.Batch(a.settingsChanged("Pi-hole password "+label), a.requestRefresh(true))
	case action == "nas_quota":
		if a.demo {
			return a.setToast("Demo mode — NAS changes are simulated")
		}
		bytes, err := tashnet.ParseNASQuota(value)
		if err != nil {
			return a.setToast("Invalid quota: " + err.Error())
		}
		a.cfg.NAS.QuotaBytes = bytes
		cmd := a.commitConfig()
		restart := a.restartAgentIfRunning()
		text := a.setToast("NAS space allocation set to " + tashnet.FormatNASBytes(bytes))
		reload := a.ensureNASLoaded()
		return tea.Batch(cmd, restart, text, reload)
	case action == "nas_mkdir":
		return a.nasMkdir(value)
	case action == "nas_upload":
		return a.nasUpload(value)
	case strings.HasPrefix(action, "tashnet_ping:"):
		parts := strings.Split(strings.TrimPrefix(action, "tashnet_ping:"), "|")
		if len(parts) != 3 {
			return nil
		}
		ip, port, name := parts[0], parts[1], parts[2]
		cfg := a.cfg
		ctx := a.ctx
		p, _ := atoi(port)
		return tea.Batch(a.setToast("Pinging "+name+" over Tashnet…"), func() tea.Msg {
			lat, err := tashnet.PingAgent(ctx, ip, p, cfg.Tashnet.Key, 5*time.Second)
			return tashnetPingDoneMsg{name: name, host: fmt.Sprintf("%s:%d", ip, p), latency: lat, err: err}
		})
	case strings.HasPrefix(action, "tashnet_ssh:"):
		parts := strings.Split(strings.TrimPrefix(action, "tashnet_ssh:"), "|")
		if len(parts) != 3 {
			return nil
		}
		ip, port, name := parts[0], parts[1], parts[2]
		command := strings.TrimSpace(value)
		if command == "" {
			return a.setToast("No command given — nothing run")
		}
		cfg := a.cfg
		ctx := a.ctx
		p, _ := atoi(port)
		return tea.Batch(a.setToast("Running on "+name+"…"), func() tea.Msg {
			resp, err := tashnet.SSH(ctx, ip, p, cfg.Tashnet.Key, tashnet.SSHRequest{Command: command}, 40*time.Second)
			if err != nil {
				return sshDoneMsg{name: name, command: command, err: err}
			}
			return sshDoneMsg{name: name, command: command, stdout: resp.Stdout, stderr: resp.Stderr, exitCode: resp.ExitCode, duration: resp.Duration}
		})
	case strings.HasPrefix(action, "send_msg:"):
		parts := strings.Split(strings.TrimPrefix(action, "send_msg:"), "|")
		if len(parts) != 3 {
			return nil
		}
		ip, port, name := parts[0], parts[1], parts[2]
		if value == "" {
			return a.setToast("Message is empty — not sent")
		}
		cfg := a.cfg
		ctx := a.ctx
		p, _ := atoi(port)
		return func() tea.Msg {
			_, err := tashnet.SendMessage(ctx, ip, p, cfg.Tashnet.Key, tashnet.SendMessageRequest{
				From: cfg.Tashnet.Name, FromID: cfg.Tashnet.AgentID, Text: value,
			}, 6*time.Second)
			return sendDoneMsg{kind: "Send message", target: name, detail: "Message sent to " + name, err: err}
		}
	case strings.HasPrefix(action, "send_file:"):
		parts := strings.Split(strings.TrimPrefix(action, "send_file:"), "|")
		if len(parts) != 3 {
			return nil
		}
		ip, port, name := parts[0], parts[1], parts[2]
		path := strings.TrimSpace(value)
		path = strings.Trim(path, `"'`)
		if path == "" {
			return a.setToast("No file path given — not sent")
		}
		cfg := a.cfg
		ctx := a.ctx
		p, _ := atoi(port)
		base := path
		if i := strings.LastIndexAny(base, `/\`); i >= 0 {
			base = base[i+1:]
		}
		return func() tea.Msg {
			fr, err := tashnet.SendFile(ctx, ip, p, cfg.Tashnet.Key, path, 1500*time.Millisecond)
			if err != nil {
				return sendDoneMsg{kind: "Send file", target: name, err: err}
			}
			return sendDoneMsg{kind: "Send file", target: name, detail: fmt.Sprintf("Sent %s (%s) to %s", fr.Name, humanBytes(uint64(fr.Bytes)), name)}
		}
	}
	return nil
}

func (a *App) runConfirm(action string) tea.Cmd {
	switch {
	case action == "new_key":
		key, err := tashnet.NewKey()
		if err != nil {
			return a.setToast("Could not generate key: " + err.Error())
		}
		a.cfg.Tashnet.Key = key
		cmd := a.commitConfig()
		restart := a.restartAgentIfRunning()
		toast := a.setToast("New Tashnet network key generated — share it with your devices")
		return tea.Batch(cmd, restart, toast)
	case action == "reset_settings":
		fresh := config.Default()
		fresh.TermsAccepted = a.cfg.TermsAccepted
		fresh.TermsVersion = a.cfg.TermsVersion
		fresh.Tashnet.Key = a.cfg.Tashnet.Key
		fresh.Tashnet.AgentID = a.cfg.Tashnet.AgentID
		fresh.Tashnet.Name = a.cfg.Tashnet.Name
		fresh.Locations = a.cfg.Locations
		fresh.PluginConfig = a.cfg.PluginConfig
		a.cfg = fresh
		a.applyConfig()
		cmd := a.commitConfig()
		text := a.setToast("Settings reset to defaults")
		refresh := a.requestRefresh(false)
		return tea.Batch(cmd, text, refresh)
	case action == "restart_agent":
		return a.restartAgentIfRunning()
	case strings.HasPrefix(action, "nas_delete|"):
		return a.nasDeleteFromAction(strings.TrimPrefix(action, "nas_delete|"))
	case strings.HasPrefix(action, "uninstall:"):
		id := strings.TrimPrefix(action, "uninstall:")
		if app, ok := a.catalog.Get(id); ok {
			return a.startUninstall(app)
		}
	case strings.HasPrefix(action, "docker_rm:"):
		id := strings.TrimPrefix(action, "docker_rm:")
		ctx := a.ctx
		return func() tea.Msg {
			res := docker.Remove(ctx, id)
			return actionDoneMsg{what: "Container removed", target: shortID(id), err: errFromResult(res), output: res.Output()}
		}
	case strings.HasPrefix(action, "docker_rmi:"):
		id := strings.TrimPrefix(action, "docker_rmi:")
		ctx := a.ctx
		return func() tea.Msg {
			res := docker.RemoveImage(ctx, id)
			return actionDoneMsg{what: "Image removed", target: shortID(id), err: errFromResult(res), output: res.Output()}
		}
	}
	return nil
}

func errFromResult(res interface{ OK() bool }) error {
	// Kept generic so UI code can wrap execx.Result cleanly.
	if res.OK() {
		return nil
	}
	if r, ok := res.(interface{ Summary() string }); ok {
		return errors.New(r.Summary())
	}
	return errors.New("command failed")
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func atoi(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int(r-'0')
		if n > 1<<30 {
			return 0, errors.New("too large")
		}
	}
	return n, nil
}

// Tashnet agent helpers ------------------------------------------------------

func (a *App) resolveAgentIP() string {
	if ip := a.snap.Tailscale.SelfIP(); ip != "" {
		return ip
	}
	if a.snap.Tailscale.Self != nil {
		for _, ip := range a.snap.Tailscale.Self.IPs {
			if strings.Contains(ip, ".") {
				return ip
			}
		}
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	defer cancel()
	return tailscale.IP4(ctx)
}

func (a *App) startAgentCmd() tea.Cmd {
	cfg := a.cfg
	ctrl := a.agent
	ip := a.resolveAgentIP()
	return func() tea.Msg {
		if ctrl.Running() {
			return agentDoneMsg{action: "start", addr: ctrl.Addr()}
		}
		if ip == "" {
			return agentDoneMsg{action: "start", err: errors.New("Tailscale is not connected — connect Tailscale first")}
		}
		if err := ctrl.Start(a.ctx, cfg, ip); err != nil {
			return agentDoneMsg{action: "start", err: err}
		}
		return agentDoneMsg{action: "start", addr: ctrl.Addr()}
	}
}

func (a *App) stopAgentCmd() tea.Cmd {
	ctrl := a.agent
	return func() tea.Msg {
		err := ctrl.Stop(a.ctx)
		return agentDoneMsg{action: "stop", err: err}
	}
}

func (a *App) restartAgentCmd() tea.Cmd {
	cfg := a.cfg
	ctrl := a.agent
	ip := a.resolveAgentIP()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
		_ = ctrl.Stop(ctx)
		cancel()
		if ip == "" {
			return agentDoneMsg{action: "stop", err: errors.New("agent stopped — Tailscale is not connected, so it was not restarted")}
		}
		if err := ctrl.Start(a.ctx, cfg, ip); err != nil {
			return agentDoneMsg{action: "start", err: err}
		}
		return agentDoneMsg{action: "start", addr: ctrl.Addr()}
	}
}

// restartAgentIfRunning restarts the embedded agent when it is running and the
// key/name/port changed. Returns nil when no restart is needed.
func (a *App) restartAgentIfRunning() tea.Cmd {
	if a.demo || a.agent == nil || !a.agent.Running() || a.agentBusy {
		return nil
	}
	if err := tashnet.ValidateKey(a.cfg.Tashnet.Key); err != nil {
		return nil
	}
	a.agentBusy = true
	return a.restartAgentCmd()
}

func (a *App) toggleAgent() tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — the Tashnet agent is simulated")
	}
	if a.agentBusy {
		return a.setToast("Tashnet agent is already changing state")
	}
	a.agentBusy = true
	if a.agent != nil && a.agent.Running() {
		return a.stopAgentCmd()
	}
	if err := tashnet.ValidateKey(a.cfg.Tashnet.Key); err != nil {
		a.agentBusy = false
		return a.setToast("Tashnet agent needs a network key — press g in Network to create one")
	}
	return a.startAgentCmd()
}

func (a *App) showKeyDetail() tea.Cmd {
	w := a.overlayInnerWidth(78)
	var lines []string
	lines = append(lines, a.styleMuted("A Tashnet network key is a shared secret. Every device that uses the same key"))
	lines = append(lines, a.styleMuted("joins the same private Tashnet. Tailscale's WireGuard tunnels encrypt all traffic."))
	lines = append(lines, "")
	key := a.cfg.Tashnet.Key
	if strings.TrimSpace(key) == "" {
		lines = append(lines, a.styleWarn("No network key is configured yet."))
		lines = append(lines, "Go to Network and press g to generate one.")
	} else {
		lines = append(lines, a.stylePrimary("Network key"))
		lines = append(lines, wrapText(key, w)...)
		lines = append(lines, "")
		lines = append(lines, a.stylePrimary("Network ID")+"  "+tashnet.NetworkID(key))
		lines = append(lines, a.stylePrimary("Agent port")+fmt.Sprintf("  %d", a.cfg.Tashnet.Port))
		lines = append(lines, a.stylePrimary("Device name")+"  "+a.cfg.Tashnet.Name)
	}
	lines = append(lines, "")
	lines = append(lines, a.styleMuted("Share the key only over a trusted channel. To join another device:"))
	lines = append(lines, "  1. Install Tailscale on it and sign in to the same tailnet.")
	lines = append(lines, "  2. "+a.txt("Install Tash and open Settings → Tashnet key → Set key."))
	lines = append(lines, "  3. Paste this key. Both devices should now discover each other on port "+fmt.Sprint(a.cfg.Tashnet.Port)+".")
	a.openDetail("Tashnet Network Key", lines)
	a.detailScroll = 0
	return nil
}

// External helpers -----------------------------------------------------------

func (a *App) openTarget(target string) tea.Cmd {
	if target == "" {
		return a.setToast("Nothing to open")
	}
	name, args := platform.OpenCommand(target)
	c := exec.Command(name, args...)
	return func() tea.Msg {
		if err := c.Start(); err != nil {
			return openErrMsg{err: err}
		}
		go func() { _ = c.Wait() }()
		return nil
	}
}

func (a *App) installedText() string {
	if a.demo {
		return "demo"
	}
	return "live"
}

// Small utilities shared by pages -------------------------------------------

func (a *App) headerHost() string {
	if a.snap.Sys.Hostname != "" {
		return a.snap.Sys.Hostname
	}
	return platform.Hostname()
}

// uiScale returns the configured resolution scale as a percentage, clamped
// to the supported range.
func (a *App) uiScale() int {
	s := a.cfg.UIScale
	if s <= 0 {
		s = config.DefaultUIScale
	}
	if s < config.MinUIScale {
		s = config.MinUIScale
	}
	if s > config.MaxUIScale {
		s = config.MaxUIScale
	}
	return s
}

// scaleMetric scales a layout measurement by the UI resolution scale.
func (a *App) scaleMetric(v int) int {
	if v <= 0 {
		return v
	}
	return maxInt(1, (v*a.uiScale()+50)/100)
}

// sidebarWidthFor returns the scaled navigation sidebar width, clamped so the
// main content area stays usable on narrow terminals.
func (a *App) sidebarWidthFor(total int) int {
	base := a.scaleMetric(sidebarWidth)
	if base < 12 {
		base = 12
	}
	if total > 0 {
		maxSide := maxInt(14, total/3)
		if base > maxSide {
			base = maxSide
		}
	}
	return base
}

// boxPad returns the horizontal text padding inside bordered panels for the
// current resolution scale.
func (a *App) boxPad() int {
	if !a.cfg.ShowBorders || a.cfg.Compact {
		return 0
	}
	s := a.uiScale()
	switch {
	case s < 100:
		return 0
	case s >= 150:
		return 2
	default:
		return 1
	}
}

func (a *App) contentWidth() int {
	if a.width >= 92 {
		return maxInt(20, a.width-a.sidebarWidthFor(a.width)-1)
	}
	return maxInt(20, a.width)
}

func (a *App) contentHeight() int {
	h := a.height
	if h <= 0 {
		h = 36
	}
	if a.width < 92 {
		return maxInt(4, h-3)
	}
	return maxInt(4, h-2)
}

func (a *App) boxInnerW(width int) int {
	if !a.cfg.ShowBorders {
		return width
	}
	pad := a.boxPad()
	inner := width - 2 - 2*pad
	if inner < 4 {
		inner = maxInt(4, width-2)
	}
	return inner
}

func (a *App) boxChromeH() int {
	if !a.cfg.ShowBorders {
		return 1
	}
	return 2
}

func (a *App) seqText(sec float64) float64 { return sec }

func spinnerFrame(i int, unicode bool) string {
	if !unicode {
		return []string{"|", "/", "-", "\\"}[i%4]
	}
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	return frames[i%len(frames)]
}

// spinner returns the live activity glyph, or a static dot when animations
// are disabled in Settings.
func (a *App) spinner() string {
	if !a.cfg.Animations {
		return a.sym("●", "*")
	}
	return spinnerFrame(a.frame, a.cfg.UseUnicode)
}

func (a *App) refreshIndicator() string {
	if a.demo {
		return a.styleAccent("DEMO")
	}
	if a.collecting {
		return a.stylePrimary(a.spinner() + " refreshing")
	}
	age := time.Since(a.lastCollect)
	if a.lastCollect.IsZero() {
		return a.styleMuted(a.txt("starting…"))
	}
	return a.styleMuted("updated " + relTime(a.lastCollect.Add(age), a.now))
}

func (a *App) modeBadge() string {
	if a.demo {
		return a.styleBadge(" DEMO ", a.palette().Accent, "#14101C")
	}
	return ""
}

func currentGOOS() string { return runtime.GOOS }

// avoid unused warnings if build tags shift helpers
var _ = os.Getenv
var _ = version.Version
var _ = lipgloss.Width
