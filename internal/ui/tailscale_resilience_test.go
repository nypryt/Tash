package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/demo"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

func tailscaleTestCfg() config.Config {
	cfg := demoCfg()
	cfg.TermsAccepted = true
	cfg.TermsVersion = "1.0"
	// Keep the Tailscale card visible so the unavailable/stopped card body is
	// exercised too (AutoHideUnused would otherwise remove it from the Deck).
	cfg.AutoHideUnused = false
	return cfg
}

func tailscaleSnapshot(now time.Time, ts tailscale.Status) snapshot.Snapshot {
	snap := demo.Snapshot(now)
	snap.At = now
	snap.Tailscale = ts
	return snap
}

func assertNoBrokenMarkup(t *testing.T, label, plain string) {
	t.Helper()
	if strings.Contains(plain, "<nil>") || strings.Contains(plain, "%!") || strings.Contains(plain, "{{") {
		t.Errorf("%s contains suspicious formatting:\n%s", label, plain)
	}
}

// TestTailscaleUnavailableRendersAllPagesSafely covers startup with no
// Tailscale installed at all (or before the first snapshot arrives).
func TestTailscaleUnavailableRendersAllPagesSafely(t *testing.T) {
	cfg := tailscaleTestCfg()
	now := time.Now()
	statuses := []struct {
		name string
		ts   tailscale.Status
	}{
		{"not installed", tailscale.Status{Installed: false, Err: "tailscale is not installed"}},
		{"zero status", tailscale.Status{}},
	}
	for _, tc := range statuses {
		t.Run(tc.name, func(t *testing.T) {
			snap := tailscaleSnapshot(now, tc.ts)
			snap.Tashnet = tashnet.Status{Port: cfg.Tashnet.Port, KeySet: false, Err: "tailscale unavailable"}
			for _, page := range PageList() {
				for _, sz := range [][2]int{{120, 36}, {80, 24}, {64, 16}} {
					out := Render(cfg, snap, page, sz[0], sz[1])
					checkFrame(t, tc.name+"/"+page, out, sz[0], sz[1])
					plain := ansi.Strip(out)
					if strings.TrimSpace(plain) == "" {
						t.Errorf("%s/%s rendered nothing", tc.name, page)
					}
					assertNoBrokenMarkup(t, tc.name+"/"+page, plain)
					switch page {
					case "network":
						if !strings.Contains(plain, "Tailscale is not installed on this machine.") {
							t.Errorf("%s/network missing unavailable explanation:\n%s", tc.name, plain)
						}
						if strings.Contains(plain, "Connected") {
							t.Errorf("%s/network claimed Connected while Tailscale is absent:\n%s", tc.name, plain)
						}
						if sz[0] == 120 && !strings.Contains(plain, "Install:") {
							t.Errorf("%s/network missing install hint:\n%s", tc.name, plain)
						}
					case "deck":
						if !strings.Contains(plain, "Tailscale") || !strings.Contains(plain, "Not installed") {
							t.Errorf("%s/deck missing unavailable Tailscale card:\n%s", tc.name, plain)
						}
						if sz[0] >= 120 && !strings.Contains(plain, "Tailscale is not installed on this") {
							t.Errorf("%s/deck missing card body text:\n%s", tc.name, plain)
						}
					case "map":
						if !strings.Contains(plain, "Map") {
							t.Errorf("%s/map stopped rendering:\n%s", tc.name, plain)
						}
					}
					if sz[0] >= 92 && !strings.Contains(plain, "Navigation") {
						t.Errorf("%s/%s missing sidebar:\n%s", tc.name, page, plain)
					}
				}
			}
			// Network actions at 120x36 with no rows must be safe no-ops/toasts.
			a := NewApp(cfg, "", false)
			t.Cleanup(a.cancel)
			a.width, a.height = 120, 36
			a.Update(snapshotMsg{snap: snap})
			a.active = PageNetwork
			for _, r := range []rune{'p', 's', 'f', 'a', 'g', 'k', 'c'} {
				a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				if a.overlay != overlayNone {
					a.overlay = overlayNone
				}
				a.active = PageNetwork
				checkFrame(t, tc.name+"/network-action-"+string(r), a.View(), 120, 36)
			}
			for _, k := range []tea.KeyType{tea.KeyUp, tea.KeyDown, tea.KeyHome, tea.KeyEnd, tea.KeyEnter} {
				a.Update(tea.KeyMsg{Type: k})
				if a.overlay != overlayNone {
					a.overlay = overlayNone
				}
				checkFrame(t, tc.name+"/network-nav", a.View(), 120, 36)
			}
		})
	}
}

func TestTailscaleNetworkStatesRenderAndActions(t *testing.T) {
	cfg := tailscaleTestCfg()
	now := time.Now()
	states := []struct {
		name     string
		ts       tailscale.Status
		wantNet  []string
		banNet   []string
		wantDeck []string
	}{
		{
			name:    "daemon error",
			ts:      tailscale.Status{Installed: true, Binary: "tailscale", BackendState: "Stopped", Err: "failed to connect to local tailscaled; it doesn't appear to be running"},
			wantNet: []string{"Not connected", "failed to connect to local tailscaled"},
			banNet:  []string{"Connected", "of 0 online", "of 1 online"},
		},
		{
			name:    "daemon stopped json",
			ts:      tailscale.Status{Installed: true, Binary: "tailscale", BackendState: "Stopped"},
			wantNet: []string{"Not connected", "Stopped", "tailscale up"},
			banNet:  []string{"Connected"},
		},
		{
			name:    "needs login",
			ts:      tailscale.Status{Installed: true, BackendState: "NeedsLogin"},
			wantNet: []string{"Not connected", "Needs login"},
			banNet:  []string{"Connected"},
		},
		{
			name:    "stale running backend with running false",
			ts:      tailscale.Status{Installed: true, Running: false, BackendState: "Running"},
			wantNet: []string{"Not connected", "Offline"},
			banNet:  []string{"Connected"},
		},
		{
			name:    "running nil self zero devices",
			ts:      tailscale.Status{Installed: true, Running: true, BackendState: "Running"},
			wantNet: []string{"0 of 0 online", "Connected", "This machine", "No devices reported yet."},
			banNet:  []string{"1 of 0", "Not connected"},
		},
		{
			name: "running nil self with peers",
			ts: tailscale.Status{
				Installed: true, Running: true, BackendState: "Running", Tailnet: "example.ts.net",
				Health: []string{"some health warning"},
				Devices: []tailscale.Device{
					{Host: "Kite", Online: true, IPs: []string{"100.64.0.2"}, Relay: "sea"},
					{Host: "Dune", Online: false},
				},
			},
			wantNet:  []string{"1 of 2 online", "Connected", "Tailnet example.ts.net", "Kite", "Dune", "some health warning"},
			banNet:   []string{"2 of 2", "1 of 1"},
			wantDeck: []string{"1/2 online"},
		},
		{
			name: "running self missing fields",
			ts: tailscale.Status{
				Installed: true, Running: true, BackendState: "Running",
				Self: &tailscale.Device{Online: true},
			},
			wantNet: []string{"1 of 1 online", "Connected", "This machine", "self"},
			banNet:  []string{"1 of 0", " · —"},
		},
	}
	for _, tc := range states {
		t.Run(tc.name, func(t *testing.T) {
			snap := tailscaleSnapshot(now, tc.ts)
			snap.Tashnet = tashnet.Status{Port: cfg.Tashnet.Port, KeySet: false}
			for _, sz := range [][2]int{{120, 36}, {80, 24}} {
				out := Render(cfg, snap, "network", sz[0], sz[1])
				checkFrame(t, tc.name+"/network", out, sz[0], sz[1])
				plain := ansi.Strip(out)
				assertNoBrokenMarkup(t, tc.name+"/network", plain)
				for _, want := range tc.wantNet {
					if !strings.Contains(plain, want) {
						t.Errorf("%s network at %dx%d missing %q:\n%s", tc.name, sz[0], sz[1], want, plain)
					}
				}
				for _, ban := range tc.banNet {
					if strings.Contains(plain, ban) {
						t.Errorf("%s network at %dx%d unexpectedly contains %q:\n%s", tc.name, sz[0], sz[1], ban, plain)
					}
				}
			}
			deckOut := Render(cfg, snap, "deck", 120, 36)
			checkFrame(t, tc.name+"/deck", deckOut, 120, 36)
			deckPlain := ansi.Strip(deckOut)
			if !strings.Contains(deckPlain, "TASH") || !strings.Contains(deckPlain, "System") {
				t.Errorf("%s deck lost core content:\n%s", tc.name, deckPlain)
			}
			for _, want := range tc.wantDeck {
				if !strings.Contains(deckPlain, want) {
					t.Errorf("%s deck missing %q:\n%s", tc.name, want, deckPlain)
				}
			}

			// Live App interaction with a stale cursor and every network action.
			a := NewApp(cfg, "", false)
			t.Cleanup(a.cancel)
			a.width, a.height = 120, 36
			a.Update(snapshotMsg{snap: snap})
			a.active = PageNetwork
			a.netCursor = 50 // stale index from a longer list
			checkFrame(t, tc.name+"/network-stale-cursor", a.View(), 120, 36)
			entries := a.netEntries()
			press := func(msg tea.KeyMsg) {
				a.Update(msg)
				if a.overlay != overlayNone {
					a.Update(tea.KeyMsg{Type: tea.KeyEsc})
				}
				a.active = PageNetwork
				checkFrame(t, tc.name+"/network-key-"+msg.String(), a.View(), 120, 36)
				if len(entries) > 0 && (a.netCursor < 0 || a.netCursor >= len(entries)) {
					t.Errorf("%s netCursor=%d out of range for %d entries", tc.name, a.netCursor, len(entries))
				}
			}
			press(tea.KeyMsg{Type: tea.KeyDown})
			press(tea.KeyMsg{Type: tea.KeyUp})
			press(tea.KeyMsg{Type: tea.KeyEnd})
			press(tea.KeyMsg{Type: tea.KeyHome})
			press(tea.KeyMsg{Type: tea.KeyEnter})
			for _, r := range []rune{'p', 's', 'f', 'k', 'g', 'a'} {
				press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			}
		})
	}
}

// TestTailscaleDisappearsMidRunUI drives the live App from connected to a
// stopped daemon, then a vanished binary, then recovery.
func TestTailscaleDisappearsMidRunUI(t *testing.T) {
	cfg := tailscaleTestCfg()
	now := time.Now()
	a := NewApp(cfg, "", false)
	t.Cleanup(a.cancel)
	a.width, a.height = 120, 36

	healthy := demo.Snapshot(now)
	healthy.At = now
	if !healthy.Tailscale.Running || healthy.Tailscale.Self == nil || len(healthy.Tailscale.Devices) == 0 {
		t.Fatal("demo fixture must start with a connected Tailscale")
	}
	a.Update(snapshotMsg{snap: healthy})
	plain := ansi.Strip(a.View())
	if !strings.Contains(plain, "Connected") {
		t.Fatalf("initial deck/network did not show Connected:\n%s", plain)
	}
	a.active = PageNetwork
	netPlain := ansi.Strip(a.View())
	if !strings.Contains(netPlain, "Connected") || !strings.Contains(netPlain, "online") {
		t.Fatalf("initial network page not connected:\n%s", netPlain)
	}
	a.netCursor = 3 // device index that will not exist after Tailscale goes away

	checkAllPages := func(label string, snap snapshot.Snapshot) {
		t.Helper()
		a.Update(snapshotMsg{snap: snap})
		for _, page := range PageList() {
			a.active = PageByName(page)
			a.overlay = overlayNone
			out := a.View()
			checkFrame(t, label+"/"+page, out, 120, 36)
			p := ansi.Strip(out)
			if strings.TrimSpace(p) == "" {
				t.Errorf("%s/%s rendered nothing", label, page)
			}
			assertNoBrokenMarkup(t, label+"/"+page, p)
		}
	}

	// 1. Daemon stops while the binary is still installed.
	stopped := healthy
	stopped.At = now.Add(5 * time.Second)
	stopped.Tailscale = tailscale.Status{
		Installed: true, Binary: "tailscale", BackendState: "Stopped",
		Err: "failed to connect to local tailscaled; it doesn't appear to be running",
	}
	stopped.Tashnet = tashnet.Status{Port: cfg.Tashnet.Port, KeySet: true, Err: "tailscale unavailable"}
	checkAllPages("daemon-stopped", stopped)

	a.active = PageNetwork
	netPlain = ansi.Strip(a.View())
	if strings.Contains(netPlain, "Connected") || strings.Contains(netPlain, "online") {
		t.Errorf("network still claims connected after daemon stopped:\n%s", netPlain)
	}
	if !strings.Contains(netPlain, "Not connected") || !strings.Contains(netPlain, "failed to connect") {
		t.Errorf("network missing stopped explanation:\n%s", netPlain)
	}
	if a.netCursor != 0 {
		t.Errorf("netCursor after snapshot clamp = %d, want 0 with no entries", a.netCursor)
	}
	// Stale cursor injected directly still cannot crash actions or rendering.
	a.netCursor = 50
	for _, r := range []rune{'p', 's', 'f', 'k', 'g'} {
		a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		a.overlay = overlayNone
		a.active = PageNetwork
		checkFrame(t, "daemon-stopped/action-"+string(r), a.View(), 120, 36)
	}
	a.active = PageDeck
	deckPlain := ansi.Strip(a.View())
	if !strings.Contains(deckPlain, "Tailscale") || !strings.Contains(deckPlain, "offline") {
		t.Errorf("deck after daemon stopped missing offline Tailscale card:\n%s", deckPlain)
	}
	if !strings.Contains(deckPlain, "System") || !strings.Contains(deckPlain, "Docker") {
		t.Errorf("deck lost other cards after daemon stopped:\n%s", deckPlain)
	}

	// 2. Binary is uninstalled while the process keeps running.
	gone := stopped
	gone.At = now.Add(10 * time.Second)
	gone.Tailscale = tailscale.Status{Installed: false, Err: "tailscale is not installed"}
	checkAllPages("binary-gone", gone)
	a.active = PageNetwork
	netPlain = ansi.Strip(a.View())
	if !strings.Contains(netPlain, "not installed") || strings.Contains(netPlain, "Connected") {
		t.Errorf("network after uninstall should be unavailable:\n%s", netPlain)
	}
	if !strings.Contains(netPlain, "Navigation") || !strings.Contains(netPlain, "Tailscale") {
		t.Errorf("sidebar missing after uninstall:\n%s", netPlain)
	}

	// 3. Tailscale comes back; the UI must transition back to connected.
	back := healthy
	back.At = now.Add(15 * time.Second)
	back.Tashnet = tashnet.Status{Port: cfg.Tashnet.Port, KeySet: true, NetworkID: "tn-test", AgentRunning: true, AgentAddr: "100.64.0.1:47821"}
	checkAllPages("recovered", back)
	a.active = PageNetwork
	netPlain = ansi.Strip(a.View())
	if !strings.Contains(netPlain, "Connected") || strings.Contains(netPlain, "not installed") {
		t.Errorf("network did not recover to connected:\n%s", netPlain)
	}
	// Selecting a device and opening its detail must still work after recovery.
	a.netCursor = 0
	a.Update(tea.KeyMsg{Type: tea.KeyEnter})
	checkFrame(t, "recovered/detail", a.View(), 120, 36)
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	checkFrame(t, "recovered/after-detail", a.View(), 120, 36)
}

// TestTailscaleStartupNewAppZeroSnapshot renders every page before the first
// collector result arrives and then after a missing-Tailscale snapshot.
func TestTailscaleStartupNewAppZeroSnapshot(t *testing.T) {
	cfg := tailscaleTestCfg()
	a := NewApp(cfg, "", false)
	t.Cleanup(a.cancel)
	a.width, a.height = 120, 36
	for _, page := range PageList() {
		a.active = PageByName(page)
		out := a.View()
		checkFrame(t, "startup-zero/"+page, out, 120, 36)
	}
	a.active = PageNetwork
	if plain := ansi.Strip(a.View()); !strings.Contains(plain, "not installed") {
		t.Errorf("zero-snapshot network should show not installed:\n%s", plain)
	}

	missing := tailscaleSnapshot(time.Now(), tailscale.Status{Installed: false, Err: "tailscale is not installed"})
	missing.Tashnet = tashnet.Status{Port: cfg.Tashnet.Port, KeySet: true, Err: "tailscale unavailable"}
	a.Update(snapshotMsg{snap: missing})
	for _, page := range PageList() {
		a.active = PageByName(page)
		checkFrame(t, "startup-missing/"+page, a.View(), 120, 36)
	}
	// A late ping error produced while Tailscale vanished must render safely.
	a.Update(pingDoneMsg{host: "kite", err: errors.New("tailscale is not installed")})
	checkFrame(t, "startup-missing/ping-error", a.View(), 120, 36)
	a.Update(tea.KeyMsg{Type: tea.KeyEsc})
	checkFrame(t, "startup-missing/ping-closed", a.View(), 120, 36)
}
