package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/version"
)

func (a *App) renderOverlayView(width, height int) []string {
	modal := a.overlayBoxLines(width, height)
	placed := lipgloss.Place(width, maxInt(1, height), lipgloss.Center, lipgloss.Center, strings.Join(modal, "\n"))
	return strings.Split(placed, "\n")
}

func (a *App) overlayBoxLines(mainW, mainH int) []string {
	switch a.overlay {
	case overlayPalette:
		return a.paletteBoxLines(mainW, mainH)
	case overlayPrompt:
		return a.promptBoxLines(mainW, mainH)
	case overlayConfirm:
		return a.confirmBoxLines(mainW, mainH)
	case overlayDetail:
		return a.detailBoxLines(mainW, mainH)
	case overlayThemeEditor:
		return a.themeEditorBoxLines(mainW, mainH)
	case overlayGradientEditor:
		return a.gradientEditorBoxLines(mainW, mainH)
	case overlaySearch:
		return a.searchBoxLines(mainW, mainH)
	}
	return nil
}

func (a *App) inputLine(value, hint string, width int) string {
	p := a.palette()
	if width < 4 {
		return ""
	}
	prefix := boldFG(p.Primary).Render(a.sym("❯", ">") + " ")
	cursor := bgFg(p.Primary, "#0B0D14").Bold(true).Render(a.sym(" ", "_"))
	// The cursor occupies one cell; for ASCII fallback style the underscore.
	if !a.cfg.UseUnicode {
		cursor = boldFG(p.Primary).Render("_")
	}
	maxText := width - 3 - 1
	if maxText < 1 {
		maxText = 1
	}
	var text string
	if value == "" {
		text = fg(p.Faint).Render(a.trunc(hint, maxText))
	} else {
		text = boldFG(p.Text).Render(tailFit(value, maxText))
	}
	return padRight(prefix+text+cursor, width)
}

func tailFit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && ansi.StringWidth(string(r)) > w {
		r = r[1:]
	}
	return string(r)
}

// Palette --------------------------------------------------------------------

func (a *App) paletteBoxLines(mainW, mainH int) []string {
	p := a.palette()
	w := minInt(78, maxInt(28, mainW-2))
	inner := a.boxInnerW(w)
	items := a.paletteSuggestions()
	bodyH := maxInt(5, mainH-a.boxChromeH()-2)
	listH := maxInt(2, bodyH-2)
	if a.paletteCursor >= len(items) {
		a.paletteCursor = maxInt(0, len(items)-1)
	}
	start := 0
	if len(items) > listH {
		start = clampInt(a.paletteCursor-listH/2, 0, len(items)-listH)
	}
	body := make([]string, 0, bodyH)
	body = append(body, a.inputLine(a.paletteInput, a.txt("Type a command or page name…"), inner))
	rule := fg(p.Faint).Render(strings.Repeat(a.sym("─", "-"), inner))
	body = append(body, rule)
	for i := 0; i < listH; i++ {
		idx := start + i
		if idx >= len(items) {
			body = append(body, "")
			continue
		}
		it := items[idx]
		selected := idx == a.paletteCursor
		idW := 16
		if inner < 34 {
			idW = 12
		}
		if selected {
			row := fmt.Sprintf(" %s %s", padRight(it.ID, idW), it.Summary)
			body = append(body, a.selectedRow(row, inner, true, true))
		} else {
			row := " " + boldFG(p.Text).Render(padRight(it.ID, idW)) + " " + fg(p.Muted).Render(it.Summary)
			body = append(body, padRight(truncASCII(row, inner, !a.cfg.UseUnicode), inner))
		}
	}
	if len(items) == 0 {
		body = body[:2]
		body = append(body, padRight(fg(p.Muted).Render(" No matching commands. Press esc to close."), inner))
		for len(body) < bodyH {
			body = append(body, "")
		}
	}
	meta := fmt.Sprintf("%d / %d", len(items), len(paletteCommands))
	return a.box("Command Palette", meta, w, true, body, bodyH)
}

// Prompt ---------------------------------------------------------------------

func (a *App) promptBoxLines(mainW, mainH int) []string {
	p := a.palette()
	w := minInt(68, maxInt(28, mainW-2))
	inner := a.boxInnerW(w)
	var body []string
	for _, l := range wrapText(a.promptHint, inner) {
		body = append(body, fg(p.Muted).Render(a.trunc(l, inner)))
	}
	if len(body) > 0 {
		body = append(body, "")
	}
	body = append(body, a.inputLine(a.promptValue, a.txt("Type here…"), inner))
	maxBody := maxInt(3, mainH-a.boxChromeH()-2)
	if len(body) > maxBody {
		body = body[len(body)-maxBody:]
	}
	return a.box(a.promptTitle, "", w, true, body, len(body))
}

// Confirm --------------------------------------------------------------------

func (a *App) confirmBoxLines(mainW, mainH int) []string {
	p := a.palette()
	w := minInt(62, maxInt(28, mainW-2))
	inner := a.boxInnerW(w)
	textW := maxInt(12, inner-2)
	var body []string
	maxMsg := maxInt(2, mainH-a.boxChromeH()-4)
	for i, l := range wrapText(a.confirmBody, textW) {
		if i >= maxMsg {
			break
		}
		body = append(body, " "+fg(p.Text).Render(l))
	}
	body = append(body, "")
	yes := bgFg(p.Good, "#0B140D").Bold(true).Render(" y  Confirm ")
	no := bgFg(p.Border, p.Text).Bold(true).Render(" esc  Cancel ")
	body = append(body, " "+yes+"   "+no)
	return a.box(a.confirmTitle, "", w, true, body, len(body))
}

// Detail (logs, help, device info) ------------------------------------------

func (a *App) detailBoxLines(mainW, mainH int) []string {
	p := a.palette()
	preferred := 88
	if a.detailDim {
		preferred = maxInt(88, mainW-2)
	}
	w := minInt(preferred, maxInt(28, mainW-2))
	bodyH := maxInt(3, mainH-a.boxChromeH()-2)
	lines := a.detailLines
	if len(lines) == 0 {
		lines = []string{a.styleMuted("Nothing to show.")}
	}
	maxScroll := maxInt(0, len(lines)-bodyH)
	scroll := clampInt(a.detailScroll, 0, maxScroll)
	a.detailScroll = scroll
	end := minInt(len(lines), scroll+bodyH)
	body := make([]string, 0, bodyH)
	for _, l := range lines[scroll:end] {
		if a.detailDim {
			body = append(body, fg(p.Muted).Render(truncASCII(l, a.boxInnerW(w), !a.cfg.UseUnicode)))
		} else {
			body = append(body, l)
		}
	}
	for len(body) < bodyH {
		body = append(body, "")
	}
	meta := ""
	if len(lines) > bodyH {
		meta = a.txt(fmt.Sprintf("%d–%d of %d", scroll+1, end, len(lines)))
	}
	return a.box(a.detailTitle, meta, w, true, body, bodyH)
}

// Help content ---------------------------------------------------------------

func (a *App) openHelp() {
	w := maxInt(24, a.overlayInnerWidth(90))
	var lines []string
	add := func(s string) { lines = append(lines, s) }
	para := func(s string) {
		for _, l := range wrapText(a.txt(s), w) {
			add(fg(a.palette().Text).Render(l))
		}
	}
	section := func(s string) {
		add(boldFG(a.palette().Primary).Render(a.txt(s)))
	}
	key := func(k, desc string) {
		k = a.txt(a.arrowsText(k))
		desc = a.txt(desc)
		kw := 20
		if w < 52 {
			kw = 12
		}
		row := "  " + boldFG(a.palette().Secondary).Render(padRight(k, kw)) + fg(a.palette().Text).Render(desc)
		add(row)
	}
	blank := func() { add("") }

	add(boldFG(a.palette().Primary).Render(a.txt("Tash — Help")))
	para("Tash is a keyboard-first dashboard for your machine, Docker, Tailscale, Tashnet peers and NAS, plugins and app catalog. Every panel adapts to the terminal size; all settings persist in config.json.")
	blank()

	section("GLOBAL KEYS")
	key("1 … 9 / 0", "Jump to the visible page with that number (numbers stay contiguous when modules are hidden)")
	key(a.cfg.Key("nav_next")+" / "+a.cfg.Key("nav_prev"), "Cycle through visible pages")
	key(a.cfg.Key("refresh"), "Refresh every collector right now")
	key(a.cfg.Key("theme"), "Cycle built-in and custom color themes")
	key(a.cfg.Key("alerts"), "Open alerts plus every service and listening port detail")
	key(a.cfg.Key("search"), "Open global search")
	key(a.cfg.Key("palette"), "Open the command palette")
	key(a.cfg.Key("help"), "Open this help")
	key(a.cfg.Key("quit")+" / Ctrl+C", "Quit Tash")
	para("Every key listed for a page below can be rebound in Settings → Key Bindings.")
	blank()

	section("DECK")
	para("Your customizable first page: live cards for System, Tailscale, Tashnet, Docker, Plugins, Quick Actions and Activity. Reorder, hide cards or hide whole modules in Settings. Auto-hide unused hides cards for software you have not installed.")
	key(a.cfg.Key("deck_catalog")+" / "+a.cfg.Key("deck_docker")+" / "+a.cfg.Key("deck_network")+" / "+a.cfg.Key("deck_map"), "Jump to Catalog, Docker, Network, Map")
	key(a.cfg.Key("deck_settings")+" / "+a.cfg.Key("deck_plugins"), "Jump to Settings, Plugins")
	blank()

	section("NETWORK — TAILSCALE & TASHNET")
	para("Tailscale devices are shown with their locations. Tashnet adds encrypted peer-to-peer connectivity for Tash itself: the agent runs on your Tailnet IP on port 47821 by default and every request is authenticated with a key derived from your shared network key. WireGuard encryption comes from Tailscale. Device details include the peer's location, live CPU, memory, load, uptime, storage and NAS usage, and remote NAS files can be browsed from the NAS page.")
	key("↑ / ↓ or j / k", "Move through tailnet devices")
	key(config.KeyLabel(a.cfg.Key("network_details")), "Device details, Tashnet agent, performance and storage")
	key(config.KeyLabel(a.cfg.Key("network_ping")), "Ping the selected device with tailscale ping")
	key(config.KeyLabel(a.cfg.Key("network_message")), "Send a message to the selected Tashnet peer")
	key(config.KeyLabel(a.cfg.Key("network_file")), "Send a file to the selected peer's inbox")
	key(config.KeyLabel(a.cfg.Key("network_tashnet_ping")), "Ping the selected Tashnet peer agent")
	key(config.KeyLabel(a.cfg.Key("network_ssh")), "Run a command on the selected peer (if allowed there)")
	key(config.KeyLabel(a.cfg.Key("network_agent")), "Start or stop the embedded Tashnet agent")
	key(config.KeyLabel(a.cfg.Key("network_newkey")), "Generate a new Tashnet network key (restarts agent)")
	key(config.KeyLabel(a.cfg.Key("network_key")), "Show the network key and joining instructions")
	key(config.KeyLabel(a.cfg.Key("network_catalog")), "Open the Catalog to install Tailscale or apps")
	blank()

	section("DOCKER")
	key(config.KeyLabel(a.cfg.Key("docker_prev_tab"))+" / "+config.KeyLabel(a.cfg.Key("docker_next_tab")), "Switch between Containers, Stacks and Images")
	key("↑ / ↓ or j / k", "Move through the list")
	key(config.KeyLabel(a.cfg.Key("docker_details")), "Details for the selected container, stack or image")
	key(config.KeyLabel(a.cfg.Key("docker_toggle")), "Start or stop the selected container")
	key(config.KeyLabel(a.cfg.Key("docker_restart")), "Restart the selected container")
	key(config.KeyLabel(a.cfg.Key("docker_logs")), "Show live logs for the selected container")
	key(config.KeyLabel(a.cfg.Key("docker_remove")), "Remove the selected container or image (asks first)")
	key(config.KeyLabel(a.cfg.Key("docker_catalog")), "Open the Catalog to install Docker or apps")
	blank()

	section("CATALOG")
	para("Install curated apps with one key. Docker apps run from a generated Compose stack with data under Tash's data folder. System apps such as Tailscale and Docker use the native package manager for your platform.")
	key(config.KeyLabel(a.cfg.Key("catalog_search")), "Search the catalog")
	key(config.KeyLabel(a.cfg.Key("catalog_prev_category"))+" / "+config.KeyLabel(a.cfg.Key("catalog_next_category")), "Previous / next category")
	key("↑ / ↓ or j / k", "Move through apps")
	key(config.KeyLabel(a.cfg.Key("catalog_details")), "Full details, notes and Compose preview")
	key(config.KeyLabel(a.cfg.Key("catalog_install")), "Install the selected app")
	key(config.KeyLabel(a.cfg.Key("catalog_uninstall")), "Uninstall the selected app (keeps app data)")
	key(config.KeyLabel(a.cfg.Key("catalog_open")), "Open its web UI or homepage in the browser")
	blank()

	section("MAP")
	para("An offline zoomable world map showing device locations. Locations resolve from manual config overrides, then Tailscale shared locations, then the nearest DERP relay. Relays and labels can be toggled.")
	key("Arrows / h j k l", "Pan the map")
	key(config.KeyLabel(a.cfg.Key("map_zoom_in"))+" / "+config.KeyLabel(a.cfg.Key("map_zoom_out")), "Zoom in and out")
	key(config.KeyLabel(a.cfg.Key("map_fit")), "Auto-fit the view around all devices")
	key(config.KeyLabel(a.cfg.Key("map_relays")), "Toggle DERP relays on the map")
	key(config.KeyLabel(a.cfg.Key("map_labels")), "Toggle labels")
	key(config.KeyLabel(a.cfg.Key("map_next"))+" / "+config.KeyLabel(a.cfg.Key("map_prev")), "Select next / previous point")
	key(config.KeyLabel(a.cfg.Key("map_details")), "Details for the selected point")
	blank()

	section("NAS — SHARED STORAGE")
	para("The NAS page is Tashnet's shared storage space. Every device with your network key can browse, upload, download and manage files in each other's NAS folder over the encrypted tailnet. Space is allocation-limited and starts at 10 GiB.")
	key("↑ / ↓ or j / k", "Move through files and folders")
	key("Enter", "Open a folder, preview a file, or download it")
	key("Backspace / ←", "Go up one folder")
	key(config.KeyLabel(a.cfg.Key("nas_upload"))+" / "+config.KeyLabel(a.cfg.Key("nas_newdir")), "Upload a local file / create a folder")
	key(config.KeyLabel(a.cfg.Key("nas_open")), "Open or preview the selected file locally")
	key(config.KeyLabel(a.cfg.Key("nas_download")), "Download the selected file to Downloads/TashNAS")
	key(config.KeyLabel(a.cfg.Key("nas_delete")), "Delete the selected file or folder (asks first)")
	key(config.KeyLabel(a.cfg.Key("nas_device")), "Cycle between the local NAS and peer devices")
	key(config.KeyLabel(a.cfg.Key("nas_toggle")), "Enable or disable sharing this device's NAS")
	key(config.KeyLabel(a.cfg.Key("nas_quota")), "Change the NAS space allocation")
	key(config.KeyLabel(a.cfg.Key("nas_backup")), "Archive the NAS with a SHA-256 manifest")
	key(config.KeyLabel(a.cfg.Key("nas_verify")), "Scan the local NAS for interrupted uploads and checksum changes")
	key(config.KeyLabel(a.cfg.Key("nas_website")), "Upload the NAS summary to your Tash website account")
	blank()

	section("PLUGINS")
	para("Any executable or script in a folder under the plugins directory with a plugin.json manifest becomes a widget. Scripts receive JSON on stdin and return widget JSON on stdout.")
	key("Space / "+config.KeyLabel(a.cfg.Key("plugins_toggle")), "Enable or disable the selected plugin")
	key(config.KeyLabel(a.cfg.Key("plugins_run")), "Run the selected plugin now")
	key(config.KeyLabel(a.cfg.Key("plugins_sample")), "Create the sample plugin in the plugins folder")
	key(config.KeyLabel(a.cfg.Key("plugins_reload")), "Reload local plugins or refresh the plugin catalog")
	key(config.KeyLabel(a.cfg.Key("plugins_remove")), "Remove the selected local plugin")
	key(config.KeyLabel(a.cfg.Key("plugins_catalog"))+" / "+config.KeyLabel(a.cfg.Key("plugins_catalog_back")), "Open the plugin catalog / return to local plugins")
	key(config.KeyLabel(a.cfg.Key("plugins_catalog_install"))+" / "+config.KeyLabel(a.cfg.Key("plugins_catalog_remove")), "In the plugin catalog: install or update / remove the selected plugin")
	key(config.KeyLabel(a.cfg.Key("plugins_details")), "Plugin details and recent output")
	key(config.KeyLabel(a.cfg.Key("plugin_module_run")), "On a plugin module page: run the plugin now")
	key(config.KeyLabel(a.cfg.Key("plugin_module_tab_prev"))+" / "+config.KeyLabel(a.cfg.Key("plugin_module_tab_next")), "On a plugin module page: switch tabs")
	key(config.KeyLabel(a.cfg.Key("plugin_module_back")), "On a plugin module page: return to Plugins")
	blank()

	section("ABOUT")
	key(config.KeyLabel(a.cfg.Key("about_website")), "Open the Tash website")
	key(config.KeyLabel(a.cfg.Key("about_source")), "Open the website source")
	key(config.KeyLabel(a.cfg.Key("about_docs")), "Open the documentation")
	key(config.KeyLabel(a.cfg.Key("about_issues")), "Open the issue tracker")
	key(config.KeyLabel(a.cfg.Key("about_terms")), "Open the Terms & Conditions")
	key(config.KeyLabel(a.cfg.Key("about_logo")), "Toggle the full-screen Logo view")
	blank()

	section("SETTINGS & CUSTOMIZATION")
	key("↑ / ↓ or j / k", "Move between settings")
	key("← / → or enter", "Change a value: toggle, cycle themes, adjust numbers, run actions")
	key("Space", "Toggle a setting")
	key(config.KeyLabel(a.cfg.Key("settings_card_up"))+" / "+config.KeyLabel(a.cfg.Key("settings_card_down")), "Move the selected Deck card up or down")
	para("Settings cover themes plus the true-color theme editor, resolution scale (75%–200% layout scaling like Windows display scaling), compact layout, borders, gradients, header hostname and footer hints. The Display section changes the Deck's disk view (C: only, D: only, both combined, both separate) and toggles the GPU meter, sparklines and network rates. Privacy mode blurs sensitive fields per category, and Plugins exposes the restricted-environment toggle.")
	para("Theme Editor: run :theme editor or choose Custom theme editor in Settings. Arrows / h j k l move hue and saturation on the color wheel, - / + adjust brightness, Tab switches to 8-bit RGB channel editing (every one of the 16.7M accents is reachable), s / [ ] or 1-6 choose the palette slot (primary, secondary, accent, good, warn, bad), Enter names and exports the theme to the themes folder as JSON, and Esc cancels. Non-primary slots that differ from the palette derived from primary are saved as colors overrides in the theme JSON; slots left at their derived color keep following primary.")
	para("Gradient Editor: choose Gradient colors in Settings or run :gradient editor. Start and End stops are edited with the same hue-saturation color wheel, brightness, Tab RGB channel controls and live preview; s / [ ] or 1-2 switch stops, r resets to the active theme's colors, Enter applies and saves gradient_from and gradient_to in config.json, and Esc cancels without changing the gradient.")
	blank()

	section("PRIVACY MODE")
	para("Privacy mode masks sensitive values across every page, overlay and detail view and shows a PRIVATE badge in the header. Run :privacy to toggle it quickly, or choose which categories to blur in Settings: emails, hostnames, locations, IP addresses, file paths, network names, file names and plugin details.")
	blank()

	section("FILES & CUSTOMIZATION")
	para("Config: " + a.configPathForHelp())
	para("Data / Compose stacks: " + a.cfg.DataDir() + "  ·  " + a.cfg.StacksDir())
	para("Plugins: " + a.cfg.PluginDir() + "  ·  Inbox: " + a.cfg.InboxDir() + "  ·  NAS: " + a.cfg.NASDir())
	themesLine := "Themes: " + strings.Join(ThemeNames(), ", ") + " (built-in and custom)."
	if dir, err := config.ThemesDir(); err == nil {
		themesLine += " Themes folder: " + dir + "."
	}
	para(themesLine)
	para("Toggle Unicode or borders for older terminals. Config is JSON and can be edited by hand.")
	blank()

	section("ABOUT TASH")
	para(version.Full())
	para("Owned and operated by " + version.Company + ". Creators: " + version.CreatorsLine() + ".")
	para(version.Copyright + " Licensed under the " + version.LicenseName + " (" + version.License + "). Use is subject to the Tash Terms & Conditions v" + version.TermsVer + ".")
	add(fg(a.palette().Muted).Render(a.sym("Tip: ", "Tip: ") + "Press esc to close this help. Use : for the command palette."))
	a.openDetail("Help", lines)
}

func (a *App) configPathForHelp() string {
	if a.cfgPath != "" {
		return a.cfgPath
	}
	return "config.json (default Tash config folder)"
}
