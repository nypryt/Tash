package ui

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/version"
)

func aboutMeta() string {
	return fmt.Sprintf("v%s · %s", version.Version, version.Codename)
}

func (a *App) updateAbout(key string) tea.Cmd {
	switch key {
	case "`":
		a.aboutLogo = !a.aboutLogo
		return nil
	case "esc":
		if a.aboutLogo {
			a.aboutLogo = false
		}
		return nil
	case "o":
		return a.openTarget(version.WebsiteURL)
	case "s":
		return a.openTarget(version.WebsiteSourceURL)
	case "d":
		return a.openTarget(version.DocsURL)
	case "i":
		return a.openTarget(version.IssuesURL)
	case "l":
		a.openLegal()
		return nil
	}
	return nil
}

func logoHash(x, y, t int) uint32 {
	h := uint32(x)*374761393 + uint32(y)*668265263 + uint32(t)*1442695041
	h = (h ^ (h >> 13)) * 1274126177
	return h ^ (h >> 16)
}

// aboutLogoLines renders the full-screen Logo view (toggled with "`" on
// About): a cmatrix-style digital rain of cascading glyph trails in the active
// theme with the TASH wordmark glowing in the middle of the rain.
func (a *App) aboutLogoLines(w, h int) []string {
	if w < 1 || h < 1 {
		return nil
	}
	p := a.palette()
	unicodeArt := []string{
		"████████╗ █████╗ ███████╗██╗  ██╗",
		"╚══██╔══╝██╔══██╗██╔════╝██║  ██║",
		"   ██║   ███████║███████╗███████║",
		"   ██║   ██╔══██║╚════██║██╔══██║",
		"   ██║   ██║  ██║███████║██║  ██║",
		"   ╚═╝   ╚═╝  ╚═╝╚══════╝╚═╝  ╚═╝",
	}
	asciiArt := []string{
		"#####  ###   ####  #   #",
		"  #   #   #  #     #   #",
		"  #   #####  ####  #####",
		"  #   #   #     #  #   #",
		"  #   #   #  ####  #   #",
	}
	art := asciiArt
	if a.cfg.UseUnicode && w >= 40 && h >= len(unicodeArt)+4 {
		art = unicodeArt
	} else if w < len(asciiArt[0])+2 || h < len(art)+3 {
		art = []string{"T A S H"}
	}
	artW := 0
	for _, l := range art {
		if lw := len([]rune(l)); lw > artW {
			artW = lw
		}
	}
	alphabet := []rune("01TASH#%&@$+=<>/\\|01TASH")
	if !a.cfg.UseUnicode {
		alphabet = []rune("01TASH#*+=<>01")
	}
	// Advance the rain on the wall clock in live mode and on the frame counter
	// in demo mode so tests and static renders stay deterministic.
	tick := int64(a.frame) * 2
	if !a.demo {
		tick = a.now.UnixNano() / int64(90*time.Millisecond)
	}
	type column struct {
		head  int
		trail int
	}
	cols := make([]column, w)
	for x := 0; x < w; x++ {
		trail := 6 + int(logoHash(x, 0, 1)%12)
		speed := 1 + int(logoHash(x, 0, 2)%3)
		offset := int(logoHash(x, 0, 3) % uint32(h+trail+4))
		span := h + trail + 4
		head := int((tick*int64(speed)+int64(offset))%int64(span)) - trail
		cols[x] = column{head: head, trail: trail}
	}
	// rain draws a single background cell, shading the trail from the bright
	// leading glyph down to nearly invisible tail characters.
	rain := func(x, y int) string {
		c := cols[x]
		d := c.head - y
		if d < 0 || d > c.trail {
			return " "
		}
		hval := logoHash(x, y, int(tick/3))
		ch := alphabet[int(hval)%len(alphabet)]
		// Glyphs flicker as they fall, changing a few times per head step.
		if d > 0 && int(logoHash(x, y, int(tick/7)))%3 == 0 {
			ch = alphabet[int(logoHash(x, y, int(tick/5)+17))%len(alphabet)]
		}
		switch {
		case d == 0:
			return boldFG(p.Accent).Render(string(ch))
		case d <= 2:
			return boldFG(p.Primary).Render(string(ch))
		case d <= 5:
			return fg(p.Secondary).Render(string(ch))
		case d <= 9:
			return fg(p.Muted).Render(string(ch))
		default:
			return fg(p.Faint).Render(string(ch))
		}
	}
	bgLine := func(y, from, count int) string {
		if count <= 0 {
			return ""
		}
		var sb strings.Builder
		for x := from; x < from+count; x++ {
			sb.WriteString(rain(x, y))
		}
		return sb.String()
	}
	top := maxInt(0, (h-len(art))/2)
	var out []string
	for y := 0; y < h; y++ {
		ai := y - top
		if ai >= 0 && ai < len(art) && len(art[ai]) > 0 {
			row := art[ai]
			aw := len([]rune(row))
			padL := maxInt(0, (w-aw)/2)
			padR := maxInt(0, w-padL-aw)
			from, to := p.Secondary, p.Primary
			if ai%2 == 1 {
				from, to = p.Primary, p.Accent
			}
			logoText := a.gradientText(row, from, to)
			out = append(out, bgLine(y, 0, padL)+logoText+bgLine(y, padL+aw, padR))
			continue
		}
		if y == top+len(art)+1 && h >= top+len(art)+3 {
			label := "` Logo · press ` or esc to close"
			if len([]rune(label)) > w {
				label = "` Logo"
			}
			padL := maxInt(0, (w-len([]rune(label)))/2)
			padR := maxInt(0, w-padL-len([]rune(label)))
			out = append(out, bgLine(y, 0, padL)+fg(p.Muted).Render(label)+bgLine(y, padL+len([]rune(label)), padR))
			continue
		}
		out = append(out, bgLine(y, 0, w))
	}
	return out
}

// aboutBanner returns the ASCII-art wordmark for the About page. Unicode block
// letters are used when the terminal supports them and there is room; the
// plain ASCII fallback keeps the page readable on legacy terminals.
func (a *App) aboutBanner(inner int) []string {
	if a.cfg.UseUnicode && inner >= 39 {
		art := []string{
			"████████╗ █████╗ ███████╗██╗  ██╗",
			"╚══██╔══╝██╔══██╗██╔════╝██║  ██║",
			"   ██║   ███████║███████╗███████║",
			"   ██║   ██╔══██║╚════██║██╔══██║",
			"   ██║   ██║  ██║███████║██║  ██║",
			"   ╚═╝   ╚═╝  ╚═╝╚══════╝╚═╝  ╚═╝",
		}
		p := a.palette()
		out := make([]string, 0, len(art))
		for i, l := range art {
			from, to := p.Secondary, p.Primary
			if i%2 == 1 {
				from, to = p.Primary, p.Accent
			}
			out = append(out, a.gradientText(l, from, to))
		}
		return out
	}
	if inner >= 26 {
		art := []string{
			"#####  ###   ####  #   #",
			"  #   #   #  #     #   #",
			"  #   #####  ####  #####",
			"  #   #   #     #  #   #",
			"  #   #   #  ####  #   #",
		}
		p := a.palette()
		out := make([]string, 0, len(art))
		for i, l := range art {
			from, to := p.Secondary, p.Primary
			if i%2 == 1 {
				from, to = p.Primary, p.Accent
			}
			out = append(out, a.gradientText(l, from, to))
		}
		return out
	}
	return nil
}

func (a *App) aboutLeftLines(inner int) []string {
	p := a.palette()
	wrapW := maxInt(10, inner-4)
	var body []string

	if art := a.aboutBanner(inner); len(art) > 0 {
		pad := "  "
		if inner < 42 {
			pad = " "
		}
		for _, l := range art {
			body = append(body, pad+l)
		}
		body = append(body, "")
	}

	body = append(body, "  "+boldFG(p.Text).Render(version.Short()))
	body = append(body, "  "+fg(p.Accent).Render(version.Tagline))
	for _, l := range wrapText(a.txt(version.Copyright), maxInt(10, inner-4)) {
		body = append(body, "  "+fg(p.Faint).Render(l))
	}
	body = append(body, "")

	intro := "Tash is an all-in-one terminal dashboard for the machines and services behind your network. " +
		"Docker, Tailscale, Tashnet, shared NAS storage, a curated app catalog, custom plugins and a zoomable world map live together " +
		"in one fast, keyboard-driven window on Windows, macOS, Linux and FreeBSD."
	for _, l := range wrapText(intro, wrapW) {
		body = append(body, "  "+fg(p.Muted).Render(l))
	}

	body = append(body, "", a.sectionRule("FEATURES", -1, inner))
	features := [][2]string{
		{"Deck", "your customizable home page with system gauges, Docker, Tailscale, Tashnet and plugin widgets — hide or reorder any card in Settings."},
		{"Tashnet", "encrypted device-to-device messages, file drops and peer discovery secured by a single shared network key."},
		{"Docker", "containers, stacks and images with start, stop, restart, live logs and removal."},
		{"Tailscale", "tailnet devices, online state, DERP relays, latency pings and shared locations."},
		{"Catalog", "42 embedded self-hosted apps with curated Compose templates and native install plans for every OS — works offline."},
		{"NAS", "shared storage: browse, upload, download and manage files on any Tashnet peer, with a configurable space allocation."},
		{"Plugins", "drop-in scripts that return widgets as JSON; create the bundled sample to start your own."},
		{"Device Map", "an offline, zoomable world map with embedded land polygons that plots tailnet devices and DERP relays with no external tiles."},
		{"Settings", "themes and a true-color theme editor, display and disk meters, privacy mode, compact layout, ASCII fallback, module visibility, map tuning and per-card Deck control."},
	}
	for _, f := range features {
		bullet := "  " + fg(p.Primary).Render(a.sym("◆", "*")) + " "
		// 2 leading spaces + glyph + space + name + " — " all share the first line.
		descW := maxInt(10, inner-7-runeLen(f[0]))
		wrapped := wrapText(a.txt(f[1]), descW)
		if len(wrapped) == 0 {
			body = append(body, bullet+boldFG(p.Text).Render(f[0]))
			continue
		}
		body = append(body, bullet+boldFG(p.Text).Render(f[0])+fg(p.Muted).Render(a.txt(" — ")+wrapped[0]))
		for _, l := range wrapped[1:] {
			body = append(body, "    "+fg(p.Muted).Render(l))
		}
	}
	return body
}

func (a *App) aboutInfoLines(inner int) []string {
	p := a.palette()
	wrapW := maxInt(10, inner-14)
	var body []string
	kv := func(label, value string) {
		value = a.txt(value)
		if strings.TrimSpace(value) == "" {
			return
		}
		for i, l := range wrapText(value, wrapW) {
			if i == 0 {
				body = append(body, "  "+boldFG(p.Secondary).Render(padRight(label, 11))+" "+fg(p.Text).Render(l))
			} else {
				body = append(body, "  "+strings.Repeat(" ", 12)+fg(p.Text).Render(l))
			}
		}
	}
	para := func(s string) {
		for _, l := range wrapText(a.txt(s), maxInt(10, inner-2)) {
			body = append(body, " "+fg(p.Muted).Render(l))
		}
	}
	section := func(title string) {
		body = append(body, "", a.sectionRule(title, -1, inner))
	}

	section("BUILD")
	kv("Version", fmt.Sprintf("%s %s (%s)", version.AppName, version.Version, version.Codename))
	kv("Commit", version.Commit)
	kv("Built", version.Date)
	kv("Runtime", fmt.Sprintf("%s · %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH))
	kv("Owner", version.Company)
	kv("Creators", version.CreatorsLine())
	kv("License", version.LicenseName)
	kv("License ID", version.License)
	kv("Terms", "v"+version.TermsVer)
	kv("Config", fmt.Sprintf("schema v%d", version.SchemaVer))

	section("FOLDERS")
	kv("Config", a.configPathForHelp())
	kv("Data", a.cfg.DataDir())
	kv("Plugins", a.cfg.PluginDir())
	kv("NAS", a.cfg.NASDir())

	section("EMBEDDED CONTENT")
	if n := len(a.catalog.Apps); n > 0 {
		compose, system := 0, 0
		cats := map[string]bool{}
		for _, app := range a.catalog.Apps {
			if app.IsDocker() {
				compose++
			} else {
				system++
			}
			if app.Category != "" {
				cats[app.Category] = true
			}
		}
		kv("Catalog", fmt.Sprintf("%s · %d Compose · %d native", plural(n, "app", "apps"), compose, system))
		kv("Categories", fmt.Sprintf("%d · templates embedded, no network fetch", len(cats)))
	} else {
		kv("Catalog", "no catalog data loaded")
	}
	kv("Tashnet", fmt.Sprintf("protocol v%d · default port %d · keys %s…", version.Protocol, tashnet.DefaultPort, tashnet.KeyPrefix))
	kv("Map", "offline world map · embedded land polygons, no tile downloads")

	section("LINKS")
	kv("Website", version.WebsiteURL)
	kv("Source", version.WebsiteSourceURL)
	kv("Repository", version.RepoURL)
	kv("Docs", version.DocsURL)
	kv("Issues", version.IssuesURL)
	body = append(body, "  "+fg(p.Faint).Render(a.trunc(a.txt("o website · s site source · d docs · i issues · l terms · ` Logo"), maxInt(4, inner-2))))

	section("LICENSE & COPYRIGHT")
	body = append(body, "  "+boldFG(p.Text).Render(version.LicenseName+" ("+version.License+")"))
	para("Tash is released under the PolyForm Noncommercial License 1.0.0. The license permits noncommercial use only and includes strict conditions and termination terms; see LICENSE.md for the full text.")
	para("Use of Tash is also subject to the Tash Terms & Conditions (v" + version.TermsVer + "), including the \"as is\" warranty disclaimer and limitation of liability: Nypr Studioz, Opencode and Nypr are not responsible for any damage arising from the installation or use of Tash. Review TERMS.md or run `tash terms`.")
	para("Built with Go and open-source packages including Bubble Tea, Lip Gloss, gopsutil and go-runewidth. Their licenses and trademarks belong to their respective authors.")
	body = append(body, "", "  "+fg(p.Faint).Render(a.txt(version.Copyright)))
	return body
}

func (a *App) viewAbout(width, height int) []string {
	if a.aboutLogo {
		return fitViewLines(a.aboutLogoLines(a.layoutWidth(), maxInt(1, a.height)), width, height)
	}
	meta := a.txt(aboutMeta())
	bodyH := maxInt(1, height-a.boxChromeH())

	if width >= 92 {
		// Leave the left column wide enough to keep the copyright notice on
		// one line even when the sidebar consumes part of the frame.
		leftW := clampInt(width*52/100, 48, 66)
		rightW := width - leftW - 1
		leftInner := a.boxInnerW(leftW)
		rightInner := a.boxInnerW(rightW)
		left := a.box("About", meta, leftW, true,
			fitLines(a.aboutLeftLines(leftInner), bodyH), bodyH)
		right := a.box("Build & Legal", version.License, rightW, false,
			fitLines(a.aboutInfoLines(rightInner), bodyH), bodyH)
		return hjoin(1, left, right)
	}

	inner := a.boxInnerW(width)
	body := a.aboutLeftLines(inner)
	body = append(body, "", a.sectionRule("BUILD, LINKS & LICENSE", -1, inner))
	body = append(body, a.aboutInfoLines(inner)...)
	return a.box("About", meta, width, true, fitLines(body, bodyH), bodyH)
}
