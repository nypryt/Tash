package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/plugins"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/update"
)

type settingKind int

const (
	setSection settingKind = iota
	setToggle
	setChoice
	setNumber
	setText
	setAction
)

type settingItem struct {
	group  string
	kind   settingKind
	id     string
	label  string
	desc   string
	value  string
	status string
	hint   string
}

var refreshPresets = []int{2, 3, 5, 10, 15, 30, 60, 120, 300}

func boolLabel(v bool) string {
	if v {
		return "On"
	}
	return "Off"
}

func boolStatus(v bool) string {
	if v {
		return "ok"
	}
	return "muted"
}

func deckCardShown(c config.Config, id string) bool {
	switch id {
	case "status":
		return c.Deck.ShowStatus
	case "system":
		return c.Deck.ShowSystem
	case "tailscale":
		return c.Deck.ShowTailscale
	case "tashnet":
		return c.Deck.ShowTashnet
	case "docker":
		return c.Deck.ShowDocker
	case "pihole":
		return c.Deck.ShowPiHole
	case "plugins":
		return c.Deck.ShowPlugins
	case "quick":
		return c.Deck.ShowQuickActions
	case "activity":
		return c.Deck.ShowActivity
	}
	return false
}

func setDeckCardShown(c *config.Config, id string, v bool) {
	switch id {
	case "status":
		c.Deck.ShowStatus = v
	case "system":
		c.Deck.ShowSystem = v
	case "tailscale":
		c.Deck.ShowTailscale = v
	case "tashnet":
		c.Deck.ShowTashnet = v
	case "docker":
		c.Deck.ShowDocker = v
	case "pihole":
		c.Deck.ShowPiHole = v
	case "plugins":
		c.Deck.ShowPlugins = v
	case "quick":
		c.Deck.ShowQuickActions = v
	case "activity":
		c.Deck.ShowActivity = v
	}
}

func deckCardDescription(id string) string {
	switch id {
	case "status":
		return "At-a-glance overview: alerts, IP addresses, listening ports, services (Tailscale, Docker, Pi-hole, Tashnet, NAS, web terminal) and connected devices."
	case "system":
		return "CPU, memory, disk usage, live network throughput, load average and uptime."
	case "tailscale":
		return "Tailnet state, online peers, exit nodes and relay summary."
	case "tashnet":
		return "Local agent state, network ID, nearby Tashnet peers and recent messages."
	case "docker":
		return "Engine status, running containers, images, stacks and quick tips."
	case "pihole":
		return "DNS blocking state, blocked percentage, top queried domains and recent queries."
	case "plugins":
		return "Widgets returned by your enabled plugins, with sparklines and status dots."
	case "quick":
		return "One-key shortcuts to Catalog, Docker, Network, Map, Plugins and Settings."
	case "activity":
		return "A merged timeline of Tashnet messages, plugin runs, container changes and notices."
	}
	return ""
}

func (a *App) tashnetKeyDisplay() (string, string) {
	key := strings.TrimSpace(a.cfg.Tashnet.Key)
	if key == "" && a.demo && a.snap.Tashnet.KeySet {
		id := a.snap.Tashnet.NetworkID
		if id == "" {
			id = "demo"
		}
		return "set · " + id, "ok"
	}
	if key == "" {
		return "not set", "warn"
	}
	return "set · " + tashnet.NetworkID(key), "ok"
}

func (a *App) settingItems() []settingItem {
	c := a.cfg
	var rows []settingItem
	add := func(it settingItem) {
		if it.hint == "" {
			switch it.kind {
			case setToggle:
				it.hint = "space / enter toggle"
			case setChoice:
				it.hint = "← / → change · enter next"
			case setNumber:
				it.hint = "← / → adjust"
			case setText:
				it.hint = "enter edit"
			case setAction:
				it.hint = "enter run"
			}
		}
		rows = append(rows, it)
	}
	section := func(title string) {
		rows = append(rows, settingItem{kind: setSection, label: title, group: title})
	}
	cardLabel := func() string {
		// labels are filled by add() callers; helper keeps group consistent
		return "Deck Cards"
	}
	_ = cardLabel

	// Appearance -------------------------------------------------------------
	section("Appearance")
	add(settingItem{kind: setChoice, id: "theme", label: "Theme", value: titleCase(c.Theme),
		desc: "Built-in or custom color theme for every panel, gauge, map cell and overlay. Press t anywhere to cycle themes. Built-ins include the animated rainbow theme — VERY COOL! Custom themes live in the themes folder as JSON files.",
		hint: "← / → preview · t cycles anywhere"})
	add(settingItem{kind: setAction, id: "theme_editor", label: "Custom theme editor", value: "Open",
		desc: "Open the true-color theme editor: pick any hue and saturation on the color wheel, adjust brightness, or edit 8-bit RGB channels directly for any of the 16.7 million accent colors. Enter saves the theme as a JSON file in the themes folder and applies it immediately."})
	add(settingItem{kind: setAction, id: "themes_folder", label: "Custom themes folder", value: "Open",
		desc: "Open the folder containing your exported custom theme JSON files. Each file stores a name, accent color and optional per-slot overrides. Built-in names are reserved."})
	add(settingItem{kind: setChoice, id: "ui_scale", label: "Resolution scale", value: fmt.Sprintf("%d%%", a.uiScale()),
		desc: "Scale the interface layout like display scaling in Windows: 75%, 80%, 90%, 100%, 110%, 120%, 125%, 150%, 175% and 200%. Higher values widen the navigation sidebar and add panel padding and breathing room; lower values tighten the layout so more content fits. Terminal font size is controlled by your terminal, not Tash.",
		hint: "← / → 75% … 200%"})
	add(settingItem{kind: setToggle, id: "compact", label: "Compact layout", value: boolLabel(c.Compact), status: boolStatus(c.Compact),
		desc: "Removes padding inside panel borders so tables and cards fit more rows in small terminals."})
	add(settingItem{kind: setToggle, id: "unicode", label: "Unicode symbols", value: boolLabel(c.UseUnicode), status: boolStatus(c.UseUnicode),
		desc: "Draws boxes, icons, gauges and the map with Unicode glyphs. Turn off for plain ASCII on old terminals, serial consoles or bitmap fonts."})
	add(settingItem{kind: setToggle, id: "borders", label: "Panel borders", value: boolLabel(c.ShowBorders), status: boolStatus(c.ShowBorders),
		desc: "Draws titled borders around panels. Turn off for a flat layout that reclaims two rows per panel."})
	add(settingItem{kind: setToggle, id: "clock", label: "Header clock", value: boolLabel(c.ShowClock), status: boolStatus(c.ShowClock),
		desc: "Shows the time and date on the right side of the header."})
	add(settingItem{kind: setChoice, id: "clock_format", label: "Clock format", value: c.ClockFormat,
		desc: "Layout of the header clock (Go time layout). Built-in presets include seconds, 12/24 hour time and a full date.",
		hint: "← / → pick a format"})
	tzVal := "System"
	if c.ClockTimezone != "" {
		tzVal = c.ClockTimezone
	}
	add(settingItem{kind: setText, id: "clock_timezone", label: "Clock timezone", value: tzVal,
		desc: "IANA timezone name for the header clock, for example Europe/Stockholm, America/New_York or UTC. Leave empty (or type system) to use this computer's local time.",
		hint: "enter timezone or blank for system"})
	add(settingItem{kind: setToggle, id: "gradient", label: "Gradient accents", value: boolLabel(c.ShowGradient), status: boolStatus(c.ShowGradient),
		desc: "Blend between theme colors on the header wordmark, About banner and Terms header. Turn off for flat, single-color accents."})
	add(settingItem{kind: setAction, id: "gradient_editor", label: "Gradient colors", value: "Open",
		desc: "Customize the Tash gradient with a live preview, hue-saturation color wheel and 8-bit RGB editing. Enter applies and saves the Start and End stops to config.json; press r inside the editor to reset to the active theme's colors. Current: " + a.gradientSummary()})
	add(settingItem{kind: setToggle, id: "show_host", label: "Header hostname", value: boolLabel(c.ShowHost), status: boolStatus(c.ShowHost),
		desc: "Show this computer's hostname on the right side of the header when the terminal is wide enough."})
	add(settingItem{kind: setToggle, id: "footer_hints", label: "Footer key hints", value: boolLabel(c.ShowFooterHints), status: boolStatus(c.ShowFooterHints),
		desc: "Show context-sensitive keyboard hints along the bottom of the screen. Turn off to reclaim the footer row; toasts still appear in its place."})
	add(settingItem{kind: setChoice, id: "nav_pos", label: "Navigation bar", value: titleCase(c.Nav.Position),
		desc: "Where the page navigation sits: left or right sidebar, or a strip along the top or bottom. Page numbers renumber to stay contiguous when modules are hidden.",
		hint: "← / → left / right / top / bottom"})
	add(settingItem{kind: setToggle, id: "animations", label: "Animations", value: boolLabel(c.Animations), status: boolStatus(c.Animations),
		desc: "Animate spinners while Tash is refreshing, installing or running a plugin. Turn off for a completely still dashboard."})
	add(settingItem{kind: setNumber, id: "refresh", label: "Background refresh", value: fmt.Sprintf("%ds", c.RefreshSeconds),
		desc: "How often live data is collected in the background. Press r on any page to refresh immediately.",
		hint: "← / → pick 2s … 5m"})
	add(settingItem{kind: setToggle, id: "autohide", label: "Auto-hide unused cards", value: boolLabel(c.AutoHideUnused), status: boolStatus(c.AutoHideUnused),
		desc: "Hides Deck cards for software that is not installed or configured: Docker, Tailscale, Tashnet and Plugins."})

	// Display / System card --------------------------------------------------
	section("Display")
	add(settingItem{kind: setChoice, id: "disk_mode", label: "Disk display", value: config.DiskModeLabel(c.Display.DiskMode),
		desc: "Which drives the System card shows. C: only shows the first drive (C: on Windows), D: only shows the second drive (D:), Both combined adds C: and D: into one usage meter, and Both separate draws one meter for each drive. Other drives and non-Windows mounts fall back gracefully.",
		hint: "← / → C: only · D: only · combined · separate"})
	add(settingItem{kind: setToggle, id: "display_gpu", label: "GPU meter", value: boolLabel(c.Display.ShowGPU), status: boolStatus(c.Display.ShowGPU),
		desc: "Show a GPU utilization meter directly under the CPU meter on the Deck System card, with VRAM usage when the driver reports it. Missing GPUs or tools are shown gracefully and never break the snapshot."})
	add(settingItem{kind: setToggle, id: "display_sparklines", label: "Sparklines", value: boolLabel(c.Display.ShowSparklines), status: boolStatus(c.Display.ShowSparklines),
		desc: "Draw compact history sparklines next to CPU, GPU, memory, disk and network readings on the Deck."})
	add(settingItem{kind: setToggle, id: "display_net_rates", label: "Network rates", value: boolLabel(c.Display.ShowNetRates), status: boolStatus(c.Display.ShowNetRates),
		desc: "Show live receive and transmit rates on the System card. Total bytes are still shown when rates are hidden."})

	// Modules ----------------------------------------------------------------
	section("Modules")
	add(settingItem{kind: setToggle, id: "mod_tailscale", label: "Tailscale", value: boolLabel(c.Modules.Tailscale), status: boolStatus(c.Modules.Tailscale),
		desc: "Tailnet devices, relays, pings and device locations. Also powers the Map page and Tashnet transport."})
	add(settingItem{kind: setToggle, id: "mod_tashnet", label: "Tashnet", value: boolLabel(c.Modules.Tashnet), status: boolStatus(c.Modules.Tashnet),
		desc: "Encrypted device-to-device messages, file drops and peer status between Tash instances that share a network key."})
	add(settingItem{kind: setToggle, id: "mod_docker", label: "Docker", value: boolLabel(c.Modules.Docker), status: boolStatus(c.Modules.Docker),
		desc: "Containers, stacks, images and the Compose-based app installer."})
	add(settingItem{kind: setToggle, id: "mod_catalog", label: "App Catalog", value: boolLabel(c.Modules.Catalog), status: boolStatus(c.Modules.Catalog),
		desc: "The embedded catalog of 42 self-hosted apps with curated Compose templates and native install plans."})
	add(settingItem{kind: setToggle, id: "mod_plugins", label: "Plugins", value: boolLabel(c.Modules.Plugins), status: boolStatus(c.Modules.Plugins),
		desc: "Custom widgets from scripts in your plugins folder, shown on the Deck and on the Plugins page."})
	add(settingItem{kind: setToggle, id: "mod_map", label: "Device Map", value: boolLabel(c.Modules.Map), status: boolStatus(c.Modules.Map),
		desc: "Offline zoomable world map with device locations and DERP relays. Also requires the Tailscale module."})
	add(settingItem{kind: setToggle, id: "mod_nas", label: "NAS", value: boolLabel(c.Modules.NAS), status: boolStatus(c.Modules.NAS),
		desc: "The Tashnet NAS page: shared storage space, local and peer folders, uploads, downloads and the space allocation."})
	add(settingItem{kind: setToggle, id: "mod_pihole", label: "Pi-hole", value: boolLabel(c.Modules.PiHole), status: boolStatus(c.Modules.PiHole),
		desc: "The Pi-hole page: DNS blocking stats, query counters and blocking toggle for a Pi-hole v5 or v6 server."})

	// Deck cards -------------------------------------------------------------
	section("Deck Cards")
	for _, id := range c.Deck.Order {
		if _, _, ok := parseExtensionCardID(id); ok {
			continue
		}
		shown := deckCardShown(c, id)
		hint := "space toggle · K / J move up / down"
		if id == "tailscale" && !c.Modules.Tailscale {
			hint = "module hidden · K / J move up / down"
		}
		label := deckCardTitle(id)
		if n := strings.TrimSpace(a.pluginExtensions().ModuleRenames["deck"]); n != "" {
			_ = n
		}
		add(settingItem{kind: setToggle, id: "card_" + id, label: label, value: boolLabel(shown), status: boolStatus(shown),
			desc: deckCardDescription(id) + " Use K and J to move this card earlier or later on the Deck.",
			hint: hint})
	}
	for _, card := range a.pluginExtensions().Cards {
		id := extensionCardID(card.PluginID, card.ID)
		shown := !plugins.CardHidden(c, card.PluginID, card.ID)
		desc := card.Description
		if desc == "" {
			desc = "Custom Deck card."
		}
		add(settingItem{kind: setToggle, id: "card_" + id, label: card.Title, value: boolLabel(shown), status: boolStatus(shown),
			desc: desc, hint: "space toggle"})
	}

	// Map --------------------------------------------------------------------
	section("Device Map")
	add(settingItem{kind: setToggle, id: "map_relays", label: "Show DERP relays", value: boolLabel(c.Map.ShowRelays), status: boolStatus(c.Map.ShowRelays),
		desc: "Plot Tailscale DERP relay servers on the map. Press g on the Map page to toggle this quickly."})
	add(settingItem{kind: setToggle, id: "map_labels", label: "Show labels", value: boolLabel(c.Map.ShowLabels), status: boolStatus(c.Map.ShowLabels),
		desc: "Draw host and relay names next to markers. Press L on the Map page to toggle this quickly."})
	add(settingItem{kind: setToggle, id: "map_grid", label: "Show lat/lon grid", value: boolLabel(c.Map.ShowGrid), status: boolStatus(c.Map.ShowGrid),
		desc: "Draw faint latitude and longitude guide dots over the ocean."})
	add(settingItem{kind: setToggle, id: "map_autofit", label: "Auto-fit view", value: boolLabel(c.Map.AutoFit), status: boolStatus(c.Map.AutoFit),
		desc: "Automatically reframe the map around located devices when the terminal is resized or locations change. Panning or zooming manually pauses auto-fit until you press a."})

	// Network ----------------------------------------------------------------
	section("Network")
	add(settingItem{kind: setNumber, id: "net_probe", label: "Probe timeout", value: fmt.Sprintf("%d ms", c.Network.ProbeTimeoutMS),
		desc: "How long Tash waits for a Tashnet agent health probe before giving up."})
	add(settingItem{kind: setNumber, id: "net_ttl", label: "Discovery TTL", value: fmt.Sprintf("%ds", c.Network.DiscoveryTTLSeconds),
		desc: "Cached peer discoveries are kept for this long. Lower values find new devices sooner, higher values reduce network chatter."})
	add(settingItem{kind: setNumber, id: "net_ping", label: "Ping timeout", value: fmt.Sprintf("%ds", c.Network.PingTimeoutSeconds),
		desc: "Maximum time for tailscale ping when probing a device from the Network page."})
	webVal, webSt := "stopped", "muted"
	if a.demo {
		webVal, webSt = "simulated", "muted"
	} else if a.webterm != nil && a.webterm.Running() {
		webVal, webSt = "running", "ok"
	} else if a.webterm != nil && a.webterm.Busy() {
		webVal, webSt = "starting…", "warn"
	}
	webDesc := fmt.Sprintf("Browser terminal served over Tailscale by default on port %d using xterm.js, with keyboard and phone-friendly touch keys (Ctrl, Alt, Esc, Tab, arrows, Paste). Starting binds this machine's Tailscale IPv4 address and shows a private token URL; the server stops when Tash exits. Port and bind address persist in config.json as web_term.port and web_term.addr; `tash webterm` starts it from the CLI.", c.WebTerm.Port)
	add(settingItem{kind: setAction, id: "webterm", label: "Web terminal", value: webVal, status: webSt,
		desc: webDesc, hint: "enter start / stop"})

	// Tashnet ----------------------------------------------------------------
	section("Tashnet")
	keyVal, keySt := a.tashnetKeyDisplay()
	add(settingItem{kind: setText, id: "tashnet_key", label: "Network key", value: keyVal, status: keySt,
		desc: "Shared secret that defines your private Tashnet. Every device with the same key can discover and message each other. The key is stored only in your local config file.",
		hint: "enter paste key"})
	add(settingItem{kind: setText, id: "tashnet_name", label: "Device name", value: c.Tashnet.Name,
		desc: "Name announced to other Tashnet peers and attached to messages you send.",
		hint: "enter rename"})
	portDesc := "TCP port the local Tashnet agent listens on. All peers use the same port for discovery and API calls (default 47821)."
	add(settingItem{kind: setText, id: "tashnet_port", label: "Agent port", value: fmt.Sprintf("%d", c.Tashnet.Port),
		desc: portDesc, hint: "enter change 1024–65535"})
	add(settingItem{kind: setToggle, id: "tashnet_discover", label: "Auto-discover peers", value: boolLabel(c.Tashnet.AutoDiscover), status: boolStatus(c.Tashnet.AutoDiscover),
		desc: "Listen for and probe Tashnet agents on the tailnet during refresh. When off, peers are not discovered automatically."})
	add(settingItem{kind: setToggle, id: "tashnet_location", label: "Share location", value: boolLabel(!c.Tashnet.HideLocation), status: boolStatus(!c.Tashnet.HideLocation),
		desc: "Share this device's saved location with Tashnet peers. Turn off to keep the location private; peers will show it as hidden."})
	add(settingItem{kind: setToggle, id: "tashnet_ssh", label: "Allow SSH from peers", value: boolLabel(c.Tashnet.AllowSSH), status: boolStatus(c.Tashnet.AllowSSH),
		desc: "Opt in to letting same-network Tashnet peers run shell commands on this device over the encrypted tailnet. Off by default; turning it on restarts the local agent."})
	agentVal, agentSt := "stopped", "warn"
	if a.demo {
		if a.snap.Tashnet.AgentRunning {
			agentVal, agentSt = "running", "ok"
		}
	} else if a.agent != nil && a.agent.Running() {
		agentVal, agentSt = "running", "ok"
	}
	agentDesc := "The embedded agent serves hello, stats, message and file endpoints on your Tailscale IP. It is authenticated with a token derived from the network key; Tailscale's WireGuard tunnels provide encryption."
	if a.demo {
		agentDesc += " Agent control is simulated in demo mode."
	}
	add(settingItem{kind: setAction, id: "tashnet_agent", label: "Local agent", value: agentVal, status: agentSt,
		desc: agentDesc, hint: "enter start / stop"})
	add(settingItem{kind: setAction, id: "new_key", label: "Generate network key", value: "Generate",
		desc: "Create a fresh random network key (tsk_ + 32 random bytes). Every other device must be updated with the new key before it can reconnect."})
	add(settingItem{kind: setAction, id: "view_key", label: "Show key & join steps", value: "View",
		desc: "Show the current network key, its public network ID and step-by-step instructions for joining another device."})

	// Pi-hole ----------------------------------------------------------------
	section("Pi-hole")
	phURL := c.PiHole.URL
	if phURL == "" {
		phURL = "not set"
	}
	add(settingItem{kind: setText, id: "pihole_url", label: "Pi-hole URL", value: phURL,
		desc: "Web address of your Pi-hole server, for example http://pi.hole or http://192.168.1.10:8089. The Pi-hole page reads DNS statistics and blocking controls from this server.",
		hint: "enter URL"})
	phToken := "not set"
	if strings.TrimSpace(c.PiHole.APIToken) != "" {
		phToken = "set"
	}
	add(settingItem{kind: setText, id: "pihole_token", label: "API token (v5)", value: phToken,
		desc: "Legacy Pi-hole v5 API token (shown in Pi-hole Settings → API/Web interface). Stored only in your local config file and never displayed again. Leave empty in the prompt to clear.",
		hint: "enter token · blank clears"})
	phPass := "not set"
	if strings.TrimSpace(c.PiHole.Password) != "" {
		phPass = "set"
	}
	add(settingItem{kind: setText, id: "pihole_password", label: "Password (v6)", value: phPass,
		desc: "Pi-hole v6 admin or app password used to create a short-lived API session. Stored only in your local config file and never displayed again. Leave empty in the prompt to clear.",
		hint: "enter password · blank clears"})
	add(settingItem{kind: setNumber, id: "pihole_timeout", label: "Pi-hole timeout", value: fmt.Sprintf("%ds", c.PiHole.TimeoutSeconds),
		desc: "How long Tash waits for Pi-hole API requests before showing the server as unreachable."})

	// Privacy ----------------------------------------------------------------
	section("Privacy")
	add(settingItem{kind: setToggle, id: "privacy_enabled", label: "Privacy mode", value: boolLabel(c.Privacy.Enabled), status: boolStatus(c.Privacy.Enabled),
		desc: "Blur sensitive values across every page, overlay and detail view so the screen is safe to share or stream. A PRIVATE badge appears in the header while active. Choose exactly which categories are blurred below.",
		hint: "space toggle · : privacy also toggles"})
	add(settingItem{kind: setToggle, id: "privacy_email", label: "Blur emails", value: boolLabel(c.Privacy.Email), status: boolStatus(c.Privacy.Email),
		desc: "Mask email addresses (for example owner or account emails) wherever they appear."})
	add(settingItem{kind: setToggle, id: "privacy_hostnames", label: "Blur hostnames", value: boolLabel(c.Privacy.Hostnames), status: boolStatus(c.Privacy.Hostnames),
		desc: "Mask local and remote machine hostnames, device names and node names."})
	add(settingItem{kind: setToggle, id: "privacy_locations", label: "Blur locations", value: boolLabel(c.Privacy.Locations), status: boolStatus(c.Privacy.Locations),
		desc: "Mask city, region, country and relay locations shown on the Map, Network and Deck pages."})
	add(settingItem{kind: setToggle, id: "privacy_ips", label: "Blur IP addresses", value: boolLabel(c.Privacy.IPs), status: boolStatus(c.Privacy.IPs),
		desc: "Mask IPv4 and IPv6 addresses, including Tailscale and Tashnet peer addresses."})
	add(settingItem{kind: setToggle, id: "privacy_paths", label: "Blur file paths", value: boolLabel(c.Privacy.Paths), status: boolStatus(c.Privacy.Paths),
		desc: "Mask filesystem paths such as config, data, plugins and NAS folders, including Windows drive paths and home directories."})
	add(settingItem{kind: setToggle, id: "privacy_network", label: "Blur network names", value: boolLabel(c.Privacy.Network), status: boolStatus(c.Privacy.Network),
		desc: "Mask network names, tailnet identifiers and shared Tashnet key or network IDs."})
	add(settingItem{kind: setToggle, id: "privacy_files", label: "Blur file names", value: boolLabel(c.Privacy.Files), status: boolStatus(c.Privacy.Files),
		desc: "Mask file and folder names in the NAS browser, transfer lists and file-related details."})
	add(settingItem{kind: setToggle, id: "privacy_plugins", label: "Blur plugin details", value: boolLabel(c.Privacy.Plugins), status: boolStatus(c.Privacy.Plugins),
		desc: "Mask plugin names, descriptions and widget output on the Plugins page and Deck."})

	// Plugins ----------------------------------------------------------------
	section("Plugins")
	add(settingItem{kind: setToggle, id: "plugins_auto", label: "Auto-run plugins", value: boolLabel(c.Plugins.AutoRun), status: boolStatus(c.Plugins.AutoRun),
		desc: "Run enabled plugins automatically on their interval during refresh. When off, plugins only run when you press o."})
	add(settingItem{kind: setNumber, id: "plugins_timeout", label: "Plugin timeout", value: fmt.Sprintf("%ds", c.Plugins.TimeoutSeconds),
		desc: "Default timeout for plugins whose manifest does not set one. A plugin that runs too long is stopped and marked failed."})
	add(settingItem{kind: setToggle, id: "plugins_inherit_env", label: "Inherit host environment", value: boolLabel(c.Plugins.InheritEnv), status: boolStatus(c.Plugins.InheritEnv),
		desc: "Off by default: plugins receive a restricted allowlisted environment (PATH, HOME, temp folders, TASH_* variables and manifest env values) so host secrets and tokens are not exposed. Turn On only for trusted plugins that genuinely need the full host environment."})
	dirVal := "default"
	if strings.TrimSpace(c.Plugins.Directory) != "" {
		dirVal = "custom"
	}
	add(settingItem{kind: setText, id: "plugins_dir", label: "Plugins folder", value: dirVal,
		desc: "Folder that holds one sub-folder per plugin, each with a plugin.json manifest. Currently: " + c.PluginDir() + ". Leave empty in the prompt to restore the default.",
		hint: "enter set folder"})
	add(settingItem{kind: setAction, id: "plugins_sample", label: "Create sample plugin", value: "Create",
		desc: "Write a working starter plugin into the plugins folder. It displays the current time and is a safe template to copy for your own widgets."})
	add(settingItem{kind: setAction, id: "plugins_reload", label: "Rescan plugins", value: "Rescan",
		desc: "Re-read the plugins folder and refresh manifests and entry points. Do this after adding or editing a plugin."})
	add(settingItem{kind: setAction, id: "plugins_open", label: "Open plugins folder", value: "Open",
		desc: "Open the plugins folder in your system file manager."})

	// Settings contributed by enabled plugins. Values live in plugin_config.
	if ext := a.pluginExtensions(); len(ext.Settings) > 0 {
		section("Plugin Settings")
		for _, s := range ext.Settings {
			id := pluginSettingID(s.PluginID, s.ID)
			desc := s.Description
			if desc == "" {
				desc = "Custom setting."
			}
			switch s.Type {
			case "bool":
				b, _ := s.Value.(bool)
				add(settingItem{kind: setToggle, id: id, label: s.Name, value: boolLabel(b), status: boolStatus(b), desc: desc})
			case "choice":
				val, _ := s.Value.(string)
				add(settingItem{kind: setChoice, id: id, label: s.Name, value: val, desc: desc, hint: "← / → change"})
			case "number":
				add(settingItem{kind: setNumber, id: id, label: s.Name, value: formatPluginSettingValue(s.Value), desc: desc})
			case "password":
				val := "not set"
				if str, _ := s.Value.(string); str != "" {
					val = "set"
				}
				add(settingItem{kind: setText, id: id, label: s.Name, value: val, desc: desc, hint: "enter replace"})
			default:
				add(settingItem{kind: setText, id: id, label: s.Name, value: formatPluginSettingValue(s.Value), desc: desc, hint: "enter edit"})
			}
		}
	}

	// Keys -------------------------------------------------------------------
	section("Key Bindings")
	for _, ka := range config.KeyActions {
		add(settingItem{kind: setText, id: "key_" + ka.ID, label: ka.Label, value: config.KeyLabel(c.Key(ka.ID)),
			desc: ka.Desc + " Press enter and type a single key, or a key name such as space, esc, tab, enter, backspace or ctrl+k.",
			hint: "enter rebind"})
	}

	// Updates ----------------------------------------------------------------
	section("Updates")
	betaDesc := "Use the preview branch on GitHub instead of the stable main branch for update checks and self-installs."
	if c.BetaRelease {
		betaDesc += " Warning: beta builds could have very bad issues, unfinished work, or break or corrupt your data."
	}
	add(settingItem{kind: setToggle, id: "beta_release", label: "Beta release channel", value: boolLabel(c.BetaRelease), status: boolStatus(c.BetaRelease),
		desc: betaDesc})
	checkDesc := "Check GitHub for the latest Tash version on the " + update.Branch(c.BetaRelease) + " branch. When a newer version is found, Tash downloads the matching release binary (or builds from source if none is published), verifies it and installs it over the running Tash executable; restart Tash to use it. Config and data are preserved."
	if c.BetaRelease {
		checkDesc += " Beta warning: preview builds could have very bad issues, unfinished work, or break or corrupt your data."
	}
	if a.updateBusy {
		checkDesc += " Checking now…"
	} else if a.updateNotice != "" {
		checkDesc += " Last result: " + a.updateNotice + "."
	}
	checkVal := "Check"
	if a.updateBusy {
		checkVal = "Checking…"
	}
	add(settingItem{kind: setAction, id: "check_update", label: "Check for update", value: checkVal,
		desc: checkDesc, hint: "enter check and install"})
	versionDesc := "Install a specific Tash version to upgrade, reinstall or downgrade (for example 1.2.2 or a git ref like main). Published releases download a checksum-verified binary; unreleased refs are built from source with Go. The selected Tash binary replaces the running executable, existing data is kept and config.json preserves fields from newer versions, so you can downgrade and re-upgrade safely. Leave empty to check the latest version on the active channel."
	add(settingItem{kind: setText, id: "download_version", label: "Install / downgrade version", value: "Enter version",
		desc: versionDesc, hint: "enter version or ref"})

	// Config & data ----------------------------------------------------------
	section("Config & Data")
	add(settingItem{kind: setAction, id: "save", label: "Save settings now", value: "Save",
		desc: "Settings save automatically after every change. Use this to force a write or confirm the config file is writable."})
	add(settingItem{kind: setAction, id: "backup", label: "Back up config file", value: "Backup",
		desc: "Copy config.json next to itself with a timestamp (config.backup-YYYYMMDD-HHMMSS.json)."})
	add(settingItem{kind: setAction, id: "open_config", label: "Open config folder", value: "Open",
		desc: "Open the folder that contains config.json in your system file manager."})
	add(settingItem{kind: setAction, id: "reset", label: "Reset settings", value: "Reset", status: "warn",
		desc: "Restore appearance, modules, Deck cards, Map, Network and Plugins settings to their defaults. Your Tashnet key, device name, manual locations and plugin configuration are kept.",
		hint: "enter reset (asks first)"})

	// Apply plugin rename/remove overrides for built-in settings and modules.
	ext := a.pluginExtensions()
	removedModule := map[string]bool{}
	for _, id := range ext.RemovedModules {
		removedModule[id] = true
	}
	removedSetting := map[string]bool{}
	for _, id := range ext.RemovedSettings {
		removedSetting[id] = true
	}
	if len(removedSetting) > 0 || len(ext.SettingRenames) > 0 || len(removedModule) > 0 || len(ext.ModuleRenames) > 0 {
		filtered := rows[:0]
		for _, row := range rows {
			if row.id != "" {
				if removedSetting[row.id] {
					continue
				}
				if strings.HasPrefix(row.id, "mod_") {
					mod := strings.TrimPrefix(row.id, "mod_")
					if removedModule[mod] {
						continue
					}
					if n := strings.TrimSpace(ext.ModuleRenames[mod]); n != "" {
						row.label = n
					}
				}
				if n := strings.TrimSpace(ext.SettingRenames[row.id]); n != "" {
					row.label = n
				}
			}
			filtered = append(filtered, row)
		}
		rows = filtered
	}
	return rows
}

func formatPluginSettingValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return boolLabel(t)
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%g", t)
	default:
		return fmt.Sprintf("%v", t)
	}
}

func (a *App) settingSelectableIndices(rows []settingItem) []int {
	var sel []int
	for i, r := range rows {
		if r.kind != setSection {
			sel = append(sel, i)
		}
	}
	return sel
}

// Updating -------------------------------------------------------------------

func (a *App) settingsChanged(text string) tea.Cmd {
	a.applyConfig()
	var cmds []tea.Cmd
	if text != "" {
		cmds = append(cmds, a.setToast(text))
	}
	if err := a.saveConfig(); err != nil {
		cmds = append(cmds, a.setToast("Could not save settings: "+err.Error()))
	}
	return tea.Batch(cmds...)
}

func (a *App) updateSettings(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	rows := a.settingItems()
	sel := a.settingSelectableIndices(rows)
	if len(sel) == 0 {
		return nil
	}
	cur := clampInt(a.settingsCursor, 0, len(sel)-1)
	row := rows[sel[cur]]
	step := maxInt(3, a.contentHeight()/3)
	switch key {
	case "up", "k":
		a.settingsCursor = (cur - 1 + len(sel)) % len(sel)
		return nil
	case "down", "j":
		a.settingsCursor = (cur + 1) % len(sel)
		return nil
	case "home", "g":
		a.settingsCursor = 0
		return nil
	case "end", "G":
		a.settingsCursor = len(sel) - 1
		return nil
	case "pgup":
		a.settingsCursor = maxInt(0, cur-step)
		return nil
	case "pgdown":
		a.settingsCursor = minInt(len(sel)-1, cur+step)
		return nil
	}
	// Deck card rows: K / J move the card up or down in the Deck order.
	if strings.HasPrefix(row.id, "card_") && (key == "K" || key == "J") {
		dir := -1
		if key == "J" {
			dir = 1
		}
		return a.moveDeckCard(strings.TrimPrefix(row.id, "card_"), dir)
	}
	switch key {
	case "left", "h", "-", "_":
		return a.applySetting(row, -1)
	case "right", "l", "+", "=", "enter", " ":
		return a.applySetting(row, 1)
	}
	return nil
}

func (a *App) applySetting(row settingItem, dir int) tea.Cmd {
	switch row.kind {
	case setToggle:
		return a.toggleSetting(row.id)
	case setChoice:
		return a.chooseSetting(row.id, dir)
	case setNumber:
		return a.adjustSettingNumber(row.id, dir)
	case setText:
		return a.promptForSetting(row.id)
	case setAction:
		return a.runSettingAction(row.id)
	}
	return nil
}

func (a *App) toggleSetting(id string) tea.Cmd {
	c := &a.cfg
	toast := ""
	refresh := false
	restartAgent := false
	switch id {
	case "compact":
		c.Compact = !c.Compact
		toast = "Compact layout " + boolLabel(c.Compact)
	case "unicode":
		c.UseUnicode = !c.UseUnicode
		toast = "Unicode symbols " + boolLabel(c.UseUnicode)
	case "borders":
		c.ShowBorders = !c.ShowBorders
		toast = "Panel borders " + boolLabel(c.ShowBorders)
	case "clock":
		c.ShowClock = !c.ShowClock
		toast = "Header clock " + boolLabel(c.ShowClock)
	case "animations":
		c.Animations = !c.Animations
		toast = "Animations " + boolLabel(c.Animations)
	case "autohide":
		c.AutoHideUnused = !c.AutoHideUnused
		toast = "Auto-hide unused cards " + boolLabel(c.AutoHideUnused)
	case "gradient":
		c.ShowGradient = !c.ShowGradient
		toast = "Gradient accents " + boolLabel(c.ShowGradient)
	case "show_host":
		c.ShowHost = !c.ShowHost
		toast = "Header hostname " + boolLabel(c.ShowHost)
	case "footer_hints":
		c.ShowFooterHints = !c.ShowFooterHints
		toast = "Footer key hints " + boolLabel(c.ShowFooterHints)
	case "display_gpu":
		c.Display.ShowGPU = !c.Display.ShowGPU
		toast = "GPU meter " + boolLabel(c.Display.ShowGPU)
	case "display_sparklines":
		c.Display.ShowSparklines = !c.Display.ShowSparklines
		toast = "Sparklines " + boolLabel(c.Display.ShowSparklines)
	case "display_net_rates":
		c.Display.ShowNetRates = !c.Display.ShowNetRates
		toast = "Network rates " + boolLabel(c.Display.ShowNetRates)
	case "plugins_inherit_env":
		c.Plugins.InheritEnv = !c.Plugins.InheritEnv
		toast = "Plugin host environment inheritance " + boolLabel(c.Plugins.InheritEnv)
	case "privacy_enabled":
		c.Privacy.Enabled = !c.Privacy.Enabled
		if c.Privacy.Enabled && !c.Privacy.AnyField() {
			d := config.DefaultPrivacy()
			d.Enabled = true
			c.Privacy = d
		}
		toast = "Privacy mode " + boolLabel(c.Privacy.Enabled)
		if c.Privacy.Enabled {
			toast += " — sensitive info blurred"
		}
	case "privacy_email", "privacy_hostnames", "privacy_locations", "privacy_ips",
		"privacy_paths", "privacy_network", "privacy_files", "privacy_plugins":
		var field *bool
		label := ""
		switch id {
		case "privacy_email":
			field, label = &c.Privacy.Email, "Email"
		case "privacy_hostnames":
			field, label = &c.Privacy.Hostnames, "Hostnames"
		case "privacy_locations":
			field, label = &c.Privacy.Locations, "Locations"
		case "privacy_ips":
			field, label = &c.Privacy.IPs, "IP addresses"
		case "privacy_paths":
			field, label = &c.Privacy.Paths, "File paths"
		case "privacy_network":
			field, label = &c.Privacy.Network, "Network names"
		case "privacy_files":
			field, label = &c.Privacy.Files, "File names"
		case "privacy_plugins":
			field, label = &c.Privacy.Plugins, "Plugin details"
		}
		*field = !*field
		if c.Privacy.Enabled && !c.Privacy.AnyField() {
			*field = true
			return a.setToast("Keep at least one blur category on while privacy mode is enabled")
		}
		toast = "Blur " + strings.ToLower(label) + " " + boolLabel(*field)
	case "mod_docker":
		c.Modules.Docker = !c.Modules.Docker
		toast = "Docker module " + boolLabel(c.Modules.Docker)
		refresh = true
	case "mod_tailscale":
		c.Modules.Tailscale = !c.Modules.Tailscale
		toast = "Tailscale module " + boolLabel(c.Modules.Tailscale)
		refresh = true
	case "mod_tashnet":
		c.Modules.Tashnet = !c.Modules.Tashnet
		toast = "Tashnet module " + boolLabel(c.Modules.Tashnet)
		refresh = true
	case "mod_catalog":
		c.Modules.Catalog = !c.Modules.Catalog
		toast = "App Catalog module " + boolLabel(c.Modules.Catalog)
	case "mod_plugins":
		c.Modules.Plugins = !c.Modules.Plugins
		toast = "Plugins module " + boolLabel(c.Modules.Plugins)
		refresh = true
	case "mod_map":
		c.Modules.Map = !c.Modules.Map
		toast = "Device Map module " + boolLabel(c.Modules.Map)
		if c.Modules.Map && !c.Modules.Tailscale {
			toast += " (needs Tailscale)"
		}
	case "mod_nas":
		c.Modules.NAS = !c.Modules.NAS
		toast = "NAS module " + boolLabel(c.Modules.NAS)
	case "mod_pihole":
		c.Modules.PiHole = !c.Modules.PiHole
		toast = "Pi-hole module " + boolLabel(c.Modules.PiHole)
		refresh = true
	case "beta_release":
		c.BetaRelease = !c.BetaRelease
		toast = "Beta release channel " + boolLabel(c.BetaRelease) + " — updates use " + update.Branch(c.BetaRelease)
		if c.BetaRelease {
			toast = "Beta release channel On — beta builds could have very bad issues, unfinished work, or break or corrupt your data"
		}
	case "map_relays":
		c.Map.ShowRelays = !c.Map.ShowRelays
		toast = "DERP relays " + boolLabel(c.Map.ShowRelays) + " on the map"
	case "map_labels":
		c.Map.ShowLabels = !c.Map.ShowLabels
		toast = "Map labels " + boolLabel(c.Map.ShowLabels)
	case "map_grid":
		c.Map.ShowGrid = !c.Map.ShowGrid
		toast = "Map grid " + boolLabel(c.Map.ShowGrid)
	case "map_autofit":
		c.Map.AutoFit = !c.Map.AutoFit
		a.mapInit = false
		a.mapManual = !c.Map.AutoFit
		toast = "Map auto-fit " + boolLabel(c.Map.AutoFit)
	case "tashnet_discover":
		c.Tashnet.AutoDiscover = !c.Tashnet.AutoDiscover
		toast = "Peer auto-discovery " + boolLabel(c.Tashnet.AutoDiscover)
		refresh = true
		restartAgent = true
	case "tashnet_location":
		c.Tashnet.HideLocation = !c.Tashnet.HideLocation
		toast = "Location sharing " + boolLabel(!c.Tashnet.HideLocation)
		refresh = true
		restartAgent = true
	case "tashnet_ssh":
		c.Tashnet.AllowSSH = !c.Tashnet.AllowSSH
		toast = "Tashnet SSH " + boolLabel(c.Tashnet.AllowSSH)
		if c.Tashnet.AllowSSH {
			toast += " — same-network peers can run commands"
		}
		refresh = true
		restartAgent = true
	case "plugins_auto":
		c.Plugins.AutoRun = !c.Plugins.AutoRun
		toast = "Plugin auto-run " + boolLabel(c.Plugins.AutoRun)
		refresh = true
	default:
		if strings.HasPrefix(id, "card_") {
			card := strings.TrimPrefix(id, "card_")
			if pid, cid, ok := parseExtensionCardID(card); ok {
				wasShown := !plugins.CardHidden(*c, pid, cid)
				plugins.SetCardHidden(c, pid, cid, wasShown)
				title := card
				if spec, found := a.extensionCard(card); found {
					title = spec.Title
				}
				toast = title + " card " + boolLabel(!wasShown)
			} else {
				on := !deckCardShown(*c, card)
				setDeckCardShown(c, card, on)
				toast = deckCardTitle(card) + " card " + boolLabel(on)
			}
		} else if pid, sid, ok := parsePluginSettingID(id); ok {
			if spec, _, found := a.pluginSettingSpec(pid, sid); found {
				cur, _ := a.pluginSettingValue(pid, sid)
				b, _ := cur.(bool)
				if err := plugins.SetPluginSetting(c, pid, spec, !b); err != nil {
					return a.setToast(err.Error())
				}
				toast = spec.DisplayName() + " " + boolLabel(!b)
				refresh = true
			}
		}
	}
	if toast == "" {
		return nil
	}
	a.applyConfig()
	cmds := []tea.Cmd{a.setToast(toast)}
	if err := a.saveConfig(); err != nil {
		cmds = append(cmds, a.setToast("Could not save settings: "+err.Error()))
	}
	if restartAgent {
		cmds = append(cmds, a.restartAgentIfRunning())
	}
	if refresh {
		cmds = append(cmds, a.requestRefresh(false))
	}
	return tea.Batch(cmds...)
}

func cycleChoice(list []string, cur string, dir int) string {
	idx := 0
	for i, v := range list {
		if v == cur {
			idx = i
			break
		}
	}
	n := len(list)
	return list[(idx+dir+n)%n]
}

func (a *App) chooseSetting(id string, dir int) tea.Cmd {
	switch id {
	case "theme":
		themes := ThemeNames()
		if len(themes) == 0 {
			themes = config.Themes
		}
		a.cfg.Theme = cycleChoice(themes, a.cfg.Theme, dir)
		return a.settingsChanged("Theme: " + titleCase(a.cfg.Theme))
	case "ui_scale":
		cur := a.uiScale()
		next := cur
		if dir > 0 {
			next = config.MaxUIScale
			for _, v := range config.UIScalePresets {
				if v > cur {
					next = v
					break
				}
			}
		} else {
			next = config.MinUIScale
			for i := len(config.UIScalePresets) - 1; i >= 0; i-- {
				if config.UIScalePresets[i] < cur {
					next = config.UIScalePresets[i]
					break
				}
			}
		}
		a.cfg.UIScale = next
		return a.settingsChanged(fmt.Sprintf("Resolution scale: %d%%", next))
	case "disk_mode":
		a.cfg.Display.DiskMode = cycleChoice(config.DiskModes, a.cfg.Display.DiskMode, dir)
		return a.settingsChanged("Disk display: " + config.DiskModeLabel(a.cfg.Display.DiskMode))
	case "clock_format":
		a.cfg.ClockFormat = cycleChoice(config.ClockFormats, a.cfg.ClockFormat, dir)
		return a.settingsChanged("Clock format: " + a.cfg.ClockFormat)
	case "nav_pos":
		a.cfg.Nav.Position = cycleChoice(config.NavPositions, a.cfg.Nav.Position, dir)
		return a.settingsChanged("Navigation bar: " + titleCase(a.cfg.Nav.Position))
	}
	if pid, sid, ok := parsePluginSettingID(id); ok {
		if spec, _, found := a.pluginSettingSpec(pid, sid); found && spec.Type == "choice" {
			cur, _ := a.pluginSettingValue(pid, sid)
			curStr, _ := cur.(string)
			next := cycleChoice(spec.Options, curStr, dir)
			if err := plugins.SetPluginSetting(&a.cfg, pid, spec, next); err != nil {
				return a.setToast(err.Error())
			}
			return tea.Batch(a.settingsChanged(spec.DisplayName()+": "+next), a.requestRefresh(false))
		}
	}
	return nil
}

func (a *App) adjustSettingNumber(id string, dir int) tea.Cmd {
	c := &a.cfg
	toast := ""
	refresh := false
	switch id {
	case "refresh":
		cur := c.RefreshSeconds
		next := cur
		if dir > 0 {
			next = refreshPresets[len(refreshPresets)-1]
			for _, v := range refreshPresets {
				if v > cur {
					next = v
					break
				}
			}
		} else {
			next = refreshPresets[0]
			for i := len(refreshPresets) - 1; i >= 0; i-- {
				if refreshPresets[i] < cur {
					next = refreshPresets[i]
					break
				}
			}
		}
		c.RefreshSeconds = next
		toast = fmt.Sprintf("Background refresh every %ds", next)
	case "net_probe":
		c.Network.ProbeTimeoutMS = clampInt(c.Network.ProbeTimeoutMS+dir*100, 200, 5000)
		toast = fmt.Sprintf("Probe timeout %d ms", c.Network.ProbeTimeoutMS)
		refresh = true
	case "net_ttl":
		c.Network.DiscoveryTTLSeconds = clampInt(c.Network.DiscoveryTTLSeconds+dir*5, 5, 600)
		toast = fmt.Sprintf("Discovery TTL %ds", c.Network.DiscoveryTTLSeconds)
		refresh = true
	case "net_ping":
		c.Network.PingTimeoutSeconds = clampInt(c.Network.PingTimeoutSeconds+dir, 2, 60)
		toast = fmt.Sprintf("Ping timeout %ds", c.Network.PingTimeoutSeconds)
	case "plugins_timeout":
		c.Plugins.TimeoutSeconds = clampInt(c.Plugins.TimeoutSeconds+dir, 2, 120)
		toast = fmt.Sprintf("Plugin timeout %ds", c.Plugins.TimeoutSeconds)
	case "pihole_timeout":
		c.PiHole.TimeoutSeconds = clampInt(c.PiHole.TimeoutSeconds+dir, 1, 30)
		toast = fmt.Sprintf("Pi-hole timeout %ds", c.PiHole.TimeoutSeconds)
		refresh = true
	default:
		if pid, sid, ok := parsePluginSettingID(id); ok {
			if spec, _, found := a.pluginSettingSpec(pid, sid); found && spec.Type == "number" {
				cur, _ := a.pluginSettingValue(pid, sid)
				curF, _ := cur.(float64)
				step := 1.0
				if spec.Min != nil && spec.Max != nil && *spec.Max-*spec.Min <= 10 {
					step = 0.5
				}
				next := curF + float64(dir)*step
				if spec.Min != nil && next < *spec.Min {
					next = *spec.Min
				}
				if spec.Max != nil && next > *spec.Max {
					next = *spec.Max
				}
				if err := plugins.SetPluginSetting(c, pid, spec, next); err != nil {
					return a.setToast(err.Error())
				}
				toast = fmt.Sprintf("%s: %s", spec.DisplayName(), formatPluginSettingValue(next))
				refresh = true
			}
		}
	}
	if toast == "" {
		return nil
	}
	cmd := a.settingsChanged(toast)
	if refresh {
		return tea.Batch(cmd, a.requestRefresh(false))
	}
	return cmd
}

func (a *App) promptForSetting(id string) tea.Cmd {
	switch id {
	case "tashnet_key":
		a.openPrompt("Tashnet Network Key",
			"Paste the shared key that starts with tsk_ (tsk_ followed by 43 base64url characters). Every device using the same key joins the same private Tashnet.",
			"", "set_tashnet_key")
	case "tashnet_name":
		a.openPrompt("Tashnet Device Name",
			"Name announced to other Tashnet peers and attached to the messages you send.",
			a.cfg.Tashnet.Name, "set_tashnet_name")
	case "tashnet_port":
		a.openPrompt("Tashnet Agent Port",
			"TCP port the local Tashnet agent listens on (1024–65535). Every peer should use the same port. Default: 47821.",
			fmt.Sprintf("%d", a.cfg.Tashnet.Port), "set_tashnet_port")
	case "plugins_dir":
		a.openPrompt("Plugins Folder",
			"Folder holding one sub-folder per plugin with its plugin.json manifest. Leave empty to restore the default folder.",
			a.cfg.Plugins.Directory, "set_plugin_dir")
	case "clock_timezone":
		a.openPrompt("Clock Timezone",
			"IANA timezone name such as Europe/Stockholm, America/New_York or UTC. Leave empty (or type system) to use this computer's local time.",
			a.cfg.ClockTimezone, "set_clock_timezone")
	case "pihole_url":
		a.openPrompt("Pi-hole URL",
			"Web address of your Pi-hole server, for example http://pi.hole or http://192.168.1.10:8089. Leave empty to clear.",
			a.cfg.PiHole.URL, "set_pihole_url")
	case "pihole_token":
		a.openPrompt("Pi-hole API Token (v5)",
			"Legacy Pi-hole v5 API token. Leave empty to clear the stored token.",
			"", "set_pihole_token")
	case "pihole_password":
		a.openPrompt("Pi-hole Password (v6)",
			"Pi-hole v6 admin or app password. Leave empty to clear the stored password.",
			"", "set_pihole_password")
	case "download_version":
		a.openPrompt("Install Tash Version",
			"Version to install (for example 1.2.2) or a git ref such as main. Published releases install a checksum-verified binary; unreleased refs are built from source. Older versions are allowed for downgrades; config.json and your data are preserved so re-upgrading works, and Tash must be restarted after installing. Leave empty to check the latest version on the active channel.",
			"", "download_version")
	default:
		if pid, sid, ok := parsePluginSettingID(id); ok {
			if spec, _, found := a.pluginSettingSpec(pid, sid); found {
				cur := ""
				if spec.Type != "password" {
					if v, ok := a.pluginSettingValue(pid, sid); ok {
						cur = formatPluginSettingValue(v)
					}
				}
				hint := "Stored in plugin_config for plugin " + pid + ". Leave empty to clear."
				if spec.Description != "" {
					hint = spec.Description
				}
				a.openPrompt(spec.DisplayName(), hint, cur, "plugin_setting:"+id)
				return nil
			}
		}
		if strings.HasPrefix(id, "key_") {
			action := strings.TrimPrefix(id, "key_")
			ka, ok := config.KeyActionByID(action)
			if !ok {
				return nil
			}
			cur := a.cfg.Key(action)
			a.openPrompt("Rebind — "+ka.Label,
				"Current key: "+config.KeyLabel(cur)+". Press a key (for example ctrl+k) or type a key name such as space, tab, shift+tab, f5, up or ctrl+k, then press enter. Every key can be bound except Ctrl+C, which always quits.",
				"", "set_key:"+action)
		}
	}
	return nil
}

func (a *App) openFolder(target string) tea.Cmd {
	if err := os.MkdirAll(target, 0o700); err != nil {
		return a.setToast("Could not create folder: " + err.Error())
	}
	return a.openTarget(target)
}

func (a *App) runSettingAction(id string) tea.Cmd {
	switch id {
	case "theme_editor":
		return a.openThemeEditor()
	case "gradient_editor":
		return a.openGradientEditor()
	case "themes_folder":
		dir, err := config.ThemesDir()
		if err != nil {
			return a.setToast("Themes folder is not available: " + err.Error())
		}
		return a.openFolder(dir)
	case "new_key":
		a.openConfirm("Generate Tashnet Network Key",
			"Create a brand-new Tashnet network key? Every other device will need the new key before it can reconnect. The local agent restarts automatically if it is running.",
			"new_key")
		return nil
	case "view_key":
		return a.showKeyDetail()
	case "tashnet_agent":
		return a.toggleAgent()
	case "webterm":
		return a.toggleWebTerm()
	case "check_update":
		return a.checkForUpdate()
	case "plugins_sample":
		return a.createSamplePlugin()
	case "plugins_reload":
		return a.reloadPlugins()
	case "plugins_open":
		return a.openFolder(a.cfg.PluginDir())
	case "save":
		a.applyConfig()
		if err := a.saveConfig(); err != nil {
			return a.setToast("Could not save settings: " + err.Error())
		}
		return a.setToast("Settings saved to " + a.configPathForHelp())
	case "backup":
		if a.cfgPath == "" {
			return a.setToast("No config file is in use — nothing to back up")
		}
		if err := a.saveConfig(); err != nil {
			return a.setToast("Could not save settings before backup: " + err.Error())
		}
		dst, err := config.Backup(a.cfgPath)
		if err != nil {
			return a.setToast("Backup failed: " + err.Error())
		}
		return a.setToast("Config backed up to " + filepath.Base(dst))
	case "open_config":
		dir := ""
		if a.cfgPath != "" {
			dir = filepath.Dir(a.cfgPath)
		} else if d, err := platform.ConfigDir(); err == nil {
			dir = d
		}
		if dir == "" {
			return a.setToast("Config folder is not available")
		}
		return a.openFolder(dir)
	case "reset":
		a.openConfirm("Reset Settings",
			"Restore appearance, modules, Deck cards, Map, Network and Plugins settings to their defaults? Your Tashnet key, device name, manual locations and plugin configuration are kept. No backup is made automatically.",
			"reset_settings")
		return nil
	}
	return nil
}

func (a *App) moveDeckCard(card string, dir int) tea.Cmd {
	order := append([]string{}, a.cfg.Deck.Order...)
	idx := -1
	for i, id := range order {
		if id == card {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	next := idx + dir
	if next < 0 {
		return a.setToast(titleCase(deckCardTitle(card)) + " is already the first card")
	}
	if next >= len(order) {
		return a.setToast(titleCase(deckCardTitle(card)) + " is already the last card")
	}
	order[idx], order[next] = order[next], order[idx]
	a.cfg.Deck.Order = order
	a.settingsCursor = maxInt(0, a.settingsCursor+dir)
	word := "up"
	if dir > 0 {
		word = "down"
	}
	return a.settingsChanged(titleCase(deckCardTitle(card)) + " card moved " + word)
}

// View -----------------------------------------------------------------------

func (a *App) settingsSectionRow(title string, inner int) string {
	p := a.palette()
	label := " " + strings.ToUpper(title) + " "
	lw := ansi.StringWidth(label)
	if lw >= inner {
		return boldFG(p.Primary).Render(a.trunc(strings.ToUpper(title), inner))
	}
	return boldFG(p.Primary).Render(" "+strings.ToUpper(title)+" ") + fg(p.Faint).Render(strings.Repeat(a.sym("─", "-"), inner-lw))
}

func (a *App) settingRow(item settingItem, inner int, selected bool) string {
	p := a.palette()
	valW := clampInt(inner/3, 9, 26)
	labelW := maxInt(4, inner-3-valW)
	label := padRight(a.trunc(item.label, labelW), labelW)
	val := padRight(a.trunc(item.value, valW), valW)
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	plain := a.trunc(pointer+label+" "+val, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	valCol := p.Secondary
	switch {
	case item.kind == setToggle:
		valCol = p.Faint
		if item.value == "On" {
			valCol = p.Good
		}
	case item.kind == setAction:
		valCol = p.Accent
	case item.status != "":
		valCol = a.statusColor(item.status)
	}
	disp := fg(p.Faint).Render(pointer) + fg(p.Text).Render(label) + " "
	if item.kind == setToggle && item.value == "On" {
		disp += boldFG(valCol).Render(val)
	} else if item.status == "warn" || item.status == "err" {
		disp += boldFG(valCol).Render(val)
	} else {
		disp += fg(valCol).Render(val)
	}
	return padRight(hardClip(disp, inner), inner)
}

func (a *App) settingsListPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	rows := a.settingItems()
	sel := a.settingSelectableIndices(rows)
	cur := 0
	if len(sel) > 0 {
		cur = clampInt(a.settingsCursor, 0, len(sel)-1)
		a.settingsCursor = cur
	}
	meta := ""
	if len(sel) > 0 {
		meta = a.txt(fmt.Sprintf("%d of %d · %s", cur+1, len(sel), titleCase(a.cfg.Theme)))
	}
	curRow := -1
	if cur < len(sel) {
		curRow = sel[cur]
	}
	start := 0
	if curRow >= 0 {
		start = windowAround(curRow, len(rows), bodyH)
		// Pull in the section heading just above the window when possible.
		if start > 0 {
			for head := start; head >= maxInt(0, start-3); head-- {
				if rows[head].kind == setSection {
					if curRow-head+1 <= bodyH {
						start = head
					}
					break
				}
			}
		}
	}
	end := minInt(len(rows), start+bodyH)
	var body []string
	for i := start; i < end; i++ {
		row := rows[i]
		if row.kind == setSection {
			body = append(body, a.settingsSectionRow(row.label, inner))
		} else {
			body = append(body, a.settingRow(row, inner, i == curRow))
		}
	}
	if len(body) == 0 {
		body = append(body, " "+fg(p.Muted).Render("No settings available."))
	}
	body = fitLines(body, bodyH)
	// Scroll indicator when there are rows hidden below.
	if end < len(rows) && bodyH >= 2 {
		more := fmt.Sprintf("%s %d more", a.sym("↓", "v"), len(rows)-end)
		body[bodyH-1] = fg(p.Faint).Render(padRight(a.trunc(more, inner-1), inner))
	}
	return a.box("Settings", meta, w, true, body, bodyH)
}

func (a *App) settingsInfoPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	rows := a.settingItems()
	sel := a.settingSelectableIndices(rows)
	meta := ""
	var body []string
	wrapW := maxInt(8, inner-2)
	if len(sel) > 0 {
		cur := clampInt(a.settingsCursor, 0, len(sel)-1)
		row := rows[sel[cur]]
		group := row.group
		if group == "" {
			for i := sel[cur]; i >= 0; i-- {
				if rows[i].kind == setSection {
					group = rows[i].label
					break
				}
			}
		}
		meta = strings.ToUpper(group)
		body = append(body, " "+fg(p.Faint).Render(strings.ToUpper(group)))
		body = append(body, " "+boldFG(p.Text).Render(a.trunc(row.label, maxInt(6, inner-1))))

		val := row.value
		valCol := p.Secondary
		if row.kind == setToggle {
			valCol = p.Faint
			if val == "On" {
				valCol = p.Good
			}
		} else if row.kind == setAction {
			valCol = p.Accent
		}
		if row.status != "" && row.kind != setToggle {
			valCol = a.statusColor(row.status)
		}
		body = append(body, " "+boldFG(valCol).Render(a.trunc(val, maxInt(6, inner-1))))
		body = append(body, "")
		for _, l := range wrapText(row.desc, wrapW) {
			body = append(body, " "+fg(p.Muted).Render(l))
		}
		if row.hint != "" {
			body = append(body, "")
			for _, l := range wrapText("Keys  "+a.txt(a.arrowsText(row.hint)), wrapW) {
				body = append(body, " "+fg(p.Faint).Render(l))
			}
		}

		if row.id == "gradient" || row.id == "gradient_editor" {
			pal := a.palette()
			from, to := a.gradientEndpoints(pal.Primary, pal.Secondary)
			body = append(body, "", a.sectionRule("GRADIENT PREVIEW", -1, inner))
			barW := clampInt(inner-2, 8, 32)
			body = append(body, " "+gradientBar(from, to, barW))
			word := a.sym("◆ TASH", "TASH")
			if a.cfg.ShowGradient {
				body = append(body, " "+gradientText(word, from, to, true))
			} else {
				body = append(body, " "+boldFG(pal.Primary).Render(word))
				body = append(body, " "+fg(p.Warn).Render("gradient accents off"))
			}
			body = append(body, " "+fg(p.Muted).Render(from+" -> "+to))
		}
		if row.id == "theme" {
			body = append(body, "", a.sectionRule("PALETTE", -1, inner))
			pal := a.palette()
			swatches := [][2]string{
				{"Primary", pal.Primary}, {"Secondary", pal.Secondary},
				{"Accent", pal.Accent}, {"Good", pal.Good},
				{"Warn", pal.Warn}, {"Bad", pal.Bad},
			}
			perLine := 1
			if inner >= 32 {
				perLine = 2
			}
			chunkW := 14
			for i := 0; i < len(swatches); i += perLine {
				line := " "
				for j := i; j < minInt(i+perLine, len(swatches)) && j-i < perLine; j++ {
					if j > i {
						line += "  "
					}
					sw := bgFg(swatches[j][1], "#0B0D14").Render("  ") + " " + fg(p.Text).Render(padRight(swatches[j][0], 10))
					line += sw
				}
				body = append(body, line)
			}
			_ = chunkW
		}

		// Files block: helpful regardless of the selected row.
		body = append(body, "", a.sectionRule("FILES", -1, inner))
		fileKV := func(label, value string) {
			lines := wrapText(value, maxInt(6, inner-2))
			for i, l := range lines {
				if i == 0 {
					body = append(body, " "+boldFG(p.Secondary).Render(padRight(label, 8))+" "+fg(p.Muted).Render(l))
				} else {
					body = append(body, " "+strings.Repeat(" ", 8)+" "+fg(p.Muted).Render(l))
				}
			}
		}
		fileKV("Config", a.configPathForHelp())
		fileKV("Data", a.cfg.DataDir())
		fileKV("Plugins", a.cfg.PluginDir())
		if dir, err := config.ThemesDir(); err == nil {
			fileKV("Themes", dir)
		}
	} else {
		body = append(body, " "+fg(p.Muted).Render("Nothing selected."))
	}
	return a.box("Setting Info", meta, w, false, fitLines(body, bodyH), bodyH)
}

func (a *App) viewSettings(width, height int) []string {
	if width >= 92 {
		sideW := clampInt(width*32/100, 30, 42)
		listW := width - sideW - 1
		return hjoin(1, a.settingsListPanel(listW, height), a.settingsInfoPanel(sideW, height))
	}
	return a.settingsListPanel(width, height)
}
