package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/demo"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

// TestDashboardSurvivesTailscaleUninstallWhileRunning drives the App through
// a refresh where Tailscale is healthy and then a refresh after the Tailscale
// binary vanished. Every page must keep rendering the rest of the dashboard.
func TestDashboardSurvivesTailscaleUninstallWhileRunning(t *testing.T) {
	cfg := demoCfg()
	cfg.TermsAccepted = true
	cfg.TermsVersion = "1.0"
	a := NewApp(cfg, "", false)
	t.Cleanup(a.cancel)
	a.width, a.height = 120, 36

	now := time.Now()
	before := demo.Snapshot(now)
	before.Tailscale.Installed = true
	before.Tailscale.Running = true
	before.Tailscale.Err = ""
	before.Tailscale.BackendState = "Running"

	a.Update(snapshotMsg{snap: before})
	if plain := ansi.Strip(a.View()); !strings.Contains(plain, "TASH") {
		t.Fatal("dashboard lost branding before uninstall")
	}

	// Tailscale is now gone. Everything else in the snapshot stays intact.
	after := before
	after.At = now.Add(5 * time.Second)
	after.Tailscale = tailscale.Status{Installed: false, Err: "tailscale is not installed"}
	after.Tashnet = tashnet.Status{Port: cfg.Tashnet.Port, KeySet: true, Err: "tailscale unavailable"}
	a.Update(snapshotMsg{snap: after})

	for _, page := range PageList() {
		a.active = PageByName(page)
		a.overlay = overlayNone
		out := a.View()
		checkFrame(t, "after-tailscale-uninstall/"+page, out, 120, 36)
		plain := ansi.Strip(out)
		if strings.TrimSpace(plain) == "" {
			t.Errorf("page %s rendered nothing after Tailscale disappeared", page)
		}
		switch page {
		case "deck":
			for _, want := range []string{"Deck", "System", "Docker"} {
				if !strings.Contains(plain, want) {
					t.Errorf("deck after Tailscale uninstall missing %q", want)
				}
			}
		case "network":
			if !strings.Contains(plain, "not installed") {
				t.Errorf("network page after Tailscale uninstall should explain Tailscale is missing:\n%s", plain)
			}
		case "map":
			if !strings.Contains(plain, "Map") {
				t.Errorf("map page stopped rendering after Tailscale uninstall:\n%s", plain)
			}
		}
	}

	// Network actions must be safe no-ops/toasts with no Tailscale rows left.
	a.active = PageNetwork
	for _, r := range []rune{'p', 's', 'f', 'g'} {
		a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	checkFrame(t, "network-actions-after-uninstall", a.View(), 120, 36)
}
