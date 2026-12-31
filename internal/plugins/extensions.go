package plugins

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"tash.dev/tash/internal/config"
)

// ModuleSpec adds a module (a named capability/page) to Tash from a plugin.
type ModuleSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

// SettingSpec adds a configurable setting exposed in Settings and passed to
// the plugin as Input.Config. Values are stored in config.PluginConfig[plugin].
type SettingSpec struct {
	ID          string   `json:"id"`
	Name        string   `json:"name,omitempty"`
	Label       string   `json:"label,omitempty"`
	Description string   `json:"description,omitempty"`
	Type        string   `json:"type,omitempty"` // text, bool, number, choice, password
	Default     any      `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
}

func (s SettingSpec) DisplayName() string {
	if strings.TrimSpace(s.Label) != "" {
		return strings.TrimSpace(s.Label)
	}
	if strings.TrimSpace(s.Name) != "" {
		return strings.TrimSpace(s.Name)
	}
	return s.ID
}

// TabSpec adds a tab to the plugin UI/extension surface. Widgets can set
// their Tab field to group themselves under a declared tab.
type TabSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Module      string `json:"module,omitempty"`
}

// CardSpec adds a dedicated Deck card backed by one of the plugin's widgets.
type CardSpec struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Widget      string `json:"widget,omitempty"`
}

// CatalogAppSpec adds a custom app to the Catalog. It mirrors the useful
// fields of catalog.App so plugins can contribute apps without importing
// internal packages.
type CatalogAppSpec struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Icon        string              `json:"icon,omitempty"`
	Tagline     string              `json:"tagline,omitempty"`
	Description string              `json:"description"`
	Category    string              `json:"category"`
	Tags        []string            `json:"tags,omitempty"`
	Homepage    string              `json:"homepage,omitempty"`
	Kind        string              `json:"kind,omitempty"` // docker or system
	Popular     bool                `json:"popular,omitempty"`
	Ports       []CatalogAppPort    `json:"ports,omitempty"`
	WebUI       string              `json:"webui,omitempty"`
	Notes       []string            `json:"notes,omitempty"`
	Requires    []string            `json:"requires,omitempty"`
	Detect      []string            `json:"detect,omitempty"`
	Install     map[string][]string `json:"install,omitempty"`
	Uninstall   map[string][]string `json:"uninstall,omitempty"`
	Compose     string              `json:"compose,omitempty"`
}

type CatalogAppPort struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Port  int    `json:"port"`
	Proto string `json:"proto,omitempty"`
}

var (
	extIDRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	catalogIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)
)

// AllowedPermissions is the closed set of permission names a manifest may
// declare. Unknown names are rejected so typos are caught at load time.
var AllowedPermissions = map[string]bool{
	"network": true, "filesystem": true, "process": true, "docker": true,
	"system": true, "nas": true, "config": true, "notifications": true,
}

// BuiltinModules lists Tash's built-in module identifiers that plugins may
// rename or remove from the extension surface.
var BuiltinModules = map[string]bool{
	"docker": true, "tailscale": true, "tashnet": true, "catalog": true,
	"plugins": true, "map": true, "nas": true, "pihole": true,
}

func validateExtensions(mf *Manifest) error {
	if mf.Concurrency == 0 {
		mf.Concurrency = 1
	}
	if mf.Concurrency < 1 {
		mf.Concurrency = 1
	}
	if mf.Concurrency > 8 {
		mf.Concurrency = 8
	}
	// Modules.
	if len(mf.Modules) > 16 {
		return fmt.Errorf("too many modules (max 16)")
	}
	seen := map[string]bool{}
	for i := range mf.Modules {
		mod := &mf.Modules[i]
		mod.ID = strings.TrimSpace(mod.ID)
		if !extIDRe.MatchString(mod.ID) {
			return fmt.Errorf("module %d: invalid id %q", i, mod.ID)
		}
		if seen[mod.ID] {
			return fmt.Errorf("duplicate module id %q", mod.ID)
		}
		seen[mod.ID] = true
		if strings.TrimSpace(mod.Name) == "" {
			mod.Name = mod.ID
		}
	}
	// Settings.
	if len(mf.Settings) > 32 {
		return fmt.Errorf("too many settings (max 32)")
	}
	seen = map[string]bool{}
	settings := make([]SettingSpec, 0, len(mf.Settings))
	for i := range mf.Settings {
		s := mf.Settings[i]
		s.ID = strings.TrimSpace(s.ID)
		if !extIDRe.MatchString(s.ID) {
			return fmt.Errorf("setting %d: invalid id %q", i, s.ID)
		}
		if seen[s.ID] {
			return fmt.Errorf("duplicate setting id %q", s.ID)
		}
		seen[s.ID] = true
		s.Type = strings.ToLower(strings.TrimSpace(s.Type))
		switch s.Type {
		case "":
			s.Type = "text"
		case "text", "bool", "number", "choice", "password":
		default:
			return fmt.Errorf("setting %s: unknown type %q", s.ID, s.Type)
		}
		if s.Type == "choice" && len(s.Options) == 0 {
			return fmt.Errorf("setting %s: choice type requires options", s.ID)
		}
		if len(s.Options) > 32 {
			return fmt.Errorf("setting %s: too many options", s.ID)
		}
		// Normalize the default so bad defaults fail validation rather than
		// surfacing later during a plugin run.
		if s.Default != nil {
			if _, ok := normalizeSettingValue(s, s.Default); !ok {
				return fmt.Errorf("setting %s: invalid default %v for type %s", s.ID, s.Default, s.Type)
			}
		}
		if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
			return fmt.Errorf("setting %s: min is greater than max", s.ID)
		}
		settings = append(settings, s)
	}
	mf.Settings = settings
	// Tabs.
	if len(mf.Tabs) > 16 {
		return fmt.Errorf("too many tabs (max 16)")
	}
	seen = map[string]bool{}
	for i := range mf.Tabs {
		t := &mf.Tabs[i]
		t.ID = strings.TrimSpace(t.ID)
		if !extIDRe.MatchString(t.ID) {
			return fmt.Errorf("tab %d: invalid id %q", i, t.ID)
		}
		if seen[t.ID] {
			return fmt.Errorf("duplicate tab id %q", t.ID)
		}
		seen[t.ID] = true
		if strings.TrimSpace(t.Name) == "" {
			t.Name = t.ID
		}
	}
	// Deck cards.
	if len(mf.Cards) > 16 {
		return fmt.Errorf("too many cards (max 16)")
	}
	seen = map[string]bool{}
	for i := range mf.Cards {
		c := &mf.Cards[i]
		c.ID = strings.TrimSpace(c.ID)
		if !extIDRe.MatchString(c.ID) {
			return fmt.Errorf("card %d: invalid id %q", i, c.ID)
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate card id %q", c.ID)
		}
		seen[c.ID] = true
		if strings.TrimSpace(c.Title) == "" {
			c.Title = mf.Name
		}
	}
	// Rename/remove maps.
	if len(mf.RenameModules) > 32 || len(mf.RemoveModules) > 32 ||
		len(mf.RenameSettings) > 32 || len(mf.RemoveSettings) > 32 {
		return fmt.Errorf("too many rename/remove overrides")
	}
	for id, name := range mf.RenameModules {
		if !extIDRe.MatchString(id) {
			return fmt.Errorf("rename_modules: invalid id %q", id)
		}
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("rename_modules: empty name for %q", id)
		}
	}
	for _, id := range mf.RemoveModules {
		if !extIDRe.MatchString(id) {
			return fmt.Errorf("remove_modules: invalid id %q", id)
		}
	}
	for id, name := range mf.RenameSettings {
		if !extIDRe.MatchString(id) {
			return fmt.Errorf("rename_settings: invalid id %q", id)
		}
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("rename_settings: empty name for %q", id)
		}
	}
	for _, id := range mf.RemoveSettings {
		if !extIDRe.MatchString(id) {
			return fmt.Errorf("remove_settings: invalid id %q", id)
		}
	}
	// Permissions.
	if len(mf.Permissions) > 16 {
		return fmt.Errorf("too many permissions (max 16)")
	}
	seen = map[string]bool{}
	perms := make([]string, 0, len(mf.Permissions))
	for _, p := range mf.Permissions {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if !AllowedPermissions[p] {
			return fmt.Errorf("unknown permission %q", p)
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		perms = append(perms, p)
	}
	sort.Strings(perms)
	mf.Permissions = perms
	// Catalog apps.
	if len(mf.CatalogApps) > 16 {
		return fmt.Errorf("too many catalog_apps (max 16)")
	}
	seen = map[string]bool{}
	for i := range mf.CatalogApps {
		a := &mf.CatalogApps[i]
		a.ID = strings.TrimSpace(a.ID)
		if !catalogIDRe.MatchString(a.ID) {
			return fmt.Errorf("catalog_apps %d: invalid id %q", i, a.ID)
		}
		if seen[a.ID] {
			return fmt.Errorf("catalog_apps: duplicate id %q", a.ID)
		}
		seen[a.ID] = true
		if strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Description) == "" || strings.TrimSpace(a.Category) == "" {
			return fmt.Errorf("catalog_apps %s: name, description and category are required", a.ID)
		}
		if strings.TrimSpace(a.Tagline) == "" {
			a.Tagline = a.Description
		}
		a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
		if a.Kind == "" {
			a.Kind = "system"
		}
		switch a.Kind {
		case "system":
			if len(a.Install) == 0 {
				return fmt.Errorf("catalog_apps %s: system apps need install plans", a.ID)
			}
		case "docker":
			if strings.TrimSpace(a.Compose) == "" {
				return fmt.Errorf("catalog_apps %s: docker apps need a compose template", a.ID)
			}
		default:
			return fmt.Errorf("catalog_apps %s: unknown kind %q", a.ID, a.Kind)
		}
	}
	return nil
}

// normalizeSettingValue coerces a stored/default value to the setting's type.
func normalizeSettingValue(s SettingSpec, v any) (any, bool) {
	switch s.Type {
	case "bool":
		switch t := v.(type) {
		case bool:
			return t, true
		case string:
			switch strings.ToLower(strings.TrimSpace(t)) {
			case "true", "1", "yes", "on":
				return true, true
			case "false", "0", "no", "off", "":
				return false, true
			}
		case float64:
			return t != 0, true
		case int:
			return t != 0, true
		}
		return nil, false
	case "number":
		var f float64
		switch t := v.(type) {
		case float64:
			f = t
		case float32:
			f = float64(t)
		case int:
			f = float64(t)
		case int64:
			f = float64(t)
		case json.Number:
			n, err := t.Float64()
			if err != nil {
				return nil, false
			}
			f = n
		case string:
			if strings.TrimSpace(t) == "" {
				f = 0
			} else if _, err := fmt.Sscanf(strings.TrimSpace(t), "%f", &f); err != nil {
				return nil, false
			}
		default:
			return nil, false
		}
		if s.Min != nil && f < *s.Min {
			return nil, false
		}
		if s.Max != nil && f > *s.Max {
			return nil, false
		}
		return f, true
	case "choice":
		str, ok := v.(string)
		if !ok {
			return nil, false
		}
		for _, opt := range s.Options {
			if opt == str {
				return str, true
			}
		}
		return nil, false
	case "password", "text":
		str, ok := v.(string)
		if !ok {
			return nil, false
		}
		return str, true
	}
	return nil, false
}

func defaultSettingValue(s SettingSpec) any {
	if s.Default != nil {
		if v, ok := normalizeSettingValue(s, s.Default); ok {
			return v
		}
	}
	switch s.Type {
	case "bool":
		return false
	case "number":
		return float64(0)
	case "choice":
		if len(s.Options) > 0 {
			return s.Options[0]
		}
		return ""
	default:
		return ""
	}
}

// EffectiveConfig merges manifest defaults with the user's saved values. Raw
// plugin_config entries that are not declared settings are passed through
// untouched so existing plugins keep working after they adopt manifest
// settings; declared settings are normalized and fall back to their defaults
// when missing or invalid.
func EffectiveConfig(mf Manifest, cfg config.Config, pluginID string) map[string]any {
	out := map[string]any{}
	vals := map[string]any(nil)
	if cfg.PluginConfig != nil {
		vals = cfg.PluginConfig[pluginID]
	}
	for k, v := range vals {
		out[k] = v
	}
	for _, s := range mf.Settings {
		out[s.ID] = defaultSettingValue(s)
	}
	for _, s := range mf.Settings {
		raw, exists := vals[s.ID]
		if !exists {
			continue
		}
		if v, ok := normalizeSettingValue(s, raw); ok {
			out[s.ID] = v
		}
	}
	return out
}

// ValidateSettingValue checks a value for one setting spec.
func ValidateSettingValue(s SettingSpec, v any) (any, error) {
	nv, ok := normalizeSettingValue(s, v)
	if !ok {
		return nil, fmt.Errorf("invalid value for %s (%s)", s.ID, s.Type)
	}
	return nv, nil
}

// ExtensionModule is a module contributed by a plugin (or a built-in module
// renamed/hidden by one).
type ExtensionModule struct {
	PluginID    string `json:"plugin_id"`
	PluginName  string `json:"plugin_name"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Builtin     bool   `json:"builtin,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// ExtensionSetting is a plugin-declared setting with its effective value.
type ExtensionSetting struct {
	PluginID    string   `json:"plugin_id"`
	PluginName  string   `json:"plugin_name"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Type        string   `json:"type"`
	Value       any      `json:"value"`
	Default     any      `json:"default"`
	Options     []string `json:"options,omitempty"`
	Enabled     bool     `json:"enabled"`
}

type ExtensionTab struct {
	PluginID    string `json:"plugin_id"`
	PluginName  string `json:"plugin_name"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Module      string `json:"module,omitempty"`
	Enabled     bool   `json:"enabled"`
}

type ExtensionCard struct {
	PluginID    string `json:"plugin_id"`
	PluginName  string `json:"plugin_name"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Widget      string `json:"widget,omitempty"`
	Enabled     bool   `json:"enabled"`
}

type ExtensionCatalogApp struct {
	PluginID   string         `json:"plugin_id"`
	PluginName string         `json:"plugin_name"`
	App        CatalogAppSpec `json:"app"`
	Enabled    bool           `json:"enabled"`
}

// ExtensionSet aggregates every valid, enabled plugin's extensions plus the
// rename/remove overrides plugins declare for built-in modules and settings.
type ExtensionSet struct {
	Modules         []ExtensionModule     `json:"modules,omitempty"`
	Settings        []ExtensionSetting    `json:"settings,omitempty"`
	Tabs            []ExtensionTab        `json:"tabs,omitempty"`
	Cards           []ExtensionCard       `json:"cards,omitempty"`
	CatalogApps     []ExtensionCatalogApp `json:"catalog_apps,omitempty"`
	ModuleRenames   map[string]string     `json:"module_renames,omitempty"`
	RemovedModules  []string              `json:"removed_modules,omitempty"`
	SettingRenames  map[string]string     `json:"setting_renames,omitempty"`
	RemovedSettings []string              `json:"removed_settings,omitempty"`
}

// BuildExtensions computes the aggregated extension set from plugin statuses.
// Disabled or broken plugins contribute nothing.
func BuildExtensions(statuses []PluginStatus, cfg config.Config) ExtensionSet {
	ext := ExtensionSet{
		ModuleRenames:  map[string]string{},
		SettingRenames: map[string]string{},
	}
	removedMod := map[string]bool{}
	removedSet := map[string]bool{}
	var mods []ExtensionModule
	for _, st := range statuses {
		if st.Broken || !st.Enabled {
			continue
		}
		mf := st.Manifest
		for id, name := range mf.RenameModules {
			ext.ModuleRenames[id] = name
		}
		for _, id := range mf.RemoveModules {
			if BuiltinModules[id] || extIDRe.MatchString(id) {
				removedMod[id] = true
			}
		}
		for id, name := range mf.RenameSettings {
			ext.SettingRenames[id] = name
		}
		for _, id := range mf.RemoveSettings {
			removedSet[id] = true
		}
		// Add modules (with removal applied to plugin modules too).
		for _, mod := range mf.Modules {
			if removedMod[mod.ID] {
				continue
			}
			name := mod.Name
			if n := ext.ModuleRenames[mod.ID]; n != "" {
				name = n
			}
			mods = append(mods, ExtensionModule{
				PluginID: mf.ID, PluginName: mf.Name, ID: mod.ID, Name: name,
				Description: mod.Description, Icon: mod.Icon, Enabled: true,
			})
		}
		for _, s := range mf.Settings {
			if removedSet[s.ID] {
				continue
			}
			name := s.DisplayName()
			if n := ext.SettingRenames[s.ID]; n != "" {
				name = n
			}
			vals := EffectiveConfig(mf, cfg, mf.ID)
			ext.Settings = append(ext.Settings, ExtensionSetting{
				PluginID: mf.ID, PluginName: mf.Name, ID: s.ID, Name: name,
				Description: s.Description, Type: s.Type, Value: vals[s.ID],
				Default: defaultSettingValue(s), Options: append([]string(nil), s.Options...),
				Enabled: true,
			})
		}
		for _, t := range mf.Tabs {
			ext.Tabs = append(ext.Tabs, ExtensionTab{
				PluginID: mf.ID, PluginName: mf.Name, ID: t.ID, Name: t.Name,
				Description: t.Description, Icon: t.Icon, Module: t.Module, Enabled: true,
			})
		}
		for _, c := range mf.Cards {
			hidden := configBool(cfg.PluginConfig, mf.ID, "__card_hidden_"+c.ID)
			title := c.Title
			if n := configString(cfg.PluginConfig, mf.ID, "__card_title_"+c.ID); n != "" {
				title = n
			}
			ext.Cards = append(ext.Cards, ExtensionCard{
				PluginID: mf.ID, PluginName: mf.Name, ID: c.ID, Title: title,
				Description: c.Description, Widget: c.Widget, Enabled: !hidden,
			})
		}
		for _, a := range mf.CatalogApps {
			ext.CatalogApps = append(ext.CatalogApps, ExtensionCatalogApp{
				PluginID: mf.ID, PluginName: mf.Name, App: a, Enabled: true,
			})
		}
	}
	// Rename built-in modules too and collect hidden built-ins.
	for id := range BuiltinModules {
		if removedMod[id] {
			ext.RemovedModules = append(ext.RemovedModules, id)
			continue
		}
		name := ""
		if n := ext.ModuleRenames[id]; n != "" {
			name = n
		}
		ext.Modules = append(ext.Modules, ExtensionModule{
			PluginID: "", PluginName: "Tash", ID: id, Name: name,
			Builtin: true, Enabled: true,
		})
	}
	ext.Modules = append(ext.Modules, mods...)
	for id := range removedSet {
		ext.RemovedSettings = append(ext.RemovedSettings, id)
	}
	sort.SliceStable(ext.Modules, func(i, j int) bool {
		if ext.Modules[i].Builtin != ext.Modules[j].Builtin {
			return ext.Modules[i].Builtin
		}
		return ext.Modules[i].ID < ext.Modules[j].ID
	})
	sort.Strings(ext.RemovedModules)
	sort.Strings(ext.RemovedSettings)
	return ext
}

func configString(m map[string]map[string]any, plugin, key string) string {
	if m == nil {
		return ""
	}
	vals := m[plugin]
	if vals == nil {
		return ""
	}
	s, _ := vals[key].(string)
	return strings.TrimSpace(s)
}

func configBool(m map[string]map[string]any, plugin, key string) bool {
	if m == nil {
		return false
	}
	vals := m[plugin]
	if vals == nil {
		return false
	}
	switch v := vals[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true") || v == "1"
	}
	return false
}

// Extensions returns the aggregated extension set from the manager's current
// plugin statuses.
func (m *Manager) Extensions() ExtensionSet {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	return BuildExtensions(m.Statuses(), cfg)
}

// PluginSetting finds one manifest setting by plugin and setting id.
func (m *Manager) PluginSetting(pluginID, settingID string) (Manifest, SettingSpec, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mf := range m.manifests {
		if mf.ID != pluginID {
			continue
		}
		for _, s := range mf.Settings {
			if s.ID == settingID {
				return mf, s, true
			}
		}
	}
	return Manifest{}, SettingSpec{}, false
}

// SetPluginSetting validates and stores a setting value in cfg.PluginConfig.
func SetPluginSetting(cfg *config.Config, pluginID string, s SettingSpec, raw any) error {
	nv, err := ValidateSettingValue(s, raw)
	if err != nil {
		return err
	}
	if cfg.PluginConfig == nil {
		cfg.PluginConfig = map[string]map[string]any{}
	}
	if cfg.PluginConfig[pluginID] == nil {
		cfg.PluginConfig[pluginID] = map[string]any{}
	}
	cfg.PluginConfig[pluginID][s.ID] = nv
	return nil
}

// SetCardHidden toggles a plugin Deck card's hidden override.
func SetCardHidden(cfg *config.Config, pluginID, cardID string, hidden bool) {
	if cfg.PluginConfig == nil {
		cfg.PluginConfig = map[string]map[string]any{}
	}
	if cfg.PluginConfig[pluginID] == nil {
		cfg.PluginConfig[pluginID] = map[string]any{}
	}
	cfg.PluginConfig[pluginID]["__card_hidden_"+cardID] = hidden
}

// CardHidden reports whether a plugin Deck card is hidden by user override.
func CardHidden(cfg config.Config, pluginID, cardID string) bool {
	return configBool(cfg.PluginConfig, pluginID, "__card_hidden_"+cardID)
}

// ParseSettingValue parses a CLI/UI string into the typed setting value.
func ParseSettingValue(s SettingSpec, raw string) (any, error) {
	switch s.Type {
	case "bool":
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true", "1", "yes", "on":
			return ValidateSettingValue(s, true)
		case "false", "0", "no", "off":
			return ValidateSettingValue(s, false)
		}
		return nil, fmt.Errorf("expected true or false")
	case "number":
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, fmt.Errorf("expected a number")
		}
		var f float64
		if _, err := fmt.Sscanf(trimmed, "%f", &f); err != nil {
			return nil, fmt.Errorf("expected a number")
		}
		return ValidateSettingValue(s, f)
	case "choice":
		return ValidateSettingValue(s, strings.TrimSpace(raw))
	default:
		return ValidateSettingValue(s, raw)
	}
}

// CatalogAppPackage validates and returns the catalog apps declared by all
// enabled plugins.
func (m *Manager) CatalogApps() []ExtensionCatalogApp {
	ex := m.Extensions()
	return ex.CatalogApps
}
