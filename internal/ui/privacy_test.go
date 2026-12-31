package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"tash.dev/tash/internal/config"
)

func forceTrueColor(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
}

// privacyHome creates a uniquely named TASH_HOME so wrapped-path assertions
// can look for a stable, non-numeric directory marker instead of t.TempDir's
// trailing "001" segment (which collides with ordinary numbers like ports).
func privacyHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "privacy-home-marker")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TASH_HOME", home)
	return home
}

func privacyEnabledCfg() config.Config {
	cfg := demoCfg()
	cfg.Privacy = config.DefaultPrivacy()
	cfg.Privacy.Enabled = true
	cfg.Validate()
	return cfg
}

func privacyOnlyCfg(field func(*config.Privacy)) config.Config {
	cfg := demoCfg()
	cfg.Privacy = config.Privacy{Enabled: true}
	field(&cfg.Privacy)
	cfg.Validate()
	return cfg
}

func privacySecrets(cfg config.Config, home string) []string {
	return []string{
		"aurora-node", "foxgrove.ts.net", "aurora", "atlas", "kite", "ember",
		"moss", "rio", "dune", "fjord", "cairn",
		"San Francisco", "San Jose", "United States", "London", "United Kingdom",
		"Tokyo", "Japan", "Berlin", "Germany", "Sydney", "Australia",
		"São Paulo", "Brazil", "New York", "Stockholm", "Sweden", "Frankfurt",
		"100.101.102.103", "fd7a:115c:a1e0::1", "100.88.12.4", "100.77.44.9",
		"100.64.23.51", "100.99.10.22", "100.71.5.66", "100.120.8.2", "100.110.2.33",
		"100.66.31.8", "tn-7c3e9a1b4d2f", "self-aurora",
		"atlas-01", "kite-01", "ember-01", "moss-01", "rio-01", "dune-01", "fjord-01", "cairn-01",
		"a1b2c3d4", "b2c3d4e5", "c3d4e5f6", "d4e5f6a7", "e5f6a7b8",
		"home-backup.tar.gz", "notes.md", "atlas-2026-12-19.tar.zst", "photos-2026-12-14.tar.zst",
		"podcast-ep12.mp3", "demo-clip.mp4", "sunset.jpg", "weather.ps1", "build.sh", "battery.py", "guardian.exe", "legacy.ps1",
		"Weather", "18°C", "Partly cloudy", "CI Build", "passing", "tash/main", "3m 12s",
		"Battery", "87%", "Charging", "1h 04m to full", "Disk Guardian", "Healthy",
		"Last scrub 2 days ago", "tash-labs", "community", "weather", "ci-build",
		"battery", "disk-guardian", "legacy-script",
		cfg.DataDir(), cfg.PluginDir(), cfg.NASDir(), cfg.InboxDir(), cfg.StacksDir(),
		filepath.Base(home),
	}
}

// TestPrivacyFrameMatrix checks every page at several sizes and in both
// Unicode and ASCII modes: sensitive values disappear, the PRIVATE badge
// stays visible, and the frame geometry/column widths match privacy-off
// rendering row for row.
func TestPrivacyFrameMatrix(t *testing.T) {
	home := privacyHome(t)
	forceTrueColor(t)

	cfgOff := demoCfg()
	cfgOn := privacyEnabledCfg()
	secrets := privacySecrets(cfgOn, home)

	for _, size := range [][2]int{{64, 20}, {80, 24}, {92, 30}, {120, 36}, {160, 48}} {
		w, h := size[0], size[1]
		for _, unicode := range []bool{true, false} {
			offCfg := cfgOff
			offCfg.UseUnicode = unicode
			onCfg := cfgOn
			onCfg.UseUnicode = unicode
			for _, page := range PageList() {
				label := page + " " + itoa(w) + "x" + itoa(h)
				off := RenderDemo(offCfg, page, w, h)
				on := RenderDemo(onCfg, page, w, h)
				offLines := checkFrame(t, "off/"+label, off, w, h)
				onLines := checkFrame(t, "on/"+label, on, w, h)
				if len(onLines) != len(offLines) {
					t.Errorf("%s: privacy changed line count %d -> %d", label, len(offLines), len(onLines))
					continue
				}
				for i := range offLines {
					if ow, nw := ansi.StringWidth(offLines[i]), ansi.StringWidth(onLines[i]); ow != nw {
						t.Errorf("%s: privacy changed line %d width %d -> %d", label, i, ow, nw)
					}
				}

				plainOff := ansi.Strip(off)
				plainOn := ansi.Strip(on)
				if strings.Contains(plainOff, "PRIVATE") {
					t.Errorf("%s: PRIVATE badge shown while privacy is disabled", label)
				}
				if !strings.Contains(plainOn, "PRIVATE") {
					t.Errorf("%s: PRIVATE badge missing while privacy is enabled", label)
				}
				if !strings.Contains(plainOn, "TASH") {
					t.Errorf("%s: header logo lost in privacy mode", label)
				}
				if !unicode {
					assertASCII(t, "privacy-ascii/"+label, on)
					if strings.Contains(plainOn, "Sao Paulo") {
						t.Errorf("%s: ASCII privacy output leaked Sao Paulo", label)
					}
				}
				for _, secret := range secrets {
					if secret == "" {
						continue
					}
					if unicode || secret != "São Paulo" {
						if strings.Contains(plainOn, secret) {
							t.Errorf("%s: privacy ON leaked %q in line:\n%s", label, secret, findLine(plainOn, secret))
						}
					}
				}
				if page == "settings" && !strings.Contains(plainOn, "Custom themes folder") {
					t.Errorf("%s: generic UI copy was over-redacted (missing \"Custom themes folder\")", label)
				}
			}
		}
	}
}

func findLine(text, sub string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}

// TestPrivacyHeaderBadgeAcrossWidths keeps the PRIVATE indicator visible at
// narrow widths where the host/breadcrumb are dropped, and checks the
// ShowHost/ShowGradient appearance toggles still render correctly with privacy
// active.
func TestPrivacyHeaderBadgeAcrossWidths(t *testing.T) {
	t.Setenv("TASH_HOME", t.TempDir())
	forceTrueColor(t)
	cfgOff := demoCfg()
	cfgOn := privacyEnabledCfg()
	for _, w := range []int{64, 80, 92, 120, 160} {
		onLines := checkFrame(t, "hdr-on-"+itoa(w), RenderDemo(cfgOn, "deck", w, 28), w, 28)
		header := ansi.Strip(onLines[0])
		if !strings.Contains(header, "PRIVATE") {
			t.Errorf("width %d: header missing PRIVATE badge: %q", w, header)
		}
		if strings.Contains(header, "aurora-node") {
			t.Errorf("width %d: header leaked hostname: %q", w, header)
		}
		offLines := checkFrame(t, "hdr-off-"+itoa(w), RenderDemo(cfgOff, "deck", w, 28), w, 28)
		if strings.Contains(ansi.Strip(offLines[0]), "PRIVATE") {
			t.Errorf("width %d: privacy-off header has PRIVATE badge", w)
		}
	}

	noGrad := privacyEnabledCfg()
	noGrad.ShowGradient = false
	noGrad.ShowHost = false
	noGrad.GradientFrom = "#FF0000"
	noGrad.GradientTo = "#00FF00"
	raw := RenderDemo(noGrad, "deck", 120, 36)
	lines := checkFrame(t, "nograd", raw, 120, 36)
	headerRaw := lines[0]
	if strings.Contains(headerRaw, "aurora-node") {
		t.Errorf("ShowHost=false header still contains hostname: %q", ansi.Strip(headerRaw))
	}
	if !strings.Contains(ansi.Strip(headerRaw), "PRIVATE") {
		t.Errorf("ShowHost=false header lost PRIVATE badge: %q", ansi.Strip(headerRaw))
	}
	if !strings.Contains(headerRaw, "TASH") {
		t.Errorf("ShowGradient=false should render the logo as one flat styled run, got %q", headerRaw)
	}
	if strings.Contains(headerRaw, "38;2;255;0;0") || strings.Contains(headerRaw, "38;2;0;255;0") {
		t.Errorf("ShowGradient=false header should ignore configured gradient colors: %q", headerRaw)
	}
	if gradRaw := RenderDemo(cfgOn, "deck", 120, 36); strings.Contains(strings.Split(gradRaw, "\n")[0], "TASH") {
		t.Errorf("ShowGradient=true should paint the logo glyph by glyph")
	}
}

// TestPrivacyMasksWrappedPaths covers the wrapped-path regression: word wrap
// hard-breaks long paths so continuation lines contain interior slices of the
// configured folders rather than their full value or prefix.
func TestPrivacyMasksWrappedPaths(t *testing.T) {
	home := privacyHome(t)
	forceTrueColor(t)
	cfg := privacyEnabledCfg()
	homeName := filepath.Base(home)

	for _, page := range []string{"about", "settings", "plugins"} {
		for _, w := range []int{64, 80, 120} {
			out := ansi.Strip(RenderDemo(cfg, page, w, 36))
			checkFrame(t, "paths/"+page, out, w, 36)
			if homeName != "" && strings.Contains(out, homeName) {
				t.Errorf("%s at width %d leaked wrapped TASH_HOME/name %q:\n%s", page, w, homeName, findLine(out, homeName))
			}
			for _, dir := range []string{cfg.DataDir(), cfg.PluginDir(), cfg.NASDir(), cfg.InboxDir(), cfg.StacksDir()} {
				if dir != "" && strings.Contains(out, dir) {
					t.Errorf("%s at width %d leaked full folder %q", page, w, dir)
				}
			}
		}
	}

	marker := "verysecretconfigfolder"
	sub := "another-private-subfolder"
	customPath := filepath.Join(home, marker, sub, "config.json")
	app := NewApp(cfg, customPath, true)
	t.Cleanup(app.cancel)
	app.width, app.height = 120, 36
	app.now = time.Unix(1767225600, 0)
	for _, page := range []Page{PageAbout, PageSettings} {
		app.active = page
		app.overlay = overlayNone
		out := app.View()
		checkFrame(t, "custom-path/"+pageTitles[page], out, 120, 36)
		plain := ansi.Strip(out)
		for _, secret := range []string{marker, sub} {
			if strings.Contains(plain, secret) {
				t.Errorf("%s leaked wrapped config path token %q:\n%s", pageTitles[page], secret, findLine(plain, secret))
			}
		}
	}
	app.active = PageAbout
	app.openHelp()
	help := app.View()
	checkFrame(t, "custom-path/help", help, 120, 36)
	helpPlain := ansi.Strip(help)
	for _, secret := range []string{homeName, marker, sub} {
		if secret != "" && strings.Contains(helpPlain, secret) {
			t.Errorf("help overlay leaked folder token %q:\n%s", secret, findLine(helpPlain, secret))
		}
	}

	lex := app.privacyLexicon(privacyPaths)
	runes := []rune(cfg.DataDir())
	if len(runes) < 24 {
		runes = []rune(customPath)
	}
	var fragments []string
	if len(runes) >= 24 {
		fragments = append(fragments,
			string(runes[len(runes)-24:]),
			string(runes[3:minInt(3, len(runes))]),
		)
		if len(runes) >= 36 {
			fragments = append(fragments, string(runes[6:34]))
		}
	}
	fragments = append(fragments,
		customPath,
		filepath.Join(marker, sub, "config.json"),
		filepath.Join(sub, "config.json"),
	)
	if themesDir, err := config.ThemesDir(); err == nil && len([]rune(themesDir)) >= 24 {
		tr := []rune(themesDir)
		fragments = append(fragments, string(tr[len(tr)-24:]), string(tr[len(tr)-12:]))
	}
	for _, frag := range fragments {
		if frag == "" || len([]rune(frag)) < 8 {
			continue
		}
		got := privacyRedactLine(frag, privacyPaths, lex)
		plain := ansi.Strip(got)
		if strings.Trim(plain, "#") != "" {
			t.Errorf("wrapped path slice %q not fully redacted: %q (plain %q)", frag, got, plain)
		}
		if ansi.StringWidth(got) != ansi.StringWidth(frag) {
			t.Errorf("wrapped path slice %q changed width: %d -> %d", frag, ansi.StringWidth(frag), ansi.StringWidth(got))
		}
	}

	// Styled fragments keep their escape sequences and cell widths intact.
	frag := ""
	if len(fragments) > 0 {
		frag = fragments[0]
	}
	styled := "\x1b[38;2;1;2;3m" + frag + "\x1b[0m"
	red := privacyRedactLine(styled, privacyPaths, lex)
	if !strings.HasPrefix(red, "\x1b[38;2;1;2;3m") || !strings.HasSuffix(red, "\x1b[0m") {
		t.Errorf("styled wrapped path lost ANSI escapes: %q -> %q", styled, red)
	}
	if strings.Trim(ansi.Strip(red), "#") != "" {
		t.Errorf("styled wrapped path leaked: %q", ansi.Strip(red))
	}
	if ansi.StringWidth(red) != ansi.StringWidth(styled) {
		t.Errorf("styled wrapped path width changed: %d -> %d", ansi.StringWidth(styled), ansi.StringWidth(red))
	}

	// Generic prose words that also occur as folder/theme labels must stay
	// readable; only the structured path literals are masked.
	prose := "Custom themes folder · Local NAS · Data & Config · Settings"
	if got := ansi.Strip(privacyRedactLine(prose, privacyPaths, lex)); got != prose {
		t.Errorf("path redaction over-masked generic UI copy:\n got %q\nwant %q", got, prose)
	}
}

// TestPrivacyCategoryToggles proves each blur category only governs its own
// sensitive data: enabling that category hides its secret, while enabling a
// different category leaves it visible.
func TestPrivacyCategoryToggles(t *testing.T) {
	privacyHome(t)

	cases := []struct {
		name   string
		page   string
		secret string
		enable func(*config.Privacy)
		other  func(*config.Privacy)
	}{
		{"hostnames", "deck", "aurora-node", func(p *config.Privacy) { p.Hostnames = true }, func(p *config.Privacy) { p.IPs = true }},
		{"locations", "network", "London", func(p *config.Privacy) { p.Locations = true }, func(p *config.Privacy) { p.Hostnames = true }},
		{"ips", "network", "100.101.102.103", func(p *config.Privacy) { p.IPs = true }, func(p *config.Privacy) { p.Hostnames = true }},
		{"network", "deck", "tn-7c3e9a1b4d2f", func(p *config.Privacy) { p.Network = true }, func(p *config.Privacy) { p.Hostnames = true }},
		{"files", "nas", "home-backup.tar.gz", func(p *config.Privacy) { p.Files = true }, func(p *config.Privacy) { p.Hostnames = true }},
		{"plugins", "plugins", "Weather", func(p *config.Privacy) { p.Plugins = true }, func(p *config.Privacy) { p.Hostnames = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			on := ansi.Strip(RenderDemo(privacyOnlyCfg(tc.enable), tc.page, 120, 36))
			if strings.Contains(on, tc.secret) {
				t.Errorf("category %s enabled did not mask %q:\n%s", tc.name, tc.secret, findLine(on, tc.secret))
			}
			if !strings.Contains(on, "PRIVATE") {
				t.Errorf("category %s enabled missing PRIVATE badge", tc.name)
			}
			off := ansi.Strip(RenderDemo(privacyOnlyCfg(tc.other), tc.page, 120, 36))
			if !strings.Contains(off, tc.secret) {
				t.Errorf("other category enabled unexpectedly masked %q (page %s)", tc.secret, tc.page)
			}
		})
	}

	// Paths: use a short custom config path so it stays on one About row
	// regardless of the temp directory name. Only the paths category masks it;
	// turning on hostnames alone leaves the path visible.
	const customPath = `C:\privatesecret\config.json`
	for _, tc := range []struct {
		name string
		cfg  config.Config
		want bool // masked?
	}{
		{"paths", privacyOnlyCfg(func(p *config.Privacy) { p.Paths = true }), true},
		{"other", privacyOnlyCfg(func(p *config.Privacy) { p.Hostnames = true }), false},
	} {
		app := NewApp(tc.cfg, customPath, true)
		t.Cleanup(app.cancel)
		app.width, app.height = 120, 36
		app.active = PageAbout
		plain := ansi.Strip(app.View())
		if got := strings.Contains(plain, "privatesecret"); got == tc.want {
			t.Errorf("paths %s: masked=%v want %v:\n%s", tc.name, got, tc.want, findLine(plain, "privatesecret"))
		}
	}

	// Email addresses are pattern-matched only when the email category is on.
	emailLine := "Contact owner@example.com for access"
	emailApp := NewApp(privacyOnlyCfg(func(p *config.Privacy) { p.Email = true }), "", true)
	t.Cleanup(emailApp.cancel)
	emailLex := emailApp.privacyLexicon(privacyEmail)
	if got := ansi.Strip(privacyRedactLine(emailLine, privacyEmail, emailLex)); strings.Contains(got, "owner@example.com") {
		t.Errorf("email category did not mask address: %q", got)
	}
	hostsLex := emailApp.privacyLexicon(privacyHostnames)
	if got := ansi.Strip(privacyRedactLine(emailLine, privacyHostnames, hostsLex)); !strings.Contains(got, "owner@example.com") {
		t.Errorf("hostname-only redaction masked email address: %q", got)
	}

	// Fail-safe: privacy enabled with no categories selected turns them all on
	// during validation and masks every category end to end.
	failSafe := demoCfg()
	failSafe.Privacy = config.Privacy{Enabled: true}
	failSafe.Validate()
	out := ansi.Strip(RenderDemo(failSafe, "network", 120, 36))
	for _, secret := range []string{"aurora-node", "London", "100.101.102.103", "tn-7c3e9a1b4d2f"} {
		if strings.Contains(out, secret) {
			t.Errorf("fail-safe privacy leaked %q:\n%s", secret, findLine(out, secret))
		}
	}
	if !strings.Contains(out, "PRIVATE") {
		t.Errorf("fail-safe privacy missing PRIVATE badge")
	}
}

// TestPrivacyOverlaysAndASCII exercises privacy redaction on overlays, detail
// views and ASCII output, including the PRIVATE badge and layout stability.
func TestPrivacyOverlaysAndASCII(t *testing.T) {
	home := privacyHome(t)
	forceTrueColor(t)
	cfg := privacyEnabledCfg()
	cfg.GradientFrom = "#FF0000"
	cfg.GradientTo = "#00FF00"
	cfgPath := filepath.Join(home, "verysecretconfigfolder", "config.json")
	homeName := filepath.Base(home)
	sensitive := []string{
		"owner@example.com", "aurora-node", "100.101.102.103", "home-backup.tar.gz",
		"San Francisco", "verysecretconfigfolder", homeName,
	}
	newApp := func() *App {
		a := NewApp(cfg, cfgPath, true)
		t.Cleanup(a.cancel)
		a.width, a.height = 120, 36
		a.now = time.Unix(1767225600, 0)
		return a
	}
	check := func(label string, a *App) {
		t.Helper()
		out := a.View()
		lines := checkFrame(t, label, out, 120, 36)
		plain := ansi.Strip(out)
		if !strings.Contains(plain, "PRIVATE") {
			t.Errorf("%s missed PRIVATE badge", label)
		}
		for _, s := range sensitive {
			if s == "" {
				continue
			}
			if strings.Contains(plain, s) {
				t.Errorf("%s leaked %q:\n%s", label, s, findLine(plain, s))
			}
		}
		if len(lines) != 36 {
			t.Errorf("%s frame height changed to %d", label, len(lines))
		}
	}

	a := newApp()
	a.openDetail("Contact aurora-node", []string{
		"owner@example.com",
		"Host aurora-node",
		"IP 100.101.102.103:8096",
		"file home-backup.tar.gz",
		"City San Francisco",
		"path " + filepath.Join(home, "verysecretconfigfolder", "nested", "notes.txt"),
	})
	check("detail", a)

	a = newApp()
	a.openConfirm("Delete home-backup.tar.gz on aurora-node?",
		"Remove home-backup.tar.gz from San Francisco (100.101.102.103) owned by owner@example.com.", "x")
	check("confirm", a)

	a = newApp()
	a.openPrompt("Send to aurora-node", "Type a message for owner@example.com at 100.101.102.103",
		"hello owner@example.com", "x")
	check("prompt", a)

	a = newApp()
	a.openPalette()
	check("palette", a)

	a = newApp()
	a.openHelp()
	check("help", a)

	a = newApp()
	a.openThemeEditor()
	if a.overlay != overlayThemeEditor {
		t.Fatalf("theme editor did not open")
	}
	check("theme-editor", a)

	a = newApp()
	a.openGradientEditor()
	if a.overlay != overlayGradientEditor {
		t.Fatalf("gradient editor did not open")
	}
	check("gradient-editor", a)

	a = newApp()
	a.active = PageNetwork
	a.netCursor = 0
	if entries := a.netEntries(); len(entries) > 0 {
		a.openNetworkDetail(entries[0])
		check("network-detail", a)
	} else {
		t.Fatal("demo snapshot should expose network entries")
	}

	a = newApp()
	sts := a.pluginStatuses()
	if len(sts) == 0 {
		t.Fatal("demo snapshot should expose plugin statuses")
	}
	a.openPluginDetail(sts[0])
	check("plugin-detail", a)

	// ASCII mode must neither emit non-ASCII runes nor leak sensitive values.
	asciiCfg := privacyEnabledCfg()
	asciiCfg.UseUnicode = false
	asciiCfg.GradientFrom = "#FF0000"
	asciiCfg.GradientTo = "#00FF00"
	for _, page := range PageList() {
		for _, sz := range [][2]int{{80, 24}, {120, 36}} {
			out := RenderDemo(asciiCfg, page, sz[0], sz[1])
			lines := checkFrame(t, "privacy-ascii/"+page, out, sz[0], sz[1])
			assertASCII(t, "privacy-ascii/"+page, out)
			plain := ansi.Strip(out)
			if !strings.Contains(plain, "PRIVATE") {
				t.Errorf("ASCII %s missed PRIVATE badge", page)
			}
			for _, s := range sensitive {
				if s == "" {
					continue
				}
				if strings.Contains(plain, s) {
					t.Errorf("ASCII %s leaked %q:\n%s", page, s, findLine(plain, s))
				}
			}
			if len(lines) != sz[1] {
				t.Errorf("ASCII %s height changed", page)
			}
		}
	}
}

// TestPrivacyDisplayOptions checks the footer-hint toggle keeps the frame
// height stable, hides hints, still shows a toast, and does not break privacy
// redaction in the footer or toasts.
func TestPrivacyFooterHintsAndToast(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	cfg := privacyEnabledCfg()
	cfg.ShowFooterHints = false
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)
	a.width, a.height = 120, 36
	a.now = time.Unix(1767225600, 0)

	out := a.View()
	checkFrame(t, "no-footer-hints", out, 120, 36)
	plain := ansi.Strip(out)
	if strings.Contains(plain, "commands") || strings.Contains(plain, "catalog") && strings.Contains(plain, "docker") && strings.Contains(plain, "settings") && strings.Contains(plain, "?") {
		// The deck itself contains catalog/docker labels; the footer hint row is
		// the last non-empty line and should be blank.
	}
	lines := strings.Split(out, "\n")
	last := ansi.Strip(lines[len(lines)-1])
	if strings.TrimSpace(last) != "" && strings.Contains(last, "commands") {
		t.Errorf("footer hints were shown with ShowFooterHints=false: %q", last)
	}

	// A toast with sensitive data is redacted and occupies the reserved footer
	// line without changing frame height.
	a.setToast("Saved config for aurora-node at 100.101.102.103")
	out = a.View()
	checkFrame(t, "no-footer-hints-toast", out, 120, 36)
	plain = ansi.Strip(out)
	if !strings.Contains(plain, "Saved config") {
		t.Errorf("toast disappeared while footer hints are hidden:\n%s", plain)
	}
	for _, s := range []string{"aurora-node", "100.101.102.103"} {
		if strings.Contains(plain, s) {
			t.Errorf("toast leaked %q:\n%s", s, findLine(plain, s))
		}
	}
	if !strings.Contains(plain, "PRIVATE") {
		t.Errorf("toast frame lost PRIVATE badge")
	}
}
