// Package snapshot defines the combined data model rendered by the TUI.
package snapshot

import (
	"context"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/pihole"
	"tash.dev/tash/internal/plugins"
	"tash.dev/tash/internal/sysinfo"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

type Snapshot struct {
	At             time.Time              `json:"at"`
	DurationMS     int64                  `json:"duration_ms"`
	Sys            sysinfo.Info           `json:"sys"`
	Docker         docker.Status          `json:"docker"`
	Tailscale      tailscale.Status       `json:"tailscale"`
	Tashnet        tashnet.Status         `json:"tashnet"`
	PiHole         pihole.Status          `json:"pihole"`
	Plugins        []plugins.Widget       `json:"plugins,omitempty"`
	PluginStatuses []plugins.PluginStatus `json:"-"`
	Warnings       []string               `json:"warnings,omitempty"`
	Alerts         []Alert                `json:"alerts,omitempty"`
}

// Collector gathers all subsystems for one refresh. Create one per app.
type Collector struct {
	Cfg     config.Config
	Plugins *plugins.Manager
	Agent   *tashnet.Controller
}

// Collector seams let tests simulate missing/disappearing tools and stalls.
var (
	collectSys       = sysinfo.Collect
	collectDocker    = docker.Collect
	collectTailscale = tailscale.Collect
	collectTashnet   = tashnet.Collect
	collectPiHole    = pihole.Collect
)

func (c *Collector) Collect(ctx context.Context) Snapshot {
	if c == nil {
		c = &Collector{}
	}
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	// Copy the configuration once so every subsystem in this snapshot sees
	// the same settings even if the UI applies changes mid-collection.
	cfg := c.Cfg

	snap := Snapshot{}
	var wg sync.WaitGroup
	var mu sync.Mutex

	// System info is always collected: it is cheap and feeds the header.
	wg.Add(1)
	go func() {
		defer wg.Done()
		sys := collectSys(ctx)
		mu.Lock()
		snap.Sys = sys
		snap.Warnings = append(snap.Warnings, sys.Warnings...)
		mu.Unlock()
	}()

	// Docker status is also needed by the catalog for install detection.
	if cfg.Modules.Docker || cfg.Modules.Catalog {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ds := collectDocker(ctx, 8*time.Second)
			mu.Lock()
			snap.Docker = ds
			mu.Unlock()
		}()
	}

	if cfg.Modules.Tailscale || cfg.Modules.Tashnet {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ts := collectTailscale(ctx, &cfg)
			mu.Lock()
			snap.Tailscale = ts
			mu.Unlock()
		}()
	}

	if cfg.Modules.Plugins && c.Plugins != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			widgets, statuses := c.Plugins.Collect(ctx)
			mu.Lock()
			snap.Plugins = widgets
			snap.PluginStatuses = statuses
			mu.Unlock()
		}()
	}

	if cfg.Modules.PiHole {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ps := collectPiHole(ctx, cfg)
			mu.Lock()
			snap.PiHole = ps
			mu.Unlock()
		}()
	}

	wg.Wait()

	if cfg.Modules.Tashnet {
		snap.Tashnet = collectTashnet(ctx, cfg, snap.Tailscale, c.Agent)
	} else {
		snap.Tashnet = tashnet.Status{Port: cfg.Tashnet.Port}
	}

	snap.At = time.Now()
	snap.DurationMS = time.Since(start).Milliseconds()
	snap.Alerts = CurrentAlerts(snap)
	return snap
}

// History keeps rolling samples for sparklines.
type History struct {
	CPU, Mem       []float64 // percentages
	NetRx, NetTx   []float64 // bytes per second
	MaxPoints      int
	lastRx, lastTx uint64
	lastAt         time.Time
	haveLast       bool
}

func (h *History) Push(s Snapshot) {
	if h.MaxPoints <= 0 {
		h.MaxPoints = 90
	}
	at := s.At
	if at.IsZero() {
		at = time.Now()
	}
	h.CPU = pushFloat(h.CPU, s.Sys.CPUPercent, h.MaxPoints)
	h.Mem = pushFloat(h.Mem, s.Sys.MemPercent, h.MaxPoints)
	if h.haveLast && !h.lastAt.IsZero() {
		if dt := at.Sub(h.lastAt).Seconds(); dt > 0 {
			// Interface counters can reset when an adapter reconnects. Treat a
			// decrease as zero traffic for that interval instead of underflowing
			// the unsigned subtraction into an enormous spike.
			var drx, dtx uint64
			if s.Sys.NetRx > h.lastRx {
				drx = s.Sys.NetRx - h.lastRx
			}
			if s.Sys.NetTx > h.lastTx {
				dtx = s.Sys.NetTx - h.lastTx
			}
			rx := float64(drx) / dt
			tx := float64(dtx) / dt
			h.NetRx = pushFloat(h.NetRx, rx, h.MaxPoints)
			h.NetTx = pushFloat(h.NetTx, tx, h.MaxPoints)
		}
	}
	h.lastRx, h.lastTx, h.lastAt, h.haveLast = s.Sys.NetRx, s.Sys.NetTx, at, true
}

func pushFloat(s []float64, v float64, max int) []float64 {
	s = append(s, v)
	if len(s) > max {
		s = s[len(s)-max:]
	}
	return s
}
