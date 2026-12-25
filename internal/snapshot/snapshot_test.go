package snapshot

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/sysinfo"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

func withSnapshotSeams(t *testing.T,
	sys func(context.Context) sysinfo.Info,
	dk func(context.Context, time.Duration) docker.Status,
	ts func(context.Context, *config.Config) tailscale.Status,
	tn func(context.Context, config.Config, tailscale.Status, *tashnet.Controller) tashnet.Status,
) {
	t.Helper()
	oldSys, oldDocker, oldTailscale, oldTashnet := collectSys, collectDocker, collectTailscale, collectTashnet
	collectSys, collectDocker, collectTailscale, collectTashnet = sys, dk, ts, tn
	t.Cleanup(func() {
		collectSys, collectDocker, collectTailscale, collectTashnet = oldSys, oldDocker, oldTailscale, oldTashnet
	})
}

func TestCollectContinuesWhenTailscaleDisappears(t *testing.T) {
	var calls int32
	withSnapshotSeams(t,
		func(ctx context.Context) sysinfo.Info {
			return sysinfo.Info{CPUPercent: 17.5, MemPercent: 41, Warnings: []string{"ignored warning text"}}
		},
		func(ctx context.Context, timeout time.Duration) docker.Status {
			return docker.Status{Installed: true, Daemon: true, Containers: []docker.Container{{Name: "web", Running: true}}}
		},
		func(ctx context.Context, cfg *config.Config) tailscale.Status {
			if atomic.AddInt32(&calls, 1) == 1 {
				return tailscale.Status{
					Installed: true, Running: true, Tailnet: "example.ts.net",
					Self:    &tailscale.Device{Host: "atlas", IPs: []string{"100.64.0.1"}, Online: true},
					Devices: []tailscale.Device{{Host: "kite", Online: true}},
				}
			}
			// Tailscale was uninstalled after the first refresh.
			return tailscale.Status{Installed: false, Err: "tailscale is not installed"}
		},
		func(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *tashnet.Controller) tashnet.Status {
			return tashnet.Status{Port: cfg.Tashnet.Port, Err: "tailscale unavailable"}
		},
	)

	cfg := config.Default()
	cfg.Modules.Docker = true
	cfg.Modules.Tailscale = true
	cfg.Modules.Tashnet = true
	c := &Collector{Cfg: cfg}

	first := c.Collect(context.Background())
	if !first.Tailscale.Installed || !first.Tailscale.Running {
		t.Fatalf("first snapshot Tailscale = %+v, want running", first.Tailscale)
	}
	if first.Sys.CPUPercent != 17.5 || !first.Docker.Daemon || len(first.Docker.Containers) != 1 {
		t.Fatalf("first snapshot missing subsystem data: %+v", first)
	}
	if len(first.Warnings) == 0 {
		t.Fatal("sysinfo warnings were not copied")
	}

	// The next refresh must still deliver the rest of the dashboard.
	second := c.Collect(context.Background())
	if second.Tailscale.Installed || second.Tailscale.Running {
		t.Fatalf("second snapshot Tailscale = %+v, want not installed", second.Tailscale)
	}
	if second.Sys.CPUPercent != 17.5 || !second.Docker.Daemon || len(second.Docker.Containers) != 1 {
		t.Fatalf("dashboard subsystems stopped after Tailscale disappeared: %+v", second)
	}
	if second.Tashnet.Port == 0 {
		t.Errorf("Tashnet status missing port: %+v", second.Tashnet)
	}
	if second.DurationMS < 0 || second.At.IsZero() {
		t.Errorf("snapshot timestamps missing: %+v", second)
	}
}

func TestCollectDisabledModulesAndContextCancellation(t *testing.T) {
	withSnapshotSeams(t,
		func(ctx context.Context) sysinfo.Info {
			<-ctx.Done()
			return sysinfo.Info{CPUPercent: 5}
		},
		func(ctx context.Context, timeout time.Duration) docker.Status {
			t.Error("docker collector called while Dockers/Catalog modules are disabled")
			return docker.Status{}
		},
		func(ctx context.Context, cfg *config.Config) tailscale.Status {
			t.Error("tailscale collector called while Tailscale/Tashnet modules are disabled")
			return tailscale.Status{}
		},
		func(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *tashnet.Controller) tashnet.Status {
			t.Error("tashnet collector called while Tashnet is disabled")
			return tashnet.Status{}
		},
	)
	cfg := config.Default()
	cfg.Modules.Docker = false
	cfg.Modules.Catalog = false
	cfg.Modules.Tailscale = false
	cfg.Modules.Tashnet = false
	cfg.Modules.Plugins = false
	cfg.Modules.Map = false
	c := &Collector{Cfg: cfg}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	snap := c.Collect(ctx)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Collect on a cancelled context took %s", elapsed)
	}
	if snap.Tashnet.Port != cfg.Tashnet.Port {
		t.Errorf("Tashnet port = %d, want %d", snap.Tashnet.Port, cfg.Tashnet.Port)
	}
}

func TestCollectConcurrentRefreshes(t *testing.T) {
	withSnapshotSeams(t,
		func(ctx context.Context) sysinfo.Info { return sysinfo.Info{CPUPercent: 20} },
		func(ctx context.Context, timeout time.Duration) docker.Status {
			time.Sleep(time.Millisecond)
			return docker.Status{Installed: true}
		},
		func(ctx context.Context, cfg *config.Config) tailscale.Status {
			time.Sleep(time.Millisecond)
			return tailscale.Status{Installed: true, Running: true}
		},
		func(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *tashnet.Controller) tashnet.Status {
			return tashnet.Status{Port: cfg.Tashnet.Port, KeySet: true}
		},
	)
	cfg := config.Default()
	cfg.Modules.Docker = true
	cfg.Modules.Catalog = true
	cfg.Modules.Tailscale = true
	cfg.Modules.Tashnet = true
	cfg.Modules.Plugins = false

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			snap := (&Collector{Cfg: cfg}).Collect(context.Background())
			if snap.Sys.CPUPercent != 20 || !snap.Tailscale.Running || !snap.Tashnet.KeySet {
				t.Errorf("concurrent snapshot = %+v", snap)
			}
		}()
	}
	wg.Wait()
}

func TestCollectTailscaleDaemonStopsClearsStaleState(t *testing.T) {
	var calls int32
	var seen tailscale.Status
	withSnapshotSeams(t,
		func(ctx context.Context) sysinfo.Info { return sysinfo.Info{CPUPercent: 12} },
		func(ctx context.Context, timeout time.Duration) docker.Status {
			return docker.Status{Installed: true, Daemon: true}
		},
		func(ctx context.Context, cfg *config.Config) tailscale.Status {
			if atomic.AddInt32(&calls, 1) == 1 {
				return tailscale.Status{
					Installed: true, Running: true, BackendState: "Running", Tailnet: "example.ts.net",
					Self:    &tailscale.Device{Host: "atlas", Online: true, IPs: []string{"100.64.0.1"}},
					Devices: []tailscale.Device{{Host: "kite", Online: true}},
				}
			}
			return tailscale.Status{
				Installed: true, Running: false, BackendState: "Stopped",
				Err: "failed to connect to local tailscaled; it doesn't appear to be running",
			}
		},
		func(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *tashnet.Controller) tashnet.Status {
			seen = ts
			return tashnet.Status{Port: cfg.Tashnet.Port, KeySet: true, Err: "tailscale unavailable"}
		},
	)
	cfg := config.Default()
	cfg.Modules.Docker = true
	cfg.Modules.Tailscale = true
	cfg.Modules.Tashnet = true
	cfg.Modules.Plugins = false
	c := &Collector{Cfg: cfg}

	first := c.Collect(context.Background())
	if !first.Tailscale.Running || first.Tailscale.Self == nil || len(first.Tailscale.Devices) != 1 {
		t.Fatalf("first snapshot Tailscale = %+v", first.Tailscale)
	}
	if seen.Self == nil || len(seen.Devices) != 1 {
		t.Fatalf("tashnet did not receive first Tailscale status: %+v", seen)
	}

	second := c.Collect(context.Background())
	if !second.Tailscale.Installed || second.Tailscale.Running {
		t.Fatalf("second snapshot Tailscale = %+v, want installed but stopped", second.Tailscale)
	}
	if second.Tailscale.Self != nil || len(second.Tailscale.Devices) != 0 || second.Tailscale.Err == "" {
		t.Fatalf("stale devices survived daemon stop: %+v", second.Tailscale)
	}
	if seen.Self != nil || len(seen.Devices) != 0 {
		t.Fatalf("tashnet saw stale Tailscale devices: %+v", seen)
	}
	if second.Sys.CPUPercent != 12 || !second.Docker.Daemon || second.Tashnet.Port == 0 {
		t.Fatalf("other subsystems stopped after daemon stop: %+v", second)
	}
}

func TestCollectNilContextAndTashnetOnlyTailscaleProbe(t *testing.T) {
	var tsCalls, dockerCalls int32
	var gotTS tailscale.Status
	withSnapshotSeams(t,
		func(ctx context.Context) sysinfo.Info {
			if ctx == nil {
				t.Error("sysinfo collector got nil context")
			}
			return sysinfo.Info{CPUPercent: 7}
		},
		func(ctx context.Context, timeout time.Duration) docker.Status {
			atomic.AddInt32(&dockerCalls, 1)
			return docker.Status{}
		},
		func(ctx context.Context, cfg *config.Config) tailscale.Status {
			if ctx == nil {
				t.Error("tailscale collector got nil context")
			}
			if cfg == nil || !cfg.Modules.Tashnet || cfg.Tashnet.Port != 47821 {
				t.Errorf("tailscale collector got unexpected config: %+v", cfg)
			}
			atomic.AddInt32(&tsCalls, 1)
			return tailscale.Status{Installed: true, Running: true, BackendState: "Running", Self: &tailscale.Device{Host: "atlas"}}
		},
		func(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *tashnet.Controller) tashnet.Status {
			gotTS = ts
			return tashnet.Status{Port: cfg.Tashnet.Port, KeySet: true}
		},
	)
	cfg := config.Default()
	cfg.Modules.Docker = false
	cfg.Modules.Catalog = false
	cfg.Modules.Tailscale = false // Tashnet alone still needs the Tailscale probe
	cfg.Modules.Tashnet = true
	cfg.Modules.Plugins = false
	cfg.Modules.Map = false
	c := &Collector{Cfg: cfg}

	snap := c.Collect(nil)
	if tsCalls != 1 {
		t.Errorf("tailscale collect calls = %d, want 1", tsCalls)
	}
	if dockerCalls != 0 {
		t.Errorf("docker collect calls = %d, want 0", dockerCalls)
	}
	if !snap.Tailscale.Running || snap.Tailscale.Self == nil || !gotTS.Running {
		t.Fatalf("snapshot/tashnet Tailscale status = %+v / %+v", snap.Tailscale, gotTS)
	}
	if snap.Sys.CPUPercent != 7 || snap.Tashnet.Port != cfg.Tashnet.Port || snap.At.IsZero() {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestCollectTailscaleTimeoutDoesNotBlockOtherSubsystems(t *testing.T) {
	withSnapshotSeams(t,
		func(ctx context.Context) sysinfo.Info { return sysinfo.Info{CPUPercent: 33} },
		func(ctx context.Context, timeout time.Duration) docker.Status {
			return docker.Status{Installed: true, Daemon: true}
		},
		func(ctx context.Context, cfg *config.Config) tailscale.Status {
			<-ctx.Done()
			return tailscale.Status{Installed: true, Err: "timed out after 5s"}
		},
		func(ctx context.Context, cfg config.Config, ts tailscale.Status, ctrl *tashnet.Controller) tashnet.Status {
			return tashnet.Status{Port: cfg.Tashnet.Port, Err: ts.Err}
		},
	)
	cfg := config.Default()
	cfg.Modules.Docker = true
	cfg.Modules.Tailscale = true
	cfg.Modules.Tashnet = true
	cfg.Modules.Plugins = false
	c := &Collector{Cfg: cfg}

	parent, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	snap := c.Collect(parent)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Collect waited %s after Tailscale stalled", elapsed)
	}
	if snap.Sys.CPUPercent != 33 || !snap.Docker.Daemon {
		t.Fatalf("other subsystems missing after Tailscale timeout: %+v", snap)
	}
	if snap.Tailscale.Running || snap.Tailscale.Err == "" {
		t.Fatalf("Tailscale timeout snapshot = %+v", snap.Tailscale)
	}
}

func TestHistoryPushRatesAndWindow(t *testing.T) {
	var h History
	h.MaxPoints = 3
	t0 := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	h.Push(Snapshot{At: t0, Sys: sysinfo.Info{CPUPercent: 10, MemPercent: 20, NetRx: 1000, NetTx: 2000}})
	if len(h.CPU) != 1 || len(h.NetRx) != 0 {
		t.Fatalf("first push history = cpu %v rx %v", h.CPU, h.NetRx)
	}
	h.Push(Snapshot{At: t0.Add(time.Second), Sys: sysinfo.Info{CPUPercent: 12, MemPercent: 22, NetRx: 1500, NetTx: 1800}})
	if len(h.NetRx) != 1 || h.NetRx[0] != 500 || h.NetTx[0] != 0 {
		t.Fatalf("net rates = rx %v tx %v, want 500 / 0", h.NetRx, h.NetTx)
	}
	for i := 0; i < 4; i++ {
		h.Push(Snapshot{At: t0.Add(time.Duration(2+i) * time.Second), Sys: sysinfo.Info{CPUPercent: float64(13 + i)}})
	}
	if len(h.CPU) != 3 || h.CPU[len(h.CPU)-1] != 16 {
		t.Errorf("CPU window = %v, want last 3 values ending at 16", h.CPU)
	}
}
