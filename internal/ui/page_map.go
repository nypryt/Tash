package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/tailscale"
)

type mapPoint struct {
	kind      string // self, online, offline, relay
	title     string
	label     string
	lat, lon  float64
	loc       geo.Location
	device    tailscale.Device
	hasDevice bool
	relay     tailscale.Relay
	hasRelay  bool
}

func (a *App) mapPoints() []mapPoint {
	ts := a.snap.Tailscale
	var out []mapPoint
	if ts.Self != nil && ts.Self.Location != nil {
		loc := *ts.Self.Location
		if loc.Valid() && !loc.Zero() {
			host := ts.Self.Host
			if host == "" {
				host = "this device"
			}
			out = append(out, mapPoint{
				kind: "self", title: "This Device — " + host, label: host + " (this)",
				lat: loc.Lat, lon: loc.Lon, loc: loc, device: *ts.Self, hasDevice: true,
			})
		}
	}
	var online, offline []mapPoint
	for i := range ts.Devices {
		d := ts.Devices[i]
		if d.Location == nil {
			continue
		}
		loc := *d.Location
		if !loc.Valid() || loc.Zero() {
			continue
		}
		pt := mapPoint{
			kind: "online", title: "Device — " + d.Host, label: d.Host,
			lat: loc.Lat, lon: loc.Lon, loc: loc, device: d, hasDevice: true,
		}
		if !d.Online {
			pt.kind = "offline"
			offline = append(offline, pt)
		} else {
			online = append(online, pt)
		}
	}
	out = append(out, online...)
	out = append(out, offline...)
	if a.cfg.Map.ShowRelays && a.cfg.Modules.Tailscale {
		seen := map[string]bool{}
		for _, r := range ts.Relays {
			loc := r.Location
			if !loc.Valid() || loc.Zero() {
				continue
			}
			key := r.Code
			if key == "" {
				key = r.Name
			}
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			name := r.Name
			if name == "" {
				name = strings.ToUpper(r.Code)
			}
			out = append(out, mapPoint{
				kind: "relay", title: "DERP Relay — " + name, label: strings.ToUpper(r.Code),
				lat: loc.Lat, lon: loc.Lon, loc: loc, relay: r, hasRelay: true,
			})
		}
	}
	return out
}

func (a *App) mapSelectedPoint() (int, mapPoint, bool) {
	pts := a.mapPoints()
	if len(pts) == 0 || a.mapCursor < 0 || a.mapCursor >= len(pts) {
		return -1, mapPoint{}, false
	}
	return a.mapCursor, pts[a.mapCursor], true
}

func primaryMapPoints(pts []mapPoint) []mapPoint {
	out := make([]mapPoint, 0, len(pts))
	for _, p := range pts {
		if p.kind != "relay" {
			out = append(out, p)
		}
	}
	return out
}

func mapPointSig(pts []mapPoint) string {
	var sb strings.Builder
	for _, p := range pts {
		fmt.Fprintf(&sb, "%s:%.4f:%.4f;", p.kind, p.lat, p.lon)
	}
	return sb.String()
}

// mapFontAspect is the assumed terminal cell height/width ratio the map
// layout and projection are calibrated for.
const mapFontAspect = geo.DefaultFontAspect

func (a *App) mapFitView(pts []mapPoint, w, h int) geo.View {
	var markers []geo.Marker
	for _, p := range pts {
		if p.kind == "relay" {
			continue
		}
		markers = append(markers, geo.Marker{Lat: p.lat, Lon: p.lon})
	}
	v := geo.FitAspect(markers, w, h, mapFontAspect)
	maxZ := 9.0
	switch len(markers) {
	case 0:
		maxZ = 1
	case 1:
		maxZ = 2.4
	case 2:
		maxZ = 4.0
	case 3:
		maxZ = 5.5
	}
	if v.Zoom > maxZ {
		v.Zoom = maxZ
	}
	if v.Zoom < 1 {
		v.Zoom = 1
	}
	return v
}

func (a *App) mapSideWidth(mainW int) int {
	if mainW >= 92 {
		return clampInt(mainW*30/100, 28, 38)
	}
	return 0
}

// mapCellDims returns the map drawing area for the current terminal size.
func (a *App) mapCellDims(mainW, mainH int) (int, int) {
	w, h := mainW, mainH
	if sideW := a.mapSideWidth(mainW); sideW > 0 {
		w = mainW - sideW - 1
	} else if mainW >= 60 && mainH >= 22 {
		h = mainH - 7
	}
	return a.boxInnerW(w), h - a.boxChromeH()
}

func (a *App) ensureMapView(w, h int) {
	if w < 4 {
		w = 4
	}
	if h < 3 {
		h = 3
	}
	prim := primaryMapPoints(a.mapPoints())
	sig := mapPointSig(prim)
	if !a.mapInit {
		a.mapFitW, a.mapFitH, a.mapSig = w, h, sig
		a.mapInit = true
		if a.cfg.Map.AutoFit {
			a.mapView = a.mapFitView(prim, w, h)
			a.mapManual = false
		} else if a.mapView.Zoom <= 0 {
			a.mapView = geo.View{CenterLat: 15, CenterLon: 0, Zoom: 1}
			a.mapManual = true
		}
		return
	}
	if a.cfg.Map.AutoFit && !a.mapManual && (a.mapFitW != w || a.mapFitH != h || a.mapSig != sig) {
		a.mapView = a.mapFitView(prim, w, h)
		a.mapFitW, a.mapFitH, a.mapSig = w, h, sig
	}
}

func (a *App) updateMap(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	pts := a.mapPoints()
	n := len(pts)
	if a.mapView.Zoom < 1 {
		a.mapView.Zoom = 1
	}
	cellW, cellH := a.mapCellDims(a.contentWidth(), a.contentHeight())
	spanLon, spanLat := a.mapView.Spans(maxInt(4, cellW), maxInt(3, cellH), mapFontAspect)
	pan := func(dLat, dLon float64) tea.Cmd {
		a.mapView.CenterLat = geo.ClampLat(a.mapView.CenterLat + dLat)
		a.mapView.CenterLon = geo.NormalizeLon(a.mapView.CenterLon + dLon)
		a.mapManual = true
		return nil
	}
	zoom := func(factor float64) tea.Cmd {
		z := a.mapView.Zoom * factor
		if z < 1 {
			z = 1
		}
		if z > 16 {
			z = 16
		}
		a.mapView.Zoom = z
		a.mapManual = true
		return nil
	}
	switch key {
	case "up", "k":
		return pan(spanLat*0.10, 0)
	case "down", "j":
		return pan(-spanLat*0.10, 0)
	case "left", "h":
		return pan(0, -spanLon*0.10)
	case "right", "l":
		return pan(0, spanLon*0.10)
	case "K":
		return pan(spanLat*0.25, 0)
	case "J":
		return pan(-spanLat*0.25, 0)
	case "H":
		return pan(0, -spanLon*0.25)
	case "L":
		a.cfg.Map.ShowLabels = !a.cfg.Map.ShowLabels
		state := "hidden"
		if a.cfg.Map.ShowLabels {
			state = "shown"
		}
		return tea.Batch(a.commitConfig(), a.setToast("Map labels "+state))
	case "+", "=":
		return zoom(1.25)
	case "-", "_":
		return zoom(0.8)
	case "a":
		w, h := a.mapCellDims(a.contentWidth(), a.contentHeight())
		w, h = maxInt(4, w), maxInt(3, h)
		prim := primaryMapPoints(pts)
		a.mapView = a.mapFitView(prim, w, h)
		a.mapFitW, a.mapFitH, a.mapSig = w, h, mapPointSig(prim)
		a.mapManual = !a.cfg.Map.AutoFit
		a.mapInit = true
		return a.setToast(fmt.Sprintf("Map fitted to %s", plural(len(prim), "device", "devices")))
	case "g":
		a.cfg.Map.ShowRelays = !a.cfg.Map.ShowRelays
		state := "hidden"
		if a.cfg.Map.ShowRelays {
			state = "shown"
		}
		a.clampCursors()
		return tea.Batch(a.commitConfig(), a.setToast("DERP relays "+state+" on the map"))
	case "n", "p":
		if n == 0 {
			return a.setToast("No map points yet — connect Tailscale to locate devices")
		}
		cur := a.mapCursor
		if cur < 0 || cur >= n {
			if key == "n" {
				cur = 0
			} else {
				cur = n - 1
			}
		} else if key == "n" {
			cur = (cur + 1) % n
		} else {
			cur = (cur - 1 + n) % n
		}
		a.mapCursor = cur
		w, h := a.mapCellDims(a.contentWidth(), a.contentHeight())
		w, h = maxInt(4, w), maxInt(3, h)
		if _, _, ok := geo.ProjectAspect(a.mapView, w, h, mapFontAspect, pts[cur].lat, pts[cur].lon); !ok {
			a.mapView.CenterLat = geo.ClampLat(pts[cur].lat)
			a.mapView.CenterLon = geo.NormalizeLon(pts[cur].lon)
			a.mapManual = true
		}
		return a.setToast("Selected " + a.mapPointTitle(pts[cur]))
	case "enter":
		if _, pt, ok := a.mapSelectedPoint(); ok {
			a.openMapDetail(pt)
		} else {
			return a.setToast("No map point selected — press n to pick one")
		}
	}
	return nil
}

// Rendering -------------------------------------------------------------------

func firstRune(s string, fallback rune) rune {
	for _, r := range s {
		return r
	}
	return fallback
}

func (a *App) mapGlyph(pt mapPoint, selected bool) (glyph, source string) {
	if selected {
		return a.sym("◈", "X"), "selected"
	}
	switch pt.kind {
	case "self":
		return a.sym("◉", "@"), "self"
	case "online":
		return a.sym("●", "*"), "online"
	case "offline":
		return a.sym("○", "o"), "offline"
	case "relay":
		return a.sym("◆", "+"), "relay"
	}
	return a.sym("●", "*"), "online"
}

func (a *App) mapPointKindLabel(pt mapPoint) string {
	switch pt.kind {
	case "self":
		return "This device"
	case "online":
		return "Online device"
	case "offline":
		return "Offline device"
	case "relay":
		return "DERP relay"
	}
	return "Point"
}

func (a *App) mapPointStatus(pt mapPoint) string {
	switch pt.kind {
	case "offline":
		return "err"
	case "relay":
		return "warn"
	}
	return "ok"
}

func (a *App) mapPointTitle(pt mapPoint) string {
	switch pt.kind {
	case "self":
		if pt.device.Host != "" {
			return pt.device.Host + " (this device)"
		}
		return pt.label
	case "relay":
		if pt.relay.Name != "" {
			return pt.relay.Name + " DERP relay"
		}
		return strings.ToUpper(pt.label) + " DERP relay"
	}
	return pt.label
}

func (a *App) mapPointSourceText(pt mapPoint) string {
	if pt.hasDevice {
		switch src := pt.device.LocationSource; {
		case strings.HasPrefix(src, "relay:"):
			return "DERP " + strings.ToUpper(strings.TrimPrefix(src, "relay:"))
		case src == "manual":
			return "manual override"
		case src == "tailscale":
			return "Tailscale shared location"
		case src != "":
			return src
		}
		return "Tailscale location"
	}
	if pt.hasRelay {
		if pt.relay.Code != "" {
			return "DERP " + strings.ToUpper(pt.relay.Code)
		}
		return "DERP relay"
	}
	return ""
}

func (a *App) mapPointExtraLine(pt mapPoint) string {
	if pt.hasDevice {
		d := pt.device
		parts := []string{}
		if d.RelayName != "" {
			parts = append(parts, "via "+d.RelayName)
		}
		if ip := firstDeviceIP(d.IPs); ip != "" && ip != "—" {
			parts = append(parts, ip)
		}
		return strings.Join(parts, " · ")
	}
	return ""
}

func (a *App) mapMarkers(pts []mapPoint, w, h int) []geo.Marker {
	type entry struct {
		pt  mapPoint
		m   geo.Marker
		sel bool
	}
	all := make([]entry, 0, len(pts))
	for i, pt := range pts {
		if pt.kind == "relay" && !a.cfg.Map.ShowRelays {
			continue
		}
		isSel := i == a.mapCursor
		glyph, src := a.mapGlyph(pt, isSel)
		m := geo.Marker{Lat: pt.lat, Lon: pt.lon, Glyph: firstRune(glyph, 'o'), Color: src}
		switch {
		case isSel:
			m.Kind = geo.MarkerSelected
		case pt.kind == "self":
			m.Kind = geo.MarkerSelf
		case pt.kind == "online":
			m.Kind = geo.MarkerOnline
		case pt.kind == "offline":
			m.Kind = geo.MarkerOffline
		default:
			m.Kind = geo.MarkerRelay
		}
		all = append(all, entry{pt: pt, m: m, sel: isSel})
	}

	// geo.Render draws every label independently, so two nearby markers would
	// otherwise interleave their names. Place labels here in priority order and
	// skip any that would overlap an existing label or another marker.
	if a.cfg.Map.ShowLabels && len(all) > 0 && w > 4 && h > 0 {
		type pos struct {
			x, y int
			ok   bool
		}
		positions := make([]pos, len(all))
		occupied := map[[2]int]bool{}
		for i := range all {
			x, y, ok := geo.ProjectAspect(a.mapView, w, h, mapFontAspect, all[i].m.Lat, all[i].m.Lon)
			positions[i] = pos{x: x, y: y, ok: ok}
			if ok {
				occupied[[2]int{x, y}] = true
			}
		}
		priority := func(e entry) int {
			switch {
			case e.sel:
				return 0
			case e.pt.kind == "self":
				return 1
			case e.pt.kind == "online":
				return 2
			case e.pt.kind == "offline":
				return 3
			}
			return 4
		}
		order := make([]int, len(all))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool {
			return priority(all[order[i]]) < priority(all[order[j]])
		})
		type rect struct{ x0, x1, y int }
		var claimed []rect
		for _, oi := range order {
			e := all[oi]
			p := positions[oi]
			if !p.ok {
				continue
			}
			// Relay codes are only labelled when zoomed in or selected; at
			// world zoom they crowd out the device names.
			if e.pt.kind == "relay" && !e.sel && a.mapView.Zoom < 2.2 {
				continue
			}
			label := e.pt.label
			if e.pt.kind == "self" && e.pt.device.Host != "" {
				label = e.pt.device.Host
			}
			if e.sel {
				label = a.sym("▸", ">") + label
			} else if e.pt.kind == "relay" {
				label = strings.ToUpper(label)
			}
			label = a.trunc(label, 14)
			runes := []rune(" " + label)
			// Mirror geo.Render's placement: right of the marker unless it
			// would overflow the row, in which case place it to the left.
			start := p.x + 2
			if start+len(runes) > w {
				start = p.x - 1 - len(runes)
			}
			if start < 0 {
				runes = runes[:maxInt(0, w-2)]
				start = 2
			}
			if len(runes) == 0 || start+len(runes) > w {
				continue
			}
			end := start + len(runes) - 1
			bad := false
			for _, r := range claimed {
				if r.y == p.y && start <= r.x1+1 && end+1 >= r.x0 {
					bad = true
					break
				}
			}
			if !bad {
				for k := range runes {
					c := [2]int{start + k, p.y}
					if occupied[c] && c != [2]int{p.x, p.y} {
						bad = true
						break
					}
				}
			}
			if bad {
				continue
			}
			claimed = append(claimed, rect{x0: start, x1: end, y: p.y})
			all[oi].m.Label = label
		}
	}

	var normal, selected []geo.Marker
	for _, e := range all {
		if e.sel {
			selected = append(selected, e.m)
		} else {
			normal = append(normal, e.m)
		}
	}
	return append(normal, selected...)
}

func (a *App) mapCellColorFor(c geo.Cell) (string, bool) {
	switch c.Kind {
	case geo.CellLand:
		return a.mapCellColor("land", ""), false
	case geo.CellOcean:
		return a.mapCellColor("", "ocean"), false
	case geo.CellGrid:
		return a.mapCellColor("", "grid"), false
	case geo.CellMarker:
		return a.mapCellColor("marker", c.Color), c.Color == "selected"
	case geo.CellLabel:
		return a.mapCellColor("label", c.Color), c.Color == "selected"
	}
	return a.palette().Muted, false
}

// renderMapGrid turns raw cells into styled terminal lines, grouping runs of
// equal color so the escape sequences stay cheap.
func (a *App) renderMapGrid(grid [][]geo.Cell) []string {
	lines := make([]string, len(grid))
	for y, row := range grid {
		var sb, run strings.Builder
		key := ""
		style := func(k, s string) string {
			if k == "" || strings.TrimSpace(s) == "" {
				return s
			}
			if strings.HasSuffix(k, "|b") {
				return boldFG(strings.TrimSuffix(k, "|b")).Render(s)
			}
			return fg(k).Render(s)
		}
		flush := func() {
			if run.Len() == 0 {
				return
			}
			sb.WriteString(style(key, run.String()))
			run.Reset()
		}
		for _, c := range row {
			col, bold := a.mapCellColorFor(c)
			k := col
			if bold {
				k += "|b"
			}
			if k != key {
				flush()
				key = k
			}
			run.WriteRune(c.R)
		}
		flush()
		lines[y] = sb.String()
	}
	return lines
}

func (a *App) mapMeta(pts []mapPoint) string {
	z := a.mapView.Zoom
	if z < 1 {
		z = 1
	}
	zoom := fmt.Sprintf("%.1f%s", z, a.sym("×", "x"))
	if z >= 9.95 {
		zoom = fmt.Sprintf("%.0f%s", z, a.sym("×", "x"))
	}
	prim := primaryMapPoints(pts)
	parts := []string{"zoom " + zoom, plural(len(prim), "device", "devices")}
	if rel := len(pts) - len(prim); rel > 0 {
		parts = append(parts, fmt.Sprintf("%d relays", rel))
	}
	if a.mapManual {
		parts = append(parts, "manual")
	}
	return strings.Join(parts, " · ")
}

func (a *App) mapPanel(w, totalH int) []string {
	inner := a.boxInnerW(w)
	bodyH := maxInt(3, totalH-a.boxChromeH())
	a.ensureMapView(inner, bodyH)
	pts := a.mapPoints()
	grid := geo.Render(geo.RenderOpts{
		Width:      inner,
		Height:     bodyH,
		View:       a.mapView,
		Markers:    a.mapMarkers(pts, inner, bodyH),
		ShowLabels: a.cfg.Map.ShowLabels,
		ShowGrid:   a.cfg.Map.ShowGrid,
		LandRune:   firstRune(a.sym("█", "#"), '#'),
		OceanRune:  ' ',
		GridRune:   firstRune(a.sym("·", "."), '.'),
		FontAspect: mapFontAspect,
	})
	body := a.renderMapGrid(grid)
	return a.box("Device Map", a.mapMeta(pts), w, true, fitLines(body, bodyH), bodyH)
}

func (a *App) mapListRow(idx int, pt mapPoint, sel, inner int) string {
	p := a.palette()
	selected := idx == sel
	glyph, src := a.mapGlyph(pt, selected)
	col := a.mapCellColor("marker", src)
	right := pt.loc.City
	if pt.kind == "relay" {
		right = "relay"
	} else if right == "" {
		right = pt.loc.Country
	}
	if right == "" {
		right = strings.ToUpper(pt.kind)
	}
	right = a.trunc(right, maxInt(4, inner/3))
	nameW := maxInt(3, inner-4-ansi.StringWidth(right)-1)
	name := padRight(a.trunc(pt.label, nameW), nameW)
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	plain := a.trunc(pointer+glyph+" "+name+" "+right, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	disp := fg(p.Faint).Render(pointer) + fg(col).Render(glyph) + " " + boldFG(p.Text).Render(name) + " " + fg(p.Muted).Render(right)
	return padRight(hardClip(disp, inner), inner)
}

func (a *App) mapSidePanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	pts := a.mapPoints()
	prim := primaryMapPoints(pts)
	meta := plural(len(prim), "device", "devices")
	if rel := len(pts) - len(prim); rel > 0 {
		meta += fmt.Sprintf(" · %d relays", rel)
	}
	if len(pts) == 0 {
		body := []string{" " + a.styleWarn("No located devices yet."), ""}
		for _, l := range wrapText("Locations come from manual overrides, Tailscale shared locations, then the nearest DERP relay. Connect Tailscale and refresh.", maxInt(8, inner-2)) {
			body = append(body, " "+fg(p.Muted).Render(l))
		}
		body = append(body, "", " "+fg(p.Faint).Render(a.txt("Arrows pan · +/- zoom · a fit · L labels")))
		return a.box("Map Points", meta, w, false, fitLines(body, bodyH), bodyH)
	}
	sel := clampInt(a.mapCursor, 0, len(pts)-1)
	pt := pts[sel]

	// Selected detail block, only when there is room for the list too.
	var det []string
	locText := pt.loc.Short()
	det = append(det, a.sectionRule("SELECTED", -1, inner))
	det = append(det, " "+boldFG(p.Text).Render(a.trunc(a.mapPointTitle(pt), maxInt(8, inner-1))))
	kindLine := " " + a.statusPill(a.mapPointKindLabel(pt), a.mapPointStatus(pt))
	if space := inner - ansi.StringWidth(kindLine) - 2; space >= 6 {
		kindLine += fg(p.Muted).Render("  " + a.trunc(locText, space))
	}
	det = append(det, kindLine)
	coord := fmt.Sprintf("%.2f, %.2f", pt.lat, pt.lon)
	if src := a.mapPointSourceText(pt); src != "" {
		coord += " · " + src
	}
	det = append(det, " "+fg(p.Faint).Render(a.trunc(coord, maxInt(4, inner-1))))
	if extra := a.mapPointExtraLine(pt); extra != "" {
		det = append(det, " "+fg(p.Muted).Render(a.trunc(extra, maxInt(4, inner-1))))
	}
	detH := 0
	if bodyH >= 14 {
		detH = len(det)
	}
	listH := bodyH - detH
	var body []string
	start := windowAround(sel, len(pts), listH)
	end := minInt(len(pts), start+listH)
	for i := start; i < end; i++ {
		body = append(body, a.mapListRow(i, pts[i], sel, inner))
	}
	body = fitLines(body, listH)
	body = append(body, det[:detH]...)
	return a.box("Map Points", meta, w, false, body, bodyH)
}

func (a *App) mapBottomPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	pts := a.mapPoints()
	prim := primaryMapPoints(pts)
	meta := plural(len(prim), "device", "devices")
	if rel := len(pts) - len(prim); rel > 0 {
		meta += fmt.Sprintf(" · %d relays", rel)
	}
	var body []string
	if len(pts) == 0 {
		body = append(body, " "+a.styleWarn("No located devices yet."))
		for _, l := range wrapText("Connect Tailscale or set a location override, then refresh.", maxInt(8, inner-2)) {
			body = append(body, " "+fg(p.Muted).Render(l))
		}
		return a.box("Map Points", meta, w, false, fitLines(body, bodyH), bodyH)
	}
	if _, pt, ok := a.mapSelectedPoint(); ok {
		loc := pt.loc.Short()
		line := " " + boldFG(p.Text).Render(a.mapPointTitle(pt)) + fg(p.Muted).Render("  "+loc)
		if src := a.mapPointSourceText(pt); src != "" {
			line += fg(p.Faint).Render("  ·  " + src)
		}
		body = append(body, hardClip(line, inner))
	}
	sel := clampInt(a.mapCursor, 0, len(pts)-1)
	tokens := make([]string, 0, len(pts))
	for i, pt := range pts {
		glyph, src := a.mapGlyph(pt, i == sel)
		tokens = append(tokens, fg(a.mapCellColor("marker", src)).Render(glyph)+" "+fg(p.Text).Render(pt.label))
	}
	line, lineW := "", 0
	maxW := maxInt(8, inner-1)
	for _, tok := range tokens {
		tw := ansi.StringWidth(tok)
		if lineW > 0 && lineW+3+tw > maxW {
			body = append(body, " "+line)
			line, lineW = "", 0
		}
		if lineW > 0 {
			line += fg(p.Faint).Render(" · ")
			lineW += 3
		}
		line += tok
		lineW += tw
	}
	if line != "" {
		body = append(body, " "+line)
	}
	hint := "arrows pan · +/- zoom · a fit · n/p select · g relays · L labels · enter details"
	if len(body) < bodyH {
		body = append(body, " "+fg(p.Faint).Render(a.trunc(a.txt(hint), maxInt(4, inner-1))))
	}
	return a.box("Map Points", meta, w, false, fitLines(body, bodyH), bodyH)
}

func (a *App) viewMap(width, height int) []string {
	if sideW := a.mapSideWidth(width); sideW > 0 {
		mapW := width - sideW - 1
		left := a.mapPanel(mapW, height)
		right := a.mapSidePanel(sideW, height)
		return hjoin(1, left, right)
	}
	if width >= 60 && height >= 22 {
		mapH := height - 7
		out := a.mapPanel(width, mapH)
		out = append(out, a.mapBottomPanel(width, height-mapH)...)
		return out
	}
	return a.mapPanel(width, height)
}

// Detail overlay -------------------------------------------------------------

func (a *App) openMapDetail(pt mapPoint) {
	p := a.palette()
	inner := a.overlayInnerWidth(84)
	wrapW := maxInt(10, inner-16)
	var lines []string
	add := func(s string) { lines = append(lines, s) }
	kv := func(label, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		for i, l := range wrapText(value, wrapW) {
			if i == 0 {
				add("  " + boldFG(p.Secondary).Render(padRight(label, 13)) + " " + fg(p.Text).Render(l))
			} else {
				add("  " + strings.Repeat(" ", 14) + fg(p.Text).Render(l))
			}
		}
	}
	section := func(s string) {
		add("")
		add(boldFG(p.Primary).Render(s))
	}

	glyph, src := a.mapGlyph(pt, false)
	add(fg(a.mapCellColor("marker", src)).Render(glyph) + " " + boldFG(p.Text).Render(a.mapPointTitle(pt)) + fg(p.Faint).Render("   "+a.mapPointKindLabel(pt)))

	section("LOCATION")
	kv("Place", pt.loc.Short())
	kv("Coordinates", fmt.Sprintf("%.4f, %.4f", pt.lat, pt.lon))
	kv("Source", a.mapPointSourceText(pt))
	if pt.hasRelay && pt.kind == "relay" {
		code := strings.ToUpper(pt.relay.Code)
		name := pt.relay.Name
		kv("DERP relay", strings.TrimSpace(code+"  "+name))
	}

	if pt.hasDevice {
		d := pt.device
		section("TAILSCALE DEVICE")
		kv("Host", d.Host)
		kv("DNS name", d.DNS)
		if d.OS != "" {
			kv("OS", titleCase(d.OS))
		}
		if len(d.IPs) > 0 {
			kv("Tailscale IPs", strings.Join(d.IPs, ", "))
		}
		st, label := "ok", "Online"
		switch {
		case pt.kind == "self":
			label = "This device"
		case pt.kind == "offline" || !d.Online:
			st, label = "err", "Offline"
		}
		add("  " + boldFG(p.Secondary).Render(padRight("Status", 13)) + " " + a.statusPill(label, st))
		if d.RelayName != "" || d.Relay != "" {
			relay := d.RelayName
			if d.Relay != "" {
				relay = strings.TrimSpace(relay + " (" + strings.ToUpper(d.Relay) + ")")
			}
			kv("DERP relay", relay)
		}
		if !d.LastSeen.IsZero() && !d.Online {
			kv("Last seen", d.LastSeen.Format("2006-01-02 15:04")+" ("+relTime(d.LastSeen, a.now)+")")
		}
		if d.RxBytes > 0 || d.TxBytes > 0 {
			kv("Tailscale I/O", fmt.Sprintf("%s in · %s out",
				humanBytes(uint64(maxInt64(d.RxBytes, 0))), humanBytes(uint64(maxInt64(d.TxBytes, 0)))))
		}
		if d.ExitNode {
			kv("Exit node", "advertised by this device")
		} else if d.ExitNodeOption {
			kv("Exit node", "available")
		}
		if len(d.Tags) > 0 {
			kv("Tags", strings.Join(d.Tags, ", "))
		}

		section("TASHNET PEER")
		if peer := a.peerForDevice(d); peer != nil {
			if peer.SameNetwork {
				kv("Agent", fmt.Sprintf("on this network · %d ms", peer.LatencyMS))
			} else {
				kv("Agent", "discovered with a different network key")
			}
			addr := peer.IP
			if peer.Port > 0 {
				addr = fmt.Sprintf("%s:%d", peer.IP, peer.Port)
			}
			kv("Address", addr)
			kv("Tash version", peer.Version)
		} else if a.cfg.Modules.Tashnet {
			add("  " + fg(p.Muted).Render("No Tashnet agent discovered on this device."))
		} else {
			add("  " + fg(p.Faint).Render("The Tashnet module is disabled."))
		}
	} else if pt.hasRelay {
		section("DERP RELAY")
		kv("Code", strings.ToUpper(pt.relay.Code))
		kv("Name", pt.relay.Name)
		add("")
		for _, l := range wrapText("DERP relays are Tailscale's encrypted relay servers. They carry traffic when a direct peer-to-peer connection cannot be established and give Tash a fallback location when a device does not share its own.", maxInt(10, inner-2)) {
			add(fg(p.Muted).Render(l))
		}
	}

	add("")
	add(fg(p.Faint).Render(a.txt("esc close · arrows pan the map · +/- zoom · n/p next point")))
	a.openDetail("Map — "+pt.label, lines)
}
