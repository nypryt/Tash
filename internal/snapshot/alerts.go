package snapshot

import (
	"fmt"
	"sort"
	"time"

	"tash.dev/tash/internal/config"
)

// Alert is a notable failure surfaced in the Status card, activity feed and
// alert details. Severity is one of "err", "warn" or "info".
type Alert struct {
	ID       string    `json:"id"`
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail,omitempty"`
	At       time.Time `json:"at"`
	Source   string    `json:"source,omitempty"`
}

// CurrentAlerts derives alerts that are visible from a single snapshot.
func CurrentAlerts(s Snapshot) []Alert {
	var out []Alert
	now := s.At
	if now.IsZero() {
		now = time.Now()
	}
	if s.Tailscale.Installed {
		for i, h := range s.Tailscale.Health {
			out = append(out, Alert{
				ID:       fmt.Sprintf("tailscale-health-%d", i),
				Severity: "warn",
				Title:    "Tailscale health warning",
				Detail:   h,
				At:       now,
				Source:   "tailscale",
			})
		}
		if s.Tailscale.Running && s.Tailscale.BackendState != "" && s.Tailscale.BackendState != "Running" && s.Tailscale.BackendState != "Starting" && s.Tailscale.BackendState != "NeedsLogin" && s.Tailscale.BackendState != "Stopped" {
			out = append(out, Alert{
				ID:       "tailscale-backend",
				Severity: "warn",
				Title:    "Tailscale backend is " + s.Tailscale.BackendState,
				Detail:   s.Tailscale.Err,
				At:       now,
				Source:   "tailscale",
			})
		}
	}
	if s.Docker.Installed && !s.Docker.Daemon {
		out = append(out, Alert{
			ID:       "docker-daemon-down",
			Severity: "warn",
			Title:    "Docker daemon is not running",
			Detail:   s.Docker.Err,
			At:       now,
			Source:   "docker",
		})
	}
	if s.PiHole.Configured && !s.PiHole.Reachable && s.PiHole.Err != "" {
		out = append(out, Alert{
			ID:       "pihole-unreachable",
			Severity: "warn",
			Title:    "Pi-hole is unreachable",
			Detail:   s.PiHole.Err,
			At:       now,
			Source:   "pihole",
		})
	}
	for _, w := range s.Warnings {
		out = append(out, Alert{
			ID:       "warning-" + w,
			Severity: "warn",
			Title:    "Collector warning",
			Detail:   w,
			At:       now,
			Source:   "system",
		})
	}
	return out
}

// DetectAlerts compares two snapshots and reports unexpected service shutdowns
// and containers that stopped between refreshes.
func DetectAlerts(prev, cur Snapshot, cfg config.Config) []Alert {
	now := cur.At
	if now.IsZero() {
		now = time.Now()
	}
	if prev.At.IsZero() {
		return nil
	}
	var out []Alert
	if prev.Tailscale.Installed && prev.Tailscale.Running && cur.Tailscale.Installed && !cur.Tailscale.Running {
		out = append(out, Alert{
			ID: "tailscale-stopped", Severity: "err",
			Title:  "Tailscale stopped unexpectedly",
			Detail: "The Tailscale backend was running and is now " + firstNonEmpty(cur.Tailscale.StateLabel(), cur.Tailscale.BackendState, "stopped") + ".",
			At:     now, Source: "tailscale",
		})
	}
	if prev.Docker.Installed && prev.Docker.Daemon && cur.Docker.Installed && !cur.Docker.Daemon {
		out = append(out, Alert{
			ID: "docker-stopped", Severity: "err",
			Title:  "Docker daemon stopped unexpectedly",
			Detail: firstNonEmpty(cur.Docker.Err, "The Docker daemon was reachable on the previous refresh and is now unavailable."),
			At:     now, Source: "docker",
		})
	}
	if cfg.Modules.Tashnet && prev.Tashnet.KeySet && prev.Tashnet.AgentRunning && cur.Tashnet.KeySet && !cur.Tashnet.AgentRunning {
		out = append(out, Alert{
			ID: "tashnet-stopped", Severity: "err",
			Title:  "Tashnet agent stopped unexpectedly",
			Detail: firstNonEmpty(cur.Tashnet.Err, "The local Tashnet agent was running and is no longer listening."),
			At:     now, Source: "tashnet",
		})
	}
	wasRunning := map[string]bool{}
	for _, c := range prev.Docker.Containers {
		if c.Running {
			wasRunning[c.ID] = true
		}
	}
	for _, c := range cur.Docker.Containers {
		if wasRunning[c.ID] && !c.Running {
			out = append(out, Alert{
				ID: "container-stopped-" + c.ID, Severity: "err",
				Title:  "Container " + c.Name + " stopped",
				Detail: firstNonEmpty(c.Status, "The container was running on the previous refresh."),
				At:     now, Source: "docker",
			})
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// MergeAlerts adds new alerts to an existing list, de-duplicating by ID and
// keeping the newest entries first. Entries of a lower severity never replace
// an existing entry with the same ID. The result is capped at max entries.
func MergeAlerts(existing, incoming []Alert, max int) []Alert {
	if max <= 0 {
		max = 32
	}
	byID := make(map[string]Alert, len(existing)+len(incoming))
	order := make([]string, 0, len(existing)+len(incoming))
	add := func(a Alert) {
		if a.ID == "" {
			return
		}
		if old, ok := byID[a.ID]; ok {
			if severityRank(a.Severity) < severityRank(old.Severity) || !a.At.After(old.At) {
				return
			}
			byID[a.ID] = a
			return
		}
		byID[a.ID] = a
		order = append(order, a.ID)
	}
	for _, a := range existing {
		add(a)
	}
	for _, a := range incoming {
		add(a)
	}
	out := make([]Alert, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := severityRank(out[i].Severity), severityRank(out[j].Severity)
		if ri != rj {
			return ri > rj
		}
		return out[i].At.After(out[j].At)
	})
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func severityRank(s string) int {
	switch s {
	case "err":
		return 3
	case "warn":
		return 2
	case "ok", "info":
		return 1
	}
	return 0
}
