package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/sysinfo"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

func (a *App) updateDeck(key string) tea.Cmd {
	switch key {
	case "c":
		return a.gotoPage(PageCatalog)
	case "d":
		return a.gotoPage(PageDocker)
	case "n":
		return a.gotoPage(PageNetwork)
	case "m":
		return a.gotoPage(PageMap)
	case "s":
		return a.gotoPage(PageSettings)
	case "p":
		return a.gotoPage(PagePlugins)
	}
	return nil
}

type deckCard struct {
	id     string
	title  string
	meta   string
	body   []string
	width  int
	height int
}

func (a *App) viewDeck(width, height int) []string {
	p := a.palette()
	ids := a.visibleDeckCards()
	if len(ids) == 0 {
		var lines []string
		lines = append(lines, a.styleMuted("All Deck cards are hidden."))
		lines = append(lines, "")
		lines = append(lines, a.styleText(a.txt("Open Settings (press s) → Deck cards to turn cards back on.")))
		return a.box("Deck", "", width, true, lines, maxInt(3, height-a.boxChromeH()))
	}

	cols := 1
	if width >= 72 {
		cols = 2
	}
	if width >= 124 || (height < 28 && width >= 86) {
		cols = 3
	}
	if height < 21 && width >= 112 {
		cols = 4
	}
	cols = minInt(cols, len(ids))

	// Column widths (first columns absorb an extra cell so the total matches).
	type colWidth struct{ start, width int }
	widths := make([]colWidth, cols)
	base := (width - (cols - 1)) / cols
	rem := (width - (cols - 1)) - base*cols
	x := 0
	for i := 0; i < cols; i++ {
		w := base
		if i < rem {
			w++
		}
		widths[i] = colWidth{x, w}
		x += w + 1
	}

	// Render natural card content for each position.
	rendered := make([]deckCard, len(ids))
	for i, id := range ids {
		c := i % cols
		w := widths[c].width
		inner := a.boxInnerW(w)
		title, meta, body := a.deckCardContent(id, inner)
		rendered[i] = deckCard{id: id, title: title, meta: meta, body: body, width: w}
	}

	// Group into rows.
	numRows := (len(ids) + cols - 1) / cols
	rows := make([][]*deckCard, numRows)
	for r := 0; r < numRows; r++ {
		for c := 0; c < cols; c++ {
			idx := r*cols + c
			if idx >= len(rendered) {
				break
			}
			rows[r] = append(rows[r], &rendered[idx])
		}
	}
	// A lone card in the final row spans the full width.
	if last := rows[numRows-1]; len(last) == 1 && cols > 1 {
		last[0].width = width
		// Re-render for the wider panel.
		title, meta, body := a.deckCardContent(last[0].id, a.boxInnerW(width))
		last[0].title, last[0].meta, last[0].body = title, meta, body
	}

	chrome := a.boxChromeH()
	rowGap := 1
	if a.cfg.Compact {
		rowGap = 0
	}
	budget := height - (numRows-1)*rowGap
	if budget < numRows*(chrome+1) {
		// Tight terminal: drop row gaps, then accept clipping.
		rowGap = 0
		budget = height
	}
	rowBody := make([]int, numRows)
	natural := make([]int, numRows)
	for r, cards := range rows {
		h := 1
		for _, c := range cards {
			if len(c.body) > h {
				h = len(c.body)
			}
		}
		natural[r] = h
		rowBody[r] = h
	}
	// Shrink tallest rows until everything fits.
	total := 0
	for r := range rows {
		total += rowBody[r] + chrome
	}
	for total > budget {
		// Find the row with the largest body that can shrink.
		best, bestH := -1, 1
		for r := range rows {
			if rowBody[r] > bestH {
				best, bestH = r, rowBody[r]
			}
		}
		if best < 0 {
			break
		}
		rowBody[best]--
		total--
	}
	// Stretch boxes to fill leftover height, round-robin for a tidy grid.
	leftover := budget - total
	for i := 0; leftover > 0 && numRows > 0; i++ {
		rowBody[i%numRows]++
		leftover--
	}

	// Render rows.
	var out []string
	for r, cards := range rows {
		var blocks [][]string
		for _, c := range cards {
			title := c.title
			blocks = append(blocks, a.box(title, c.meta, c.width, false, c.body, rowBody[r]))
		}
		rowLines := hjoin(1, blocks...)
		out = append(out, rowLines...)
		if r < numRows-1 {
			for g := 0; g < rowGap; g++ {
				out = append(out, "")
			}
		}
	}
	if len(out) < height {
		// Should not happen, but guard against a blank gap under the header.
		for len(out) < height {
			out = append(out, strings.Repeat(" ", width))
		}
	}
	_ = p
	return out
}

func (a *App) visibleDeckCards() []string {
	var out []string
	pluginCount := 0
	for _, st := range a.pluginStatuses() {
		if !st.Broken {
			pluginCount++
		}
	}
	addCard := func(id string) {
		for _, existing := range out {
			if existing == id {
				return
			}
		}
		out = append(out, id)
	}
	for _, id := range a.cfg.Deck.Order {
		if !a.cfg.CardEnabled(id) {
			continue
		}
		if pid, cid, ok := parseExtensionCardID(id); ok {
			if card, found := a.extensionCard(extensionCardID(pid, cid)); !found || !card.Enabled {
				continue
			}
		}
		if a.cfg.AutoHideUnused {
			switch id {
			case "docker":
				if !a.snap.Docker.Installed {
					continue
				}
			case "tailscale":
				if !a.snap.Tailscale.Installed {
					continue
				}
			case "tashnet":
				if !a.snap.Tashnet.KeySet && !a.cfg.HasTashnetKey() {
					continue
				}
			case "plugins":
				if pluginCount == 0 && len(a.snap.Plugins) == 0 {
					continue
				}
			}
		}
		addCard(id)
	}
	// Deck cards declared by enabled plugins are appended automatically.
	for _, card := range a.pluginExtensions().Cards {
		if !card.Enabled {
			continue
		}
		addCard(extensionCardID(card.PluginID, card.ID))
	}
	return out
}

func (a *App) deckCardContent(id string, w int) (title, meta string, body []string) {
	if _, _, ok := parseExtensionCardID(id); ok {
		return a.pluginCardContent(id, w)
	}
	title = a.cardIcon(id) + " " + deckCardTitle(id)
	switch id {
	case "status":
		return title, a.statusCardMeta(), a.statusCardBody(w)
	case "system":
		return title, a.systemCardMeta(), a.systemCardBody(w)
	case "tailscale":
		return title, a.tailscaleCardMeta(), a.tailscaleCardBody(w)
	case "tashnet":
		return title, a.tashnetCardMeta(), a.tashnetCardBody(w)
	case "docker":
		return title, a.dockerCardMeta(), a.dockerCardBody(w)
	case "pihole":
		return title, a.piholeCardMeta(), a.piholeCardBody(w)
	case "plugins":
		return title, a.pluginsCardMeta(), a.pluginsCardBody(w)
	case "quick":
		return title, "", a.quickCardBody(w)
	case "activity":
		return title, a.activityCardMeta(), a.activityCardBody(w)
	}
	return title, "", nil
}

func (a *App) cardIcon(id string) string {
	if _, _, ok := parseExtensionCardID(id); ok {
		return a.sym("◆", "*")
	}
	var u, ascii string
	switch id {
	case "status":
		u, ascii = "◉", "@"
	case "system":
		u, ascii = "▤", "#"
	case "tailscale":
		u, ascii = "◈", "*"
	case "tashnet":
		u, ascii = "⇄", "~"
	case "docker":
		u, ascii = "▣", "[]"
	case "pihole":
		u, ascii = "⊘", "P"
	case "plugins":
		u, ascii = "✦", "+"
	case "quick":
		u, ascii = "⌁", ">"
	case "activity":
		u, ascii = "◔", "o"
	}
	return a.sym(u, ascii)
}

func (a *App) deckCardTitleFor(id string) string {
	if _, _, ok := parseExtensionCardID(id); ok {
		if card, found := a.extensionCard(id); found {
			return card.Title
		}
		return "Plugin card"
	}
	return deckCardTitle(id)
}

func deckCardTitle(id string) string {
	switch id {
	case "status":
		return "Status"
	case "system":
		return "System"
	case "tailscale":
		return "Tailscale"
	case "tashnet":
		return "Tashnet"
	case "docker":
		return "Docker"
	case "pihole":
		return "Pi-hole"
	case "plugins":
		return "Plugin Widgets"
	case "quick":
		return "Quick Actions"
	case "activity":
		return "Activity"
	}
	return id
}

func alignLR(left, right string, w int) string {
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	if lw+rw+1 > w {
		// Drop the right-hand part if the line is too narrow.
		if lw <= w {
			return left
		}
		return hardClip(left, w)
	}
	return left + strings.Repeat(" ", w-lw-rw) + right
}

func ansiPad(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return padRight(truncASCII(s, w, true), w)
}

// Status card ----------------------------------------------------------------

// statusService describes one service or listening port shown on the Status
// card and the Status / Alerts detail overlay.
type statusService struct {
	Name   string
	Addr   string
	Status string // "ok", "warn", "err", "muted"
	Detail string
}

func (a *App) statusServices() []statusService {
	var out []statusService
	cfg := a.cfg
	snap := a.snap
	if snap.Tailscale.Installed {
		st, detail := "ok", snap.Tailscale.StateLabel()
		if !snap.Tailscale.Running {
			st, detail = "err", "not running"
		}
		addr := ""
		if snap.Tailscale.Self != nil {
			for _, ip := range snap.Tailscale.Self.IPs {
				if ip != "" && !strings.Contains(ip, ":") {
					addr = ip
					break
				}
			}
		}
		out = append(out, statusService{Name: "Tailscale", Addr: addr, Status: st, Detail: detail})
	}
	if snap.Docker.Installed {
		st, detail := "ok", fmt.Sprintf("%d running", snap.Docker.RunningCount())
		if !snap.Docker.Daemon {
			st, detail = "err", "daemon not running"
		}
		out = append(out, statusService{Name: "Docker", Status: st, Detail: detail})
	}
	if snap.PiHole.Configured {
		st, detail := "ok", "reachable"
		if !snap.PiHole.Reachable {
			st, detail = "warn", "unreachable"
		}
		out = append(out, statusService{Name: "Pi-hole", Addr: snap.PiHole.URL, Status: st, Detail: detail})
	}
	if cfg.Modules.Tashnet && (snap.Tashnet.KeySet || cfg.HasTashnetKey()) {
		st, detail := "ok", "agent running"
		if !snap.Tashnet.AgentRunning {
			st, detail = "warn", "agent stopped"
		}
		port := snap.Tashnet.Port
		if port <= 0 {
			port = cfg.Tashnet.Port
		}
		out = append(out, statusService{Name: "Tashnet", Addr: fmt.Sprintf(":%d", port), Status: st, Detail: detail})
	}
	if cfg.Modules.NAS {
		st, detail := "ok", "shared"
		if !cfg.NAS.Enabled {
			st, detail = "muted", "disabled"
		}
		addr := ""
		if cfg.NAS.Enabled {
			addr = fmt.Sprintf(":%d", cfg.Tashnet.Port)
		}
		out = append(out, statusService{Name: "NAS", Addr: addr, Status: st, Detail: detail})
	}
	if cfg.WebTerm.Enabled {
		port := cfg.WebTerm.Port
		if port <= 0 {
			port = config.DefaultWebTermPort
		}
		st := "ok"
		if a.snap.Tashnet.Err != "" {
			st = "warn"
		}
		out = append(out, statusService{Name: "Web terminal", Addr: fmt.Sprintf(":%d", port), Status: st, Detail: "browser terminal"})
	}
	// Other listening sockets, with process names when available. Deduplicate
	// against our own services per protocol+port so a TCP and UDP socket on
	// the same port are both listed rather than dropped together.
	known := map[string]bool{}
	if cfg.Tashnet.Port > 0 {
		known[fmt.Sprintf("tcp:%d", cfg.Tashnet.Port)] = true
	}
	if cfg.WebTerm.Enabled && cfg.WebTerm.Port > 0 {
		known[fmt.Sprintf("tcp:%d", cfg.WebTerm.Port)] = true
	}
	for _, p := range snap.Sys.Listening {
		if p.Port <= 0 {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(p.Proto))
		if proto == "" {
			proto = "tcp"
		}
		key := fmt.Sprintf("%s:%d", proto, p.Port)
		if known[key] {
			continue
		}
		known[key] = true
		label := strings.TrimSpace(p.Process)
		if label == "" {
			label = "listening"
		}
		addr := fmt.Sprintf(":%d/%s", p.Port, proto)
		if bind := strings.TrimSpace(p.Address); bind != "" && bind != "0.0.0.0" && bind != "::" && bind != "*" {
			addr = fmt.Sprintf("%s:%d/%s", bind, p.Port, proto)
		}
		detail := "listening"
		if p.PID > 0 {
			detail += fmt.Sprintf(" · pid %d", p.PID)
		}
		out = append(out, statusService{
			Name: label, Addr: addr, Status: "ok", Detail: detail,
		})
	}
	return out
}

func (a *App) statusIPs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(ip string) {
		ip = strings.TrimSpace(ip)
		if ip == "" || seen[ip] || strings.Contains(ip, ":") {
			return
		}
		seen[ip] = true
		out = append(out, ip)
	}
	if a.snap.Tailscale.Self != nil {
		for _, ip := range a.snap.Tailscale.Self.IPs {
			add(ip)
		}
	}
	for _, ip := range a.snap.Sys.LocalIPs {
		add(ip)
	}
	return out
}

func (a *App) statusCardMeta() string {
	services := a.statusServices()
	devices := a.snap.Tailscale.DeviceCount() + a.snap.Tashnet.SameNetworkPeers()
	parts := []string{plural(len(services), "service", "services")}
	if devices > 0 {
		parts = append(parts, plural(devices, "device", "devices"))
	}
	if n := len(a.snap.Alerts); n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", n, plural(n, "alert", "alerts")))
	}
	return strings.Join(parts, " · ")
}

func (a *App) statusCardBody(w int) []string {
	p := a.palette()
	var b []string
	if alerts := a.snap.Alerts; len(alerts) > 0 {
		for i, al := range alerts {
			if i >= 3 {
				break
			}
			col := "warn"
			if al.Severity == "err" {
				col = "err"
			}
			left := a.statusDot(col) + " " + boldFG(a.statusColor(col)).Render(a.trunc(al.Title, maxInt(4, w-4)))
			b = append(b, left)
			if al.Detail != "" && w >= 24 {
				b = append(b, "  "+fg(p.Muted).Render(a.trunc(a.txt(al.Detail), maxInt(4, w-2))))
			}
		}
		if len(alerts) > 3 {
			b = append(b, fg(p.Faint).Render(fmt.Sprintf("+ %d more alerts — press !", len(alerts)-3)))
		}
		b = append(b, "")
	}
	// IP addresses.
	ips := a.statusIPs()
	if len(ips) > 0 {
		label := boldFG(p.Accent).Render("IPs")
		b = append(b, alignLR(label, fg(p.Muted).Render(fmt.Sprintf("%d", len(ips))), w))
		line := ""
		shown := 0
		for _, ip := range ips {
			if shown >= 4 {
				break
			}
			if line != "" && ansi.StringWidth(line)+1+len(ip) > maxInt(6, w-2) {
				b = append(b, "  "+fg(p.Text).Render(line))
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += ip
			shown++
		}
		if line != "" {
			b = append(b, "  "+fg(p.Text).Render(line))
		}
	}
	// Services and ports.
	services := a.statusServices()
	if len(services) > 0 {
		b = append(b, boldFG(p.Accent).Render("Services & ports"))
		limit := 5
		if len(b)+limit > 16 {
			limit = maxInt(1, 15-len(b))
		}
		for i, svc := range services {
			if i >= limit {
				if extra := len(services) - limit; extra > 0 {
					b = append(b, fg(p.Faint).Render(fmt.Sprintf("+ %d more — press ! for status", extra)))
				}
				break
			}
			left := "  " + a.statusDot(svc.Status) + " " + fg(p.Text).Render(a.trunc(svc.Name, maxInt(4, w-14)))
			right := svc.Addr
			if right == "" {
				right = svc.Detail
			}
			b = append(b, alignLR(left, fg(p.Muted).Render(a.trunc(right, maxInt(4, w/2))), w))
		}
	}
	// Devices summary.
	var dev []string
	if ts := a.snap.Tailscale; ts.Installed && (ts.Self != nil || len(ts.Devices) > 0) {
		dev = append(dev, fmt.Sprintf("Tailscale %d/%d online", ts.OnlineCount(), ts.DeviceCount()))
	}
	if tn := a.snap.Tashnet; tn.KeySet || tn.AgentRunning {
		dev = append(dev, fmt.Sprintf("Tashnet %d %s", tn.SameNetworkPeers(), plural(tn.SameNetworkPeers(), "peer", "peers")))
	}
	if d := a.snap.Docker; d.Installed && len(d.Containers) > 0 {
		dev = append(dev, fmt.Sprintf("Docker %d/%d up", d.RunningCount(), len(d.Containers)))
	}
	if len(dev) > 0 {
		b = append(b, boldFG(p.Accent).Render("Devices"))
		for _, l := range dev {
			b = append(b, "  "+fg(p.Muted).Render(a.trunc(l, maxInt(4, w-2))))
		}
	}
	if len(b) == 0 {
		b = append(b, a.styleMuted(a.trunc("No services or network interfaces detected yet.", w)))
	}
	return b
}

// System card ----------------------------------------------------------------

func (a *App) systemCardMeta() string {
	sys := a.snap.Sys
	if sys.CPUCores > 0 {
		return fmt.Sprintf("%d cores · %s", sys.CPUCores, sys.Arch)
	}
	return sys.Arch
}

// sanitizePercent folds NaN/Inf to zero and clamps into the 0..100 range so
// gauges never see values that cannot be drawn.
func sanitizePercent(v float64) float64 {
	switch {
	case math.IsNaN(v):
		return 0
	case math.IsInf(v, 1):
		return 100
	case math.IsInf(v, -1):
		return 0
	}
	return clampFloat(v, 0, 100)
}

// gpuBlockLines renders the GPU meter: availability notice, or label with the
// GPU name (truncated to fit), utilization, VRAM and a threshold-colored gauge.
func (a *App) gpuBlockLines(gpu sysinfo.GPUInfo, w int) []string {
	p := a.palette()
	if !gpu.Available {
		return []string{a.styleMuted(a.trunc("GPU  no supported GPU detected", w))}
	}
	pct := sanitizePercent(gpu.Percent)
	pctStr := fmt.Sprintf("%.1f%%", pct)
	name := strings.TrimSpace(gpu.Name)
	if name == "" {
		name = strings.TrimSpace(gpu.Vendor)
	}
	vramStr := ""
	if gpu.MemTotal > 0 {
		vramStr = fmt.Sprintf("%s / %s", humanBytes(gpu.MemUsed), humanBytes(gpu.MemTotal))
	}
	tempStr := ""
	if gpu.TempC > 0 {
		tempStr = fmt.Sprintf("%.0f%s", gpu.TempC, a.sym("°C", "C"))
	}
	// "GPU  <name>  <pct>  <temp>  <vram>"; keep percent/temp/VRAM visible and
	// truncate only the name when the card is narrow.
	fixedW := len("GPU") + 2 + ansi.StringWidth(pctStr)
	if tempStr != "" {
		fixedW += 2 + ansi.StringWidth(tempStr)
	}
	if vramStr != "" {
		fixedW += 2 + ansi.StringWidth(vramStr)
	}
	nameW := 0
	if name != "" && w-fixedW-2 >= 1 {
		nameW = w - fixedW - 2
	}
	plainName := ""
	if nameW > 0 {
		plainName = a.trunc(name, nameW)
	}
	var sb strings.Builder
	sb.WriteString(boldFG(p.Accent).Render("GPU"))
	if plainName != "" {
		sb.WriteString("  ")
		sb.WriteString(fg(p.Text).Render(plainName))
	}
	sb.WriteString("  ")
	sb.WriteString(boldFG(p.Text).Render(pctStr))
	if tempStr != "" {
		sb.WriteString("  ")
		sb.WriteString(fg(p.Muted).Render(tempStr))
	}
	if vramStr != "" {
		sb.WriteString("  ")
		sb.WriteString(fg(p.Muted).Render(vramStr))
	}
	label := hardClip(sb.String(), w)
	return []string{label, a.gauge(pct, w, a.gaugeColor(pct))}
}

// diskMountKey normalizes a mount point for matching: drive letters collapse
// to "C:"/"D:" (case-insensitive), other mounts are trimmed.
func diskMountKey(mount string) string {
	m := strings.ToUpper(strings.TrimSpace(mount))
	if len(m) >= 2 && m[1] == ':' {
		return m[:2]
	}
	return m
}

func diskLabel(d sysinfo.DiskInfo) string {
	key := diskMountKey(d.Mount)
	if len(key) == 2 && key[1] == ':' {
		return key
	}
	if m := strings.TrimSpace(d.Mount); m != "" {
		return m
	}
	return "disk"
}

func findDriveDisk(disks []sysinfo.DiskInfo, letter string) (sysinfo.DiskInfo, bool) {
	want := strings.ToUpper(letter) + ":"
	for _, d := range disks {
		if diskMountKey(d.Mount) == want {
			return d, true
		}
	}
	return sysinfo.DiskInfo{}, false
}

func findRootDisk(disks []sysinfo.DiskInfo) (sysinfo.DiskInfo, bool) {
	for _, d := range disks {
		if strings.TrimSpace(d.Mount) == "/" {
			return d, true
		}
	}
	return sysinfo.DiskInfo{}, false
}

// selectCDisk picks the C: drive, then "/" on Unix-like systems, then the
// first reported disk so the default mode still shows something useful.
func selectCDisk(disks []sysinfo.DiskInfo) (sysinfo.DiskInfo, bool) {
	if d, ok := findDriveDisk(disks, "C"); ok {
		return d, true
	}
	if d, ok := findRootDisk(disks); ok {
		return d, true
	}
	if len(disks) > 0 {
		return disks[0], true
	}
	return sysinfo.DiskInfo{}, false
}

type deckDisk struct {
	label string
	info  sysinfo.DiskInfo
}

// selectDiskPair resolves the C: and D: drives for combined/separate modes.
// On non-Windows hosts without drive letters, fall back to the first two
// reported mounts so the demo and Unix systems still show disks.
func selectDiskPair(disks []sysinfo.DiskInfo) (c, d *deckDisk) {
	if cd, ok := findDriveDisk(disks, "C"); ok {
		c = &deckDisk{label: "C:", info: cd}
	}
	if dd, ok := findDriveDisk(disks, "D"); ok {
		d = &deckDisk{label: "D:", info: dd}
	}
	if c == nil && d == nil && !platform.IsWindows() {
		if len(disks) > 0 {
			c = &deckDisk{label: diskLabel(disks[0]), info: disks[0]}
		}
		if len(disks) > 1 {
			d = &deckDisk{label: diskLabel(disks[1]), info: disks[1]}
		}
	}
	return c, d
}

func diskPercent(d sysinfo.DiskInfo) float64 {
	p := d.Percent
	if math.IsNaN(p) || math.IsInf(p, 0) || p < 0 || p > 100 || (p == 0 && d.Used > 0 && d.Total > 0) {
		if d.Total > 0 {
			p = float64(d.Used) / float64(d.Total) * 100
		} else {
			p = 0
		}
	}
	return sanitizePercent(p)
}

func (a *App) diskGaugeLines(label string, d sysinfo.DiskInfo, w int) []string {
	p := a.palette()
	pct := diskPercent(d)
	left := boldFG(p.Accent).Render("Disk " + label)
	var right string
	if d.Total > 0 {
		right = fmt.Sprintf("%s / %s  %.0f%%", humanBytes(d.Used), humanBytes(d.Total), pct)
	} else {
		right = fmt.Sprintf("%.0f%%", pct)
	}
	return []string{
		alignLR(left, fg(p.Muted).Render(right), w),
		a.gauge(pct, w, a.gaugeColor(pct)),
	}
}

func (a *App) diskLines(mode string, disks []sysinfo.DiskInfo, w int) []string {
	unavailable := func() []string {
		return []string{a.styleMuted(a.trunc("Disk  unavailable (no disks detected)", w))}
	}
	switch mode {
	case "d":
		if d, ok := findDriveDisk(disks, "D"); ok {
			return a.diskGaugeLines("D:", d, w)
		}
		return []string{a.styleMuted(a.trunc("D:  drive not found", w))}
	case "combined":
		c, d := selectDiskPair(disks)
		if c == nil && d == nil {
			return unavailable()
		}
		label := ""
		var combined sysinfo.DiskInfo
		switch {
		case c != nil && d != nil:
			if c.label == "C:" && d.label == "D:" {
				label = "C:+D:"
			} else {
				label = config.DiskModeLabel("combined")
			}
			combined.Used = c.info.Used + d.info.Used
			combined.Total = c.info.Total + d.info.Total
			if combined.Total > 0 {
				combined.Percent = float64(combined.Used) / float64(combined.Total) * 100
			}
		case c != nil:
			label = c.label
			combined = c.info
		default:
			label = d.label
			combined = d.info
		}
		return a.diskGaugeLines(label, combined, w)
	case "separate":
		c, d := selectDiskPair(disks)
		var out []string
		if c != nil {
			out = append(out, a.diskGaugeLines(c.label, c.info, w)...)
		}
		if d != nil {
			out = append(out, a.diskGaugeLines(d.label, d.info, w)...)
		}
		if len(out) == 0 {
			return unavailable()
		}
		return out
	default: // "c" and any unknown mode fall back to the C: display.
		if d, ok := selectCDisk(disks); ok {
			return a.diskGaugeLines(diskLabel(d), d, w)
		}
		return unavailable()
	}
}

func (a *App) systemCardBody(w int) []string {
	p := a.palette()
	sys := a.snap.Sys
	var b []string
	host := sys.Hostname
	if host == "" {
		host = a.headerHost()
	}
	right := sys.OS
	if right == "" {
		right = platform.Current()
	}
	b = append(b, alignLR(boldFG(p.Text).Render(a.trunc(host, maxInt(6, w-14))), fg(p.Secondary).Render(a.trunc(right, 18)), w))
	uptime := "Uptime " + humanUptime(sys.Uptime)
	line2 := uptime
	if sys.Procs > 0 {
		line2 += fmt.Sprintf(" · %d procs", sys.Procs)
	}
	if sys.LoadSupported && sys.Load1 >= 0 {
		line2 += fmt.Sprintf(" · load %.2f", sys.Load1)
	}
	if sys.WSL {
		line2 += " · WSL"
	}
	b = append(b, fg(p.Muted).Render(a.trunc(a.txt(line2), w)))
	b = append(b, "")

	sparkW := 0
	if a.cfg.Display.ShowSparklines && w >= 42 {
		sparkW = 14
	}
	// CPU — show the processor model/spec alongside the utilization.
	cpuPct := sanitizePercent(sys.CPUPercent)
	cpuPctText := fmt.Sprintf("%.1f%%", cpuPct)
	cpuModel := strings.TrimSpace(sys.CPUModel)
	if cpuModel == "" {
		cpuModel = "Processor"
		if sys.CPUCores > 0 {
			cpuModel = fmt.Sprintf("%d cores", sys.CPUCores)
		}
	}
	cpuLeft := boldFG(p.Primary).Render("CPU") + "  " + boldFG(p.Text).Render(cpuPctText)
	// Fit the model between the label/percent and the optional sparkline.
	modelRoom := w - ansi.StringWidth(cpuLeft) - 2 - sparkW
	if sparkW > 0 {
		modelRoom -= 1
	}
	if modelRoom >= 6 {
		model := a.trunc(a.txt(cpuModel), modelRoom)
		cpuLeft = boldFG(p.Primary).Render("CPU") + "  " + fg(p.Text).Render(model) + "  " + boldFG(p.Text).Render(cpuPctText)
	}
	cpuSpark := ""
	if sparkW > 0 {
		cpuSpark = a.sparkline(a.hist.CPU, sparkW, p.Primary)
	}
	b = append(b, alignLR(cpuLeft, cpuSpark, w))
	b = append(b, a.gauge(cpuPct, w, a.gaugeColor(cpuPct)))
	// GPU (directly under CPU, before memory)
	if a.cfg.Display.ShowGPU {
		b = append(b, a.gpuBlockLines(sys.GPU, w)...)
	}
	// Memory
	memPct := sanitizePercent(sys.MemPercent)
	memPctText := fmt.Sprintf("%.1f%%", memPct)
	memLeft := boldFG(p.Secondary).Render("MEM") + "  " + boldFG(p.Text).Render(memPctText) +
		fg(p.Muted).Render(fmt.Sprintf("  %s / %s", humanBytes(sys.MemUsed), humanBytes(sys.MemTotal)))
	memSpark := ""
	if sparkW > 0 {
		memSpark = a.sparkline(a.hist.Mem, sparkW, p.Secondary)
	}
	b = append(b, alignLR(memLeft, memSpark, w))
	b = append(b, a.gauge(memPct, w, a.gaugeColor(memPct)))
	// Disk
	b = append(b, a.diskLines(a.cfg.Display.DiskMode, sys.Disks, w)...)
	// Network rates
	rx, tx := 0.0, 0.0
	if n := len(a.hist.NetRx); n > 0 {
		rx = a.hist.NetRx[n-1]
	}
	if n := len(a.hist.NetTx); n > 0 {
		tx = a.hist.NetTx[n-1]
	}
	var netLine string
	if a.cfg.Display.ShowNetRates && (rx > 0 || tx > 0) {
		netLine = boldFG(p.Good).Render(a.sym("↓", "v")+" "+humanRate(rx)) + "  " +
			boldFG(p.Primary).Render(a.sym("↑", "^")+" "+humanRate(tx))
	} else {
		total := fmt.Sprintf("Net total %s in · %s out", humanBytes(sys.NetRx), humanBytes(sys.NetTx))
		netLine = fg(p.Muted).Render(a.trunc(a.txt(total), w))
	}
	if ansi.StringWidth(netLine) > w {
		netLine = hardClip(netLine, w)
	}
	b = append(b, netLine)
	return trimTrailingBlank(b)
}

// Tailscale card -------------------------------------------------------------

func (a *App) tailscaleCardMeta() string {
	st := a.snap.Tailscale
	if !st.Installed {
		return "Not installed"
	}
	return st.StateLabel()
}

func (a *App) tailscaleCardBody(w int) []string {
	p := a.palette()
	st := a.snap.Tailscale
	var b []string
	if !st.Installed {
		b = append(b, a.styleText("Tailscale is not installed on this machine."))
		for _, l := range wrapText("Install it from the Catalog (c) or run: "+tailscale.InstallHint(), w) {
			b = append(b, fg(p.Muted).Render(l))
		}
		b = append(b, "", fg(p.Muted).Render("Then run `tailscale up` and sign in to your tailnet."))
		return b
	}
	if !st.Running {
		status := "warn"
		if st.Err != "" && strings.Contains(strings.ToLower(st.Err), "stopped") {
			status = "warn"
		}
		b = append(b, a.dotLine(status, "Tailscale is "+strings.ToLower(st.StateLabel()))+".")
		if st.Err != "" {
			b = append(b, fg(p.Muted).Render(a.trunc(st.Err, w)))
		}
		b = append(b, fg(p.Muted).Render("Open Network (n) for details, or run `tailscale up`."))
		return b
	}
	netName := st.Tailnet
	if netName == "" {
		netName = "tailnet"
	}
	b = append(b, alignLR(boldFG(p.Text).Render(a.trunc(netName, maxInt(6, w-18))), a.statusPill(fmt.Sprintf("%d/%d online", st.OnlineCount(), st.DeviceCount()), "ok"), w))
	if st.Self != nil {
		ip := st.SelfIP()
		self := st.Self.Host
		if ip != "" {
			self += " · " + ip
		}
		if st.Self.RelayName != "" {
			self += " · via " + st.Self.RelayName
		}
		b = append(b, fg(p.Muted).Render(a.trunc("This device  "+self, w)))
	}
	// Show peers: online first.
	shown := 0
	for _, d := range st.Devices {
		if shown >= 4 {
			break
		}
		status := "offline"
		if d.Online {
			status = "online"
		}
		left := a.statusDot(status) + " " + fg(p.Text).Render(a.trunc(d.Host, 20))
		right := d.OS
		if d.RelayName != "" {
			if right != "" {
				right += " · "
			}
			right += d.RelayName
		}
		if right == "" {
			right = strings.Join(d.IPs, " ")
		}
		b = append(b, alignLR(left, fg(p.Muted).Render(a.trunc(right, maxInt(4, w-24))), w))
		shown++
	}
	if len(st.Devices) == 0 {
		b = append(b, fg(p.Muted).Render("No other devices in this tailnet yet."))
	} else if extra := len(st.Devices) - shown; extra > 0 {
		b = append(b, fg(p.Faint).Render(fmt.Sprintf("+ %d more devices — open Network (n)", extra)))
	}
	return b
}

// Tashnet card ---------------------------------------------------------------

func (a *App) tashnetCardMeta() string {
	tn := a.snap.Tashnet
	if !tn.KeySet {
		return "No key"
	}
	if tn.AgentRunning {
		return "Agent on"
	}
	return "Agent off"
}

func (a *App) tashnetCardBody(w int) []string {
	p := a.palette()
	tn := a.snap.Tashnet
	var b []string
	if !tn.KeySet && !a.cfg.HasTashnetKey() {
		b = append(b, a.styleWarn("No network key yet."))
		b = append(b, fg(p.Muted).Render("Open Network (n) and press g to create one, then share it with your other devices."))
		b = append(b, fg(p.Muted).Render("Traffic is encrypted end-to-end by Tailscale/WireGuard."))
		return b
	}
	agentLabel := "agent stopped"
	agentStatus := "warn"
	if tn.AgentRunning {
		agentLabel = "agent listening"
		agentStatus = "ok"
	}
	if tn.Err != "" && tn.KeySet {
		b = append(b, a.styleBad(a.trunc(tn.Err, w)))
	}
	line := a.statusDot(agentStatus) + " " + fg(p.Text).Render(agentLabel)
	right := fmt.Sprintf("%s:%d", tn.NetworkID, tn.Port)
	b = append(b, alignLR(line, fg(p.Muted).Render(a.trunc(right, maxInt(4, w-20))), w))
	summary := fmt.Sprintf("%s on this Tashnet · %d total", plural(tn.SameNetworkPeers(), "peer", "peers"), len(tn.Peers))
	if tn.AgentRunning && tn.AgentAddr != "" {
		summary += " · " + tn.AgentAddr
	}
	b = append(b, fg(p.Muted).Render(a.trunc(summary, w)))
	// Recent messages.
	if len(tn.Messages) > 0 {
		msgs := tn.Messages
		if len(msgs) > 3 {
			msgs = msgs[len(msgs)-3:]
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			left := a.sym("◫", ">") + " " + boldFG(p.Secondary).Render(a.trunc(m.From, 12)) + " " + fg(p.Text).Render(a.trunc(m.Text, maxInt(4, w-26)))
			b = append(b, alignLR(left, fg(p.Faint).Render(relTime(m.At, a.now)), w))
		}
	} else {
		b = append(b, fg(p.Faint).Render("No messages yet — select a peer in Network (n) and press s."))
	}
	return b
}

// Docker card ----------------------------------------------------------------

func (a *App) dockerCardMeta() string {
	ds := a.snap.Docker
	if !ds.Installed {
		return "Not installed"
	}
	if !ds.Daemon {
		return "Daemon down"
	}
	return fmt.Sprintf("%d running", ds.RunningCount())
}

func (a *App) dockerCardBody(w int) []string {
	p := a.palette()
	ds := a.snap.Docker
	var b []string
	if !ds.Installed {
		b = append(b, a.styleWarn("Docker is not installed."))
		b = append(b, fg(p.Muted).Render("Open the Catalog (c) and install Docker to run container apps."))
		return b
	}
	if !ds.Daemon {
		b = append(b, a.styleWarn("Docker CLI "+ds.Version+" is installed."))
		for _, l := range wrapText(ds.Hint(), w) {
			b = append(b, fg(p.Muted).Render(l))
		}
		return b
	}
	parts := []string{plural(ds.RunningCount(), "running", "running"), fmt.Sprintf("%d total", len(ds.Containers)), plural(len(ds.Stacks), "stack", "stacks")}
	b = append(b, fg(p.Muted).Render(fmt.Sprintf("%s  ·  Docker %s · Compose %s", strings.Join(parts[:2], " / "), ds.Version, ds.ComposeVersion)))
	if !ds.Compose {
		b = append(b, fg(p.Warn).Render("Compose v2 is not available — catalog installs need it."))
	}
	// Running containers first, then any exited.
	var list []docker.Container
	for _, c := range ds.Containers {
		if c.Running {
			list = append(list, c)
		}
	}
	for _, c := range ds.Containers {
		if !c.Running {
			list = append(list, c)
		}
	}
	shown := 0
	for _, c := range list {
		if shown >= 4 {
			break
		}
		st := "offline"
		if c.Running {
			st = "ok"
		}
		name := c.Name
		left := a.statusDot(st) + " " + fg(p.Text).Render(a.trunc(name, maxInt(6, w/2)))
		right := c.Image
		if c.Running && c.Ports != "" {
			right = shortPorts(c.Ports)
		}
		if !c.Running {
			right = c.Status
		}
		b = append(b, alignLR(left, fg(p.Muted).Render(a.trunc(right, maxInt(4, w/2-2))), w))
		shown++
	}
	if len(list) == 0 {
		b = append(b, fg(p.Muted).Render("No containers yet. Install an app from the Catalog (c)."))
	} else if extra := len(list) - shown; extra > 0 {
		b = append(b, fg(p.Faint).Render(fmt.Sprintf("+ %d more — open Docker (d)", extra)))
	}
	return b
}

func shortPorts(ports string) string {
	ports = strings.TrimSpace(ports)
	if ports == "" {
		return ""
	}
	first := strings.Split(ports, ",")[0]
	first = strings.TrimSpace(first)
	// "0.0.0.0:8096->8096/tcp" -> ":8096"
	first = strings.TrimPrefix(first, "0.0.0.0:")
	first = strings.TrimPrefix(first, "[::]:")
	if i := strings.Index(first, "->"); i >= 0 {
		first = first[:i]
	}
	return first
}

// Pi-hole card ---------------------------------------------------------------

func (a *App) piholeCardMeta() string {
	st := a.snap.PiHole
	if st.URL == "" && strings.TrimSpace(a.cfg.PiHole.URL) == "" {
		return "Not configured"
	}
	if !st.Reachable && !(a.demo && st.Configured) {
		return "Unreachable"
	}
	if st.BlockingKnown {
		if st.Blocking {
			return "Blocking on"
		}
		return "Blocking off"
	}
	return "Connected"
}

func (a *App) piholeCardBody(w int) []string {
	p := a.palette()
	st := a.snap.PiHole
	var b []string
	url := strings.TrimSpace(st.URL)
	if url == "" {
		url = strings.TrimSpace(a.cfg.PiHole.URL)
	}
	if url == "" && !a.demo && !st.Configured {
		b = append(b, a.styleWarn("Pi-hole is not configured."))
		b = append(b, fg(p.Muted).Render("Open Settings and set the Pi-hole URL, password or v5 API token."))
		return b
	}
	if !st.Reachable && !(a.demo && st.Configured) {
		b = append(b, a.styleBad("Cannot reach Pi-hole."))
		if url != "" {
			b = append(b, fg(p.Muted).Render(a.trunc(a.txt(url), w)))
		}
		b = append(b, fg(p.Muted).Render("Showing the last known values; check Network and Settings."))
		return b
	}
	blocking := "unknown"
	status := "warn"
	if st.BlockingKnown {
		if st.Blocking {
			blocking, status = "blocking on", "ok"
		} else {
			blocking, status = "blocking off", "err"
		}
	}
	head := a.statusDot(status) + " " + boldFG(p.Text).Render(blocking)
	right := fmt.Sprintf("%s queries", formatCount(st.QueryTotal))
	b = append(b, alignLR(head, fg(p.Muted).Render(right), w))
	pct := sanitizePercent(st.BlockedPercent)
	b = append(b, alignLR(
		boldFG(p.Primary).Render(fmt.Sprintf("%.1f%% blocked", pct)),
		fg(p.Muted).Render(formatCount(st.Blocked)+" / "+formatCount(st.DomainsBlocked)+" domains"),
		w,
	))
	b = append(b, a.gauge(pct, w, a.gaugeColor(pct)))
	if len(st.TopDomains) > 0 {
		b = append(b, fg(p.Muted).Render("Top queried"))
		for i, d := range st.TopDomains {
			if i >= 3 {
				break
			}
			left := "  " + fg(p.Text).Render(a.trunc(a.txt(d.Name), maxInt(6, w-10)))
			b = append(b, alignLR(left, fg(p.Muted).Render(formatCount(d.Count)), w))
		}
	}
	if len(st.RecentQueries) > 0 {
		q := st.RecentQueries[0]
		qs := "warn"
		switch strings.ToUpper(q.Status) {
		case "BLOCKED":
			qs = "err"
		case "FORWARDED", "CACHE":
			qs = "ok"
		}
		line := "  " + a.statusDot(qs) + " " + fg(p.Muted).Render(a.trunc(a.txt(q.Domain), maxInt(6, w-6)))
		b = append(b, alignLR(line, fg(p.Faint).Render(a.trunc(q.Status, 9)), w))
	}
	return b
}

// Plugin widgets card --------------------------------------------------------

func (a *App) pluginsCardMeta() string {
	n := len(a.snap.Plugins)
	if n == 0 {
		return "No output"
	}
	return plural(n, "widget", "widgets")
}

func (a *App) pluginsCardBody(w int) []string {
	p := a.palette()
	var b []string
	widgets := a.snap.Plugins
	if len(widgets) == 0 {
		b = append(b, a.styleWarn("No plugin widgets yet."))
		b = append(b, fg(p.Muted).Render("Open Plugins (p) and press n to create a starter plugin, or add your own folder with plugin.json."))
		return b
	}
	shown := 0
	for _, wd := range widgets {
		if shown >= 4 {
			break
		}
		col := a.statusColor(wd.Status)
		title := fg(p.Muted).Render(a.sym("◆", "*") + " " + a.trunc(wd.Title, maxInt(4, w-12)))
		value := boldFG(col).Render(a.trunc(wd.Value, 16))
		b = append(b, alignLR(title, value, w))
		sparkW := 18
		if w >= 36 && len(wd.Spark) > 0 {
			spark := a.sparkline(wd.Spark, sparkW, col)
			b = append(b, alignLR("  "+fg(p.Muted).Render(a.trunc(wd.Detail, maxInt(4, w-sparkW-2))), spark, w))
		} else if wd.Detail != "" {
			b = append(b, "  "+fg(p.Muted).Render(a.trunc(wd.Detail, maxInt(4, w-2))))
		}
		shown++
	}
	if extra := len(widgets) - shown; extra > 0 {
		b = append(b, fg(p.Faint).Render(fmt.Sprintf("+ %d more widgets — open Plugins (p)", extra)))
	}
	return b
}

// Quick actions card ---------------------------------------------------------

func (a *App) quickCardBody(w int) []string {
	p := a.palette()
	chip := func(k, label string) string {
		return bgFg(p.PanelAlt, p.Primary).Bold(true).Render(" "+k+" ") + " " + fg(p.Text).Render(label)
	}
	muted := func(s string) string { return fg(p.Muted).Render(s) }
	var b []string
	items := [][2]string{
		{"c", "Catalog"}, {"d", "Docker"}, {"n", "Network"},
		{"m", "Map"}, {"p", "Plugins"}, {"s", "Settings"},
	}
	// Two chips per line if the panel is wide enough, otherwise one.
	perLine := 1
	if w >= 42 {
		perLine = 3
	} else if w >= 24 {
		perLine = 2
	}
	for i := 0; i < len(items); i += perLine {
		var row []string
		for j := i; j < minInt(i+perLine, len(items)); j++ {
			row = append(row, chip(items[j][0], items[j][1]))
		}
		b = append(b, strings.Join(row, muted("  ")))
	}
	b = append(b, "")
	line := chip("r", "Refresh") + muted("  ") + chip("t", "Theme") + muted("  ") + chip(":", "Commands") + muted("  ") + chip("?", "Help")
	for _, l := range wrapText(line, w) {
		b = append(b, l)
	}
	if a.demo {
		b = append(b, "", fg(p.Accent).Render("Demo mode — every card shows realistic sample data."))
	}
	return b
}

// Activity card --------------------------------------------------------------

type deckEvent struct {
	at     time.Time
	status string
	text   string
}

func (a *App) deckEvents() []deckEvent {
	var events []deckEvent
	for _, m := range a.snap.Tashnet.Messages {
		events = append(events, deckEvent{at: m.At, status: "ok", text: m.From + ": " + m.Text})
	}
	for _, st := range a.pluginStatuses() {
		if st.Broken {
			events = append(events, deckEvent{at: st.Last.At, status: "err", text: "Plugin " + st.ID + " is invalid: " + st.Last.Error})
		} else if st.Last.Error != "" {
			events = append(events, deckEvent{at: st.Last.At, status: "err", text: "Plugin " + st.ID + " failed: " + st.Last.Error})
		} else if st.Enabled && !st.Last.At.IsZero() {
			events = append(events, deckEvent{at: st.Last.At, status: "ok", text: fmt.Sprintf("Plugin %s ran in %d ms", st.ID, st.Last.DurationMS)})
		}
	}
	for _, h := range a.snap.Tailscale.Health {
		events = append(events, deckEvent{status: "warn", text: "Tailscale health: " + h})
	}
	for _, c := range a.snap.Docker.Containers {
		if !c.Running {
			events = append(events, deckEvent{status: "warn", text: "Container " + c.Name + " is " + c.Status})
		}
	}
	for _, w := range a.snap.Warnings {
		events = append(events, deckEvent{status: "warn", text: w})
	}
	for _, al := range a.snap.Alerts {
		st := "warn"
		if al.Severity == "err" {
			st = "err"
		}
		text := al.Title
		if al.Detail != "" {
			text += ": " + al.Detail
		}
		events = append(events, deckEvent{at: al.At, status: st, text: text})
	}
	// Events without a timestamp inherit the refresh time; stagger them a
	// little so ordering is deterministic.
	base := a.now
	if base.IsZero() {
		base = time.Now()
	}
	for i := range events {
		if events[i].at.IsZero() {
			events[i].at = base.Add(-time.Duration(i) * time.Second)
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].at.After(events[j].at) })
	return events
}

func (a *App) activityCardMeta() string {
	n := len(a.deckEvents())
	if n == 0 {
		return "Quiet"
	}
	return plural(n, "event", "events")
}

func (a *App) activityCardBody(w int) []string {
	p := a.palette()
	events := a.deckEvents()
	if len(events) == 0 {
		return []string{
			a.dotLine("ok", "All quiet."),
			"",
			fg(p.Muted).Render("Messages, plugin runs, health notices and container changes will appear here."),
		}
	}
	var b []string
	for i, ev := range events {
		if i >= 6 {
			break
		}
		when := relTime(ev.at, a.now)
		left := a.statusDot(ev.status) + " " + fg(p.Text).Render(a.trunc(ev.text, maxInt(4, w-12)))
		b = append(b, alignLR(left, fg(p.Faint).Render(a.trunc(when, 10)), w))
	}
	if len(events) > 6 {
		b = append(b, fg(p.Faint).Render(fmt.Sprintf("+ %d more events", len(events)-6)))
	}
	return b
}

func trimTrailingBlank(in []string) []string {
	for len(in) > 0 && in[len(in)-1] == "" {
		in = in[:len(in)-1]
	}
	return in
}

// keep imports referenced while features evolve
var (
	_ = docker.Container{}
	_ = tashnet.DefaultPort
)
