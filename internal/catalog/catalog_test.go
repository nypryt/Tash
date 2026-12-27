package catalog

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"tash.dev/tash/internal/config"
)

func TestEmbeddedCatalogIntegrity(t *testing.T) {
	mgr, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(mgr.Apps) != 42 {
		t.Fatalf("expected 42 embedded apps, got %d", len(mgr.Apps))
	}
	dockerN, systemN := 0, 0
	for _, app := range mgr.Apps {
		switch {
		case app.IsDocker():
			dockerN++
			if app.Compose == "" {
				t.Errorf("%s: empty compose template", app.ID)
			}
			raw, rerr := composeFS.ReadFile("compose/" + app.ID + ".yaml")
			if rerr != nil {
				t.Errorf("%s: missing embedded compose file: %v", app.ID, rerr)
			} else if string(raw) != app.Compose {
				t.Errorf("%s: Compose does not match embedded compose/%s.yaml", app.ID, app.ID)
			}
		case app.IsSystem():
			systemN++
			for _, goos := range []string{"windows", "darwin", "linux"} {
				if len(app.Plan(goos)) == 0 {
					t.Errorf("%s: missing %s install plan", app.ID, goos)
				}
			}
			if len(app.Detect) == 0 {
				t.Errorf("%s: system app has no detect entries", app.ID)
			}
		default:
			t.Errorf("%s: unexpected kind %q", app.ID, app.Kind)
		}
		if _, ok := mgr.Get(strings.ToUpper(app.ID)); !ok {
			t.Errorf("Get(%q) is not case-insensitive", app.ID)
		}
	}
	if dockerN != 40 || systemN != 2 {
		t.Fatalf("unexpected catalog mix: %d docker, %d system", dockerN, systemN)
	}
	for _, id := range []string{
		"tailscale", "pi-hole", "jellyfin", "docker", "syncthing", "ollama", "immich", "home-assistant",
		"jellyseerr", "photoprism", "paperless-ngx", "stirling-pdf", "actualbudget", "homebox",
		"node-red", "ntfy", "searxng", "changedetection", "umami", "docmost",
	} {
		if _, ok := mgr.Get(id); !ok {
			t.Errorf("expected app %q in the embedded catalog", id)
		}
	}
}

func TestComposeTemplatesAreWellFormed(t *testing.T) {
	mgr, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	lineRe := regexp.MustCompile(`^(\s*)(?:[A-Za-z0-9_.-]+:(?: .*)?|- .+)$`)
	for _, app := range mgr.Apps {
		if !app.IsDocker() {
			continue
		}
		// Templates may be checked out with CRLF line endings on Windows; the
		// structural assertions below are about the YAML content, not the
		// host's newline convention.
		tpl := strings.ReplaceAll(app.Compose, "\r\n", "\n")
		if strings.Contains(tpl, "\t") {
			t.Errorf("%s: compose template contains a tab", app.ID)
		}
		lines := strings.Split(strings.TrimRight(tpl, "\n"), "\n")
		if len(lines) < 2 || lines[0] != "name: tash-"+app.ID || lines[1] != "services:" {
			t.Errorf("%s: compose template should start with name: tash-%s and services:", app.ID, app.ID)
		}
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			indent := len(line) - len(strings.TrimLeft(line, " "))
			if indent%2 != 0 {
				t.Errorf("%s: compose line %d has odd indentation: %q", app.ID, i+1, line)
			}
			if strings.HasPrefix(trimmed, "- ") && indent == 0 {
				t.Errorf("%s: compose line %d has a top-level list item: %q", app.ID, i+1, line)
			}
			if !lineRe.MatchString(line) {
				t.Errorf("%s: compose line %d is not a mapping or list entry: %q", app.ID, i+1, line)
			}
		}
		for _, want := range []string{"tash.managed=true", "tash.app=" + app.ID} {
			if !strings.Contains(tpl, want) {
				t.Errorf("%s: compose template missing label %s", app.ID, want)
			}
		}
		for _, p := range app.Ports {
			token := "{{" + p.Key + "}}"
			if !strings.Contains(tpl, token) {
				t.Errorf("%s: compose template does not use declared port token %s", app.ID, token)
			}
		}
	}
}

func TestComposeRenderingSubstitutesEveryToken(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	mgr, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	cfg := config.Default()
	cfg.Validate()
	for _, app := range mgr.Apps {
		if !app.IsDocker() {
			if _, rerr := mgr.RenderCompose(app, cfg); rerr == nil {
				t.Errorf("%s: RenderCompose should reject system apps", app.ID)
			}
			continue
		}
		out, rerr := mgr.RenderCompose(app, cfg)
		if rerr != nil {
			t.Errorf("%s: RenderCompose: %v", app.ID, rerr)
			continue
		}
		if tokenRe.MatchString(out) {
			t.Errorf("%s: rendered compose still contains a template token", app.ID)
		}
		if strings.Contains(out, "{{") || strings.Contains(out, "}}") {
			t.Errorf("%s: rendered compose still contains template braces", app.ID)
		}
		if !strings.Contains(out, app.ID) {
			t.Errorf("%s: rendered compose does not mention the app id", app.ID)
		}
		// Every port token was substituted, and the publish port appears in
		// the rendered file.
		for _, p := range app.Ports {
			if strings.Contains(out, "{{"+p.Key+"}}") {
				t.Errorf("%s: port token {{%s}} was not replaced", app.ID, p.Key)
			}
			if !strings.Contains(app.Compose, "{{"+p.Key+"}}") {
				continue
			}
			if !strings.Contains(out, strconv.Itoa(p.Port)+":") && !strings.Contains(out, "="+strconv.Itoa(p.Port)) {
				t.Errorf("%s: port %s=%d not found in rendered compose", app.ID, p.Key, p.Port)
			}
		}
		if !strings.Contains(out, filepath.ToSlash(filepath.Join(cfg.DataDir(), app.ID))) && strings.Contains(app.Compose, "{{data}}") {
			t.Errorf("%s: data path token was not replaced", app.ID)
		}
	}
}

func TestSearchCategoriesAndPopular(t *testing.T) {
	mgr, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	all := mgr.Search("", "")
	if len(all) != len(mgr.Apps) {
		t.Fatalf("Search(\"\", \"\") returned %d, want %d", len(all), len(mgr.Apps))
	}
	// Popular apps come first.
	seenUnpopular := false
	for _, app := range all {
		if !app.Popular {
			seenUnpopular = true
		} else if seenUnpopular {
			t.Fatalf("popular app %s sorted after an unpopular app", app.ID)
		}
	}

	media := mgr.Search("", "Media")
	if len(media) == 0 {
		t.Fatal("expected Media category apps")
	}
	for _, app := range media {
		if !strings.EqualFold(app.Category, "Media") {
			t.Errorf("category filter leaked %s (%s)", app.ID, app.Category)
		}
	}

	if hits := mgr.Search("jellyfin", ""); len(hits) == 0 || hits[0].ID != "jellyfin" {
		t.Errorf("search for jellyfin should rank jellyfin first, got %v", ids(hits))
	}
	if hits := mgr.Search("dns", ""); len(hits) < 2 {
		t.Errorf("search for dns should find pi-hole and adguardhome, got %v", ids(hits))
	}
	if hits := mgr.Search("zzzz-no-such-app", ""); len(hits) != 0 {
		t.Errorf("expected no hits for nonsense query, got %v", ids(hits))
	}

	cats := mgr.Categories()
	if len(cats) < 6 || cats[0] != "All" {
		t.Errorf("unexpected categories: %v", cats)
	}
	seen := map[string]bool{}
	for _, c := range cats {
		if seen[c] {
			t.Errorf("duplicate category %q", c)
		}
		seen[c] = true
	}
	for _, want := range []string{"Finance", "Automation"} {
		if !seen[want] {
			t.Errorf("expected category %q in %v", want, cats)
		}
	}
}

func ids(apps []App) []string {
	out := make([]string, 0, len(apps))
	for _, a := range apps {
		out = append(out, a.ID)
	}
	return out
}

func TestValidateRejectsBadApps(t *testing.T) {
	good := App{
		ID: "demo", Name: "Demo", Description: "d", Category: "Dev", Kind: "system",
		Detect:  []string{"demo"},
		Install: map[string][]string{"linux": {"echo hi"}},
	}
	if err := validate(good); err != nil {
		t.Fatalf("good app rejected: %v", err)
	}
	cases := []struct {
		name string
		mod  func(*App)
	}{
		{"bad id", func(a *App) { a.ID = "Bad_ID" }},
		{"missing description", func(a *App) { a.Description = "" }},
		{"unknown kind", func(a *App) { a.Kind = "snap" }},
		{"system without detect", func(a *App) { a.Detect = nil }},
		{"bad port key", func(a *App) { a.Ports = []Port{{Key: "Web", Port: 80}} }},
		{"duplicate port key", func(a *App) { a.Ports = []Port{{Key: "web", Port: 80}, {Key: "web", Port: 81}} }},
		{"port out of range", func(a *App) { a.Ports = []Port{{Key: "web", Port: 70000}} }},
		{"unknown webui token", func(a *App) {
			a.Ports = []Port{{Key: "web", Port: 80}}
			a.WebUI = "http://localhost:{{admin}}"
		}},
	}
	for _, tc := range cases {
		a := good
		a.Ports = nil
		tc.mod(&a)
		if err := validate(a); err == nil {
			t.Errorf("%s: validate accepted an invalid app", tc.name)
		}
	}

	docker := good
	docker.Kind = "docker"
	docker.Detect = nil
	docker.Install = nil
	docker.Compose = "services:\n  app:\n    ports: [\"{{bogus}}:80\"]\n"
	if err := validate(docker); err == nil || !strings.Contains(err.Error(), "unknown compose token") {
		t.Errorf("expected unknown compose token error, got %v", err)
	}
	docker.Compose = "services:\n  app:\n    image: demo\n    ports: [\"{{web}}:80\"]\n"
	docker.Ports = []Port{{Key: "web", Label: "Web", Port: 8080}}
	if err := validate(docker); err != nil {
		t.Errorf("valid docker app rejected: %v", err)
	}
}

func TestInstallerWritesComposeUnderStacks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	cfg := config.Default()
	cfg.Validate()
	mgr, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	app, ok := mgr.Get("jellyfin")
	if !ok {
		t.Fatal("jellyfin missing")
	}
	inst := NewInstaller(cfg)
	path, err := inst.WriteCompose(app)
	if err != nil {
		t.Fatalf("WriteCompose: %v", err)
	}
	if want := filepath.Join(cfg.StacksDir(), "jellyfin", "compose.yaml"); path != want {
		t.Errorf("compose path = %q, want %q", path, want)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written compose: %v", err)
	}
	if !strings.Contains(string(b), "jellyfin/jellyfin") {
		t.Errorf("written compose does not contain the jellyfin image:\n%s", b)
	}
	if regexp.MustCompile(`\{\{[a-z0-9_]+\}\}`).Match(b) {
		t.Errorf("written compose still has unresolved tokens")
	}
	preview, err := inst.ComposePreview(app)
	if err != nil || preview != string(b) {
		t.Errorf("ComposePreview mismatch (err=%v)", err)
	}
}

func TestSystemAppsHaveUninstallPlansWhereExpected(t *testing.T) {
	mgr, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, id := range []string{"tailscale", "docker"} {
		app, ok := mgr.Get(id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		for _, goos := range []string{"windows", "darwin", "linux"} {
			if len(app.UninstallPlan(goos)) == 0 {
				t.Errorf("%s: missing %s uninstall plan", id, goos)
			}
		}
	}
	// FreeBSD falls back to the Linux plan.
	app, _ := mgr.Get("tailscale")
	if got, want := app.Plan("freebsd"), app.Plan("linux"); len(got) != len(want) {
		t.Errorf("freebsd plan should fall back to linux")
	}
}
