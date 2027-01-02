// Package config loads and persists Tash's user configuration.
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/platform"
)

// SchemaVersion is bumped when existing config files need a migration.
const SchemaVersion = 3

var Themes = []string{"aurora", "nord", "gruvbox", "dracula", "solarized", "mono", "rainbow"}

// NavPositions are the supported places for the navigation bar.
var NavPositions = []string{"left", "right", "top", "bottom"}

// ClockFormats are the built-in header clock layouts (Go time layout syntax).
var ClockFormats = []string{"Mon 15:04:05", "15:04:05", "3:04:05 PM", "Mon 02 Jan 15:04", "2006-01-02 15:04:05"}

// DiskModes are the supported ways the System card shows disks: the first
// disk ("c", C: on Windows), the second disk ("d", D:), both added together
// ("combined") or one gauge each ("separate").
var DiskModes = []string{"c", "d", "combined", "separate"}

// DefaultDiskMode preserves the original single-disk display.
const DefaultDiskMode = "c"

// UIScale controls how large Tash draws its interface metrics (sidebar width,
// panel padding and spacing) as a percentage. Terminal glyphs cannot be
// resized, but scaling the layout gives the same effect as display scaling on
// small or large monitors.
const (
	DefaultUIScale = 100
	MinUIScale     = 75
	MaxUIScale     = 200
)

// UIScalePresets are the selectable resolution scale steps.
var UIScalePresets = []int{75, 80, 90, 100, 110, 120, 125, 150, 175, 200}

// DiskModeLabel returns the human-readable name of a disk display mode.
func DiskModeLabel(mode string) string {
	switch mode {
	case "c":
		return "C: only"
	case "d":
		return "D: only"
	case "combined":
		return "Both combined"
	case "separate":
		return "Both separate"
	}
	return "C: only"
}

// ThemeSlots lists the palette slot names accepted in custom theme files.
var ThemeSlots = []string{
	"primary", "secondary", "accent", "good", "warn", "bad",
	"text", "muted", "faint", "border", "focus", "selection", "on_selection",
	"panel", "panel_alt", "land", "ocean", "grid", "relay", "track",
}

// CustomTheme is the JSON document stored under the themes folder. Accent is
// the chosen #RRGGBB color; Colors optionally overrides any palette slot.
type CustomTheme struct {
	Name   string            `json:"name"`
	Accent string            `json:"accent"`
	Colors map[string]string `json:"colors,omitempty"`
}

// Display customizes the System card meters.
type Display struct {
	DiskMode       string `json:"disk_mode"`
	ShowGPU        bool   `json:"show_gpu"`
	ShowSparklines bool   `json:"show_sparklines"`
	ShowNetRates   bool   `json:"show_net_rates"`
}

// Privacy controls the privacy-mode redaction applied to every rendered frame.
// Enabled is the master switch; the remaining fields choose what is blurred.
type Privacy struct {
	Enabled   bool `json:"enabled"`
	Email     bool `json:"email"`
	Hostnames bool `json:"hostnames"`
	Locations bool `json:"locations"`
	IPs       bool `json:"ips"`
	Paths     bool `json:"paths"`
	Network   bool `json:"network"`
	Files     bool `json:"files"`
	Plugins   bool `json:"plugins"`
}

// DefaultPrivacy returns the blur fields enabled when privacy mode is turned
// on for the first time. Privacy mode itself starts disabled.
func DefaultPrivacy() Privacy {
	return Privacy{
		Email: true, Hostnames: true, Locations: true, IPs: true,
		Paths: true, Network: true, Files: true, Plugins: true,
	}
}

// AnyField reports whether at least one blur category is selected.
func (p Privacy) AnyField() bool {
	return p.Email || p.Hostnames || p.Locations || p.IPs ||
		p.Paths || p.Network || p.Files || p.Plugins
}

// DefaultClockFormat is the header clock layout used until changed.
const DefaultClockFormat = "Mon 15:04:05"

// KeyAction describes one rebindable keyboard shortcut.
type KeyAction struct {
	ID    string
	Label string
	Desc  string
}

// KeyActions lists every shortcut that can be rebound in Settings, in display
// order. The defaults live in DefaultKeymap.
var KeyActions = []KeyAction{
	{"quit", "Quit", "Quit Tash from anywhere. Ctrl+C always quits as a safety net."},
	{"help", "Help", "Open the help overlay listing pages and shortcuts."},
	{"palette", "Command palette", "Open the : command palette."},
	{"search", "Global search", "Open global search across every page, setting, app, plugin and container."},
	{"alerts", "Alerts", "Open active alerts plus the full services and listening-ports list."},
	{"catalog_search", "Catalog search", "On the Catalog page: filter the app list."},
	{"refresh", "Refresh now", "Refresh every collector immediately."},
	{"theme", "Cycle theme", "Cycle through the built-in and custom color themes."},
	{"nav_next", "Next page", "Cycle to the next visible page."},
	{"nav_prev", "Previous page", "Cycle to the previous visible page."},
	{"nas_quota", "NAS quota", "On the NAS page: change the shared space allocation."},
	{"nas_upload", "NAS upload", "On the NAS page: upload a local file to the current folder."},
	{"nas_newdir", "NAS new folder", "On the NAS page: create a folder in the current folder."},
	{"nas_delete", "NAS delete", "On the NAS page: delete the selected file or folder."},
	{"nas_open", "NAS open local", "On the NAS page: open or preview the selected file — text and photos open in Tash or the desktop viewer, videos in the desktop player."},
	{"nas_download", "NAS download", "On the NAS page: copy the selected file to Downloads/TashNAS on this computer."},
	{"nas_device", "NAS switch device", "On the NAS page: cycle between the local NAS and peers."},
	{"nas_toggle", "NAS enable/disable", "On the NAS page: enable or disable sharing this device's NAS."},
	{"nas_backup", "NAS backup", "On the NAS page: archive the NAS with a SHA-256 manifest into Downloads/TashNAS."},
	{"nas_verify", "NAS integrity check", "On the NAS page: scan the local NAS for interrupted uploads and checksum changes."},
	{"nas_website", "NAS website sync", "On the NAS page: upload the NAS listing, usage and integrity summary to your Tash website account."},
	{"pihole_refresh", "Pi-hole refresh", "On the Pi-hole page: query Pi-hole immediately."},
	{"pihole_toggle", "Pi-hole blocking", "On the Pi-hole page: enable or disable DNS blocking."},
	{"pihole_open", "Pi-hole admin", "On the Pi-hole page: open the Pi-hole web interface."},
	{"deck_catalog", "Deck: Catalog", "On the Deck: jump to the App Catalog."},
	{"deck_docker", "Deck: Docker", "On the Deck: jump to Docker."},
	{"deck_network", "Deck: Network", "On the Deck: jump to Network."},
	{"deck_map", "Deck: Map", "On the Deck: jump to the Device Map."},
	{"deck_settings", "Deck: Settings", "On the Deck: jump to Settings."},
	{"deck_plugins", "Deck: Plugins", "On the Deck: jump to Plugins."},
	{"network_ping", "Network ping", "On the Network page: ping the selected device with tailscale ping."},
	{"network_message", "Network message", "On the Network page: send a message to the selected Tashnet peer."},
	{"network_file", "Network send file", "On the Network page: send a file to the selected peer's inbox."},
	{"network_agent", "Network agent", "On the Network page: start or stop the local Tashnet agent."},
	{"network_newkey", "Network new key", "On the Network page: generate a new Tashnet network key."},
	{"network_key", "Network view key", "On the Network page: show the network key and joining steps."},
	{"network_catalog", "Network catalog", "On the Network page: open the App Catalog."},
	{"network_tashnet_ping", "Network Tashnet ping", "On the Network page: ping the selected peer through Tashnet."},
	{"network_ssh", "Network SSH", "On the Network page: run a command on the selected peer that allows SSH."},
	{"network_details", "Network details", "On the Network page: show details for the selected device."},
	{"docker_prev_tab", "Docker previous tab", "On the Docker page: switch to the previous tab (Containers, Stacks, Images)."},
	{"docker_next_tab", "Docker next tab", "On the Docker page: switch to the next tab (Containers, Stacks, Images)."},
	{"docker_details", "Docker details", "On the Docker page: show details for the selected container, stack or image."},
	{"docker_toggle", "Docker start/stop", "On the Docker page: start or stop the selected container."},
	{"docker_restart", "Docker restart", "On the Docker page: restart the selected container."},
	{"docker_logs", "Docker logs", "On the Docker page: show logs for the selected container."},
	{"docker_remove", "Docker remove", "On the Docker page: remove the selected container, image or stack (asks first)."},
	{"docker_catalog", "Docker catalog", "On the Docker page: open the Catalog."},
	{"catalog_prev_category", "Catalog previous category", "On the Catalog page: switch to the previous category."},
	{"catalog_next_category", "Catalog next category", "On the Catalog page: switch to the next category."},
	{"catalog_details", "Catalog details", "On the Catalog page: show full details for the selected app."},
	{"catalog_install", "Catalog install", "On the Catalog page: install the selected app."},
	{"catalog_uninstall", "Catalog uninstall", "On the Catalog page: uninstall the selected app (keeps app data)."},
	{"catalog_open", "Catalog open", "On the Catalog page: open the selected app's web UI or homepage."},
	{"map_fit", "Map auto-fit", "On the Map page: fit the map around all devices."},
	{"map_relays", "Map relays", "On the Map page: toggle DERP relays."},
	{"map_labels", "Map labels", "On the Map page: toggle device and relay labels."},
	{"map_zoom_in", "Map zoom in", "On the Map page: zoom in."},
	{"map_zoom_out", "Map zoom out", "On the Map page: zoom out."},
	{"map_next", "Map next point", "On the Map page: select the next point."},
	{"map_prev", "Map previous point", "On the Map page: select the previous point."},
	{"map_details", "Map details", "On the Map page: show details for the selected point."},
	{"settings_card_up", "Settings: card up", "On the Settings page: move the selected Deck card earlier in the Deck order."},
	{"settings_card_down", "Settings: card down", "On the Settings page: move the selected Deck card later in the Deck order."},
	{"plugins_toggle", "Plugins enable/disable", "On the Plugins page: enable or disable the selected plugin."},
	{"plugins_run", "Plugins run", "On the Plugins page: run the selected plugin now."},
	{"plugins_sample", "Plugins sample", "On the Plugins page: create the sample plugin."},
	{"plugins_reload", "Plugins reload", "On the Plugins page: rescan local plugins or refresh the plugin catalog."},
	{"plugins_remove", "Plugins remove", "On the Plugins page: remove the selected local plugin."},
	{"plugins_catalog", "Plugins catalog", "On the Plugins page: open or close the plugin catalog."},
	{"plugins_catalog_install", "Plugin catalog install", "On the plugin catalog: install or update the selected plugin."},
	{"plugins_catalog_remove", "Plugin catalog remove", "On the plugin catalog: remove the selected plugin."},
	{"plugins_catalog_back", "Plugin catalog back", "On the plugin catalog: return to local plugins."},
	{"plugins_details", "Plugins details", "On the Plugins page: show details and recent output for the selected plugin."},
	{"plugin_module_run", "Plugin module run", "On a plugin module page: run the module's plugin now."},
	{"plugin_module_tab_prev", "Plugin module previous tab", "On a plugin module page: switch to the previous tab."},
	{"plugin_module_tab_next", "Plugin module next tab", "On a plugin module page: switch to the next tab."},
	{"plugin_module_back", "Plugin module back", "On a plugin module page: return to the Plugins page."},
	{"about_website", "About website", "On the About page: open the Tash website."},
	{"about_source", "About source", "On the About page: open the website source."},
	{"about_docs", "About docs", "On the About page: open the documentation."},
	{"about_issues", "About issues", "On the About page: open the issue tracker."},
	{"about_terms", "About terms", "On the About page: open the Terms & Conditions."},
	{"about_logo", "About logo view", "On the About page: open the full-screen Logo view."},
}

// DefaultKeymap returns the default key for every rebindable action.
func DefaultKeymap() map[string]string {
	return map[string]string{
		"quit":                    "q",
		"help":                    "?",
		"palette":                 ":",
		"search":                  "/",
		"alerts":                  "!",
		"catalog_search":          "f",
		"refresh":                 "r",
		"theme":                   "t",
		"nav_next":                "tab",
		"nav_prev":                "shift+tab",
		"nas_quota":               "a",
		"nas_upload":              "u",
		"nas_newdir":              "n",
		"nas_delete":              "d",
		"nas_open":                "o",
		"nas_download":            "s",
		"nas_device":              "p",
		"nas_toggle":              "e",
		"nas_backup":              "b",
		"nas_verify":              "v",
		"nas_website":             "w",
		"pihole_refresh":          "R",
		"pihole_toggle":           "b",
		"pihole_open":             "w",
		"deck_catalog":            "c",
		"deck_docker":             "d",
		"deck_network":            "n",
		"deck_map":                "m",
		"deck_settings":           "s",
		"deck_plugins":            "p",
		"network_ping":            "p",
		"network_message":         "s",
		"network_file":            "f",
		"network_agent":           "a",
		"network_newkey":          "g",
		"network_key":             "k",
		"network_catalog":         "c",
		"network_tashnet_ping":    "l",
		"network_ssh":             "x",
		"network_details":         "enter",
		"docker_prev_tab":         "[",
		"docker_next_tab":         "]",
		"docker_details":          "enter",
		"docker_toggle":           "s",
		"docker_restart":          "R",
		"docker_logs":             "l",
		"docker_remove":           "d",
		"docker_catalog":          "c",
		"catalog_prev_category":   "[",
		"catalog_next_category":   "]",
		"catalog_details":         "enter",
		"catalog_install":         "i",
		"catalog_uninstall":       "u",
		"catalog_open":            "o",
		"map_fit":                 "a",
		"map_relays":              "g",
		"map_labels":              "L",
		"map_zoom_in":             "+",
		"map_zoom_out":            "-",
		"map_next":                "n",
		"map_prev":                "p",
		"map_details":             "enter",
		"settings_card_up":        "K",
		"settings_card_down":      "J",
		"plugins_toggle":          "e",
		"plugins_run":             "o",
		"plugins_sample":          "n",
		"plugins_reload":          "R",
		"plugins_remove":          "x",
		"plugins_catalog":         "c",
		"plugins_catalog_install": "i",
		"plugins_catalog_remove":  "d",
		"plugins_catalog_back":    "esc",
		"plugins_details":         "enter",
		"plugin_module_run":       "o",
		"plugin_module_tab_prev":  "left",
		"plugin_module_tab_next":  "right",
		"plugin_module_back":      "esc",
		"about_website":           "o",
		"about_source":            "s",
		"about_docs":              "d",
		"about_issues":            "i",
		"about_terms":             "l",
		"about_logo":              "`",
	}
}

// KeyActionByID returns the metadata for a rebindable action.
func KeyActionByID(id string) (KeyAction, bool) {
	for _, ka := range KeyActions {
		if ka.ID == id {
			return ka, true
		}
	}
	return KeyAction{}, false
}

// KeyActionScope groups actions by where they apply. Global actions are
// intercepted everywhere; page actions only run on their own page, so two
// pages may share a default key without interfering with each other.
func KeyActionScope(id string) string {
	switch {
	case strings.HasPrefix(id, "nas_"):
		return "nas"
	case strings.HasPrefix(id, "pihole_"):
		return "pihole"
	case strings.HasPrefix(id, "deck_"):
		return "deck"
	case strings.HasPrefix(id, "network_"):
		return "network"
	case strings.HasPrefix(id, "docker_"):
		return "docker"
	case strings.HasPrefix(id, "catalog_"):
		return "catalog"
	case strings.HasPrefix(id, "map_"):
		return "map"
	case strings.HasPrefix(id, "plugins_"):
		return "plugins"
	case strings.HasPrefix(id, "plugin_module_"):
		return "plugin_module"
	case strings.HasPrefix(id, "settings_"):
		return "settings"
	case strings.HasPrefix(id, "about_"):
		return "about"
	}
	return "global"
}

func keyActionOrder(id string) int {
	for i, ka := range KeyActions {
		if ka.ID == id {
			return i
		}
	}
	return -1
}

// keyScopesConflict reports whether binding the two action IDs to the same key
// is a real conflict. Page actions on different pages may share a key. A
// global action may take a key from a page action declared later (the global
// binding then shadows it); earlier page defaults still have to move first,
// and page actions may never take a key from a global action.
func keyScopesConflict(curID, otherID string) bool {
	if curID == otherID {
		return false
	}
	cs, os := KeyActionScope(curID), KeyActionScope(otherID)
	if cs != "global" {
		if os == "global" {
			return true
		}
		return cs == os
	}
	if os == "global" {
		return true
	}
	return keyActionOrder(otherID) < keyActionOrder(curID)
}

// KeyBindingConflict reports whether key is already used by another action
// that conflicts with actionID, returning the conflicting action ID.
func KeyBindingConflict(actionID, key string, keymap map[string]string) (string, bool) {
	key = NormalizeKey(key)
	if key == "" {
		return "", false
	}
	for _, ka := range KeyActions {
		if ka.ID == actionID {
			continue
		}
		bound, ok := keymap[ka.ID]
		if !ok || NormalizeKey(bound) != key {
			continue
		}
		if keyScopesConflict(actionID, ka.ID) {
			return ka.ID, true
		}
	}
	return "", false
}

type Config struct {
	Version         int                       `json:"version"`
	TermsAccepted   bool                      `json:"terms_accepted"`
	TermsVersion    string                    `json:"terms_version,omitempty"`
	Theme           string                    `json:"theme"`
	UIScale         int                       `json:"ui_scale"`
	Compact         bool                      `json:"compact"`
	Animations      bool                      `json:"animations"`
	UseUnicode      bool                      `json:"use_unicode"`
	ShowBorders     bool                      `json:"show_borders"`
	ShowClock       bool                      `json:"show_clock"`
	ClockFormat     string                    `json:"clock_format,omitempty"`
	ClockTimezone   string                    `json:"clock_timezone,omitempty"`
	ShowGradient    bool                      `json:"show_gradient"`
	GradientFrom    string                    `json:"gradient_from,omitempty"`
	GradientTo      string                    `json:"gradient_to,omitempty"`
	ShowHost        bool                      `json:"show_host"`
	ShowFooterHints bool                      `json:"show_footer_hints"`
	RefreshSeconds  int                       `json:"refresh_seconds"`
	AutoHideUnused  bool                      `json:"auto_hide_unused"`
	BetaRelease     bool                      `json:"beta_release,omitempty"`
	Display         Display                   `json:"display"`
	Privacy         Privacy                   `json:"privacy"`
	Modules         Modules                   `json:"modules"`
	Nav             Nav                       `json:"nav"`
	Keymap          map[string]string         `json:"keymap,omitempty"`
	Deck            Deck                      `json:"deck"`
	Map             Map                       `json:"map"`
	Network         Network                   `json:"network"`
	Tashnet         Tashnet                   `json:"tashnet"`
	NAS             NAS                       `json:"nas"`
	PiHole          PiHole                    `json:"pihole"`
	Plugins         Plugins                   `json:"plugins"`
	WebTerm         WebTerm                   `json:"web_term"`
	Locations       map[string]geo.Location   `json:"locations,omitempty"`
	DisabledPlugins []string                  `json:"disabled_plugins,omitempty"`
	PluginConfig    map[string]map[string]any `json:"plugin_config,omitempty"`

	// raw holds the on-disk JSON this config was loaded from so fields that
	// belong to newer Tash versions survive a downgrade and re-upgrade.
	raw map[string]any
}

// WebTerm configures the optional port-9090 browser terminal served over
// Tailscale. It is disabled by default and can be started from Settings or
// with "tash webterm".
type WebTerm struct {
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	Addr    string `json:"addr,omitempty"`
}

const DefaultWebTermPort = 9090

type Modules struct {
	Docker    bool `json:"docker"`
	Tailscale bool `json:"tailscale"`
	Tashnet   bool `json:"tashnet"`
	Catalog   bool `json:"catalog"`
	Plugins   bool `json:"plugins"`
	Map       bool `json:"map"`
	NAS       bool `json:"nas"`
	PiHole    bool `json:"pihole"`
}

// PiHole configures the Pi-hole dashboard page. URL is the Pi-hole web root
// (for example http://pi.hole or http://192.168.1.10:8089). Password is the
// Pi-hole v6 admin/app password; APIToken is the legacy v5 API token (also
// accepted as a v6 password fallback when Password is empty).
type PiHole struct {
	URL            string `json:"url,omitempty"`
	APIToken       string `json:"api_token,omitempty"`
	Password       string `json:"password,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

// Nav configures the navigation bar.
type Nav struct {
	Position string `json:"position"`
}

type Deck struct {
	ShowSystem       bool     `json:"show_system"`
	ShowTailscale    bool     `json:"show_tailscale"`
	ShowTashnet      bool     `json:"show_tashnet"`
	ShowDocker       bool     `json:"show_docker"`
	ShowPiHole       bool     `json:"show_pihole"`
	ShowPlugins      bool     `json:"show_plugins"`
	ShowQuickActions bool     `json:"show_quick_actions"`
	ShowActivity     bool     `json:"show_activity"`
	ShowStatus       bool     `json:"show_status"`
	Order            []string `json:"order"`
}

type Map struct {
	ShowRelays bool `json:"show_relays"`
	ShowLabels bool `json:"show_labels"`
	ShowGrid   bool `json:"show_grid"`
	AutoFit    bool `json:"auto_fit"`
}

type Network struct {
	ProbeTimeoutMS      int `json:"probe_timeout_ms"`
	DiscoveryTTLSeconds int `json:"discovery_ttl_seconds"`
	PingTimeoutSeconds  int `json:"ping_timeout_seconds"`
}

type Tashnet struct {
	AutoDiscover bool   `json:"auto_discover"`
	Port         int    `json:"port"`
	Key          string `json:"key,omitempty"`
	AgentID      string `json:"agent_id"`
	Name         string `json:"name"`
	Inbox        string `json:"inbox,omitempty"`
	// HideLocation stops this device from sharing its location with Tashnet
	// peers. Location sharing is on by default.
	HideLocation bool `json:"hide_location,omitempty"`
	// AllowSSH opts in to remote command execution from same-network Tashnet
	// peers. Off by default so devices must explicitly allow SSH access.
	AllowSSH bool `json:"allow_ssh,omitempty"`
}

// NAS configures the Tashnet shared storage space. QuotaBytes is the total
// allocation across all files stored in the NAS folder.
type NAS struct {
	Enabled    bool   `json:"enabled"`
	QuotaBytes int64  `json:"quota_bytes"`
	Directory  string `json:"directory,omitempty"`
}

const (
	DefaultNASQuotaBytes int64 = 10 << 30 // 10 GiB
	MinNASQuotaBytes     int64 = 1 << 20  // 1 MiB
	MaxNASQuotaBytes     int64 = 10 << 40 // 10 TiB
)

type Plugins struct {
	Directory      string `json:"directory,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	AutoRun        bool   `json:"auto_run"`
	// InheritEnv passes Tash's complete host environment to plugin processes.
	// The default (false) gives plugins a small allowlisted base environment
	// plus the TASH_* variables and manifest "env" values. Plugins still run
	// with the user's privileges either way; this is not a sandbox.
	InheritEnv bool `json:"inherit_env,omitempty"`
}

var deckCards = []string{"status", "system", "tailscale", "tashnet", "docker", "pihole", "plugins", "quick", "activity"}

func Default() Config {
	host, _ := os.Hostname()
	if host == "" {
		host = "tash-node"
	}
	return Config{
		Version:         SchemaVersion,
		Theme:           "aurora",
		UIScale:         DefaultUIScale,
		Animations:      true,
		UseUnicode:      true,
		ShowBorders:     true,
		ShowClock:       true,
		ClockFormat:     DefaultClockFormat,
		ShowGradient:    true,
		ShowHost:        true,
		ShowFooterHints: true,
		RefreshSeconds:  5,
		AutoHideUnused:  true,
		Display: Display{
			DiskMode:       DefaultDiskMode,
			ShowGPU:        true,
			ShowSparklines: true,
			ShowNetRates:   true,
		},
		Privacy: DefaultPrivacy(),
		Modules: Modules{
			Docker: true, Tailscale: true, Tashnet: true,
			Catalog: true, Plugins: true, Map: true, NAS: true, PiHole: true,
		},
		Nav:    Nav{Position: "left"},
		Keymap: DefaultKeymap(),
		Deck: Deck{
			ShowSystem: true, ShowTailscale: true, ShowTashnet: true,
			ShowDocker: true, ShowPiHole: true, ShowPlugins: true, ShowQuickActions: true,
			ShowActivity: true, ShowStatus: true, Order: append([]string{}, deckCards...),
		},
		Map: Map{ShowRelays: true, ShowLabels: true, ShowGrid: true, AutoFit: true},
		Network: Network{
			ProbeTimeoutMS:      800,
			DiscoveryTTLSeconds: 20,
			PingTimeoutSeconds:  5,
		},
		Tashnet: Tashnet{
			AutoDiscover: true,
			Port:         47821,
			AgentID:      randomID(8),
			Name:         host,
		},
		NAS:     NAS{Enabled: true, QuotaBytes: DefaultNASQuotaBytes},
		PiHole:  PiHole{TimeoutSeconds: 4},
		Plugins: Plugins{TimeoutSeconds: 15, AutoRun: true},
		WebTerm: WebTerm{Port: DefaultWebTermPort},
	}
}

func DefaultPath() (string, error) {
	dir, err := platform.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// AcceptTerms records the user's acceptance of a Terms & Conditions version.
func (c *Config) AcceptTerms(ver string) {
	c.TermsAccepted = true
	c.TermsVersion = strings.TrimSpace(ver)
}

// HasAcceptedTerms reports whether the given Terms & Conditions version has
// been accepted by the user.
func (c Config) HasAcceptedTerms(ver string) bool {
	return c.TermsAccepted && c.TermsVersion == strings.TrimSpace(ver)
}

// Load reads config from path, creating a default config on first run.
func Load(path string) (Config, string, error) {
	if path == "" {
		p, err := DefaultPath()
		if err != nil {
			return Default(), "", err
		}
		path = p
	}
	cfg := Default()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg.Validate()
			if serr := SaveTo(path, cfg); serr != nil {
				return cfg, path, fmt.Errorf("create config: %w", serr)
			}
			return cfg, path, nil
		}
		return cfg, path, err
	}
	// Tolerate a UTF-8 BOM added by Notepad and similar Windows editors.
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if err := json.Unmarshal(b, &cfg); err != nil {
		if recovered, ok := recoverBackup(path); ok {
			return recovered, path, nil
		}
		return Default(), path, fmt.Errorf("parse %s: %w", path, err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err == nil {
		cfg.raw = raw
	}
	cfg.Validate()
	return cfg, path, nil
}

// recoverBackup scans the folder next to path for config.backup-*.json files
// and returns the most recent valid backup. It is used when the primary config
// cannot be parsed, so a hand-editing mistake does not wipe every setting.
func recoverBackup(path string) (Config, bool) {
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), "config.backup-*.json"))
	if err != nil || len(matches) == 0 {
		return Config{}, false
	}
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	for _, candidate := range matches {
		b, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
		cfg := Default()
		if err := json.Unmarshal(b, &cfg); err != nil {
			continue
		}
		cfg.Validate()
		return cfg, true
	}
	return Config{}, false
}

func (c *Config) Validate() {
	if c.Version <= 0 {
		c.Version = 1
	}
	// v1 predates the standalone NAS module toggle; keep the NAS page visible
	// for existing installs when upgrading. v3 adds the Pi-hole page.
	if c.Version < 2 {
		c.Modules.NAS = true
	}
	if c.Version < 3 {
		c.Modules.PiHole = true
	}
	if c.Version < SchemaVersion {
		c.Version = SchemaVersion
	}
	c.Theme = strings.ToLower(strings.TrimSpace(c.Theme))
	if !IsValidTheme(c.Theme) {
		c.Theme = "aurora"
	}
	if c.UIScale == 0 {
		c.UIScale = DefaultUIScale
	}
	c.UIScale = clamp(c.UIScale, MinUIScale, MaxUIScale)
	// Custom gradient endpoints are optional; empty means the active theme's
	// Primary -> Secondary colors. Invalid values fall back to the theme.
	c.GradientFrom = strings.ToUpper(strings.TrimSpace(c.GradientFrom))
	if c.GradientFrom != "" && !themeHexRe.MatchString(c.GradientFrom) {
		c.GradientFrom = ""
	}
	c.GradientTo = strings.ToUpper(strings.TrimSpace(c.GradientTo))
	if c.GradientTo != "" && !themeHexRe.MatchString(c.GradientTo) {
		c.GradientTo = ""
	}
	validDisk := false
	for _, m := range DiskModes {
		if c.Display.DiskMode == m {
			validDisk = true
			break
		}
	}
	if !validDisk {
		c.Display.DiskMode = DefaultDiskMode
	}
	// Privacy mode must never end up enabled with every category off by a
	// hand-edited or partial config; fail safe to all categories.
	if c.Privacy.Enabled && !c.Privacy.AnyField() {
		d := DefaultPrivacy()
		d.Enabled = true
		c.Privacy = d
	}
	c.RefreshSeconds = clamp(c.RefreshSeconds, 2, 300)
	c.Network.ProbeTimeoutMS = clamp(c.Network.ProbeTimeoutMS, 200, 5000)
	c.Network.DiscoveryTTLSeconds = clamp(c.Network.DiscoveryTTLSeconds, 5, 600)
	c.Network.PingTimeoutSeconds = clamp(c.Network.PingTimeoutSeconds, 2, 60)
	if strings.TrimSpace(c.ClockFormat) == "" {
		c.ClockFormat = DefaultClockFormat
	}
	c.ClockFormat = strings.TrimSpace(c.ClockFormat)
	c.ClockTimezone = strings.TrimSpace(c.ClockTimezone)
	if c.ClockTimezone != "" {
		if _, err := time.LoadLocation(c.ClockTimezone); err != nil {
			c.ClockTimezone = ""
		}
	}
	validPos := false
	for _, p := range NavPositions {
		if c.Nav.Position == p {
			validPos = true
			break
		}
	}
	if !validPos {
		c.Nav.Position = "left"
	}
	keys := DefaultKeymap()
	// Apply valid hand-edited overrides in action order. A binding is only
	// taken when it does not conflict with another action in the same scope;
	// anything invalid or conflicting is dropped and the action keeps its
	// default. Rebinding an action frees its previous key for later actions
	// in the same edit.
	for _, ka := range KeyActions {
		raw, ok := c.Keymap[ka.ID]
		if !ok {
			continue
		}
		nv := NormalizeKey(raw)
		if nv == "" || ReservedKey(nv) {
			continue
		}
		cur := keys[ka.ID]
		if nv == cur {
			continue
		}
		if _, conflict := KeyBindingConflict(ka.ID, nv, keys); conflict {
			continue
		}
		keys[ka.ID] = nv
	}
	c.Keymap = keys
	c.Tashnet.Port = clamp(c.Tashnet.Port, 1024, 65535)
	c.PiHole.URL = normalizePiHoleURL(c.PiHole.URL)
	c.PiHole.APIToken = strings.TrimSpace(c.PiHole.APIToken)
	c.PiHole.Password = strings.TrimSpace(c.PiHole.Password)
	if c.PiHole.TimeoutSeconds <= 0 {
		c.PiHole.TimeoutSeconds = 4
	}
	c.PiHole.TimeoutSeconds = clamp(c.PiHole.TimeoutSeconds, 1, 30)
	c.Plugins.TimeoutSeconds = clamp(c.Plugins.TimeoutSeconds, 2, 120)
	if c.Tashnet.AgentID == "" {
		c.Tashnet.AgentID = randomID(8)
	}
	if strings.TrimSpace(c.Tashnet.Name) == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "tash-node"
		}
		c.Tashnet.Name = host
	}
	c.Tashnet.Key = strings.TrimSpace(c.Tashnet.Key)
	if c.NAS.QuotaBytes <= 0 {
		c.NAS.QuotaBytes = DefaultNASQuotaBytes
	}
	if c.NAS.QuotaBytes < MinNASQuotaBytes {
		c.NAS.QuotaBytes = MinNASQuotaBytes
	}
	if c.NAS.QuotaBytes > MaxNASQuotaBytes {
		c.NAS.QuotaBytes = MaxNASQuotaBytes
	}
	c.NAS.Directory = strings.TrimSpace(c.NAS.Directory)
	// Normalize manual location keys so lookups are case-insensitive and
	// trailing dots are ignored even when config.json was edited by hand.
	locations := make(map[string]geo.Location, len(c.Locations))
	names := make([]string, 0, len(c.Locations))
	for name := range c.Locations {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		loc := c.Locations[name]
		key := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
		if key == "" || loc.Zero() || !loc.Valid() {
			continue
		}
		locations[key] = loc
	}
	c.Locations = locations
	if c.PluginConfig == nil {
		c.PluginConfig = map[string]map[string]any{}
	}
	seen := map[string]bool{}
	order := make([]string, 0, len(deckCards))
	for _, id := range c.Deck.Order {
		if !validCard(id) || seen[id] {
			continue
		}
		seen[id] = true
		order = append(order, id)
	}
	for _, id := range deckCards {
		if !seen[id] {
			order = append(order, id)
		}
	}
	c.Deck.Order = order
	if c.WebTerm.Port == 0 {
		c.WebTerm.Port = DefaultWebTermPort
	}
	c.WebTerm.Port = clamp(c.WebTerm.Port, 1024, 65535)
	c.WebTerm.Addr = strings.TrimSpace(c.WebTerm.Addr)
	c.DisabledPlugins = uniqueStrings(c.DisabledPlugins)
}

func validCard(id string) bool {
	for _, c := range deckCards {
		if c == id {
			return true
		}
	}
	// Deck cards contributed by plugins use "plugin:<plugin>:<card>" and are
	// validated against their manifest when the plugin manager loads.
	if strings.HasPrefix(id, "plugin:") {
		parts := strings.Split(id, ":")
		return len(parts) == 3 && parts[1] != "" && parts[2] != ""
	}
	return false
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// Save writes to the default path.
func Save(c Config) error {
	path, err := DefaultPath()
	if err != nil {
		return err
	}
	return SaveTo(path, c)
}

// SaveTo atomically writes config to path with owner-only permissions.
func SaveTo(path string, c Config) error {
	c.Validate()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := marshalConfig(c)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		// Windows has limited POSIX permission support; not fatal.
		_ = err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Windows can refuse replacement if a scanner has the file open.
		time.Sleep(30 * time.Millisecond)
		if err2 := os.Rename(tmpName, path); err2 != nil {
			return err
		}
	}
	return nil
}

// Backup copies the active config next to itself.
func Backup(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	dst := strings.TrimSuffix(path, ".json") + ".backup-" + time.Now().Format("20060102-150405") + ".json"
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return "", err
	}
	return dst, nil
}

// normalizePiHoleURL accepts an http(s) URL with a host and strips trailing
// slashes. Invalid or empty values are cleared so the page reports that it is
// not configured instead of sending requests to an unexpected target.
func normalizePiHoleURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// Redacted returns a copy safe for display in logs and the About screen.
func Redacted(c Config) Config {
	if c.Tashnet.Key != "" {
		c.Tashnet.Key = "••••••••••••"
	}
	if c.PiHole.Password != "" {
		c.PiHole.Password = "••••••••••••"
	}
	if c.PiHole.APIToken != "" {
		c.PiHole.APIToken = "••••••••••••"
	}
	return c
}

func (c Config) HasTashnetKey() bool { return strings.TrimSpace(c.Tashnet.Key) != "" }

func (c Config) CardEnabled(id string) bool {
	switch id {
	case "system":
		return c.Deck.ShowSystem
	case "tailscale":
		return c.Deck.ShowTailscale && c.Modules.Tailscale
	case "tashnet":
		return c.Deck.ShowTashnet && c.Modules.Tashnet
	case "docker":
		return c.Deck.ShowDocker && c.Modules.Docker
	case "pihole":
		return c.Deck.ShowPiHole && c.Modules.PiHole
	case "plugins":
		return c.Deck.ShowPlugins && c.Modules.Plugins
	case "quick":
		return c.Deck.ShowQuickActions
	case "activity":
		return c.Deck.ShowActivity
	case "status":
		return c.Deck.ShowStatus
	}
	if strings.HasPrefix(id, "plugin:") {
		// Hidden plugin cards are filtered through the plugin's card hidden
		// override in ExtensionSet; unknown cards are ignored on the Deck.
		return true
	}
	return false
}

func (c Config) PluginDir() string {
	if strings.TrimSpace(c.Plugins.Directory) != "" {
		return c.Plugins.Directory
	}
	dir, err := platform.PluginsDir()
	if err != nil {
		return filepath.Join(platform.HomeDir(), ".tash", "plugins")
	}
	return dir
}

func (c Config) InboxDir() string {
	if strings.TrimSpace(c.Tashnet.Inbox) != "" {
		return c.Tashnet.Inbox
	}
	dir, err := platform.InboxDir()
	if err != nil {
		return filepath.Join(platform.HomeDir(), ".tash", "inbox")
	}
	return dir
}

func (c Config) DataDir() string {
	dir, err := platform.DataDir()
	if err != nil {
		return filepath.Join(platform.HomeDir(), ".tash", "data")
	}
	return dir
}

// NASDir returns the folder that backs the local Tashnet NAS.
func (c Config) NASDir() string {
	if strings.TrimSpace(c.NAS.Directory) != "" {
		return c.NAS.Directory
	}
	dir, err := platform.NASDir()
	if err != nil {
		return filepath.Join(platform.HomeDir(), ".tash", "nas")
	}
	return dir
}

func (c Config) StacksDir() string {
	dir, err := platform.StacksDir()
	if err != nil {
		return filepath.Join(platform.HomeDir(), ".tash", "stacks")
	}
	return dir
}

func (c Config) IsPluginDisabled(id string) bool {
	for _, d := range c.DisabledPlugins {
		if d == id {
			return true
		}
	}
	return false
}

func (c *Config) SetPluginEnabled(id string, enabled bool) {
	if enabled {
		out := c.DisabledPlugins[:0]
		for _, d := range c.DisabledPlugins {
			if d != id {
				out = append(out, d)
			}
		}
		c.DisabledPlugins = out
		return
	}
	if !c.IsPluginDisabled(id) {
		c.DisabledPlugins = append(c.DisabledPlugins, id)
	}
}

func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// NormalizeKey maps user-entered key names (e.g. "space", "escape") to the
// strings Bubble Tea reports in KeyMsg.String(). Almost every key can be
// bound, including function keys, navigation keys, Ctrl/Alt combinations and
// arbitrary single runes; only empty input and Ctrl+C (the hard safety quit)
// return "".
func NormalizeKey(k string) string {
	if k == " " {
		return " "
	}
	s := strings.TrimSpace(k)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	// Friendly aliases for named keys.
	switch low {
	case "space":
		return " "
	case "escape":
		return "esc"
	case "return":
		return "enter"
	case "del":
		return "delete"
	case "pageup":
		return "pgup"
	case "pagedown", "pgdn":
		return "pgdown"
	}
	// Split an optional leading Alt modifier. Bubble Tea always prefixes
	// "alt+" in front of the rest of the key name.
	alt := false
	if strings.HasPrefix(low, "alt+") {
		alt = true
		s = s[4:]
		low = strings.ToLower(s)
		if low == "" {
			return ""
		}
		if low == "space" {
			return "alt+ "
		}
	}
	altPrefix := ""
	if alt {
		altPrefix = "alt+"
	}
	// A single rune (letter, digit, punctuation, non-ASCII character) is a
	// valid key on its own. A lone "+" is handled here before modifier parsing.
	if r := []rune(s); len(r) == 1 && r[0] != ' ' {
		if alt {
			c := r[0]
			if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
				// Terminals report alt+letter in lowercase; normalize so the
				// binding matches regardless of how the user typed it.
				return "alt+" + strings.ToLower(s)
			}
			return "alt+" + s
		}
		return s
	}
	// Named keys with no modifiers.
	switch low {
	case "esc", "enter", "tab", "backspace", "delete", "insert",
		"up", "down", "left", "right", "home", "end", "pgup", "pgdown",
		"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12",
		"f13", "f14", "f15", "f16", "f17", "f18", "f19", "f20":
		return altPrefix + low
	}
	// Modified navigation keys and control-symbol keys reported by Bubble Tea.
	switch low {
	case "shift+tab", "ctrl+home", "ctrl+end", "ctrl+shift+home", "ctrl+shift+end",
		"shift+home", "shift+end", "ctrl+pgup", "ctrl+pgdown",
		"ctrl+up", "ctrl+down", "ctrl+left", "ctrl+right",
		"shift+up", "shift+down", "shift+left", "shift+right",
		"ctrl+shift+up", "ctrl+shift+down", "ctrl+shift+left", "ctrl+shift+right":
		return altPrefix + low
	case "ctrl+@", "ctrl+\\", "ctrl+]", "ctrl+^", "ctrl+_":
		return altPrefix + low
	case "ctrl+space":
		return altPrefix + "ctrl+@"
	case "ctrl+c":
		return ""
	}
	if strings.HasPrefix(low, "ctrl+") {
		rest := s[len("ctrl+"):]
		r := []rune(rest)
		if len(r) == 1 {
			c := strings.ToLower(string(r[0]))
			// Bubble Tea names shared control codes after their navigation
			// key (KeyCtrlI is actually Tab, etc.). Keep the aliases for
			// plain Ctrl combinations so both terminal encodings match.
			switch c {
			case "h":
				if alt {
					// Alt+Ctrl+H is distinct from Alt+Backspace in Bubble Tea.
					return "alt+ctrl+h"
				}
				return "backspace"
			case "i":
				return altPrefix + "tab"
			case "m":
				return altPrefix + "enter"
			case "c":
				return ""
			}
			if c >= "a" && c <= "z" {
				return altPrefix + "ctrl+" + c
			}
		}
	}
	return ""
}

// ReservedKey reports whether a key cannot be assigned to a rebindable
// action. Every key is available except the hard-wired Ctrl+C quit safety
// net; blank input is rejected as well.
func ReservedKey(k string) bool {
	return k == "" || k == "ctrl+c"
}

// KeyLabel returns a human-friendly label for a bound key value.
func KeyLabel(k string) string {
	if k == " " {
		return "space"
	}
	return k
}

// Key returns the key bound to an action, falling back to its default.
func (c Config) Key(action string) string {
	if k, ok := c.Keymap[action]; ok && k != "" {
		return k
	}
	if k, ok := DefaultKeymap()[action]; ok {
		return k
	}
	return ""
}

// ClockLocation returns the configured timezone, or nil for the system zone.
func (c Config) ClockLocation() *time.Location {
	if c.ClockTimezone == "" {
		return nil
	}
	loc, err := time.LoadLocation(c.ClockTimezone)
	if err != nil {
		return nil
	}
	return loc
}

// FormatClock renders t in the configured timezone and layout. An empty
// timezone means the system's local time.
func (c Config) FormatClock(t time.Time) string {
	layout := c.ClockFormat
	if layout == "" {
		layout = DefaultClockFormat
	}
	if loc := c.ClockLocation(); loc != nil {
		t = t.In(loc)
	} else {
		t = t.Local()
	}
	return t.Format(layout)
}

// FindLocation returns a configured override for a device name or DNS name.
func (c Config) FindLocation(names ...string) (geo.Location, bool) {
	for _, name := range names {
		key := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
		if key == "" {
			continue
		}
		if loc, ok := c.Locations[key]; ok && loc.Valid() {
			return loc, true
		}
	}
	return geo.Location{}, false
}

// Custom themes --------------------------------------------------------------

var (
	themeSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	themeHexRe  = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

// ThemesDir returns the folder that holds custom theme JSON files.
func ThemesDir() (string, error) {
	base, err := platform.ConfigDir()
	if err != nil {
		home := platform.HomeDir()
		if home == "" {
			return "", err
		}
		return filepath.Join(home, ".tash", "themes"), nil
	}
	return filepath.Join(base, "themes"), nil
}

// ValidThemeSlug reports whether name is a safe custom theme identifier.
func ValidThemeSlug(name string) bool {
	return themeSlugRe.MatchString(strings.ToLower(strings.TrimSpace(name)))
}

func builtinTheme(name string) bool {
	for _, t := range Themes {
		if t == name {
			return true
		}
	}
	return false
}

func validThemeColors(colors map[string]string) bool {
	if len(colors) == 0 {
		return false
	}
	for k, v := range colors {
		known := false
		for _, s := range ThemeSlots {
			if s == k {
				known = true
				break
			}
		}
		if !known || !themeHexRe.MatchString(v) {
			return false
		}
	}
	return true
}

// LoadCustomTheme reads a single custom theme file. Bare names are normalized
// to a safe lower-case slug; anything else is rejected.
func LoadCustomTheme(name string) (CustomTheme, bool) {
	slug := strings.ToLower(strings.TrimSpace(name))
	if !themeSlugRe.MatchString(slug) {
		return CustomTheme{}, false
	}
	dir, err := ThemesDir()
	if err != nil {
		return CustomTheme{}, false
	}
	b, err := os.ReadFile(filepath.Join(dir, slug+".json"))
	if err != nil {
		return CustomTheme{}, false
	}
	var ct CustomTheme
	if err := json.Unmarshal(b, &ct); err != nil {
		return CustomTheme{}, false
	}
	ct.Name = strings.ToLower(strings.TrimSpace(ct.Name))
	if ct.Name == "" {
		ct.Name = slug
	}
	if ct.Name != slug {
		return CustomTheme{}, false
	}
	if strings.TrimSpace(ct.Accent) != "" && !themeHexRe.MatchString(strings.TrimSpace(ct.Accent)) {
		return CustomTheme{}, false
	}
	if ct.Colors != nil && !validThemeColors(ct.Colors) {
		return CustomTheme{}, false
	}
	if strings.TrimSpace(ct.Accent) == "" && len(ct.Colors) == 0 {
		return CustomTheme{}, false
	}
	ct.Accent = strings.TrimSpace(ct.Accent)
	return ct, true
}

// CustomThemeNames returns the sorted names of valid custom themes stored in
// the themes folder. Built-in names are never duplicated.
func CustomThemeNames() []string {
	dir, err := ThemesDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		slug := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
		if builtinTheme(slug) || !themeSlugRe.MatchString(slug) {
			continue
		}
		if _, ok := LoadCustomTheme(slug); ok {
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out
}

// IsValidTheme reports whether name is a built-in or stored custom theme.
func IsValidTheme(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if builtinTheme(name) {
		return true
	}
	_, ok := LoadCustomTheme(name)
	return ok
}

// SaveCustomTheme validates and atomically writes a custom theme JSON file to
// the themes folder with owner-only permissions. It returns the file path.
func SaveCustomTheme(name, accent string, colors map[string]string) (string, error) {
	slug := strings.ToLower(strings.TrimSpace(name))
	if !themeSlugRe.MatchString(slug) {
		return "", fmt.Errorf("invalid theme name %q: use 1-32 lowercase letters, digits, - or _", name)
	}
	if builtinTheme(slug) {
		return "", fmt.Errorf("theme name %q is reserved for a built-in theme", slug)
	}
	accent = strings.ToUpper(strings.TrimSpace(accent))
	if !themeHexRe.MatchString(accent) {
		return "", fmt.Errorf("invalid accent color %q: want #RRGGBB", accent)
	}
	if len(colors) > 0 && !validThemeColors(colors) {
		return "", fmt.Errorf("theme palette contains an unknown slot or invalid color")
	}
	clean := make(map[string]string, len(colors))
	for k, v := range colors {
		clean[k] = strings.ToUpper(v)
	}
	ct := CustomTheme{Name: slug, Accent: accent, Colors: clean}
	dir, err := ThemesDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(ct, "", "  ")
	if err != nil {
		return "", err
	}
	b = append(b, '\n')
	path := filepath.Join(dir, slug+".json")
	if err := writeAtomic(path, b); err != nil {
		return "", err
	}
	return path, nil
}

func writeAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".theme-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = err // Windows has limited POSIX permission support.
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		time.Sleep(30 * time.Millisecond)
		if err2 := os.Rename(tmpName, path); err2 != nil {
			return err
		}
	}
	return nil
}

func (c *Config) SetLocation(name string, loc geo.Location) {
	if c.Locations == nil {
		c.Locations = map[string]geo.Location{}
	}
	key := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if key == "" {
		return
	}
	if loc.Zero() {
		delete(c.Locations, key)
		return
	}
	c.Locations[key] = loc
}

// marshalConfig encodes c while preserving fields from newer Tash versions
// that this binary does not know about. That lets a user downgrade, keep
// running, and re-upgrade without losing newer settings.
func marshalConfig(c Config) ([]byte, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	if len(c.raw) == 0 {
		return json.MarshalIndent(c, "", "  ")
	}
	var cur map[string]any
	if err := json.Unmarshal(b, &cur); err != nil {
		return nil, err
	}
	mergePreserved(cur, c.raw, reflect.TypeOf(Config{}))
	return json.MarshalIndent(cur, "", "  ")
}

func mergePreserved(cur, orig map[string]any, typ reflect.Type) {
	if typ.Kind() != reflect.Struct {
		return
	}
	fields := make(map[string]reflect.Type)
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.PkgPath != "" {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" {
			name = f.Name
		}
		fields[name] = derefType(f.Type)
	}
	for k, ov := range orig {
		ft, known := fields[k]
		if !known {
			cur[k] = ov
			continue
		}
		if ft.Kind() == reflect.Struct {
			cm, cok := cur[k].(map[string]any)
			om, ook := ov.(map[string]any)
			if cok && ook {
				mergePreserved(cm, om, ft)
			}
		}
	}
}

func derefType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t
}
