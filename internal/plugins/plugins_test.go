package plugins

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tash.dev/tash/internal/config"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := config.Default()
	cfg.Plugins.AutoRun = true
	cfg.Plugins.TimeoutSeconds = 10
	cfg.Validate()
	return cfg
}

func TestSamplePluginLifecycle(t *testing.T) {
	cfg := testConfig(t)
	mgr := NewManager(cfg)

	if statuses := mgr.Statuses(); len(statuses) != 0 {
		t.Fatalf("fresh plugin dir should be empty, got %+v", statuses)
	}

	dir, created, err := mgr.CreateSample()
	if err != nil {
		t.Fatalf("CreateSample: %v", err)
	}
	if !created {
		t.Fatal("first CreateSample should create the plugin")
	}
	if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err != nil {
		t.Fatalf("sample manifest missing: %v", err)
	}

	// Idempotent: a second call reports the existing folder.
	dir2, created2, err := mgr.CreateSample()
	if err != nil || created2 || dir2 != dir {
		t.Fatalf("second CreateSample = (%q, %v, %v), want existing %q", dir2, created2, err, dir)
	}

	statuses := mgr.Statuses()
	if len(statuses) != 1 {
		t.Fatalf("expected 1 plugin, got %d", len(statuses))
	}
	st := statuses[0]
	if st.ID != "sample" || st.Broken || !st.Enabled {
		t.Fatalf("unexpected sample status: %+v", st)
	}
	if st.Interval != 30 {
		t.Errorf("sample interval = %d, want 30", st.Interval)
	}
	if err := mgr.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := mgr.RunNow(ctx, "sample")
	if err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("sample plugin failed: %s", res.Error)
	}
	if len(res.Widgets) != 1 {
		t.Fatalf("expected 1 widget, got %+v", res.Widgets)
	}
	w := res.Widgets[0]
	if w.Title != "Sample plugin" || w.Status != "ok" || w.Value == "" {
		t.Errorf("unexpected sample widget: %+v", w)
	}

	if _, err := mgr.RunNow(ctx, "does-not-exist"); err == nil {
		t.Error("RunNow on a missing plugin should fail")
	}

	// The manual result is cached and visible in Statuses.
	st = mgr.Statuses()[0]
	if st.Last.At.IsZero() || st.Last.Error != "" || len(st.Last.Widgets) != 1 {
		t.Errorf("Statuses did not reflect the run: %+v", st.Last)
	}
}

func TestDisabledAndBrokenPlugins(t *testing.T) {
	cfg := testConfig(t)
	mgr := NewManager(cfg)
	if _, _, err := mgr.CreateSample(); err != nil {
		t.Fatalf("CreateSample: %v", err)
	}

	// A folder with a broken manifest is reported, not fatal.
	badDir := filepath.Join(cfg.PluginDir(), "broken-one")
	if err := os.MkdirAll(badDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "plugin.json"), []byte(`{"id":"broken-one","entry":"../escape.sh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	enabled, broken := mgr.Count()
	if enabled != 1 || broken != 1 {
		t.Fatalf("Count() = (%d enabled, %d broken), want (1, 1)", enabled, broken)
	}

	// Disabling the sample keeps it out of Collect's widgets and runs.
	disabled := cfg
	disabled.SetPluginEnabled("sample", false)
	mgr.SetConfig(disabled)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	widgets, statuses := mgr.Collect(ctx)
	if len(widgets) != 0 {
		t.Errorf("disabled plugin produced widgets: %+v", widgets)
	}
	foundSample, foundBroken := false, false
	for _, st := range statuses {
		switch st.ID {
		case "sample":
			foundSample = true
			if st.Enabled {
				t.Error("sample should be marked disabled")
			}
		case "broken-one":
			foundBroken = true
			if !st.Broken || st.Last.Error == "" {
				t.Errorf("broken plugin should carry an error: %+v", st)
			}
		}
	}
	if !foundSample || !foundBroken {
		t.Fatalf("missing statuses: sample=%v broken=%v", foundSample, foundBroken)
	}

	// Re-enabled + AutoRun: Collect runs the plugin and returns its widget.
	mgr.SetConfig(cfg)
	widgets, _ = mgr.Collect(ctx)
	if len(widgets) != 1 || widgets[0].Title != "Sample plugin" {
		t.Fatalf("Collect after enabling returned %+v", widgets)
	}
}

func TestParseOutputForms(t *testing.T) {
	mf := Manifest{ID: "demo", Name: "Demo Plugin", Dir: t.TempDir()}

	widgets, err := parseOutput(`{"widgets":[{"title":"Load","value":"0.4","status":"warn","sparkline":[1,2,3]}]}`, mf)
	if err != nil || len(widgets) != 1 || widgets[0].Status != "warn" || len(widgets[0].Spark) != 3 {
		t.Fatalf("wrapped output: %+v, %v", widgets, err)
	}

	widgets, err = parseOutput(`{"title":"Single","value":"42"}`, mf)
	if err != nil || len(widgets) != 1 || widgets[0].Title != "Single" || widgets[0].Status != "ok" {
		t.Fatalf("single widget output: %+v, %v", widgets, err)
	}

	widgets, err = parseOutput(`[{"title":"A","value":"1"},{"title":"B","value":"2"}]`, mf)
	if err != nil || len(widgets) != 2 || widgets[1].Title != "B" {
		t.Fatalf("array output: %+v, %v", widgets, err)
	}

	// Plain text becomes a widget named after the plugin.
	widgets, err = parseOutput("All systems nominal\n3 services up\n", mf)
	if err != nil || len(widgets) != 1 || widgets[0].Title != "Demo Plugin" || widgets[0].Value != "All systems nominal" || widgets[0].Detail != "3 services up" {
		t.Fatalf("plain text output: %+v, %v", widgets, err)
	}

	if _, err := parseOutput("   \n", mf); err == nil {
		t.Error("empty output should be an error")
	}
	widgets, err = parseOutput(`{"widgets":[]}`, mf)
	if err == nil {
		t.Errorf("empty widget list should be an error, got %+v", widgets)
	}

	// Normalization: missing title falls back to plugin name, bad status to ok,
	// missing value to an em dash, NaN sparkline points dropped, capped at 8.
	in := make([]Widget, 0, 10)
	for i := 0; i < 10; i++ {
		in = append(in, Widget{Value: "", Status: "weird", Spark: []float64{1, math.NaN(), 2}})
	}
	in[0].Spark = []float64{1, 2, 3}
	out := normalizeWidgets(in, mf)
	if len(out) != 8 {
		t.Fatalf("expected 8 widgets after cap, got %d", len(out))
	}
	if out[0].Title != "Demo Plugin" || out[0].Status != "ok" || out[0].Value != "—" {
		t.Errorf("normalization failed: %+v", out[0])
	}
	if len(out[0].Spark) != 3 {
		t.Errorf("valid sparkline was altered: %+v", out[0].Spark)
	}
	if len(out[1].Spark) != 2 || out[1].Spark[0] != 1 || out[1].Spark[1] != 2 {
		t.Errorf("NaN sparkline points should be stripped, leaving [1 2]: %+v", out[1].Spark)
	}
}

func TestManifestValidation(t *testing.T) {
	cfg := testConfig(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("run.sh", "#!/bin/sh\necho hi\n")

	cases := []struct {
		name string
		mf   Manifest
		ok   bool
	}{
		{"valid", Manifest{ID: "ok-plugin", Entry: "run.sh"}, true},
		{"bad id", Manifest{ID: "Bad ID", Entry: "run.sh"}, false},
		{"absolute entry", Manifest{ID: "abs", Entry: "/bin/sh"}, false},
		{"escaping entry", Manifest{ID: "escape", Entry: "../run.sh"}, false},
		{"missing entry file", Manifest{ID: "missing", Entry: "nope.sh"}, false},
		{"empty entry", Manifest{ID: "empty", Entry: ""}, false},
		{"valid env", Manifest{ID: "envok", Entry: "run.sh", Env: map[string]string{"MANIFEST_VALUE": "1"}}, true},
		{"bad env name", Manifest{ID: "envbad", Entry: "run.sh", Env: map[string]string{"BAD-NAME": "1"}}, false},
		{"env name starts digit", Manifest{ID: "envdigit", Entry: "run.sh", Env: map[string]string{"1BAD": "1"}}, false},
		{"reserved env upper", Manifest{ID: "envrash", Entry: "run.sh", Env: map[string]string{"TASH_HOSTNAME": "x"}}, false},
		{"reserved env lower", Manifest{ID: "envrlow", Entry: "run.sh", Env: map[string]string{"tash_plugin_id": "x"}}, false},
	}
	for _, tc := range cases {
		mf := tc.mf
		mf.Dir = dir
		err := validateManifest(&mf, dir, cfg)
		if tc.ok && err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s: expected an error", tc.name)
		}
	}

	mf := Manifest{ID: "clamped", Entry: "run.sh", Interval: 1, Timeout: 9999}
	if err := validateManifest(&mf, dir, cfg); err != nil {
		t.Fatal(err)
	}
	if mf.Interval != 5 || mf.Timeout != 120 {
		t.Errorf("interval/timeout not clamped: %d/%d", mf.Interval, mf.Timeout)
	}
	if mf.Name != "clamped" || mf.Version != "0.0.0" {
		t.Errorf("defaults not applied: %+v", mf)
	}
}
