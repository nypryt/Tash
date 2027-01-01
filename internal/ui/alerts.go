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
	w := maxInt(20, a.overlayInnerWidth(86))
	alerts := a.snap.Alerts
	var lines []string
	if len(alerts) == 0 {
		lines = append(lines, a.styleGood("No active alerts — all monitored services look healthy."))
		lines = append(lines, fg(p.Muted).Render("Tash raises alerts for NAS corruption, unexpected shutdowns of Tailscale, Docker, the Tashnet agent or containers, Pi-hole outages and collector warnings."))
	} else {
		lines = append(lines, boldFG(p.Primary).Render(fmt.Sprintf("ALERTS · %d", len(alerts))))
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
				head = alignLR(head, fg(p.Faint).Render(when), w)
			}
			lines = append(lines, head)
			if al.Detail != "" {
				for _, l := range wrapText(a.txt(al.Detail), maxInt(20, w-4)) {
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
	}
	// Full services and listening ports list. The Deck Status card stays
	// compact and points here with "press !".
	services := a.statusServices()
	lines = append(lines, "")
	lines = append(lines, boldFG(p.Primary).Render(fmt.Sprintf("SERVICES & PORTS · %d", len(services))))
	if len(services) == 0 {
		lines = append(lines, fg(p.Muted).Render("No services or listening ports detected yet."))
	}
	for _, svc := range services {
		stLabel := svc.Status
		if stLabel == "" {
			stLabel = "ok"
		}
		head := a.statusDot(svc.Status) + " " + boldFG(p.Text).Render(a.trunc(svc.Name, maxInt(8, w-24))) + "  " + fg(a.statusColor(svc.Status)).Render(stLabel)
		lines = append(lines, head)
		var detailParts []string
		if strings.TrimSpace(svc.Addr) != "" {
			detailParts = append(detailParts, "address "+svc.Addr)
		}
		if strings.TrimSpace(svc.Detail) != "" {
			detailParts = append(detailParts, svc.Detail)
		}
		if len(detailParts) > 0 {
			for _, l := range wrapText(a.txt(strings.Join(detailParts, " · ")), maxInt(12, w-4)) {
				lines = append(lines, "  "+fg(p.Muted).Render(l))
			}
		}
	}
	title := "Alerts"
	if len(alerts) > 0 {
		title = fmt.Sprintf("Alerts (%d)", len(alerts))
	}
	a.openDetail(title, lines)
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
