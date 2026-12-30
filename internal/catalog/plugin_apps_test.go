package catalog

import "testing"

func TestSetPluginAppsMergesAndSkipsConflicts(t *testing.T) {
	m, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	base := len(m.Apps)
	if _, ok := m.Get("portainer"); !ok {
		t.Skip("expected builtin app missing from test assumptions")
	}
	added := m.SetPluginApps([]App{
		{
			ID: "plugin-demo", Name: "Plugin Demo", Description: "d", Category: "Tools",
			Kind: "system", Detect: []string{"sh"}, Install: map[string][]string{"linux": {"echo hi"}},
		},
		{ID: "portainer", Name: "Hijack", Description: "d", Category: "Tools", Kind: "system", Detect: []string{"sh"}, Install: map[string][]string{"linux": {"true"}}},
		{ID: "Bad ID", Name: "Bad", Description: "d", Category: "Tools", Kind: "system", Install: map[string][]string{"linux": {"true"}}},
		{ID: "bad-docker", Name: "Bad Docker", Description: "d", Category: "Tools", Kind: "docker"},
	})
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}
	if len(m.Apps) != base+1 {
		t.Fatalf("apps = %d, want %d", len(m.Apps), base+1)
	}
	if app, ok := m.Get("plugin-demo"); !ok || app.Name != "Plugin Demo" {
		t.Fatalf("plugin app missing: %+v %v", app, ok)
	}
	if app, _ := m.Get("portainer"); app.Name == "Hijack" {
		t.Errorf("plugin app replaced built-in app")
	}
	if found := m.Search("Plugin Demo", "All"); len(found) == 0 {
		t.Errorf("plugin app not searchable")
	}
	if found := m.Search("Plugin Demo", "Tools"); len(found) == 0 {
		t.Errorf("plugin app not found in category")
	}
	// Second call with no apps restores the built-in catalog.
	if added := m.SetPluginApps(nil); added != 0 {
		t.Fatalf("reset added = %d", added)
	}
	if len(m.Apps) != base {
		t.Fatalf("reset apps = %d, want %d", len(m.Apps), base)
	}
	if _, ok := m.Get("plugin-demo"); ok {
		t.Errorf("plugin app survived reset")
	}
}
