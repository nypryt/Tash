package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tash.dev/tash/internal/platform"
)

func TestResolveEntryRejectsSymlinkEscapes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "secret.sh")
	if err := os.WriteFile(secret, []byte("#!/bin/sh\necho escaped\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "run.sh")); err != nil {
		t.Skipf("cannot create symlinks on this host: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Skipf("cannot create directory symlinks on this host: %v", err)
	}
	if _, err := resolveEntry(dir, "run.sh"); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Errorf("symlinked file escape err = %v, want escape error", err)
	}
	if _, err := resolveEntry(dir, "linked/secret.sh"); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Errorf("symlinked directory escape err = %v, want escape error", err)
	}
	// A symlink whose target stays inside the plugin folder is still fine.
	real := filepath.Join(dir, "real.sh")
	if err := os.WriteFile(real, []byte("#!/bin/sh\necho ok\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(dir, "alias.sh")); err == nil {
		got, err := resolveEntry(dir, "alias.sh")
		if err != nil {
			t.Errorf("internal symlink error = %v, want nil", err)
		} else if gotInfo, gerr := os.Stat(got); gerr != nil {
			t.Errorf("stat resolved internal symlink %q: %v", got, gerr)
		} else if wantInfo, werr := os.Stat(real); werr != nil {
			t.Errorf("stat expected internal target %q: %v", real, werr)
		} else if !os.SameFile(gotInfo, wantInfo) {
			// Compare file identity rather than path text: EvalSymlinks may
			// return short (8.3) paths on Windows or /private/var on macOS.
			t.Errorf("internal symlink = %q, want target %q", got, real)
		}
	}
}

func TestPluginEnvironmentPolicy(t *testing.T) {
	t.Setenv("TASH_TEST_HOST_SECRET", "host-secret-value")
	cfg := testConfig(t)
	cfg.Plugins.InheritEnv = false

	env, replace := pluginEnvironment(cfg, Manifest{ID: "demo", Dir: t.TempDir(), Env: map[string]string{"MANIFEST_VALUE": "from-manifest"}}, "host")
	if !replace {
		t.Fatal("restricted environment should replace the host environment")
	}
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "host-secret-value") || strings.Contains(joined, "TASH_TEST_HOST_SECRET") {
		t.Errorf("restricted plugin environment leaked host secret: %v", env)
	}
	for _, want := range []string{"TASH_PLUGIN_ID=demo", "MANIFEST_VALUE=from-manifest", "PATH="} {
		if !strings.Contains(joined, want) {
			t.Errorf("restricted plugin environment missing %q", want)
		}
	}

	cfg.Plugins.InheritEnv = true
	env, replace = pluginEnvironment(cfg, Manifest{ID: "demo", Dir: t.TempDir()}, "host")
	if replace {
		t.Fatal("inherit_env should let execx inherit the host environment")
	}
	if !strings.Contains(strings.Join(env, "\n"), "TASH_PLUGIN_ID=demo") {
		t.Errorf("inherit env is missing TASH_* variables: %v", env)
	}
}

func TestPluginRunDoesNotInheritHostSecretsByDefault(t *testing.T) {
	t.Setenv("TASH_TEST_HOST_SECRET", "host-secret-value")
	cfg := testConfig(t)
	dir := cfg.PluginDir()
	pluginDir := filepath.Join(dir, "envprobe")
	if err := os.MkdirAll(pluginDir, 0o700); err != nil {
		t.Fatal(err)
	}
	entry := "probe.sh"
	script := `#!/bin/sh
printf '{"widgets":[{"title":"env","value":"%s|%s|%s","status":"ok"}]}\n' "${TASH_TEST_HOST_SECRET:-missing}" "${MANIFEST_VALUE:-missing}" "${TASH_PLUGIN_ID:-missing}"
`
	if platform.IsWindows() {
		entry = "probe.ps1"
		script = `$secret = if ($env:TASH_TEST_HOST_SECRET) { $env:TASH_TEST_HOST_SECRET } else { "missing" }
$manifest = if ($env:MANIFEST_VALUE) { $env:MANIFEST_VALUE } else { "missing" }
$id = if ($env:TASH_PLUGIN_ID) { $env:TASH_PLUGIN_ID } else { "missing" }
@{ widgets = @(@{ title = "env"; value = "$secret|$manifest|$id"; status = "ok" }) } | ConvertTo-Json -Depth 5
`
	}
	if err := os.WriteFile(filepath.Join(pluginDir, entry), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	mf := Manifest{ID: "envprobe", Name: "Env probe", Entry: entry, Env: map[string]string{"MANIFEST_VALUE": "manifest-ok"}, Timeout: 10, Interval: 30}
	b, _ := json.Marshal(mf)
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(cfg)
	if err := mgr.Reload(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := mgr.RunNow(ctx, "envprobe")
	if err != nil || res.Error != "" {
		t.Fatalf("RunNow: %+v, err=%v", res, err)
	}
	if len(res.Widgets) != 1 {
		t.Fatalf("widgets = %+v", res.Widgets)
	}
	got := res.Widgets[0].Value
	if strings.Contains(got, "host-secret-value") || !strings.HasPrefix(got, "missing|manifest-ok|envprobe") {
		t.Fatalf("restricted plugin saw unexpected environment: %q", got)
	}

	cfg.Plugins.InheritEnv = true
	mgr.SetConfig(cfg)
	res, err = mgr.RunNow(ctx, "envprobe")
	if err != nil || res.Error != "" || len(res.Widgets) != 1 {
		t.Fatalf("RunNow with inherit_env: %+v, err=%v", res, err)
	}
	if got := res.Widgets[0].Value; !strings.HasPrefix(got, "host-secret-value|manifest-ok|envprobe") {
		t.Fatalf("inherit_env plugin environment = %q", got)
	}
}

func TestPluginCollectSingleFlight(t *testing.T) {
	cfg := testConfig(t)
	dir := cfg.PluginDir()
	pluginDir := filepath.Join(dir, "slowprobe")
	if err := os.MkdirAll(pluginDir, 0o700); err != nil {
		t.Fatal(err)
	}
	entry := "probe.sh"
	script := "#!/bin/sh\nprintf 'run\\n' >> runs.txt\nsleep 0.4\nprintf '{\"widgets\":[{\"title\":\"sf\",\"value\":\"ok\",\"status\":\"ok\"}]}\\n'\n"
	if platform.IsWindows() {
		entry = "probe.ps1"
		script = `Add-Content -Path "runs.txt" -Value "run"
Start-Sleep -Milliseconds 400
@{ widgets = @(@{ title = "sf"; value = "ok"; status = "ok" }) } | ConvertTo-Json -Depth 5
`
	}
	if err := os.WriteFile(filepath.Join(pluginDir, entry), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	mf := Manifest{ID: "slowprobe", Name: "Slow probe", Entry: entry, Timeout: 10, Interval: 30}
	b, _ := json.Marshal(mf)
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(cfg)
	if err := mgr.Reload(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _ = mgr.Collect(ctx)
		}()
	}
	close(start)
	wg.Wait()

	runs, err := os.ReadFile(filepath.Join(pluginDir, "runs.txt"))
	if err != nil {
		t.Fatalf("read runs counter: %v", err)
	}
	if got := strings.Count(string(runs), "run"); got != 1 {
		t.Fatalf("overlapping Collect calls started %d plugin processes, want 1", got)
	}
	statuses := mgr.Statuses()
	if len(statuses) != 1 || statuses[0].Last.Error != "" || len(statuses[0].Last.Widgets) != 1 {
		t.Fatalf("unexpected plugin status after single-flight run: %+v", statuses)
	}
}
