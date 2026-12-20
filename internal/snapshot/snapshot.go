// Package snapshot defines the combined data model rendered by the TUI.
package snapshot

import (
	"context"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/docker"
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
	Plugins        []plugins.Widget       `json:"plugins,omitempty"`
	PluginStatuses []plugins.PluginStatus `json:"-"`
	Warnings       []string               `json:"warnings,omitempty"`
}

// Collector gathers all subsystems for one refresh. Create one per app.
type Collector struct {
	Cfg     config.Config
	Plugins *plugins.Manager
	Agent   *tashnet.Controller
}

func (c *Collector) Collect(ctx context.Context) Snapshot {
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	snap := Snapshot{}
	var wg sync.WaitGroup
	var mu sync.Mutex

	// System info is always collected: it is cheap and feeds the header.
	wg.Add(1)
	go func() {
		defer wg.Done()
		sys := sysinfo.Collect(ctx)
		mu.Lock()
		snap.Sys = sys
		snap.Warnings = append(snap.Warnings, sys.Warnings...)
		mu.Unlock()
	}()

	// Docker status is also needed by the catalog for install detection.
	if c.Cfg.Modules.Docker || c.Cfg.Modules.Catalog {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ds := docker.Collect(ctx, 8*time.Second)
			mu.Lock()
			snap.Docker = ds
			mu.Unlock()
		}()
	}

	if c.Cfg.Modules.Tailscale || c.Cfg.Modules.Tashnet {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cfg := c.Cfg
			ts := tailscale.Collect(ctx, &cfg)
			mu.Lock()
			snap.Tailscale = ts
			mu.Unlock()
		}()
	}

	if c.Cfg.Modules.Plugins && c.Plugins != nil {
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

	wg.Wait()

	if c.Cfg.Modules.Tashnet {
		snap.Tashnet = tashnet.Collect(ctx, c.Cfg, snap.Tailscale, c.Agent)
	} else {
		snap.Tashnet = tashnet.Status{Port: c.Cfg.Tashnet.Port}
	}

	snap.At = time.Now()
	snap.DurationMS = time.Since(start).Milliseconds()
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
			rx := float64(s.Sys.NetRx-h.lastRx) / dt
			tx := float64(s.Sys.NetTx-h.lastTx) / dt
			if rx < 0 {
				rx = 0
			}
			if tx < 0 {
				tx = 0
			}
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
