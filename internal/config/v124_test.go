package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUIScaleDefaultsClampAndRoundTrip(t *testing.T) {
	c := Default()
	if c.UIScale != DefaultUIScale {
		t.Fatalf("default UIScale = %d, want %d", c.UIScale, DefaultUIScale)
	}
	if DefaultUIScale != 100 || MinUIScale != 75 || MaxUIScale != 200 {
		t.Errorf("unexpected UI scale bounds: default=%d min=%d max=%d", DefaultUIScale, MinUIScale, MaxUIScale)
	}
	wantPresets := []int{75, 80, 90, 100, 110, 120, 125, 150, 175, 200}
	if len(UIScalePresets) != len(wantPresets) {
		t.Fatalf("UIScalePresets = %v, want %v", UIScalePresets, wantPresets)
	}
	for i, v := range wantPresets {
		if UIScalePresets[i] != v {
			t.Errorf("UIScalePresets[%d] = %d, want %d", i, UIScalePresets[i], v)
		}
	}

	c.UIScale = 0
	c.Validate()
	if c.UIScale != DefaultUIScale {
		t.Errorf("zero UIScale after Validate = %d, want %d", c.UIScale, DefaultUIScale)
	}
	c.UIScale = MinUIScale - 50
	c.Validate()
	if c.UIScale != MinUIScale {
		t.Errorf("low UIScale after Validate = %d, want %d", c.UIScale, MinUIScale)
	}
	c.UIScale = MaxUIScale + 50
	c.Validate()
	if c.UIScale != MaxUIScale {
		t.Errorf("high UIScale after Validate = %d, want %d", c.UIScale, MaxUIScale)
	}

	c.UIScale = 120
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"ui_scale":120`) {
		t.Errorf("marshaled config missing ui_scale: %s", raw)
	}
	var loaded Config
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	loaded.Validate()
	if loaded.UIScale != 120 {
		t.Errorf("UIScale round-trip = %d, want 120", loaded.UIScale)
	}
}

func TestEveryKeyActionHasMetadataAndScopedConflicts(t *testing.T) {
	defaults := DefaultKeymap()
	if len(defaults) != len(KeyActions) {
		t.Fatalf("DefaultKeymap has %d entries, KeyActions has %d", len(defaults), len(KeyActions))
	}
	seen := map[string]bool{}
	for _, ka := range KeyActions {
		if seen[ka.ID] {
			t.Errorf("duplicate KeyAction ID %q", ka.ID)
		}
		seen[ka.ID] = true
		if ka.ID == "" || ka.Label == "" || ka.Desc == "" {
			t.Errorf("incomplete KeyAction metadata: %+v", ka)
		}
		def, ok := defaults[ka.ID]
		if !ok || def == "" {
			t.Errorf("action %q has no default key", ka.ID)
			continue
		}
		if ReservedKey(def) {
			t.Errorf("action %q default %q is reserved", ka.ID, def)
		}
		if conflict, ok := KeyBindingConflict(ka.ID, def, defaults); ok {
			t.Errorf("default key %q for %q conflicts with %q", def, ka.ID, conflict)
		}
	}

	if KeyActionScope("quit") != "global" {
		t.Errorf("quit scope = %q", KeyActionScope("quit"))
	}
	for _, id := range []string{"nas_upload", "pihole_toggle", "deck_catalog", "network_details", "docker_details", "catalog_details", "map_details", "plugins_catalog_back", "plugin_module_back", "settings_card_up", "about_logo"} {
		if got := KeyActionScope(id); got == "" || got == "global" {
			t.Errorf("scope(%q) = %q, want page scope", id, got)
		}
	}

	// Two actions in the same page scope cannot share a key.
	if _, ok := KeyBindingConflict("plugins_catalog_back", "c", defaults); !ok {
		t.Error("plugins_catalog_back=c should conflict with plugins_catalog in the plugins scope")
	}
	// Actions on different pages may share a key.
	if _, ok := KeyBindingConflict("plugins_catalog_back", "f", defaults); ok {
		t.Error("plugins_catalog_back=f should not conflict with catalog_search on another page")
	}
	// A page action can never steal a global key.
	if _, ok := KeyBindingConflict("plugins_catalog", "q", defaults); !ok {
		t.Error("plugins_catalog=q should conflict with global quit")
	}
	// A global action may shadow a later page default.
	if _, ok := KeyBindingConflict("quit", "c", defaults); ok {
		t.Error("global quit=c should be allowed to shadow later page action")
	}
}

func TestValidateKeymapScopedOverridesAndLegacyPreservation(t *testing.T) {
	c := Default()
	c.Keymap = map[string]string{
		"quit":                   "x",
		"nas_quota":              "q",
		"plugins_catalog_back":   "b",
		"plugins_catalog_remove": "c",  // same plugins scope as plugins_catalog -> rejected
		"network_details":        "r",  // page action cannot steal global refresh -> rejected
		"docker_details":         "up", // free key in docker scope -> accepted
		"bogus_action":           "z",  // unknown action -> ignored
	}
	c.Validate()
	if got := c.Key("quit"); got != "x" {
		t.Errorf("quit = %q, want x", got)
	}
	if got := c.Key("nas_quota"); got != "q" {
		t.Errorf("nas_quota = %q, want preserved q after quit moved to x", got)
	}
	if got := c.Key("plugins_catalog_back"); got != "b" {
		t.Errorf("plugins_catalog_back = %q, want b", got)
	}
	if got := c.Key("plugins_catalog_remove"); got != "d" {
		t.Errorf("conflicting plugins_catalog_remove = %q, want default d", got)
	}
	if got := c.Key("network_details"); got != "enter" {
		t.Errorf("page action stealing global key: network_details = %q, want default enter", got)
	}
	if got := c.Key("docker_details"); got != "up" {
		t.Errorf("docker_details = %q, want up", got)
	}
	if _, ok := c.Keymap["bogus_action"]; ok {
		t.Error("unknown action survived validation")
	}
	if len(c.Keymap) != len(KeyActions) {
		t.Errorf("validated keymap has %d entries, want %d", len(c.Keymap), len(KeyActions))
	}
}
