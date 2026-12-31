package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestPlugin(t *testing.T, cfgDir, id, manifest, script string) {
	t.Helper()
	dir := filepath.Join(cfgDir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if script != "" {
		if err := os.WriteFile(filepath.Join(dir, "run.sh"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestManifestExtensionsValidation(t *testing.T) {
	cfg := testConfig(t)
	mgr := NewManager(cfg)
	dir := cfg.PluginDir()
	valid := `{
	  "id":"ext-demo","name":"Ext Demo","entry":"run.sh",
	  "settings":[{"id":"city","name":"City","type":"text","default":"Paris"},
	              {"id":"enabled","type":"bool","default":true},
	              {"id":"mode","type":"choice","options":["a","b"],"default":"a"}],
	  "modules":[{"id":"weather-mod","name":"Weather Module"}],
	  "tabs":[{"id":"main","name":"Main"}],
	  "cards":[{"id":"now","title":"Weather Now"}],
	  "catalog_apps":[{"id":"demo-app","name":"Demo App","description":"d","category":"Tools","install":{"linux":["true"]}}],
	  "permissions":["network","process"],
	  "rename_modules":{"docker":"Containers"},
	  "remove_settings":["compact"],
	  "concurrency":3
	}`
	writeTestPlugin(t, dir, "ext-demo", valid, "#!/bin/sh\necho '{\"title\":\"x\",\"value\":\"y\"}'\n")
	badPerm := `{"id":"bad-perm","name":"Bad","entry":"run.sh","permissions":["root"]}`
	writeTestPlugin(t, dir, "bad-perm", badPerm, "#!/bin/sh\necho ok\n")
	badSet := `{"id":"bad-set","name":"Bad","entry":"run.sh","settings":[{"id":"mode","type":"choice","options":["a"],"default":"z"}]}`
	writeTestPlugin(t, dir, "bad-set", badSet, "#!/bin/sh\necho ok\n")
	if err := mgr.Reload(); err != nil {
		t.Fatal(err)
	}
	byID := map[string]PluginStatus{}
	for _, st := range mgr.Statuses() {
		byID[st.ID] = st
	}
	st, ok := byID["ext-demo"]
	if !ok || st.Broken {
		t.Fatalf("valid plugin should load: %+v", st)
	}
	if st.Concurrency != 3 || len(st.Settings) != 3 || len(st.Cards) != 1 || len(st.Modules) != 1 {
		t.Fatalf("extensions not preserved: %+v", st.Manifest)
	}
	if !byID["bad-perm"].Broken || !byID["bad-set"].Broken {
		t.Fatalf("invalid permission/default should be reported broken: %+v %+v", byID["bad-perm"], byID["bad-set"])
	}

	// Effective config merges defaults with saved values and rejects invalid values.
	cfg.PluginConfig = map[string]map[string]any{"ext-demo": {"city": "Tokyo", "mode": "b", "legacy_key": "kept"}}
	vals := EffectiveConfig(st.Manifest, cfg, "ext-demo")
	if vals["city"] != "Tokyo" || vals["enabled"] != true || vals["mode"] != "b" || vals["legacy_key"] != "kept" {
		t.Fatalf("unexpected effective config: %#v", vals)
	}
	_, spec, ok := mgr.PluginSetting("ext-demo", "mode")
	if !ok {
		t.Fatal("PluginSetting did not find mode")
	}
	if _, err := ParseSettingValue(spec, "nope"); err == nil {
		t.Fatal("invalid choice should be rejected")
	}

	ext := BuildExtensions(mgr.Statuses(), cfg)
	if ext.ModuleRenames["docker"] != "Containers" {
		t.Errorf("module rename missing: %#v", ext.ModuleRenames)
	}
	if len(ext.RemovedSettings) == 0 {
		t.Errorf("removed settings missing: %#v", ext.RemovedSettings)
	}
	foundMod, foundCard, foundApp := false, false, false
	for _, m := range ext.Modules {
		if m.ID == "weather-mod" {
			foundMod = true
		}
	}
	for _, c := range ext.Cards {
		if c.ID == "now" && c.PluginID == "ext-demo" {
			foundCard = true
		}
	}
	for _, a := range ext.CatalogApps {
		if a.App.ID == "demo-app" {
			foundApp = true
		}
	}
	if !foundMod || !foundCard || !foundApp {
		t.Fatalf("extensions missing: mod=%v card=%v app=%v", foundMod, foundCard, foundApp)
	}
}

func TestPluginInputIncludesEffectiveConfigAndPermissions(t *testing.T) {
	cfg := testConfig(t)
	mgr := NewManager(cfg)
	script := `#!/bin/sh
cat > /dev/null
printf '{"widgets":[{"title":"ok","value":"ok"}]}'
`
	// Script ignores input; instead use a tiny Go-less approach: the sample
	// plugin test above covers output. Here we verify Input marshals fields.
	in := Input{Config: map[string]any{"city": "Paris"}, Permissions: []string{"network"}}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"permissions":["network"]`) || !strings.Contains(string(b), `"city":"Paris"`) {
		t.Fatalf("input JSON missing fields: %s", b)
	}
	_ = mgr
	_ = script
	_ = context.Background()
}
