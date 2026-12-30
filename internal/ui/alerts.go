package ui

import (
	"fmt"
	"strings"
	"time"

	"tash.dev/tash/internal/snapshot"
)

// addAlert records an out-of-band alert (for example a NAS checksum mismatch)
// so it appears on the Status card, the Activity card and the Alerts overlay.
func (a *App) addAlert(al snapshot.Alert) {
	if al.At.IsZero() {
		al.At = time.Now()
	}
	if al.Severity == "" {
		al.Severity = "warn"
	}
	a.extraAlerts = snapshot.MergeAlerts(append([]snapshot.Alert{al}, a.extraAlerts...), nil, 24)
	if a.snap.At.IsZero() {
		a.snap.At = a.now
	}
	a.snap.Alerts = snapshot.MergeAlerts(append(append([]snapshot.Alert(nil), a.snap.Alerts...), al), nil, 24)
}

// clearAlert removes an alert by ID (used after a NAS integrity check passes
// or a service recovers).
func (a *App) clearAlert(id string) {
	filter := func(in []snapshot.Alert) []snapshot.Alert {
		out := in[:0]
		for _, al := range in {
			if al.ID != id {
				out = append(out, al)
			}
		}
		return out
	}
	a.extraAlerts = filter(append([]snapshot.Alert(nil), a.extraAlerts...))
	a.snap.Alerts = filter(append([]snapshot.Alert(nil), a.snap.Alerts...))
}

func (a *App) openAlerts() {
	p := a.palette()
	alerts := a.snap.Alerts
	var lines []string
	if len(alerts) == 0 {
		lines = append(lines, a.styleGood("No active alerts — all monitored services look healthy."))
		lines = append(lines, "")
		lines = append(lines, fg(p.Muted).Render("Tash raises alerts for NAS corruption, unexpected shutdowns of Tailscale, Docker, the Tashnet agent or containers, Pi-hole outages and collector warnings."))
		a.openDetail("Alerts", lines)
		return
	}
	for _, al := range alerts {
		col := "warn"
		if al.Severity == "err" {
			col = "err"
		}
		when := ""
		if !al.At.IsZero() {
			when = relTime(al.At, a.now)
		}
		head := a.statusDot(col) + " " + boldFG(a.statusColor(col)).Render(al.Title)
		if when != "" {
			head = alignLR(head, fg(p.Faint).Render(when), maxInt(30, a.overlayInnerWidth(86)))
		}
		lines = append(lines, head)
		if al.Detail != "" {
			for _, l := range wrapText(a.txt(al.Detail), maxInt(20, a.overlayInnerWidth(86)-4)) {
				lines = append(lines, "  "+fg(p.Muted).Render(l))
			}
		}
		if al.Source != "" {
			lines = append(lines, "  "+fg(p.Faint).Render("source: "+al.Source))
		}
		lines = append(lines, "")
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	a.openDetail(fmt.Sprintf("Alerts (%d)", len(alerts)), lines)
}

// alertsSummary is used by the help/search surfaces.
func (a *App) alertsSummary() string {
	if len(a.snap.Alerts) == 0 {
		return "none"
	}
	var titles []string
	for i, al := range a.snap.Alerts {
		if i >= 3 {
			break
		}
		titles = append(titles, al.Title)
	}
	extra := len(a.snap.Alerts) - len(titles)
	s := strings.Join(titles, "; ")
	if extra > 0 {
		s += fmt.Sprintf(" (+%d more)", extra)
	}
	return s
}
