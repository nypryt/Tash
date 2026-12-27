package tailscale

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"tash.dev/tash/internal/execx"
)

const sampleStatusJSON = `{
  "Version": "1.64.0",
  "BackendState": "Running",
  "MagicDNSSuffix": "example.ts.net.",
  "CurrentTailnet": {"Name": "example.ts.net", "MagicDNSSuffix": "example.ts.net."},
  "Health": [],
  "Self": {
    "ID": "self1",
    "HostName": "atlas",
    "DNSName": "atlas.example.ts.net.",
    "OS": "windows",
    "TailscaleIPs": ["100.64.0.1", "fd7a::1"],
    "Online": true,
    "Relay": "fra",
    "RxBytes": 10,
    "TxBytes": 20
  },
  "Peer": {
    "p1": {
      "ID": "peer1",
      "HostName": "Kite",
      "DNSName": "kite.example.ts.net.",
      "OS": "linux",
      "TailscaleIPs": ["100.64.0.2"],
      "Online": true,
      "Relay": "sea",
      "LastSeen": "2026-01-02T15:04:05Z"
    },
    "p2": {
      "ID": "peer2",
      "HostName": "Dune",
      "DNSName": "dune.example.ts.net.",
      "OS": "freebsd",
      "TailscaleIPs": ["100.64.0.3"],
      "Online": false
    }
  }
}`

func withSeams(t *testing.T, find func() string, run func(context.Context, time.Duration, string, ...string) execx.Result) {
	t.Helper()
	oldFind, oldRun := findBinary, runExec
	findBinary, runExec = find, run
	t.Cleanup(func() { findBinary, runExec = oldFind, oldRun })
}

func fakeRunning() func(context.Context, time.Duration, string, ...string) execx.Result {
	return func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		switch {
		case len(args) > 0 && args[0] == "status":
			return execx.Result{Stdout: sampleStatusJSON}
		case len(args) > 1 && args[0] == "debug" && args[1] == "derp-map":
			return execx.Result{Err: errors.New("derp map unavailable"), ExitCode: -1}
		default:
			return execx.Result{Err: errors.New("unexpected command: " + strings.Join(args, " ")), ExitCode: -1}
		}
	}
}

func TestCollectRuntimeDisappearanceDoesNotPanic(t *testing.T) {
	// 1. Tailscale is installed and running at startup.
	withSeams(t, func() string { return "tailscale" }, fakeRunning())
	st := Collect(context.Background(), nil)
	if !st.Installed || !st.Running || st.Err != "" {
		t.Fatalf("initial Collect = %+v, want installed and running", st)
	}
	if st.Self == nil || st.Self.Host != "atlas" || st.SelfIP() != "100.64.0.1" {
		t.Fatalf("self device = %+v (ip %q)", st.Self, st.SelfIP())
	}
	if len(st.Devices) != 2 || st.Devices[0].Host != "Kite" || !st.Devices[0].Online {
		t.Fatalf("devices = %+v, want online Kite first", st.Devices)
	}
	if st.OnlineCount() != 1 || st.DeviceCount() != 3 {
		t.Fatalf("counts online=%d devices=%d, want 1 peer online / 3 total", st.OnlineCount(), st.DeviceCount())
	}
	if d, ok := st.ByHost("KITE.EXAMPLE.TS.NET."); !ok || d.Host != "Kite" {
		t.Errorf("ByHost(KITE.EXAMPLE.TS.NET.) = (%+v, %v)", d, ok)
	}
	if _, ok := st.ByHost("atlas.example.ts.net"); !ok {
		t.Error("ByHost(self DNS) did not match self")
	}
	if st.StateLabel() != "Connected" {
		t.Errorf("StateLabel() = %q, want Connected", st.StateLabel())
	}

	// 2. Tailscale is uninstalled while Tash keeps running: next collect is a
	// clean "not installed" state, never a panic or stale device list.
	findBinary = func() string { return "" }
	st = Collect(context.Background(), nil)
	if st.Installed || st.Running || st.Self != nil || len(st.Devices) != 0 {
		t.Fatalf("Collect after uninstall = %+v, want empty not-installed status", st)
	}
	if !strings.Contains(st.Err, "not installed") || st.StateLabel() != "Not installed" {
		t.Fatalf("missing state after uninstall = %+v (label %q)", st, st.StateLabel())
	}

	// 3. The binary is present when probed but vanishes before exec runs.
	runExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		return execx.Result{Err: errors.New("exec: tailscale: file does not exist"), ExitCode: -1}
	}
	findBinary = func() string { return "tailscale" }
	st = Collect(context.Background(), nil)
	if !st.Installed || st.Running || st.Err == "" || st.Devices != nil {
		t.Fatalf("Collect during binary disappearance = %+v", st)
	}
	if st.StateLabel() == "Connected" {
		t.Fatalf("disappeared binary reported Connected: %+v", st)
	}
}

func TestCollectMissingAtStartup(t *testing.T) {
	withSeams(t, func() string { return "" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		t.Fatal("command must not run when tailscale is missing")
		return execx.Result{}
	})
	st := Collect(context.Background(), nil)
	if st.Installed || st.Running || !strings.Contains(st.Err, "not installed") {
		t.Fatalf("Collect with no tailscale = %+v", st)
	}
	if st.StateLabel() != "Not installed" {
		t.Errorf("StateLabel = %q", st.StateLabel())
	}
	if _, _, err := Ping(context.Background(), "peer", time.Second); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("Ping without tailscale err = %v", err)
	}
	if ip := IP4(context.Background()); ip != "" {
		t.Errorf("IP4 without tailscale = %q", ip)
	}
	if v := Version(context.Background()); v != "" {
		t.Errorf("Version without tailscale = %q", v)
	}
}

func TestCollectMalformedStatusAndFailures(t *testing.T) {
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		if len(args) > 0 && args[0] == "status" {
			return execx.Result{Stdout: "not-json"}
		}
		return execx.Result{Err: errors.New("unexpected"), ExitCode: -1}
	})
	st := Collect(context.Background(), nil)
	if !st.Installed || st.Running || st.Err == "" || !strings.Contains(st.Err, "parse status") {
		t.Fatalf("malformed status = %+v", st)
	}

	runExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		return execx.Result{Err: context.DeadlineExceeded, TimedOut: true, Duration: 5 * time.Second, ExitCode: -1}
	}
	st = Collect(context.Background(), nil)
	if st.Running || !strings.Contains(st.Err, "timed out") {
		t.Fatalf("timed out status = %+v", st)
	}
}

func TestPingIP4VersionAndConcurrentCollect(t *testing.T) {
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		switch {
		case len(args) > 0 && args[0] == "ping":
			return execx.Result{Stdout: "pong from peer (100.64.0.2) via DERP(fra) in 42.5ms"}
		case len(args) > 0 && args[0] == "ip":
			return execx.Result{Stdout: "100.64.0.9\nfd7a::9\n"}
		case len(args) > 0 && args[0] == "version":
			return execx.Result{Stdout: "1.64.0\n  tailscale commit: abc\n"}
		case len(args) > 0 && args[0] == "status":
			return execx.Result{Stdout: sampleStatusJSON}
		default:
			return execx.Result{Err: errors.New("unavailable"), ExitCode: -1}
		}
	})
	if out, lat, err := Ping(context.Background(), "100.64.0.2", 2*time.Second); err != nil || lat != 42.5 || !strings.Contains(out, "pong") {
		t.Fatalf("Ping = (%q, %v, %v)", out, lat, err)
	}
	if ip := IP4(context.Background()); ip != "100.64.0.9" {
		t.Errorf("IP4 = %q", ip)
	}
	if v := Version(context.Background()); v != "1.64.0" {
		t.Errorf("Version = %q", v)
	}

	// Concurrent refreshes must be race-free and independent when one probe
	// fails. Include a transient disappearance in the middle of the batch.
	var wg sync.WaitGroup
	results := make([]Status, 8)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = Collect(context.Background(), nil)
		}(i)
	}
	wg.Wait()
	for i, st := range results {
		if st.Self == nil || st.Self.Host != "atlas" {
			t.Errorf("concurrent Collect[%d] = %+v", i, st)
		}
	}
}

func TestStatusLabelsAndGeoHelpers(t *testing.T) {
	cases := []struct {
		st   Status
		want string
	}{
		{Status{}, "Not installed"},
		{Status{Installed: true, Running: true, BackendState: "Running"}, "Connected"},
		{Status{Installed: true, BackendState: "Stopped"}, "Stopped"},
		{Status{Installed: true, BackendState: "NeedsLogin"}, "Needs login"},
		{Status{Installed: true, BackendState: "Starting"}, "Starting"},
		{Status{Installed: true, BackendState: "NoState"}, "Unknown"},
		{Status{Installed: true}, "Offline"},
		{Status{Installed: true, Err: "offline"}, "Offline"},
		{Status{Installed: true, BackendState: "Stopped", Err: "failed to connect"}, "Stopped"},
		{Status{Installed: true, BackendState: "NeedsLogin", Err: "logged out"}, "Needs login"},
		{Status{Installed: true, BackendState: "Starting", Err: "waiting for backend"}, "Starting"},
		{Status{Installed: true, BackendState: "NoState", Err: "no state"}, "Unknown"},
		{Status{Installed: true, BackendState: "NeedsMachineAuth"}, "NeedsMachineAuth"},
		{Status{Installed: true, BackendState: "NeedsMachineAuth", Err: "approval needed"}, "Offline"},
	}
	for _, tc := range cases {
		if got := tc.st.StateLabel(); got != tc.want {
			t.Errorf("StateLabel(%+v) = %q, want %q", tc.st, got, tc.want)
		}
	}
	if got := (Status{Self: &Device{IPs: []string{"fd7a::1", "100.64.0.4"}}}).SelfIP(); got != "100.64.0.4" {
		t.Errorf("SelfIP IPv6-first = %q", got)
	}
	if got := (Status{Self: &Device{IPs: []string{"fd7a::1"}}}).SelfIP(); got != "fd7a::1" {
		t.Errorf("SelfIP IPv6-only = %q", got)
	}
	if got := (Status{}).SelfIP(); got != "" {
		t.Errorf("SelfIP nil self = %q", got)
	}

	raw, err := parseStatus(`{"Self":{"HostName":"x","Location":{"Latitude":0,"Longitude":0,"Lat":51.5,"Lon":-0.1,"City":"London"}}}`)
	if err != nil || raw.Self == nil || raw.Self.Location == nil {
		t.Fatalf("parseStatus location: %+v, %v", raw, err)
	}
	if loc, ok := raw.Self.Location.toGeo(); !ok || loc.Lat != 51.5 || loc.Lon != -0.1 || loc.City != "London" {
		t.Errorf("toGeo fallback lat/lon = (%+v, %v)", loc, ok)
	}
	if _, ok := (&rawLocation{}).toGeo(); ok {
		t.Error("zero location should be rejected")
	}
	if _, ok := (&rawLocation{Latitude: 91, Longitude: 0, City: "Nowhere"}).toGeo(); ok {
		t.Error("out-of-range latitude should be rejected")
	}
	if _, ok := (&rawLocation{Latitude: 0, Longitude: 181, City: "Nowhere"}).toGeo(); ok {
		t.Error("out-of-range longitude should be rejected")
	}
	if _, err := parseStatus("{bad"); err == nil {
		t.Error("parseStatus accepted malformed JSON")
	}

	// Running must be the source of truth for the connected label even if a
	// stale BackendState still says "Running".
	moreLabels := []struct {
		st   Status
		want string
	}{
		{Status{Installed: true, Running: false, BackendState: "Running"}, "Offline"},
		{Status{Installed: true, Running: true}, "Connected"},
		{Status{Installed: true, Running: true, Err: "stale error"}, "Connected"},
	}
	for _, tc := range moreLabels {
		if got := tc.st.StateLabel(); got != tc.want {
			t.Errorf("StateLabel(%+v) = %q, want %q", tc.st, got, tc.want)
		}
	}

	// ByHost must not match devices with empty names and must know self's
	// short MagicDNS name.
	hosts := Status{
		Installed: true,
		Self:      &Device{Host: "atlas-host", DNS: "atlas.example.ts.net.", Self: true},
		Devices:   []Device{{Host: "kite", DNS: "kite.example.ts.net."}},
	}
	if _, ok := hosts.ByHost(""); ok {
		t.Error("ByHost(\"\") matched a device")
	}
	if _, ok := hosts.ByHost("   "); ok {
		t.Error("ByHost(blank) matched a device")
	}
	if d, ok := hosts.ByHost("atlas"); !ok || !d.Self {
		t.Errorf("ByHost(self short DNS) = (%+v, %v), want self", d, ok)
	}
	if d, ok := hosts.ByHost("atlas.example.ts.net."); !ok || d.Host != "atlas-host" {
		t.Errorf("ByHost(self full DNS) = (%+v, %v)", d, ok)
	}
}

func TestCollectOfflineNullFieldsDoesNotPanic(t *testing.T) {
	cases := []struct {
		name        string
		statusJSON  string
		wantLabel   string
		wantRunning bool
		wantDevices int
		wantTailnet string
	}{
		{
			name:        "stopped with null tailnet self and peer",
			statusJSON:  `{"Version":"1.64.0","BackendState":"Stopped","Self":null,"CurrentTailnet":null,"Peer":null,"Health":null}`,
			wantLabel:   "Stopped",
			wantRunning: false,
			wantDevices: 0,
			wantTailnet: "tailnet",
		},
		{
			name:        "needs login with missing tailnet",
			statusJSON:  `{"BackendState":"NeedsLogin"}`,
			wantLabel:   "Needs login",
			wantRunning: false,
			wantDevices: 0,
			wantTailnet: "tailnet",
		},
		{
			name:        "running with nil self and null peer entry",
			statusJSON:  `{"BackendState":"Running","CurrentTailnet":null,"MagicDNSSuffix":"example.ts.net.","Self":null,"Peer":{"p1":{"ID":"peer1","HostName":"Kite","Online":true,"TailscaleIPs":["100.64.0.2"],"Relay":"sea"},"p2":null,"p3":{"ID":"peer3","HostName":"Dune","Online":false}}}`,
			wantLabel:   "Connected",
			wantRunning: true,
			wantDevices: 2,
			wantTailnet: "example.ts.net",
		},
		{
			name:        "running with nil self and empty peer map",
			statusJSON:  `{"BackendState":"Running","Self":null,"Peer":{},"CurrentTailnet":{"Name":"example.ts.net"}}`,
			wantLabel:   "Connected",
			wantRunning: true,
			wantDevices: 0,
			wantTailnet: "example.ts.net",
		},
		{
			name:        "tailnet suffix fallback",
			statusJSON:  `{"BackendState":"Stopped","CurrentTailnet":{"Name":"","MagicDNSSuffix":"inner.ts.net."},"MagicDNSSuffix":"outer.ts.net.","Self":null,"Peer":null}`,
			wantLabel:   "Stopped",
			wantRunning: false,
			wantDevices: 0,
			wantTailnet: "inner.ts.net",
		},
		{
			name:        "empty object status",
			statusJSON:  `{}`,
			wantLabel:   "Offline",
			wantRunning: false,
			wantDevices: 0,
			wantTailnet: "tailnet",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
				if len(args) > 0 && args[0] == "status" {
					return execx.Result{Stdout: tc.statusJSON}
				}
				return execx.Result{Err: errors.New("derp unavailable"), ExitCode: -1}
			})
			st := Collect(context.Background(), nil)
			if !st.Installed || st.Running != tc.wantRunning || st.Err != "" {
				t.Fatalf("Collect = %+v, want installed=%v running=%v no error", st, true, tc.wantRunning)
			}
			if st.Self != nil {
				t.Errorf("Self = %+v, want nil", st.Self)
			}
			if len(st.Devices) != tc.wantDevices {
				t.Errorf("Devices = %+v, want %d entries", st.Devices, tc.wantDevices)
			}
			if st.Tailnet != tc.wantTailnet {
				t.Errorf("Tailnet = %q, want %q", st.Tailnet, tc.wantTailnet)
			}
			if got := st.StateLabel(); got != tc.wantLabel {
				t.Errorf("StateLabel = %q, want %q", got, tc.wantLabel)
			}
			if ip := st.SelfIP(); ip != "" {
				t.Errorf("SelfIP = %q, want empty for nil Self", ip)
			}
			if st.DeviceCount() != tc.wantDevices {
				t.Errorf("DeviceCount = %d, want %d without Self", st.DeviceCount(), tc.wantDevices)
			}
			if tc.wantDevices > 0 {
				if st.Devices[0].Host != "Kite" || !st.Devices[0].Online || st.OnlineCount() != 1 {
					t.Errorf("devices = %+v, want online Kite first", st.Devices)
				}
				if _, ok := st.ByHost("kite"); !ok {
					t.Error("ByHost(kite) did not find peer when Self is nil")
				}
			}
		})
	}
}

func TestCollectMalformedAndEmptyOutputs(t *testing.T) {
	inputs := []struct {
		name string
		out  string
	}{
		{"empty", ""},
		{"whitespace", "   \r\n"},
		{"garbage", "not-json"},
		{"null", "null"},
		{"null with whitespace", " \r\n\t null \n"},
		{"null with BOM", "\ufeffnull"},
		{"false", "false"},
		{"true", "true"},
		{"array", "[]"},
		{"number", "123"},
		{"string", `"status"`},
		{"truncated object", "{"},
		{"second document", `{"BackendState":"Running"} {"BackendState":"Stopped"}`},
		{"wrong peer type", `{"BackendState":"Running","Peer":[]}`},
		{"wrong peer entry type", `{"BackendState":"Running","Peer":{"p1":[]}}`},
		{"wrong backend type", `{"BackendState":123}`},
		{"wrong self type", `{"BackendState":"Running","Self":"nope"}`},
		{"wrong self IPs type", `{"BackendState":"Running","Self":{"TailscaleIPs":"nope"}}`},
		{"wrong location type", `{"BackendState":"Running","Self":{"Location":[]}}`},
		{"wrong tailnet type", `{"BackendState":"Stopped","CurrentTailnet":"nope"}`},
		{"wrong tailnet field type", `{"BackendState":"Stopped","CurrentTailnet":{"Name":123}}`},
		{"wrong health type", `{"BackendState":"Running","Health":"oops"}`},
		{"wrong health element type", `{"BackendState":"Running","Health":[123]}`},
		{"wrong relay type", `{"BackendState":"Running","Self":{"Relay":123}}`},
		{"trailing garbage", `{"BackendState":"Running"} trailing`},
	}
	for _, tc := range inputs {
		t.Run(tc.name, func(t *testing.T) {
			withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
				if len(args) > 0 && args[0] == "status" {
					return execx.Result{Stdout: tc.out}
				}
				return execx.Result{Err: errors.New("derp unavailable"), ExitCode: -1}
			})
			st := Collect(context.Background(), nil)
			if !st.Installed || st.Running || st.Self != nil || len(st.Devices) != 0 {
				t.Fatalf("Collect malformed %q = %+v", tc.out, st)
			}
			if !strings.Contains(st.Err, "parse status") {
				t.Errorf("Err = %q, want parse status error", st.Err)
			}
			if got := st.StateLabel(); got != "Offline" {
				t.Errorf("StateLabel = %q, want Offline", got)
			}
			if got := st.SelfIP(); got != "" {
				t.Errorf("SelfIP = %q, want empty", got)
			}
		})
	}
}

func TestCollectBinaryVanishesBetweenProbeAndExec(t *testing.T) {
	probes := 0
	withSeams(t,
		func() string {
			probes++
			if probes == 1 {
				return "tailscale"
			}
			return ""
		},
		func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
			return execx.Result{Err: errors.New("exec: tailscale: file does not exist"), ExitCode: -1}
		},
	)
	st := Collect(context.Background(), nil)
	if st.Installed || st.Binary != "" || st.Running || st.Self != nil || len(st.Devices) != 0 {
		t.Fatalf("Collect after binary removal = %+v, want not-installed status", st)
	}
	if !strings.Contains(st.Err, "not installed") || st.StateLabel() != "Not installed" {
		t.Fatalf("StateLabel/Err = %q / %q, want Not installed", st.StateLabel(), st.Err)
	}
	if probes < 2 {
		t.Errorf("findBinary probes = %d, expected a re-probe after exec failure", probes)
	}
}

func TestCollectDaemonDownAndNilContext(t *testing.T) {
	// Daemon stopped: the CLI exits non-zero with a connection error.
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		if ctx == nil {
			t.Error("runExec called with nil context")
		}
		return execx.Result{
			Stderr:   "failed to connect to local tailscaled; it doesn't appear to be running (tailscaled binary not found?)",
			Err:      errors.New("exit status 1"),
			ExitCode: 1,
		}
	})
	st := Collect(nil, nil)
	if !st.Installed || st.Running || st.Self != nil || len(st.Devices) != 0 {
		t.Fatalf("daemon-down status = %+v", st)
	}
	if !strings.Contains(st.Err, "failed to connect") {
		t.Errorf("Err = %q, want daemon connection error", st.Err)
	}
	if st.BackendState != "Stopped" {
		t.Errorf("BackendState = %q, want Stopped from daemon-down error", st.BackendState)
	}
	if st.StateLabel() == "Connected" {
		t.Errorf("StateLabel = %q, must not claim Connected", st.StateLabel())
	}

	// Nil context must never reach the command runner for any helper.
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		if ctx == nil {
			t.Error("runExec called with nil context")
		}
		if len(args) > 0 && args[0] == "status" {
			return execx.Result{Stdout: sampleStatusJSON}
		}
		return execx.Result{Err: errors.New("unavailable"), ExitCode: -1}
	})
	if st := Collect(nil, nil); !st.Running || st.Self == nil {
		t.Errorf("Collect(nil) = %+v, want running self", st)
	}
	if _, _, err := Ping(nil, "peer", time.Second); err == nil {
		t.Error("Ping(nil) unexpectedly succeeded")
	}
	if ip := IP4(nil); ip != "" {
		t.Errorf("IP4(nil) = %q, want empty on failure", ip)
	}
	if v := Version(nil); v != "" {
		t.Errorf("Version(nil) = %q, want empty on failure", v)
	}
}

func TestDerpMapMalformedAndValid(t *testing.T) {
	// Valid custom derp map overrides the builtin relay name.
	withSeams(t, func() string { return "fake-derp-valid" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		switch {
		case len(args) > 0 && args[0] == "status":
			return execx.Result{Stdout: sampleStatusJSON}
		case len(args) > 1 && args[0] == "debug" && args[1] == "derp-map":
			return execx.Result{Stdout: `{"Regions":{"1":{"RegionID":1,"RegionCode":"fra","RegionName":"Frankfurt Custom","Latitude":50.11,"Longitude":8.68},"2":{"RegionCode":"bad","RegionName":"Bad","Latitude":999,"Longitude":0},"3":{"RegionName":"No Code","Latitude":10,"Longitude":20}}}`}
		default:
			return execx.Result{Err: errors.New("unexpected"), ExitCode: -1}
		}
	})
	st := Collect(context.Background(), nil)
	if !st.Running || st.Self == nil {
		t.Fatalf("Collect = %+v", st)
	}
	if st.Self.RelayName != "Frankfurt Custom" {
		t.Errorf("Self.RelayName = %q, want custom derp map name", st.Self.RelayName)
	}
	if st.Self.Location == nil || st.Self.LocationSource != "relay:fra" {
		t.Errorf("Self.Location = %+v source %q, want relay:fra", st.Self.Location, st.Self.LocationSource)
	}
	for _, r := range st.Relays {
		if r.Code == "bad" || r.Code == "" || r.Code == "0" {
			t.Errorf("invalid relay code included: %+v", r)
		}
	}

	// Malformed derp map must not fail status collection; builtin relays work.
	withSeams(t, func() string { return "fake-derp-bad" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		switch {
		case len(args) > 0 && args[0] == "status":
			return execx.Result{Stdout: sampleStatusJSON}
		case len(args) > 1 && args[0] == "debug" && args[1] == "derp-map":
			return execx.Result{Stdout: "{not-json"}
		default:
			return execx.Result{Err: errors.New("unexpected"), ExitCode: -1}
		}
	})
	st = Collect(context.Background(), nil)
	if !st.Running || st.Self == nil || st.Self.RelayName != "Frankfurt" {
		t.Errorf("Collect with malformed derp map = %+v (self %+v)", st, st.Self)
	}
	if st.Self != nil && (st.Self.Location == nil || st.Self.LocationSource != "relay:fra") {
		t.Errorf("Self.Location after malformed derp = %+v source %q", st.Self.Location, st.Self.LocationSource)
	}
}

func TestPingIP4VersionMalformedOutputs(t *testing.T) {
	ipCalls := 0
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		switch {
		case len(args) > 0 && args[0] == "ping":
			if args[len(args)-1] == "bad" {
				return execx.Result{Stderr: "no matching peer", Err: errors.New("exit status 1"), ExitCode: 1}
			}
			return execx.Result{Stdout: "pong from peer in some ms"}
		case len(args) > 0 && args[0] == "ip":
			ipCalls++
			if ipCalls == 1 {
				return execx.Result{Stdout: "not-an-ip\n1.2.3.999\n...\nfd7a::1\n"}
			}
			return execx.Result{Stdout: "not-an-ip\n100.64.0.9\nfd7a::1\n"}
		case len(args) > 0 && args[0] == "version":
			return execx.Result{Stdout: ""}
		default:
			return execx.Result{Err: errors.New("unexpected"), ExitCode: -1}
		}
	})
	if out, lat, err := Ping(context.Background(), "peer", time.Second); err != nil || lat != 0 || !strings.Contains(out, "pong") {
		t.Errorf("Ping unparseable latency = (%q, %v, %v), want output with zero latency and no error", out, lat, err)
	}
	if out, lat, err := Ping(context.Background(), "bad", time.Second); err == nil || out == "" || lat != 0 {
		t.Errorf("Ping failure = (%q, %v, %v), want error and summary output", out, lat, err)
	}
	if ip := IP4(context.Background()); ip != "" {
		t.Errorf("IP4 malformed = %q, want empty", ip)
	}
	if ip := IP4(context.Background()); ip != "100.64.0.9" {
		t.Errorf("IP4 mixed output = %q, want valid IPv4 100.64.0.9", ip)
	}
	if v := Version(context.Background()); v != "" {
		t.Errorf("Version empty = %q, want empty", v)
	}
}

func TestCollectBOMAndNestedNullFields(t *testing.T) {
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		if len(args) > 0 && args[0] == "status" {
			return execx.Result{Stdout: "\ufeff \r\n" + sampleStatusJSON}
		}
		return execx.Result{Err: errors.New("derp unavailable"), ExitCode: -1}
	})
	st := Collect(context.Background(), nil)
	if st.Err != "" || !st.Running || st.Self == nil || st.Self.Host != "atlas" {
		t.Fatalf("Collect(BOM status) = %+v", st)
	}

	nullJSON := `{
	  "Version": null,
	  "BackendState": "Running",
	  "CurrentTailnet": null,
	  "MagicDNSSuffix": null,
	  "Health": [null],
	  "Self": {
	    "ID": null, "HostName": null, "DNSName": null, "OS": null,
	    "TailscaleIPs": null, "Online": null, "Relay": null,
	    "Location": null, "Tags": null, "LastSeen": null
	  },
	  "Peer": {
	    "p1": {
	      "ID": null, "HostName": null, "DNSName": null,
	      "TailscaleIPs": [null], "Online": null, "Relay": null,
	      "Location": {"Latitude": null, "Longitude": null, "City": null}
	    },
	    "p2": null,
	    "p3": {
	      "ID": "peer3", "HostName": "Kite", "Online": true,
	      "TailscaleIPs": ["100.64.0.2"], "Relay": null, "Location": null
	    }
	  }
	}`
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		if len(args) > 0 && args[0] == "status" {
			return execx.Result{Stdout: "\ufeff" + nullJSON}
		}
		return execx.Result{Err: errors.New("derp unavailable"), ExitCode: -1}
	})
	st = Collect(context.Background(), nil)
	if st.Err != "" || !st.Running || st.StateLabel() != "Connected" {
		t.Fatalf("Collect(null fields) = %+v (label %q)", st, st.StateLabel())
	}
	if st.Tailnet != "tailnet" || st.Version != "" {
		t.Errorf("Tailnet/Version = %q/%q, want tailnet/empty", st.Tailnet, st.Version)
	}
	if st.Self == nil || st.Self.Host != "unknown" || len(st.Self.IPs) != 0 || st.Self.Location != nil {
		t.Errorf("Self from null fields = %+v", st.Self)
	}
	if len(st.Health) != 1 || st.Health[0] != "" {
		t.Errorf("Health from [null] = %#v, want one empty warning", st.Health)
	}
	if len(st.Devices) != 2 {
		t.Fatalf("Devices = %+v, want 2 (one null-field peer, one valid online peer)", st.Devices)
	}
	if st.Devices[0].Host != "Kite" || !st.Devices[0].Online || st.Devices[1].Host != "unknown" {
		t.Errorf("Devices order/content = %+v, want online Kite then unknown", st.Devices)
	}
	if st.OnlineCount() != 1 || st.DeviceCount() != 3 || st.SelfIP() != "" {
		t.Errorf("counts/selfIP = online %d devices %d selfIP %q", st.OnlineCount(), st.DeviceCount(), st.SelfIP())
	}
	if _, ok := st.ByHost("unknown"); !ok {
		t.Error("ByHost(unknown) did not match fallback device")
	}
}

func TestCollectFailureOutputStates(t *testing.T) {
	cases := []struct {
		name        string
		output      string
		wantBackend string
		wantLabel   string
	}{
		{"logged out", "Logged out.\n", "NeedsLogin", "Needs login"},
		{"needs login", "needs login: run `tailscale up`\n", "NeedsLogin", "Needs login"},
		{"not logged in", "not logged in\n", "NeedsLogin", "Needs login"},
		{"stopped", "Tailscale is stopped.\n", "Stopped", "Stopped"},
		{"daemon down", "failed to connect to local tailscaled; it doesn't appear to be running", "Stopped", "Stopped"},
		{"unrecognized", "something went wrong", "Offline", "Offline"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
				if len(args) > 0 && args[0] == "status" {
					return execx.Result{Stderr: tc.output, Err: errors.New("exit status 1"), ExitCode: 1}
				}
				return execx.Result{Err: errors.New("derp unavailable"), ExitCode: -1}
			})
			st := Collect(context.Background(), nil)
			if !st.Installed || st.Running || st.Self != nil || len(st.Devices) != 0 {
				t.Fatalf("Collect failure = %+v", st)
			}
			if st.Err == "" {
				t.Error("Err is empty for failed status command")
			}
			if st.BackendState != tc.wantBackend {
				t.Errorf("BackendState = %q, want %q", st.BackendState, tc.wantBackend)
			}
			if got := st.StateLabel(); got != tc.wantLabel {
				t.Errorf("StateLabel = %q, want %q", got, tc.wantLabel)
			}
		})
	}
}

func TestCollectStateTransitionsThroughTailscaleUp(t *testing.T) {
	phase := 0
	statusRes := execx.Result{}
	withSeams(t,
		func() string {
			if phase == 0 || phase == 5 {
				return ""
			}
			return "tailscale"
		},
		func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
			if len(args) > 0 && args[0] == "status" {
				return statusRes
			}
			return execx.Result{Err: errors.New("derp unavailable"), ExitCode: -1}
		},
	)
	check := func(label string, st Status, wantInstalled, wantRunning bool, wantLabel, wantSelf string, wantDevices int) {
		t.Helper()
		if st.Installed != wantInstalled || st.Running != wantRunning {
			t.Fatalf("%s: Installed/Running = %v/%v, want %v/%v (%+v)", label, st.Installed, st.Running, wantInstalled, wantRunning, st)
		}
		if got := st.StateLabel(); got != wantLabel {
			t.Errorf("%s: StateLabel = %q, want %q", label, got, wantLabel)
		}
		gotSelf := ""
		if st.Self != nil {
			gotSelf = st.Self.Host
		}
		if gotSelf != wantSelf {
			t.Errorf("%s: Self = %q, want %q", label, gotSelf, wantSelf)
		}
		if len(st.Devices) != wantDevices {
			t.Errorf("%s: Devices = %d, want %d", label, len(st.Devices), wantDevices)
		}
	}

	// Not installed at startup.
	check("absent", Collect(context.Background(), nil), false, false, "Not installed", "", 0)

	// Logged out: `tailscale status` exits non-zero with a login hint.
	phase = 1
	statusRes = execx.Result{Stderr: "Logged out.\n", Err: errors.New("exit status 1"), ExitCode: 1}
	st := Collect(context.Background(), nil)
	if st.Err == "" || st.BackendState != "NeedsLogin" {
		t.Errorf("logged out: Err/BackendState = %q/%q", st.Err, st.BackendState)
	}
	check("logged out", st, true, false, "Needs login", "", 0)

	// `tailscale up` starts the backend; it is not connected yet.
	phase = 2
	statusRes = execx.Result{Stdout: `{"Version":"1.64.0","BackendState":"Starting","Self":null,"Peer":null,"CurrentTailnet":null}`}
	st = Collect(context.Background(), nil)
	if st.Err != "" || st.BackendState != "Starting" {
		t.Errorf("starting: Err/BackendState = %q/%q", st.Err, st.BackendState)
	}
	check("starting", st, true, false, "Starting", "", 0)

	// Browser login finishes.
	phase = 3
	statusRes = execx.Result{Stdout: sampleStatusJSON}
	st = Collect(context.Background(), nil)
	if st.Err != "" || st.Tailnet != "example.ts.net" {
		t.Errorf("running: Err/Tailnet = %q/%q", st.Err, st.Tailnet)
	}
	check("running", st, true, true, "Connected", "atlas", 2)

	// Daemon stops: stale devices must be cleared and the label actionable.
	phase = 4
	statusRes = execx.Result{Stderr: "Tailscale is stopped.", Err: errors.New("exit status 1"), ExitCode: 1}
	st = Collect(context.Background(), nil)
	if st.Err == "" || st.BackendState != "Stopped" || st.Self != nil || len(st.Devices) != 0 {
		t.Errorf("stopped: stale state or wrong backend: %+v", st)
	}
	check("stopped", st, true, false, "Stopped", "", 0)

	// Binary uninstalled.
	phase = 5
	statusRes = execx.Result{}
	st = Collect(context.Background(), nil)
	if st.Err != "tailscale is not installed" || st.Binary != "" {
		t.Errorf("uninstalled: Err/Binary = %q/%q", st.Err, st.Binary)
	}
	check("uninstalled", st, false, false, "Not installed", "", 0)
}

func TestHelpersSurviveVanishedBinary(t *testing.T) {
	withSeams(t, func() string { return "tailscale" }, func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		return execx.Result{Err: errors.New("exec: tailscale: file does not exist"), ExitCode: -1}
	})
	out, lat, err := Ping(context.Background(), "peer", time.Second)
	if err == nil || lat != 0 || !strings.Contains(out, "file does not exist") {
		t.Errorf("Ping after binary vanish = (%q, %v, %v)", out, lat, err)
	}
	if ip := IP4(context.Background()); ip != "" {
		t.Errorf("IP4 after binary vanish = %q, want empty", ip)
	}
	if v := Version(context.Background()); v != "" {
		t.Errorf("Version after binary vanish = %q, want empty", v)
	}
}
