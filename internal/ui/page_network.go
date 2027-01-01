package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
)

type netEntry struct {
	self bool
	dev  tailscale.Device
	peer *tashnet.Peer
}

func (a *App) netEntries() []netEntry {
	ts := a.snap.Tailscale
	// The panel only renders the device list when Tailscale is installed and
	// connected. Ignore any rows left in an inconsistent/stale snapshot so
	// hidden devices cannot be selected or acted on with enter/p/s/f.
	if !ts.Installed || !ts.Running {
		return nil
	}
	var out []netEntry
	add := func(d tailscale.Device, self bool) {
		out = append(out, netEntry{self: self, dev: d, peer: a.peerForDevice(d)})
	}
	if ts.Self != nil {
		add(*ts.Self, true)
	}
	for _, d := range ts.Devices {
		add(d, false)
	}
	return out
}

func (a *App) peerForDevice(d tailscale.Device) *tashnet.Peer {
	peers := a.snap.Tashnet.Peers
	host := strings.ToLower(strings.TrimSuffix(d.Host, "."))
	dns := strings.ToLower(strings.TrimSuffix(d.DNS, "."))
	for i := range peers {
		p := &peers[i]
		if host != "" && strings.EqualFold(p.Host, host) {
			return p
		}
		if dns != "" && strings.EqualFold(strings.TrimSuffix(p.DNS, "."), dns) {
			return p
		}
		for _, ip := range d.IPs {
			if ip != "" && ip == p.IP {
				return p
			}
		}
	}
	return nil
}

func (a *App) selectedNetEntry() (netEntry, bool) {
	entries := a.netEntries()
	if len(entries) == 0 {
		return netEntry{}, false
	}
	idx := clampInt(a.netCursor, 0, len(entries)-1)
	return entries[idx], true
}

func (a *App) updateNetwork(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	entries := a.netEntries()
	// The device list can shrink at any time (Tailscale stopped, uninstalled,
	// or a partial status response), so clamp any stale cursor before use.
	if len(entries) == 0 {
		a.netCursor = 0
	} else {
		a.netCursor = clampInt(a.netCursor, 0, len(entries)-1)
	}
	switch key {
	case "up":
		if len(entries) > 0 {
			a.netCursor = (a.netCursor - 1 + len(entries)) % len(entries)
		}
		return nil
	case "down", "j":
		if len(entries) > 0 {
			a.netCursor = (a.netCursor + 1) % len(entries)
		}
		return nil
	case "home":
		a.netCursor = 0
		return nil
	case "end", "G":
		a.netCursor = maxInt(0, len(entries)-1)
		return nil
	case "c":
		return a.gotoPage(PageCatalog)
	case "a":
		return a.toggleAgent()
	case "g":
		a.openConfirm("Generate Tashnet Network Key",
			"Create a brand-new Tashnet network key? Every other device will need the new key before it can reconnect. The local agent restarts automatically.",
			"new_key")
		return nil
	case "k":
		return a.showKeyDetail()
	case "enter":
		if e, ok := a.selectedNetEntry(); ok {
			a.openNetworkDetail(e)
		}
		return nil
	case "p":
		e, ok := a.selectedNetEntry()
		if !ok {
			return a.setToast("No Tailscale device selected")
		}
		if e.self {
			return a.setToast("Select another device to ping — this row is this machine")
		}
		if !a.snap.Tailscale.Installed {
			return a.setToast("Tailscale is not installed — press c to open the Catalog")
		}
		if !a.demo && !a.snap.Tailscale.Running {
			return a.setToast("Tailscale is not connected")
		}
		host := e.dev.Host
		if a.demo {
			return a.setToast("Demo mode — Tailscale ping is simulated for " + host)
		}
		secs := a.cfg.Network.PingTimeoutSeconds
		if secs <= 0 {
			secs = 5
		}
		ctx := a.ctx
		cmd := func() tea.Msg {
			out, lat, err := tailscale.Ping(ctx, host, time.Duration(secs)*time.Second)
			return pingDoneMsg{host: host, output: out, latency: lat, err: err}
		}
		return tea.Batch(a.setToast("Pinging "+host+"…"), cmd)
	case "s":
		e, ok := a.selectedNetEntry()
		if !ok {
			return a.setToast("No device selected")
		}
		if e.peer == nil {
			name := e.dev.Host
			return a.setToast("No Tashnet agent found on " + name + " — is Tash running there with the same key?")
		}
		if !e.peer.SameNetwork {
			return a.setToast(e.peer.Name + " uses a different Tashnet network key")
		}
		port := e.peer.Port
		if port <= 0 {
			port = a.cfg.Tashnet.Port
		}
		action := fmt.Sprintf("send_msg:%s|%d|%s", e.peer.IP, port, e.peer.Name)
		a.openPrompt("Message "+e.peer.Name, "Type a short message. It is delivered to that device's Tashnet feed over the encrypted tailnet.", "", action)
		return nil
	case "f":
		e, ok := a.selectedNetEntry()
		if !ok {
			return a.setToast("No device selected")
		}
		if e.peer == nil {
			return a.setToast("No Tashnet agent found on " + e.dev.Host)
		}
		if !e.peer.SameNetwork {
			return a.setToast(e.peer.Name + " uses a different Tashnet network key")
		}
		port := e.peer.Port
		if port <= 0 {
			port = a.cfg.Tashnet.Port
		}
		action := fmt.Sprintf("send_file:%s|%d|%s", e.peer.IP, port, e.peer.Name)
		a.openPrompt("Send file to "+e.peer.Name, "Local path of the file to send. It is uploaded to that device's Tashnet inbox (data folder) over the encrypted tailnet.", "", action)
		return nil
	case "l":
		e, ok := a.selectedNetEntry()
		if !ok {
			return a.setToast("No device selected")
		}
		if e.peer == nil {
			return a.setToast("No Tashnet agent found on " + e.dev.Host)
		}
		if !e.peer.SameNetwork {
			return a.setToast(e.peer.Name + " uses a different Tashnet network key")
		}
		if a.demo {
			return a.setToast("Demo mode — Tashnet ping is simulated for " + e.peer.Name)
		}
		port := e.peer.Port
		if port <= 0 {
			port = a.cfg.Tashnet.Port
		}
		action := fmt.Sprintf("tashnet_ping:%s|%d|%s", e.peer.IP, port, e.peer.Name)
		return a.commitPrompt(action, "")
	case "x":
		e, ok := a.selectedNetEntry()
		if !ok {
			return a.setToast("No device selected")
		}
		if e.peer == nil {
			return a.setToast("No Tashnet agent found on " + e.dev.Host)
		}
		if !e.peer.SameNetwork {
			return a.setToast(e.peer.Name + " uses a different Tashnet network key")
		}
		if !e.peer.SSH {
			return a.setToast(e.peer.Name + " does not allow SSH — enable “Allow SSH from peers” in its Settings → Tashnet")
		}
		port := e.peer.Port
		if port <= 0 {
			port = a.cfg.Tashnet.Port
		}
		action := fmt.Sprintf("tashnet_ssh:%s|%d|%s", e.peer.IP, port, e.peer.Name)
		a.openPrompt("SSH to "+e.peer.Name, "Command to run on that device. It runs through the system shell over the encrypted tailnet.", "", action)
		return nil
	}
	return nil
}

func firstDeviceIP(ips []string) string {
	for _, ip := range ips {
		if strings.Contains(ip, ".") {
			return ip
		}
	}
	if len(ips) > 0 {
		return ips[0]
	}
	return "—"
}

func deviceLocationText(d tailscale.Device) string {
	if d.Location == nil {
		return ""
	}
	city, country := d.Location.City, d.Location.Country
	switch {
	case city != "" && country != "":
		return city + ", " + country
	case city != "":
		return city
	case country != "":
		return country
	}
	return ""
}

func (a *App) openNetworkDetail(e netEntry) {
	p := a.palette()
	w := a.overlayInnerWidth(82)
	var lines []string
	addKV := func(label, value string) {
		if value == "" {
			return
		}
		lines = append(lines, boldFG(p.Secondary).Render(padRight(label, 14))+fg(p.Text).Render(a.trunc(value, maxInt(8, w-14))))
	}
	title := "Device — " + e.dev.Host
	if e.self {
		title = "This Device — " + e.dev.Host
	}
	addKV("Hostname", e.dev.Host)
	addKV("Tailscale DNS", e.dev.DNS)
	addKV("IP addresses", strings.Join(e.dev.IPs, ", "))
	addKV("Operating system", e.dev.OS)
	status := "Offline"
	if e.dev.Online {
		status = "Online"
	}
	if e.self {
		status += " (this device)"
	}
	addKV("State", status)
	if e.dev.Relay != "" {
		relay := strings.ToUpper(e.dev.Relay)
		if e.dev.RelayName != "" {
			relay += " — " + e.dev.RelayName
		}
		addKV("DERP relay", relay)
	}
	if e.dev.Location != nil {
		loc := fmt.Sprintf("%.2f, %.2f", e.dev.Location.Lat, e.dev.Location.Lon)
		if t := deviceLocationText(e.dev); t != "" {
			loc = t + "  (" + loc + ")"
		}
		addKV("Location", loc)
		if e.dev.LocationSource != "" {
			addKV("Loc. source", e.dev.LocationSource)
		}
	}
	if e.dev.ExitNode {
		addKV("Exit node", "this device is advertising an exit node")
	} else if e.dev.ExitNodeOption {
		addKV("Exit node", "available / in use")
	}
	if e.dev.RxBytes > 0 || e.dev.TxBytes > 0 {
		addKV("Tailscale I/O", fmt.Sprintf("%s in · %s out", humanBytes(uint64(maxInt64(e.dev.RxBytes, 0))), humanBytes(uint64(maxInt64(e.dev.TxBytes, 0)))))
	}
	if !e.dev.LastSeen.IsZero() && !e.dev.Online {
		addKV("Last seen", e.dev.LastSeen.Format("2006-01-02 15:04:05")+" ("+relTime(e.dev.LastSeen, a.now)+")")
	}
	if len(e.dev.Tags) > 0 {
		addKV("Tags", strings.Join(e.dev.Tags, ", "))
	}
	lines = append(lines, "")
	lines = append(lines, boldFG(p.Primary).Render("TASHNET AGENT"))
	if e.peer == nil {
		lines = append(lines, fg(p.Muted).Render("No Tashnet agent was discovered on this device."))
		lines = append(lines, fg(p.Muted).Render("Install Tash there, use the same network key, and start its agent."))
	} else {
		pr := e.peer
		same := "different network key"
		if pr.SameNetwork {
			same = "same network key — messages and files can be sent"
		}
		addKV("Agent name", pr.Name)
		addKV("Agent address", fmt.Sprintf("%s:%d", pr.IP, pr.Port))
		addKV("Agent version", "Tash "+pr.Version+" on "+pr.OS)
		addKV("Network", pr.NetworkID+" — "+same)
		if pr.LatencyMS > 0 {
			addKV("Handshake", fmt.Sprintf("%d ms", pr.LatencyMS))
		}
		if loc := pr.Location; loc != nil && loc.Valid() && !loc.Zero() {
			addKV("Agent loc.", fmt.Sprintf("%.2f, %.2f %s", loc.Lat, loc.Lon, loc.City))
		} else if pr.SameNetwork {
			addKV("Agent loc.", "hidden by that device")
		}
		if pr.SSH {
			addKV("SSH", "allowed from same-network peers")
		} else {
			addKV("SSH", "disabled (opt-in on that device)")
		}
		if pr.SameNetwork {
			if pf := pr.Performance; pf != nil {
				lines = append(lines, "")
				lines = append(lines, boldFG(p.Primary).Render("PEER PERFORMANCE"))
				cpu := fmt.Sprintf("%.1f%%", pf.CPUPercent)
				if pf.CPUCores > 0 {
					cpu += fmt.Sprintf(" · %d cores", pf.CPUCores)
				}
				addKV("CPU", cpu)
				if pf.CPUModel != "" {
					addKV("CPU model", pf.CPUModel)
				}
				mem := fmt.Sprintf("%.1f%% · %s / %s", pf.MemPercent, humanBytes(pf.MemUsed), humanBytes(pf.MemTotal))
				addKV("Memory", mem)
				if pf.SwapTotal > 0 {
					addKV("Swap", fmt.Sprintf("%s / %s", humanBytes(pf.SwapUsed), humanBytes(pf.SwapTotal)))
				}
				if pf.LoadSupported {
					addKV("Load avg", fmt.Sprintf("%.2f %.2f %.2f", pf.Load1, pf.Load5, pf.Load15))
				}
				if pf.Procs > 0 {
					addKV("Processes", fmt.Sprintf("%d", pf.Procs))
				}
				addKV("Uptime", humanUptime(pf.Uptime))
				if pf.NetRx > 0 || pf.NetTx > 0 {
					addKV("Net total", fmt.Sprintf("%s in · %s out", humanBytes(pf.NetRx), humanBytes(pf.NetTx)))
				}
			}
			if len(pr.Storage) > 0 {
				lines = append(lines, "")
				lines = append(lines, boldFG(p.Primary).Render("PEER STORAGE"))
				for _, d := range pr.Storage {
					mount := d.Mount
					if mount == "" {
						mount = "disk"
					}
					val := fmt.Sprintf("%s / %s (%.0f%%)", humanBytes(d.Used), humanBytes(d.Total), d.Percent)
					addKV(mount, val)
				}
			}
			if pr.NAS != nil {
				lines = append(lines, "")
				lines = append(lines, boldFG(p.Primary).Render("TASHNET NAS"))
				if !pr.NAS.Enabled {
					addKV("NAS", "disabled on that device")
				} else {
					addKV("NAS usage", fmt.Sprintf("%s / %s", humanBytes(uint64(maxInt64(pr.NAS.UsedBytes, 0))), humanBytes(uint64(maxInt64(pr.NAS.QuotaBytes, 0)))))
					addKV("NAS files", fmt.Sprintf("%d files · %d folders", pr.NAS.Files, pr.NAS.Dirs))
					lines = append(lines, fg(p.Muted).Render("Browse or transfer files: open the NAS page and press "+config.KeyLabel(a.cfg.Key("nas_device"))+" to select "+pr.Name+"."))
				}
			} else if pr.Performance == nil {
				lines = append(lines, fg(p.Muted).Render("Remote stats are not available yet — update Tash on that device."))
			}
			lines = append(lines, fg(p.Muted).Render("Remote NAS access: open the NAS page and press "+config.KeyLabel(a.cfg.Key("nas_device"))+" to browse "+pr.Name+"'s shared files."))
		}
	}
	if e.dev.Online && !e.self {
		lines = append(lines, "", fg(p.Muted).Render("Press esc to close. From Network, press p to ping, l for Tashnet ping, x to SSH, s to message or f to send a file."))
	}
	a.openDetail(title, lines)
}

func maxInt64(v, lo int64) int64 {
	if v < lo {
		return lo
	}
	return v
}

func windowAround(cursor, total, visible int) int {
	if visible <= 0 || total <= visible {
		return 0
	}
	start := cursor - visible/2
	if start < 0 {
		start = 0
	}
	if start > total-visible {
		start = total - visible
	}
	return start
}

type netCols struct {
	host, ip, os, relay, status int
}

func netColWidths(inner int) netCols {
	switch {
	case inner >= 78:
		return netCols{host: 16, ip: 15, os: 7, relay: 12, status: 8}
	case inner >= 64:
		return netCols{host: 14, ip: 15, os: 0, relay: 10, status: 8}
	case inner >= 48:
		return netCols{host: 11, ip: 0, os: 0, relay: 0, status: 8}
	default:
		return netCols{host: clampInt(inner-13, 4, 12), ip: 0, os: 0, relay: 0, status: 7}
	}
}

// netRow renders one tailnet device row with aligned columns.
func (a *App) netRow(e netEntry, inner int, selected bool) string {
	p := a.palette()
	cols := netColWidths(inner)
	st := "online"
	label := "online"
	col := p.Good
	if e.self {
		st = "self"
		label = "self"
		col = p.Secondary
	} else if !e.dev.Online {
		st = "offline"
		label = "offline"
		col = p.Bad
	}

	dot := a.sym("●", "*")
	if st == "offline" {
		dot = a.sym("○", "o")
	} else if st == "self" {
		dot = a.sym("◉", "@")
	}
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	hostPlain := padRight(a.trunc(e.dev.Host, cols.host), cols.host)
	ipPlain := padRight(a.trunc(firstDeviceIP(e.dev.IPs), cols.ip), cols.ip)
	osPlain := padRight(a.trunc(strings.ToUpper(e.dev.OS), cols.os), cols.os)
	relay := e.dev.RelayName
	if relay == "" {
		relay = strings.ToUpper(e.dev.Relay)
	}
	if relay == "" {
		relay = "—"
	}
	relayPlain := padRight(a.trunc(relay, cols.relay), cols.relay)
	labelPlain := padRight(label, cols.status)

	plainLeft := pointer + dot + " " + hostPlain + " "
	dispLeft := fg(p.Faint).Render(pointer) + fg(col).Render(dot) + " " + boldFG(p.Text).Render(hostPlain) + " "
	extra := ""
	if cols.ip > 0 {
		plainLeft += ipPlain + " "
		dispLeft += fg(p.Text).Render(ipPlain) + " "
	}
	if cols.os > 0 {
		plainLeft += osPlain + " "
		dispLeft += fg(p.Muted).Render(osPlain) + " "
	}
	if cols.relay > 0 {
		plainLeft += relayPlain + " "
		dispLeft += fg(p.Muted).Render(relayPlain) + " "
	}
	if cols.ip == 0 {
		// Compact layout: put IP and relay in the remaining space.
		extra = firstDeviceIP(e.dev.IPs)
		if r := e.dev.RelayName; r != "" {
			extra += " · " + r
		}
		if e.dev.Online && !e.self && e.peer != nil {
			extra += " · Tash"
		}
		maxExtra := inner - ansi.StringWidth(plainLeft) - cols.status - 2
		if maxExtra > 3 {
			extra = a.trunc(extra, maxExtra)
			plainLeft += fg(p.Muted).Render(extra) + " "
			extra = padRight(extra, maxExtra+1)
			_ = extra
		} else {
			plainLeft = padRight(plainLeft, max(0, inner-cols.status))
		}
	}
	statusPlain := labelPlain
	statusDisp := boldFG(col).Render(labelPlain)
	if cols.ip == 0 {
		// plainLeft display already includes extra; compute width for gap
		// using the plain version with exactly the same content.
		plainBase := pointer + dot + " " + hostPlain + " "
		maxExtra := inner - ansi.StringWidth(plainBase) - cols.status - 2
		if maxExtra > 3 {
			plainBase += padRight(a.trunc(extraSource(e), maxExtra), maxExtra) + " "
		}
		plainLeft = plainBase
		if selected {
			_ = extra
		}
	}
	gap := inner - ansi.StringWidth(plainLeft) - cols.status
	if gap < 0 {
		gap = 0
	}
	// Compact rows include the extra text in dispLeft as well.
	dispWithExtra := dispLeft
	if cols.ip == 0 {
		plainBase := pointer + dot + " " + hostPlain + " "
		maxExtra := inner - ansi.StringWidth(plainBase) - cols.status - 2
		if maxExtra > 3 {
			dispWithExtra = fg(p.Faint).Render(pointer) + fg(col).Render(dot) + " " + boldFG(p.Text).Render(hostPlain) + " " +
				fg(p.Muted).Render(padRight(a.trunc(extraSource(e), maxExtra), maxExtra)) + " "
		}
	}
	plain := plainLeft + strings.Repeat(" ", gap) + statusPlain
	plain = padRight(plain, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	disp := dispWithExtra + strings.Repeat(" ", gap) + statusDisp
	return padRight(disp, inner)
}

func extraSource(e netEntry) string {
	extra := firstDeviceIP(e.dev.IPs)
	if r := e.dev.RelayName; r != "" {
		extra += " · " + r
	}
	if e.dev.Online && !e.self && e.peer != nil {
		extra += " · Tash"
	}
	return extra
}

func (a *App) netTableHeader(inner int) string {
	p := a.palette()
	cols := netColWidths(inner)
	head := "    " + padRight("HOST", cols.host) + " "
	if cols.ip > 0 {
		head += padRight("TAILSCALE IP", cols.ip) + " "
	}
	if cols.os > 0 {
		head += padRight("OS", cols.os) + " "
	}
	if cols.relay > 0 {
		head += padRight("RELAY", cols.relay) + " "
	}
	if cols.ip == 0 {
		extra := "ADDRESS · RELAY"
		head += padRight(a.trunc(extra, maxInt(0, inner-ansi.StringWidth(head)-cols.status-1)), maxInt(0, inner-ansi.StringWidth(head)-cols.status-1)) + " "
	}
	gap := inner - ansi.StringWidth(head) - cols.status
	if gap < 0 {
		gap = 0
	}
	head += strings.Repeat(" ", gap) + padRight("STATE", cols.status)
	return fg(p.Faint).Render(padRight(a.trunc(head, inner), inner))
}

// Network page layout --------------------------------------------------------

func (a *App) viewNetwork(width, height int) []string {
	if width >= 82 {
		rightW := clampInt(width*42/100, 34, 54)
		leftW := width - rightW - 1
		left := a.networkTailscalePanel(leftW, height)
		right := a.networkTashnetPanel(rightW, height)
		return hjoin(1, left, right)
	}
	topH := maxInt(7, height/2)
	if height-topH < 5 {
		topH = height - 5
	}
	left := a.networkTailscalePanel(width, topH)
	right := a.networkTashnetPanel(width, height-topH)
	return vstack(left, right)
}

func (a *App) networkTailscalePanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	st := a.snap.Tailscale
	meta := st.StateLabel()
	entries := a.netEntries()
	if st.Installed && st.Running {
		// Count against the rows actually shown. The old OnlineCount()+1
		// assumed Self was always present and could report "2 of 1 online"
		// (or "1 of 0") for a partial status with a nil Self.
		online := 0
		for _, e := range entries {
			if e.self || e.dev.Online {
				online++
			}
		}
		meta = fmt.Sprintf("%d of %d online", online, len(entries))
	}
	var body []string
	fit := func() []string { return a.box("Tailscale", meta, w, true, fitLines(body, bodyH), bodyH) }
	if !st.Installed {
		body = append(body, a.styleWarn("Tailscale is not installed on this machine."))
		body = append(body, "")
		body = append(body, fg(p.Muted).Render("Tailscale connects your devices into a private encrypted mesh. Tash uses it for device locations, pings and the encrypted tunnels behind Tashnet."))
		body = append(body, "", a.styleAccent("Install: ")+fg(p.Text).Render(a.trunc(tailscale.InstallHint(), maxInt(8, inner-9))))
		body = append(body, "", fg(p.Muted).Render("Press c to open the Catalog and install Tailscale, then run `tailscale up` and sign in."))
		return fit()
	}
	if !st.Running {
		body = append(body, a.statusPill("Not connected", "warn")+"  "+a.styleMuted(st.StateLabel()))
		if st.Err != "" {
			for _, l := range wrapText(st.Err, inner) {
				body = append(body, fg(p.Muted).Render(l))
			}
		}
		body = append(body, "", a.styleText("To connect:"), "  "+fg(p.Secondary).Render("tailscale up"), fg(p.Muted).Render("Sign in through the browser window if prompted, then press r to refresh."))
		if !platformIsWindows() {
			body = append(body, fg(p.Muted).Render("If the daemon is stopped: sudo systemctl start tailscaled"))
		}
		return fit()
	}

	// Connected summary.
	netName := st.Tailnet
	if netName == "" {
		netName = "tailnet"
	}
	headLeft := boldFG(p.Text).Render(a.trunc("Tailnet "+netName, maxInt(8, inner-18)))
	headRight := a.statusPill("Connected", "ok")
	body = append(body, alignLR(headLeft, headRight, inner))
	selfLine := "This machine"
	if st.Self != nil {
		host := st.Self.Host
		if host == "" {
			host = "This machine"
		}
		selfLine = host
		if ip := firstDeviceIP(st.Self.IPs); ip != "—" {
			selfLine += " · " + ip
		}
		if st.Self.RelayName != "" {
			selfLine += " · via " + st.Self.RelayName
		}
		if lt := deviceLocationText(*st.Self); lt != "" {
			selfLine += " · " + lt
		}
	}
	body = append(body, fg(p.Muted).Render(a.trunc(selfLine, inner)))
	for i, h := range st.Health {
		if i >= 1 {
			break
		}
		body = append(body, fg(p.Warn).Render(a.trunc(a.sym("△ ", "! ")+h, inner)))
	}
	body = append(body, "")
	body = append(body, a.netTableHeader(inner))

	if len(entries) == 0 {
		body = append(body, fg(p.Muted).Render("No devices reported yet."))
		return fit()
	}
	listSpace := bodyH - len(body)
	if listSpace < 1 {
		return fit()
	}
	// When everything fits, leave one row at the bottom for a small tip.
	tip := ""
	if listSpace > len(entries)+1 {
		tip = fg(p.Faint).Render(a.trunc(a.txt("p ping · l Tashnet ping · x SSH · enter details · s message · f send file"), inner))
		listSpace--
	}
	cursor := clampInt(a.netCursor, 0, len(entries)-1)
	start := windowAround(cursor, len(entries), listSpace)
	end := minInt(len(entries), start+listSpace)
	for i := start; i < end; i++ {
		body = append(body, a.netRow(entries[i], inner, i == cursor))
	}
	if tip != "" {
		body = append(body, tip)
	}
	return fit()
}

func platformIsWindows() bool {
	return currentGOOS() == "windows"
}

func (a *App) sectionRule(label string, count, inner int) string {
	p := a.palette()
	hz := a.sym("─", "-")
	left := " " + strings.ToUpper(label)
	if count >= 0 {
		left += fmt.Sprintf(" · %d", count)
	}
	left += " "
	lw := ansi.StringWidth(left)
	if lw+2 > inner {
		return fg(p.Faint).Render(hz) + boldFG(p.Secondary).Render(padRight(a.trunc(left, maxInt(0, inner-1)), maxInt(0, inner-1)))
	}
	return fg(p.Faint).Render(hz) + boldFG(p.Secondary).Render(left) + fg(p.Faint).Render(strings.Repeat(hz, inner-lw-2)+hz)
}

func (a *App) networkTashnetPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	tn := a.snap.Tashnet
	meta := "no key"
	switch {
	case tn.KeySet && tn.AgentRunning:
		meta = fmt.Sprintf("agent on · %d peers", len(tn.Peers))
	case tn.KeySet:
		meta = "agent off"
	}
	fit := func(b []string) []string { return a.box("Tashnet", meta, w, true, fitLines(b, bodyH), bodyH) }
	var body []string
	selected, hasSel := a.selectedNetEntry()
	var selectedPeer *tashnet.Peer
	if hasSel {
		selectedPeer = selected.peer
	}

	if !tn.KeySet {
		body = append(body, a.statusPill("No network key", "warn"))
		body = append(body, "")
		for _, l := range wrapText("Create a Tashnet network key to connect your Tash devices directly. Traffic flows through Tailscale's end-to-end encrypted WireGuard tunnels.", inner) {
			body = append(body, fg(p.Muted).Render(l))
		}
		body = append(body, "", "  "+boldFG(p.Secondary).Render("g")+fg(p.Text).Render("  generate a network key"))
		body = append(body, "  "+boldFG(p.Secondary).Render("k")+fg(p.Text).Render("  view key & joining steps"))
		body = append(body, "  "+boldFG(p.Secondary).Render("a")+fg(p.Text).Render("  start / stop the local agent"))
		if tn.Err != "" {
			body = append(body, "", fg(p.Warn).Render(a.trunc(tn.Err, inner)))
		}
		// Still show anything already queued.
		if len(tn.Messages) > 0 {
			body = append(body, "")
			body = append(body, a.sectionRule("MESSAGES", len(tn.Messages), inner))
			for _, l := range a.tashnetMessageLines(tn.Messages, inner, minInt(3, bodyH-len(body)-1)) {
				body = append(body, l)
			}
		}
		return fit(body)
	}

	// Info block.
	agentText := "Agent stopped"
	agentSt := "warn"
	if tn.AgentRunning {
		agentText = "Agent listening"
		if tn.AgentAddr != "" {
			agentText += " on " + tn.AgentAddr
		}
		agentSt = "ok"
	}
	body = append(body, a.statusDot(agentSt)+" "+boldFG(p.Text).Render(agentText))
	body = append(body, fg(p.Muted).Render(a.trunc(a.txt(fmt.Sprintf("Network %s · port %d · key set (k to view)", tn.NetworkID, tn.Port)), inner)))
	if tn.Err != "" {
		body = append(body, fg(p.Warn).Render(a.trunc(a.sym("△ ", "! ")+tn.Err, inner)))
	}
	if !tn.AgentRunning {
		body = append(body, fg(p.Muted).Render(a.trunc("Press a to start the agent so peers can reach Tash here.", inner)))
	}
	same := tn.SameNetworkPeers()
	line := fmt.Sprintf("%d peer(s) on this Tashnet", same)
	if tn.Port > 0 {
		line += fmt.Sprintf(" · %d discovered", len(tn.Peers))
	}
	if !a.cfg.Tashnet.AutoDiscover {
		line = "Peer discovery is off (Settings → Tashnet)"
	}
	body = append(body, fg(p.Muted).Render(a.trunc(a.txt(line), inner)))

	// Split remaining height between peers and messages.
	remaining := bodyH - len(body)
	if remaining < 3 {
		return fit(body)
	}
	body = append(body, "")
	remaining = bodyH - len(body)
	peers := tn.Peers
	msgs := tn.Messages
	// newest messages first
	revMsgs := make([]tashnet.Message, 0, len(msgs))
	for i := len(msgs) - 1; i >= 0 && i >= len(msgs)-4; i-- {
		revMsgs = append(revMsgs, msgs[i])
	}

	// Two section headers plus optional blank separator = overhead.
	overhead := 2
	if len(peers) > 0 && len(revMsgs) > 0 {
		overhead = 3 // blank between sections
	}
	avail := remaining - overhead
	if avail < 0 {
		avail = 0
	}
	peerWant := minInt(len(peers), 5)
	msgWant := minInt(len(revMsgs), 3)
	peerShow, msgShow := 0, 0
	if peerWant+msgWant <= avail {
		peerShow, msgShow = peerWant, msgWant
	} else {
		peerShow = minInt(peerWant, avail/2)
		if peerShow == 0 && peerWant > 0 && avail > 0 {
			peerShow = 1
		}
		msgShow = minInt(msgWant, avail-peerShow)
		left := avail - peerShow - msgShow
		if left > 0 && peerShow < peerWant {
			add := minInt(left, peerWant-peerShow)
			peerShow += add
		}
		if left := avail - peerShow - msgShow; left > 0 && msgShow < msgWant {
			msgShow += minInt(left, msgWant-msgShow)
		}
	}

	if peerShow > 0 || len(peers) == 0 {
		body = append(body, a.sectionRule("PEERS", len(peers), inner))
		if len(peers) == 0 {
			hint := "No Tashnet agents discovered yet. Start Tash on another tailnet device with the same key."
			if !a.cfg.Tashnet.AutoDiscover {
				hint = "Enable Auto discover in Settings → Tashnet to find peers."
			}
			for _, l := range wrapText(a.txt(hint), inner) {
				if len(body) < bodyH {
					body = append(body, fg(p.Muted).Render(l))
				}
			}
		}
		for i := 0; i < peerShow; i++ {
			pr := peers[i]
			isSel := selectedPeer != nil && selectedPeer.IP == pr.IP && selectedPeer.Port == pr.Port
			body = append(body, a.tashnetPeerRow(pr, inner, isSel))
		}
		if len(peers) > peerShow && len(body) < bodyH {
			body = append(body, fg(p.Faint).Render(fmt.Sprintf("+ %d more peers", len(peers)-peerShow)))
		}
	}
	if len(revMsgs) > 0 && msgShow > 0 && len(body) < bodyH {
		if len(body) > 0 {
			// Only add a blank separator if there is room for it and a message.
			if bodyH-len(body) >= msgShow+2 {
				body = append(body, "")
			} else {
				msgShow = maxInt(0, minInt(msgShow, bodyH-len(body)-1))
			}
		}
		if msgShow > 0 && len(body) < bodyH {
			body = append(body, a.sectionRule("MESSAGES", len(msgs), inner))
			lines := a.tashnetMessageLines(revMsgs, inner, msgShow)
			body = append(body, lines...)
		}
	}
	if len(revMsgs) == 0 && len(peers) > 0 && len(body) < bodyH-1 {
		body = append(body, "")
		body = append(body, a.sectionRule("MESSAGES", 0, inner))
		if len(body) < bodyH {
			body = append(body, fg(p.Muted).Render("No messages yet — select a peer and press s."))
		}
	}
	_ = p
	return fit(body)
}

// tashnetPeerRow renders "▸ ● name   latency   address/key note".
func (a *App) tashnetPeerRow(pr tashnet.Peer, inner int, selected bool) string {
	p := a.palette()
	dot := a.sym("●", "*")
	col := p.Good
	if !pr.SameNetwork {
		dot = a.sym("○", "o")
		col = p.Warn
	}
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	name := pr.Name
	if name == "" {
		name = pr.Host
	}
	right := ""
	if pr.SameNetwork {
		right = fmt.Sprintf("%d ms", pr.LatencyMS)
		if pr.OS != "" {
			right += " · " + pr.OS
		}
	} else {
		right = "different key"
	}
	if selected {
		left := pointer + dot + " " + name
		gap := inner - ansi.StringWidth(left) - ansi.StringWidth(right) - 1
		if gap < 1 {
			return a.selectedRow(truncASCII(left+" "+right, inner, !a.cfg.UseUnicode), inner, true, true)
		}
		return a.selectedRow(left+strings.Repeat(" ", gap)+right+" ", inner, true, true)
	}
	nameW := maxInt(5, inner-ansi.StringWidth(right)-8)
	left := fg(p.Accent).Render(pointer) + fg(col).Render(dot) + " " + boldFG(p.Text).Render(padRight(a.trunc(name, nameW), nameW))
	rs := fg(p.Muted).Render(right)
	gap := inner - ansi.StringWidth(left+" ") - ansi.StringWidth(rs) - ansi.StringWidth(pointer) - 2 // pointer and dot accounted in left? compute plain below
	plainLeft := pointer + dot + " " + padRight(a.trunc(name, nameW), nameW)
	gap = inner - ansi.StringWidth(plainLeft) - ansi.StringWidth(right) - 1
	if gap < 1 {
		return padRight(truncASCII(plainLeft+" "+right, inner, !a.cfg.UseUnicode), inner)
	}
	_ = left
	disp := fg(p.Faint).Render(pointer) + fg(col).Render(dot) + " " + boldFG(p.Text).Render(padRight(a.trunc(name, nameW), nameW)) +
		strings.Repeat(" ", gap) + fg(p.Muted).Render(right) + " "
	return padRight(disp, inner)
}

func (a *App) tashnetMessageLines(msgs []tashnet.Message, inner, limit int) []string {
	p := a.palette()
	if limit <= 0 {
		return nil
	}
	if len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	var out []string
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		when := m.At.Local().Format("15:04")
		from := m.From
		if from == "" {
			from = "peer"
		}
		if m.Text == "" {
			continue
		}
		// Sanitize newlines for single-line display.
		text := strings.Join(strings.Fields(m.Text), " ")
		prefix := fg(p.Faint).Render(when) + " " + boldFG(p.Secondary).Render(a.trunc(from, 12)) + fg(p.Faint).Render(" › ")
		prefixW := ansi.StringWidth(when) + 1 + ansi.StringWidth(a.trunc(from, 12)) + 3
		text = a.trunc(text, maxInt(4, inner-prefixW))
		out = append(out, padRight(a.trunc(prefix+fg(p.Text).Render(text), inner), inner))
	}
	return out
}

// keep geo import for location helpers used in future overlays
var _ = geo.Location{}
