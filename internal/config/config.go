// Package config loads and persists Tash's user configuration.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/platform"
)

const SchemaVersion = 1

var Themes = []string{"aurora", "nord", "gruvbox", "dracula", "solarized", "mono"}

type Config struct {
	Version         int                       `json:"version"`
	TermsAccepted   bool                      `json:"terms_accepted"`
	TermsVersion    string                    `json:"terms_version,omitempty"`
	Theme           string                    `json:"theme"`
	Compact         bool                      `json:"compact"`
	Animations      bool                      `json:"animations"`
	UseUnicode      bool                      `json:"use_unicode"`
	ShowBorders     bool                      `json:"show_borders"`
	ShowClock       bool                      `json:"show_clock"`
	RefreshSeconds  int                       `json:"refresh_seconds"`
	AutoHideUnused  bool                      `json:"auto_hide_unused"`
	Modules         Modules                   `json:"modules"`
	Deck            Deck                      `json:"deck"`
	Map             Map                       `json:"map"`
	Network         Network                   `json:"network"`
	Tashnet         Tashnet                   `json:"tashnet"`
	NAS             NAS                       `json:"nas"`
	Plugins         Plugins                   `json:"plugins"`
	Locations       map[string]geo.Location   `json:"locations,omitempty"`
	DisabledPlugins []string                  `json:"disabled_plugins,omitempty"`
	PluginConfig    map[string]map[string]any `json:"plugin_config,omitempty"`
}

type Modules struct {
	Docker    bool `json:"docker"`
	Tailscale bool `json:"tailscale"`
	Tashnet   bool `json:"tashnet"`
	Catalog   bool `json:"catalog"`
	Plugins   bool `json:"plugins"`
	Map       bool `json:"map"`
}

type Deck struct {
	ShowSystem       bool     `json:"show_system"`
	ShowTailscale    bool     `json:"show_tailscale"`
	ShowTashnet      bool     `json:"show_tashnet"`
	ShowDocker       bool     `json:"show_docker"`
	ShowPlugins      bool     `json:"show_plugins"`
	ShowQuickActions bool     `json:"show_quick_actions"`
	ShowActivity     bool     `json:"show_activity"`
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
}

// NAS configures the Tashnet shared storage space. QuotaBytes is the total
// allocation across all files stored in the NAS folder.
type NAS struct {
	Enabled    bool   `json:"enabled"`
	QuotaBytes int64  `json:"quota_bytes"`
	Directory  string `json:"directory,omitempty"`
}

const (
	DefaultNASQuotaBytes int64 = 10 << 30  // 10 GiB
	MinNASQuotaBytes     int64 = 1 << 20   // 1 MiB
	MaxNASQuotaBytes     int64 = 10 << 40  // 10 TiB
)

type Plugins struct {
	Directory      string `json:"directory,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	AutoRun        bool   `json:"auto_run"`
}

var deckCards = []string{"system", "tailscale", "tashnet", "docker", "plugins", "quick", "activity"}

func Default() Config {
	host, _ := os.Hostname()
	if host == "" {
		host = "tash-node"
	}
	return Config{
		Version:        SchemaVersion,
		Theme:          "aurora",
		Animations:     true,
		UseUnicode:     true,
		ShowBorders:    true,
		ShowClock:      true,
		RefreshSeconds: 5,
		AutoHideUnused: true,
		Modules: Modules{
			Docker: true, Tailscale: true, Tashnet: true,
			Catalog: true, Plugins: true, Map: true,
		},
		Deck: Deck{
			ShowSystem: true, ShowTailscale: true, ShowTashnet: true,
			ShowDocker: true, ShowPlugins: true, ShowQuickActions: true,
			ShowActivity: true, Order: append([]string{}, deckCards...),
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
		Plugins: Plugins{TimeoutSeconds: 15, AutoRun: true},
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
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Default(), path, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.Validate()
	return cfg, path, nil
}

func (c *Config) Validate() {
	if c.Version <= 0 {
		c.Version = SchemaVersion
	}
	validTheme := false
	for _, t := range Themes {
		if c.Theme == t {
			validTheme = true
			break
		}
	}
	if !validTheme {
		c.Theme = "aurora"
	}
	c.RefreshSeconds = clamp(c.RefreshSeconds, 2, 300)
	c.Network.ProbeTimeoutMS = clamp(c.Network.ProbeTimeoutMS, 200, 5000)
	c.Network.DiscoveryTTLSeconds = clamp(c.Network.DiscoveryTTLSeconds, 5, 600)
	c.Network.PingTimeoutSeconds = clamp(c.Network.PingTimeoutSeconds, 2, 60)
	c.Tashnet.Port = clamp(c.Tashnet.Port, 1024, 65535)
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
	c.DisabledPlugins = uniqueStrings(c.DisabledPlugins)
}

func validCard(id string) bool {
	for _, c := range deckCards {
		if c == id {
			return true
		}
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
	b, err := json.MarshalIndent(c, "", "  ")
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

// Redacted returns a copy safe for display in logs and the About screen.
func Redacted(c Config) Config {
	if c.Tashnet.Key != "" {
		c.Tashnet.Key = "••••••••••••"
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
	case "plugins":
		return c.Deck.ShowPlugins && c.Modules.Plugins
	case "quick":
		return c.Deck.ShowQuickActions
	case "activity":
		return c.Deck.ShowActivity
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
