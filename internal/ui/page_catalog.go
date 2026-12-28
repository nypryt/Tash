package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/catalog"
	"tash.dev/tash/internal/platform"
)

func (a *App) catalogResults() []catalog.App {
	if a.catalog == nil {
		return nil
	}
	cat := ""
	cats := a.catalog.Categories()
	if len(cats) > 0 {
		a.catCat = clampInt(a.catCat, 0, len(cats)-1)
		cat = cats[a.catCat]
	}
	return a.catalog.Search(a.catQuery, cat)
}

// catalogAppState reports whether an app is installed and running. In demo
// mode the result can be toggled with pretend installs so the catalog can be
// explored safely.
func (a *App) catalogAppState(app catalog.App) (installed, running bool) {
	if a.demo {
		if v, ok := a.demoInstall[app.ID]; ok {
			return v, v
		}
	}
	return catalog.Installed(app, a.snap.Docker)
}

func (a *App) catalogAppStateText(app catalog.App) (text, status string, installed, running bool) {
	if st, busy := a.installs[app.ID]; busy {
		return strings.ToLower(st.Action) + a.ellipsis(), "warn", false, false
	}
	installed, running = a.catalogAppState(app)
	switch {
	case installed && running:
		return "running", "ok", true, true
	case installed:
		return "stopped", "warn", true, false
	default:
		return "not installed", "muted", false, false
	}
}

func (a *App) catalogSelected() (catalog.App, bool) {
	results := a.catalogResults()
	if len(results) == 0 {
		return catalog.App{}, false
	}
	return results[clampInt(a.catCursor, 0, len(results)-1)], true
}

func (a *App) cycleCatalogCategory(dir int) {
	if a.catalog == nil {
		return
	}
	cats := a.catalog.Categories()
	if len(cats) == 0 {
		return
	}
	a.catCat = (clampInt(a.catCat, 0, len(cats)-1) + dir + len(cats)) % len(cats)
	a.catCursor = 0
}

func (a *App) updateCatalog(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	results := a.catalogResults()
	n := len(results)
	switch key {
	case "up", "k":
		a.catCursor = maxInt(0, clampInt(a.catCursor, 0, maxInt(0, n-1))-1)
		return nil
	case "down", "j":
		a.catCursor = minInt(maxInt(0, n-1), clampInt(a.catCursor, 0, maxInt(0, n-1))+1)
		return nil
	case "home", "g":
		a.catCursor = 0
		return nil
	case "end", "G":
		a.catCursor = maxInt(0, n-1)
		return nil
	case "pgup":
		a.catCursor = maxInt(0, a.catCursor-maxInt(4, a.contentHeight()/2))
		return nil
	case "pgdown":
		a.catCursor = minInt(maxInt(0, n-1), a.catCursor+maxInt(4, a.contentHeight()/2))
		return nil
	case a.cfg.Key("catalog_search"), "/":
		a.openPrompt("Search Catalog", "Type part of an app name, tagline, tag or description. Leave empty to show every app.", a.catQuery, "catalog_search")
		return nil
	case "right", "l", "c", "]":
		a.cycleCatalogCategory(1)
		return nil
	case "left", "h", "C", "[":
		a.cycleCatalogCategory(-1)
		return nil
	}
	if n == 0 {
		if key == "i" || key == "u" || key == "o" || key == "enter" {
			return a.setToast("No app selected — adjust the search or category filter")
		}
		return nil
	}
	a.catCursor = clampInt(a.catCursor, 0, n-1)
	app := results[a.catCursor]
	switch key {
	case "enter":
		a.openCatalogDetail(app)
		return nil
	case "i":
		return a.startInstall(app)
	case "u":
		return a.startUninstallPrompt(app)
	case "o":
		return a.openCatalogTarget(app)
	}
	return nil
}

func (a *App) openCatalogTarget(app catalog.App) tea.Cmd {
	installed, running := a.catalogAppState(app)
	web := app.WebURL()
	if installed && running && web != "" {
		return a.openTarget(web)
	}
	if app.Homepage != "" {
		return a.openTarget(app.Homepage)
	}
	if installed && web != "" {
		return a.openTarget(web)
	}
	return a.setToast("No web UI or homepage listed for " + app.Name)
}

// startUninstallPrompt asks for confirmation before removing an app.
func (a *App) startUninstallPrompt(app catalog.App) tea.Cmd {
	if _, busy := a.installs[app.ID]; busy {
		return a.setToast(app.Name + " is already being changed")
	}
	installed, _ := a.catalogAppState(app)
	if !installed {
		return a.setToast(app.Name + " is not installed")
	}
	body := fmt.Sprintf("Remove %s from this machine? Containers and the generated Compose file are removed, but app data under %s is kept.", app.Name, filepath.Join(a.cfg.DataDir(), app.ID))
	if app.IsSystem() {
		body = fmt.Sprintf("Run the %s uninstall plan for %s? The system package manager may ask for confirmation in the terminal.", runtime.GOOS, app.Name)
	}
	a.openConfirm("Uninstall "+app.Name, body, "uninstall:"+app.ID)
	return nil
}

func (a *App) startInstall(app catalog.App) tea.Cmd {
	if _, busy := a.installs[app.ID]; busy {
		return a.setToast(app.Name + " is already being changed")
	}
	if installed, _ := a.catalogAppState(app); installed {
		return a.setToast(app.Name + " is already installed — press u to uninstall")
	}
	if a.demo {
		a.installs[app.ID] = installState{Action: "Installing"}
		id := app.ID
		return tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg {
			return installDoneMsg{appID: id, action: "install", log: "(simulated in demo mode)"}
		})
	}
	if app.IsDocker() {
		if !a.snap.Docker.Installed {
			return a.setToast("Docker is required — install Docker from Essentials first")
		}
		if !a.snap.Docker.Daemon {
			return a.setToast("Docker daemon is not running — start Docker, then press r")
		}
		if !a.snap.Docker.Compose {
			return a.setToast("Docker Compose v2 is required — install the Compose plugin first")
		}
		installer := catalog.NewInstaller(a.cfg)
		for _, conflict := range installer.CheckPortsDetailed(app) {
			if conflict.Detected {
				return a.setToast(conflict.String() + " — stop what uses it first")
			}
		}
		ctx := a.ctx
		id := app.ID
		a.installs[id] = installState{Action: "Installing"}
		return func() tea.Msg {
			var log strings.Builder
			logf := func(s string) {
				if s = strings.TrimSpace(s); s != "" {
					if log.Len() > 0 && !strings.HasSuffix(log.String(), "\n") {
						log.WriteString("\n")
					}
					log.WriteString(s)
					log.WriteString("\n")
				}
			}
			err := installer.InstallDocker(ctx, app, logf)
			return installDoneMsg{appID: id, action: "install", err: err, log: log.String()}
		}
	}
	plan := app.Plan(runtime.GOOS)
	if len(plan) == 0 {
		return a.setToast("No install plan for " + runtime.GOOS + " — visit " + app.Homepage)
	}
	a.installs[app.ID] = installState{Action: "Installing"}
	return a.execSystemPlan(app.ID, "install", plan)
}

func (a *App) startUninstall(app catalog.App) tea.Cmd {
	if _, busy := a.installs[app.ID]; busy {
		return a.setToast(app.Name + " is already being changed")
	}
	if a.demo {
		a.installs[app.ID] = installState{Action: "Removing"}
		id := app.ID
		return tea.Tick(700*time.Millisecond, func(time.Time) tea.Msg {
			return installDoneMsg{appID: id, action: "uninstall", log: "(simulated in demo mode)"}
		})
	}
	if app.IsDocker() {
		if !a.snap.Docker.Installed || !a.snap.Docker.Daemon {
			return a.setToast("Docker is not running — cannot remove " + app.Name)
		}
		installer := catalog.NewInstaller(a.cfg)
		ctx := a.ctx
		id := app.ID
		a.installs[id] = installState{Action: "Removing"}
		return func() tea.Msg {
			var log strings.Builder
			logf := func(s string) {
				if s = strings.TrimSpace(s); s != "" {
					log.WriteString(s)
					log.WriteString("\n")
				}
			}
			err := installer.UninstallDocker(ctx, app, false, logf)
			return installDoneMsg{appID: id, action: "uninstall", err: err, log: log.String()}
		}
	}
	plan := app.UninstallPlan(runtime.GOOS)
	if len(plan) == 0 {
		return a.setToast("No uninstall plan for " + runtime.GOOS + " — remove " + app.Name + " with your package manager")
	}
	a.installs[app.ID] = installState{Action: "Removing"}
	return a.execSystemPlan(app.ID, "uninstall", plan)
}

// execSystemPlan runs an install or uninstall plan in the user's terminal via
// tea.ExecProcess so sudo and UAC prompts work normally.
func (a *App) execSystemPlan(appID, action string, cmds []string) tea.Cmd {
	cmd, cleanup, err := buildPlanCommand(appID, action, cmds)
	if err != nil {
		delete(a.installs, appID)
		return a.setToast("Could not start the " + action + " plan: " + err.Error())
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if cleanup != nil {
			cleanup()
		}
		if err != nil {
			err = fmt.Errorf("%s plan failed: %w", action, err)
		}
		return installDoneMsg{appID: appID, action: action, system: true, err: err}
	})
}

// buildPlanCommand writes the plan to a temporary shell script and returns
// the command that runs it in the foreground.
func buildPlanCommand(appID, action string, cmds []string) (*exec.Cmd, func(), error) {
	var lines []string
	for _, c := range cmds {
		if s := strings.TrimSpace(c); s != "" {
			lines = append(lines, s)
		}
	}
	if len(lines) == 0 {
		return nil, nil, fmt.Errorf("empty plan")
	}
	dir, err := platform.CacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	base := fmt.Sprintf("tash-%s-%s-%d", platform.SafeName(appID), platform.SafeName(action), time.Now().UnixNano())
	var cmd *exec.Cmd
	var script string
	if runtime.GOOS == "windows" {
		ps := os.Getenv("TASH_PWSH")
		if ps == "" {
			ps = platform.Which("pwsh", "powershell.exe", "powershell")
		}
		if ps != "" {
			script = filepath.Join(dir, base+".ps1")
			var sb strings.Builder
			sb.WriteString("$ErrorActionPreference = 'Stop'\n")
			for _, l := range lines {
				sb.WriteString(l)
				sb.WriteString("\nif ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }\n")
			}
			if err := os.WriteFile(script, []byte(sb.String()), 0o700); err != nil {
				return nil, nil, err
			}
			cmd = exec.Command(ps, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script)
		} else {
			script = filepath.Join(dir, base+".cmd")
			var sb strings.Builder
			sb.WriteString("@echo off\r\n")
			for _, l := range lines {
				sb.WriteString(l)
				sb.WriteString("\r\nif errorlevel 1 exit /b %errorlevel%\r\n")
			}
			if err := os.WriteFile(script, []byte(sb.String()), 0o700); err != nil {
				return nil, nil, err
			}
			cmd = exec.Command("cmd.exe", "/c", script)
		}
	} else {
		script = filepath.Join(dir, base+".sh")
		var sb strings.Builder
		sb.WriteString("#!/bin/sh\nset -e\n")
		for _, l := range lines {
			sb.WriteString(l)
			sb.WriteString("\n")
		}
		if err := os.WriteFile(script, []byte(sb.String()), 0o700); err != nil {
			return nil, nil, err
		}
		sh := "/bin/sh"
		if !platform.Exists(sh) {
			sh = "sh"
		}
		cmd = exec.Command(sh, script)
	}
	cleanup := func() { _ = os.Remove(script) }
	return cmd, cleanup, nil
}

// View -----------------------------------------------------------------------

func (a *App) viewCatalog(width, height int) []string {
	sideW := 0
	listW := width
	if width >= 96 {
		sideW = clampInt(width*36/100, 34, 48)
		listW = width - sideW - 1
	}
	list := a.catalogListPanel(listW, height)
	if sideW == 0 {
		return list
	}
	return hjoin(1, list, a.catalogSidePanel(sideW, height))
}

type catCols struct{ name, tag, cat, state int }

func catalogColWidths(inner int) catCols {
	if inner >= 82 {
		nameW := clampInt(inner/4, 16, 24)
		return catCols{name: nameW, tag: inner - 33 - nameW, cat: 11, state: 13}
	}
	if inner >= 60 {
		nameW := clampInt(inner/4, 14, 20)
		return catCols{name: nameW, tag: inner - 21 - nameW, state: 13}
	}
	if inner >= 46 {
		return catCols{name: inner - 20, state: 13}
	}
	return catCols{name: maxInt(6, inner-6)}
}

func (a *App) catalogCategoryBar(inner int) string {
	p := a.palette()
	if a.catalog == nil || inner < 8 {
		return ""
	}
	cats := a.catalog.Categories()
	if len(cats) == 0 {
		return ""
	}
	active := clampInt(a.catCat, 0, len(cats)-1)
	type chip struct {
		disp string
		w    int
	}
	chips := make([]chip, len(cats))
	for i, c := range cats {
		label := " " + c + " "
		chips[i].w = ansi.StringWidth(label)
		if i == active {
			chips[i].disp = bgFg(p.Primary, "#0B0D14").Bold(true).Render(label)
		} else {
			chips[i].disp = fg(p.Muted).Render(label)
		}
	}
	avail := inner - 1
	start, end := active, active
	used := chips[active].w
	for {
		progressed := false
		if end+1 < len(chips) && used+1+chips[end+1].w <= avail {
			end++
			used += 1 + chips[end].w
			progressed = true
		}
		if start-1 >= 0 && used+1+chips[start-1].w <= avail {
			start--
			used += 1 + chips[start].w
			progressed = true
		}
		if !progressed {
			break
		}
	}
	var parts []string
	for i := start; i <= end; i++ {
		parts = append(parts, chips[i].disp)
	}
	left := " "
	if start > 0 {
		left = fg(p.Faint).Render(a.sym("‹ ", "< "))
	}
	right := ""
	if end < len(chips)-1 {
		right = fg(p.Faint).Render(a.sym(" ›", " >"))
	}
	return hardClip(left+strings.Join(parts, " ")+right, inner)
}

func (a *App) catalogSearchLine(inner int) string {
	p := a.palette()
	var line string
	if strings.TrimSpace(a.catQuery) == "" {
		line = fg(p.Primary).Render(" / ") + fg(p.Muted).Render(truncASCII(a.txt("Search apps by name, tag or description…  press /"), maxInt(4, inner-8), !a.cfg.UseUnicode))
	} else {
		line = boldFG(p.Primary).Render(" / ") + boldFG(p.Text).Render(a.trunc(a.catQuery, maxInt(4, inner-26))) +
			fg(p.Faint).Render(fmt.Sprintf("   %d matches%s esc clears", len(a.catalogResults()), a.sym(" · ", " | ")))
	}
	return padRight(hardClip(line, inner), inner)
}

func (a *App) catalogTableHeader(inner int) string {
	p := a.palette()
	cw := catalogColWidths(inner)
	head := "      " + padRight("APP", cw.name)
	if cw.tag > 0 {
		head += " " + padRight("TAGLINE", cw.tag)
	}
	if cw.cat > 0 {
		head += " " + padRight("CATEGORY", cw.cat)
	}
	if cw.state > 0 {
		head += " " + padRight("STATE", cw.state)
	}
	return fg(p.Faint).Render(padRight(a.trunc(head, inner), inner))
}

func (a *App) catalogRow(app catalog.App, inner int, selected bool) string {
	p := a.palette()
	cw := catalogColWidths(inner)
	stateText, st, _, _ := a.catalogAppStateText(app)
	dot := a.sym("●", "*")
	if st != "ok" {
		dot = a.sym("○", "o")
	}
	busy := ""
	if ist, ok := a.installs[app.ID]; ok {
		dot = a.spinner()
		busy = string(ist.Action)
	}
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	icon := app.Icon
	if !a.cfg.UseUnicode || icon == "" {
		icon = "*"
	}
	icon = a.trunc(icon, 1)
	name := padRight(a.trunc(app.Name, cw.name), cw.name)

	var plain strings.Builder
	plain.WriteString(pointer)
	plain.WriteString(dot)
	plain.WriteString(" ")
	plain.WriteString(icon)
	plain.WriteString(" ")
	plain.WriteString(name)
	var tag, cat, state string
	if cw.tag > 0 {
		tag = padRight(a.trunc(app.Tagline, cw.tag), cw.tag)
		plain.WriteString(" ")
		plain.WriteString(tag)
	}
	if cw.cat > 0 {
		cat = padRight(a.trunc(app.Category, cw.cat), cw.cat)
		plain.WriteString(" ")
		plain.WriteString(cat)
	}
	if cw.state > 0 {
		state = padRight(a.trunc(stateText, cw.state), cw.state)
		plain.WriteString(" ")
		plain.WriteString(state)
	}
	plainStr := padRight(plain.String(), inner)
	if selected {
		return a.selectedRow(plainStr, inner, true, true)
	}
	col := a.statusColor(st)
	dotDisp := fg(col).Render(dot)
	if busy != "" {
		dotDisp = boldFG(p.Warn).Render(dot)
	}
	disp := fg(p.Faint).Render(pointer) + dotDisp + " " + fg(p.Accent).Render(icon) + " " + boldFG(p.Text).Render(name)
	if cw.tag > 0 {
		disp += " " + fg(p.Muted).Render(tag)
	}
	if cw.cat > 0 {
		disp += " " + fg(p.Secondary).Render(cat)
	}
	if cw.state > 0 {
		stateCol := col
		if busy != "" {
			stateCol = p.Warn
		}
		disp += " " + boldFG(stateCol).Render(state)
	}
	return padRight(hardClip(disp, inner), inner)
}

func (a *App) catalogListPanel(w, totalH int) []string {
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	results := a.catalogResults()
	meta := ""
	if a.catalog != nil {
		meta = fmt.Sprintf("%d of %d apps", len(results), len(a.catalog.Apps))
	}
	faint := fg(a.palette().Faint)
	prefix := []string{a.catalogSearchLine(inner)}
	if bodyH >= 6 {
		prefix = append(prefix, a.catalogCategoryBar(inner))
	}
	if bodyH >= 4 {
		prefix = append(prefix, faint.Render(strings.Repeat(a.sym("─", "-"), inner)))
	}
	if bodyH >= 5 {
		prefix = append(prefix, a.catalogTableHeader(inner))
	}
	if len(prefix) > bodyH {
		prefix = prefix[:bodyH]
	}
	body := append([]string{}, prefix...)
	rowsH := bodyH - len(body)
	if rowsH > 0 {
		if len(results) == 0 {
			body = append(body, " "+fg(a.palette().Muted).Render(a.trunc("No apps match the current search and category.", inner-1)))
			if rowsH > 1 {
				body = append(body, " "+fg(a.palette().Faint).Render(a.trunc("Press / to change the search, or c to switch category.", inner-1)))
			}
		} else {
			cur := clampInt(a.catCursor, 0, len(results)-1)
			start := windowAround(cur, len(results), rowsH)
			end := minInt(len(results), start+rowsH)
			for i := start; i < end; i++ {
				body = append(body, a.catalogRow(results[i], inner, i == cur))
			}
		}
	}
	return a.box("Catalog", meta, w, true, fitLines(body, bodyH), bodyH)
}

func appKindLabel(app catalog.App) string {
	if app.IsSystem() {
		return "System package (" + runtime.GOOS + ")"
	}
	return "Docker Compose app"
}

func (a *App) catalogSidePanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	app, ok := a.catalogSelected()
	if !ok {
		body := []string{"", " " + fg(p.Muted).Render("Select an app to see its details."), "", " " + fg(p.Faint).Render("Press / to search or c to change category.")}
		return a.box("App Details", "", w, false, fitLines(body, bodyH), bodyH)
	}
	stateText, st, installed, running := a.catalogAppStateText(app)
	var body []string
	icon := app.Icon
	if !a.cfg.UseUnicode || icon == "" {
		icon = "*"
	}
	body = append(body, boldFG(p.Text).Render(a.trunc(icon+" "+app.Name, inner)))
	for _, l := range wrapText(app.Tagline, inner) {
		body = append(body, fg(p.Secondary).Render(l))
	}
	body = append(body, "")
	stateLine := a.statusPill(stateText, st)
	if installed && running && app.WebURL() != "" {
		stateLine += fg(p.Faint).Render("  ·  ") + fg(p.Muted).Render(a.trunc(app.WebURL(), maxInt(6, inner-26)))
	}
	body = append(body, hardClip(stateLine, inner))
	body = append(body, fg(p.Muted).Render(a.trunc(app.Category+"  ·  "+appKindLabel(app), inner)))
	body = append(body, "")
	for _, l := range wrapText(app.Description, inner) {
		body = append(body, fg(p.Text).Render(l))
	}
	if busy, isBusy := a.installs[app.ID]; isBusy {
		body = append(body, "")
		body = append(body, boldFG(p.Warn).Render(a.trunc(a.spinner()+" "+busy.Action+" "+app.Name+a.ellipsis(), inner)))
	}
	if len(app.Ports) > 0 {
		body = append(body, "")
		body = append(body, a.stylePrimary("Ports"))
		for _, port := range app.Ports {
			proto := strings.ToLower(port.Proto)
			if proto == "" {
				proto = "tcp"
			}
			row := fmt.Sprintf("  %s  :%d/%s", a.trunc(port.Label, maxInt(6, inner-18)), port.Port, proto)
			body = append(body, fg(p.Muted).Render(a.trunc(row, inner)))
		}
	}
	if len(app.Notes) > 0 {
		body = append(body, "", a.stylePrimary("Good to know"))
		for _, n := range app.Notes {
			for _, l := range wrapText(a.sym("• ", "- ")+n, inner) {
				body = append(body, fg(p.Muted).Render(l))
			}
		}
	}
	return a.box("App Details", strings.ToUpper(app.Kind), w, false, fitLines(body, bodyH), bodyH)
}

func (a *App) openCatalogDetail(app catalog.App) {
	p := a.palette()
	w := a.overlayInnerWidth(88)
	var lines []string
	add := func(s string) { lines = append(lines, s) }
	para := func(s string) {
		for _, l := range wrapText(s, w) {
			add(fg(p.Text).Render(l))
		}
	}
	section := func(s string) {
		add("")
		add(boldFG(p.Primary).Render(s))
	}
	kv := func(label, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		rows := wrapText(value, maxInt(8, w-16))
		for i, r := range rows {
			if i == 0 {
				add("  " + boldFG(p.Secondary).Render(padRight(label, 12)) + "  " + fg(p.Text).Render(r))
			} else {
				add("  " + strings.Repeat(" ", 14) + fg(p.Text).Render(r))
			}
		}
	}

	add(boldFG(p.Primary).Render(app.Name) + fg(p.Faint).Render("  "+app.ID))
	add(fg(p.Secondary).Render(app.Tagline))
	add("")
	para(app.Description)

	section("DETAILS")
	stateText, _, installed, _ := a.catalogAppStateText(app)
	if inst, busy := a.installs[app.ID]; busy {
		stateText = inst.Action + a.ellipsis()
	}
	kv("State", titleCase(stateText))
	kv("Kind", appKindLabel(app))
	kv("Category", app.Category)
	if len(app.Tags) > 0 {
		kv("Tags", strings.Join(app.Tags, ", "))
	}
	if app.Homepage != "" {
		kv("Homepage", app.Homepage)
	}
	if u := app.WebURL(); u != "" {
		note := u
		if !installed {
			note += "  (available after install)"
		}
		kv("Web UI", note)
	}
	if len(app.Ports) > 0 {
		var ports []string
		for _, port := range app.Ports {
			proto := strings.ToLower(port.Proto)
			if proto == "" {
				proto = "tcp"
			}
			ports = append(ports, fmt.Sprintf("%s  :%d/%s  (%s)", port.Label, port.Port, proto, port.Key))
		}
		kv("Ports", strings.Join(ports, "\n"))
	}
	if len(app.Requires) > 0 {
		kv("Requires", strings.Join(app.Requires, ", "))
	}
	if len(app.Notes) > 0 {
		section("NOTES")
		for _, n := range app.Notes {
			for _, l := range wrapText(a.sym("• ", "- ")+n, w) {
				add(fg(p.Muted).Render(l))
			}
		}
	}
	installer := catalog.NewInstaller(a.cfg)
	if app.IsDocker() {
		section("COMPOSE PREVIEW")
		add(fg(p.Muted).Render("Saved on install to " + installer.ComposePath(app)))
		if preview, err := installer.ComposePreview(app); err != nil {
			add(fg(p.Warn).Render("Could not render preview: " + err.Error()))
		} else {
			add("")
			for _, l := range strings.Split(strings.TrimRight(preview, "\n"), "\n") {
				add(fg(p.Text).Render(a.trunc(l, w)))
			}
		}
	} else {
		section("INSTALL PLAN — " + strings.ToUpper(runtime.GOOS))
		plan := app.Plan(runtime.GOOS)
		if len(plan) == 0 {
			add(fg(p.Warn).Render("  No plan for this platform."))
		} else {
			for _, c := range plan {
				for _, l := range wrapText("$ "+c, w) {
					add(fg(p.Text).Render(l))
				}
			}
		}
		if up := app.UninstallPlan(runtime.GOOS); len(up) > 0 {
			section("UNINSTALL PLAN — " + strings.ToUpper(runtime.GOOS))
			for _, c := range up {
				add(fg(p.Muted).Render(a.trunc("$ "+c, w)))
			}
		}
	}
	add("")
	add(fg(p.Faint).Render("Press i to install, u to uninstall, o to open, esc to close."))
	a.openDetail("App — "+app.Name, lines)
}
