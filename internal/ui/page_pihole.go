package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/pihole"
)

// piholeActionMsg reports the result of toggling Pi-hole blocking.
type piholeActionMsg struct {
	enabled bool
	err     error
}

// runPiHoleAction executes one of the Pi-hole page's rebindable actions.
func (a *App) runPiHoleAction(id string) tea.Cmd {
	switch id {
	case "pihole_refresh":
		return a.requestRefresh(true)
	case "pihole_toggle":
		return a.togglePiHoleBlocking()
	case "pihole_open":
		return a.openPiHoleAdmin()
	}
	return nil
}

func (a *App) updatePiHole(key string) tea.Cmd {
	switch key {
	case a.cfg.Key("pihole_refresh"):
		return a.requestRefresh(true)
	case a.cfg.Key("pihole_toggle"):
		return a.togglePiHoleBlocking()
	case a.cfg.Key("pihole_open"):
		return a.openPiHoleAdmin()
	}
	switch key {
	case "r":
		return a.requestRefresh(true)
	case "b":
		return a.togglePiHoleBlocking()
	case "w", "enter", "o":
		return a.openPiHoleAdmin()
	}
	return nil
}

func (a *App) togglePiHoleBlocking() tea.Cmd {
	st := a.snap.PiHole
	if strings.TrimSpace(a.cfg.PiHole.URL) == "" && !a.demo {
		return a.setToast("Set the Pi-hole URL in Settings first")
	}
	next := !st.Blocking
	if a.demo {
		a.snap.PiHole.Blocking = next
		a.snap.PiHole.BlockingKnown = true
		state := "enabled"
		if !next {
			state = "disabled"
		}
		return a.setToast("Pi-hole blocking " + state + " (demo)")
	}
	cfg := a.cfg
	ctx := a.ctx
	return func() tea.Msg {
		err := pihole.SetBlocking(ctx, cfg, next)
		return piholeActionMsg{enabled: next, err: err}
	}
}

func (a *App) openPiHoleAdmin() tea.Cmd {
	raw := strings.TrimSpace(a.cfg.PiHole.URL)
	if raw == "" && a.demo {
		raw = a.snap.PiHole.URL
	}
	if raw == "" {
		return a.setToast("Set the Pi-hole URL in Settings first")
	}
	return a.openTarget(pihole.AdminURL(raw))
}

func (a *App) viewPiHole(width, height int) []string {
	p := a.palette()
	inner := a.boxInnerW(width)
	bodyH := maxInt(1, height-a.boxChromeH())
	st := a.snap.PiHole
	url := strings.TrimSpace(st.URL)
	if url == "" {
		url = strings.TrimSpace(a.cfg.PiHole.URL)
	}
	if url == "" && !a.demo {
		st.URL = ""
	} else if st.URL == "" {
		st.URL = url
	}

	meta := "not configured"
	if st.Reachable {
		meta = "connected"
		if st.BlockingKnown {
			if st.Blocking {
				meta = "blocking on"
			} else {
				meta = "blocking off"
			}
		}
	} else if st.Configured || url != "" {
		meta = "unreachable"
	}

	var b []string
	add := func(s string) { b = append(b, s) }
	if !st.Configured && url == "" {
		add(a.styleAccent("Pi-hole is not configured yet"))
		add("")
		for _, l := range wrapText(a.txt("Open Settings and set the Pi-hole URL (for example http://pi.hole or http://192.168.1.10:8089), then add either the Pi-hole v6 password or a legacy v5 API token."), maxInt(12, inner-1)) {
			add(fg(p.Text).Render(l))
		}
		add("")
		add(fg(p.Muted).Render(a.trunc("Pi-hole is a DNS sinkhole: it blocks ads and trackers for every device on your network.", inner)))
		return a.box("Pi-hole", meta, width, true, b, bodyH)
	}
	if st.Err != "" && !st.Reachable {
		add(a.statusDot("err") + " " + a.styleBad("Cannot reach Pi-hole"))
		add("")
		add(fg(p.Text).Render(a.trunc(a.txt("URL: "+url), inner)))
		for _, l := range wrapText(a.txt(st.Err), maxInt(12, inner-1)) {
			add(fg(p.Warn).Render(l))
		}
		add("")
		add(fg(p.Muted).Render("Check the URL, password or API token in Settings, then press " + config.KeyLabel(a.cfg.Key("pihole_refresh")) + " to retry."))
		return a.box("Pi-hole", meta, width, true, b, bodyH)
	}

	// Header summary: URL, version and latency.
	top := boldFG(p.Text).Render(a.trunc(a.txt(url), maxInt(8, inner-24)))
	rightBits := []string{}
	if st.Version != "" {
		rightBits = append(rightBits, st.Version)
	}
	if st.APIVersion > 0 {
		rightBits = append(rightBits, fmt.Sprintf("API v%d", st.APIVersion))
	}
	if st.LatencyMS > 0 {
		rightBits = append(rightBits, fmt.Sprintf("%d ms", st.LatencyMS))
	}
	if right := strings.Join(rightBits, " · "); right != "" {
		top = alignLR(top, fg(p.Muted).Render(a.trunc(right, 22)), inner)
	}
	add(top)

	// Blocking state pill.
	if st.BlockingKnown {
		status := "enabled"
		col := "off"
		if st.Blocking {
			status = "enabled"
			col = "ok"
		}
		add(alignLR(
			boldFG(p.Text).Render("DNS blocking"),
			a.statusPill(strings.ToUpper(status), col),
			inner,
		))
	} else if st.Reachable {
		add(fg(p.Muted).Render("DNS blocking state unavailable"))
	}
	if !st.Reachable {
		add(a.styleWarn("Showing the last known values — Pi-hole is currently unreachable."))
		if st.Err != "" {
			add(fg(p.Muted).Render(a.trunc(a.txt(st.Err), inner)))
		}
	}
	add("")

	// Main statistic: blocked percentage with gauge.
	blocked := fmt.Sprintf("%s blocked", formatCount(st.Blocked))
	pct := fmt.Sprintf("%.1f%%", sanitizePercent(st.BlockedPercent))
	add(alignLR(
		boldFG(p.Primary).Render(pct)+"  "+fg(p.Muted).Render(blocked),
		fg(p.Muted).Render(a.txt(fmt.Sprintf("%s queries today", formatCount(st.QueryTotal)))),
		inner,
	))
	add(a.gauge(st.BlockedPercent, inner, a.gaugeColor(st.BlockedPercent)))
	add("")

	// Secondary stats in two columns when there is room, stacked otherwise.
	stats := [][2]string{
		{"Queries today", formatCount(st.QueryTotal)},
		{"Blocked", formatCount(st.Blocked)},
		{"Blocklist domains", formatCount(st.DomainsBlocked)},
		{"Active clients", formatCount(st.UniqueClients)},
		{"Forwarded", formatCount(st.Forwarded)},
		{"Cached", formatCount(st.Cached)},
	}
	if inner >= 56 {
		colW := (inner - 3) / 2
		for i := 0; i+1 < len(stats); i += 2 {
			left := fg(p.Muted).Render(padRight(a.trunc(stats[i][0], colW-12), colW-12)) + boldFG(p.Text).Render(stats[i][1])
			right := fg(p.Muted).Render(padRight(a.trunc(stats[i+1][0], colW-12), colW-12)) + boldFG(p.Text).Render(stats[i+1][1])
			add(alignLR(left, right, inner))
		}
	} else {
		for _, kv := range stats {
			add(fg(p.Muted).Render(a.trunc(kv[0], maxInt(4, inner-12))) + "  " + boldFG(p.Text).Render(kv[1]))
		}
	}
	// Top queried domains and clients make the page answer "what is being
	// queried?" rather than only showing summary counters.
	if len(st.TopDomains) > 0 || len(st.TopClients) > 0 {
		add("")
		add(a.sectionRule("TOP QUERIES", -1, inner))
		if len(st.TopDomains) > 0 {
			add(boldFG(p.Secondary).Render("Top domains"))
			for i, d := range st.TopDomains {
				if i >= 5 {
					break
				}
				left := "  " + fg(p.Text).Render(a.trunc(a.txt(d.Name), maxInt(6, inner-12)))
				right := fg(p.Muted).Render(formatCount(d.Count))
				add(alignLR(left, right, inner))
			}
		}
		if len(st.TopClients) > 0 {
			add(boldFG(p.Secondary).Render("Top clients"))
			for i, c := range st.TopClients {
				if i >= 4 {
					break
				}
				name := c.Name
				if c.Detail != "" {
					name += " (" + c.Detail + ")"
				}
				left := "  " + fg(p.Text).Render(a.trunc(a.txt(name), maxInt(6, inner-12)))
				right := fg(p.Muted).Render(formatCount(c.Count) + " queries")
				add(alignLR(left, right, inner))
			}
		}
	}
	if len(st.RecentQueries) > 0 {
		add("")
		add(a.sectionRule("RECENT QUERIES", -1, inner))
		for i, q := range st.RecentQueries {
			if i >= 6 {
				break
			}
			status := strings.ToUpper(q.Status)
			if status == "" {
				status = "—"
			}
			stCol := "muted"
			switch status {
			case "BLOCKED":
				stCol = "err"
			case "FORWARDED", "CACHE":
				stCol = "ok"
			case "REGEX", "EXTERNAL":
				stCol = "warn"
			}
			domain := q.Domain
			if q.Type != "" {
				domain += " " + q.Type
			}
			left := "  " + a.statusDot(stCol) + " " + fg(p.Text).Render(a.trunc(a.txt(domain), maxInt(6, inner-24)))
			right := fg(p.Muted).Render(a.trunc(a.txt(status), 10))
			add(alignLR(left, right, inner))
		}
	}

	add("")
	add(fg(p.Faint).Render(a.trunc(a.txt(fmt.Sprintf(
		"%s refresh · %s blocking · %s admin",
		config.KeyLabel(a.cfg.Key("pihole_refresh")),
		config.KeyLabel(a.cfg.Key("pihole_toggle")),
		config.KeyLabel(a.cfg.Key("pihole_open")),
	)), inner)))
	return a.box("Pi-hole", meta, width, true, b, bodyH)
}

// formatCount renders large integer counters with thousands separators.
func formatCount(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var out []byte
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, byte(r))
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}
