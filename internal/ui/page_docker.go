package ui

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/docker"
)

var dockerTabs = []string{"Containers", "Stacks", "Images"}

func (a *App) dockerListLen() int {
	ds := a.snap.Docker
	switch a.dockerTab {
	case 0:
		return len(ds.Containers)
	case 1:
		return len(ds.Stacks)
	case 2:
		return len(ds.Images)
	}
	return 0
}

func (a *App) dockerSelected() (kind string, idx int, ok bool) {
	n := a.dockerListLen()
	if n == 0 {
		return dockerTabs[clampInt(a.dockerTab, 0, 2)], 0, false
	}
	return dockerTabs[clampInt(a.dockerTab, 0, 2)], clampInt(a.dockerCursor, 0, n-1), true
}

func (a *App) updateDocker(key string) tea.Cmd {
	ds := a.snap.Docker
	switch key {
	case "[", "left":
		a.dockerTab = (a.dockerTab + 2) % 3
		a.dockerCursor = 0
		return nil
	case "]", "right", "v":
		a.dockerTab = (a.dockerTab + 1) % 3
		a.dockerCursor = 0
		return nil
	case "up", "k":
		a.dockerCursor = maxInt(0, a.dockerCursor-1)
		return nil
	case "down", "j":
		a.dockerCursor = minInt(maxInt(0, a.dockerListLen()-1), a.dockerCursor+1)
		return nil
	case "home", "g":
		a.dockerCursor = 0
		return nil
	case "end", "G":
		a.dockerCursor = maxInt(0, a.dockerListLen()-1)
		return nil
	case "c":
		return a.gotoPage(PageCatalog)
	case "enter":
		return a.openDockerDetail()
	}
	if !ds.Daemon {
		switch key {
		case "s", "R", "l", "d":
			return a.setToast("Docker daemon is not running")
		}
		return nil
	}
	_, idx, ok := a.dockerSelected()
	if !ok {
		return nil
	}
	ctx := a.ctx
	switch a.dockerTab {
	case 0:
		c := ds.Containers[idx]
		switch key {
		case "s":
			if c.Running {
				id, name := c.ID, c.Name
				return func() tea.Msg {
					res := docker.Stop(ctx, id)
					return actionDoneMsg{what: "Container stopped", target: name, err: errFromResult(res), output: res.Output()}
				}
			}
			id, name := c.ID, c.Name
			return func() tea.Msg {
				res := docker.Start(ctx, id)
				return actionDoneMsg{what: "Container started", target: name, err: errFromResult(res), output: res.Output()}
			}
		case "R":
			id, name := c.ID, c.Name
			return func() tea.Msg {
				res := docker.Restart(ctx, id)
				return actionDoneMsg{what: "Container restarted", target: name, err: errFromResult(res), output: res.Output()}
			}
		case "l":
			id, name := c.ID, c.Name
			return func() tea.Msg {
				res := docker.Logs(ctx, id, 300)
				return logsMsg{title: "Logs — " + name, output: res.Output(), err: errFromResult(res)}
			}
		case "d":
			id, name, image := c.ID, c.Name, c.Image
			a.openConfirm("Remove Container",
				fmt.Sprintf("Force-remove %q (%s)? Named volumes and bind-mounted data in Tash's data folder are kept. You can reinstall the app from the Catalog.", name, image),
				"docker_rm:"+id)
		}
	case 1:
		s := ds.Stacks[idx]
		switch key {
		case "l":
			if s.Config == "" {
				return a.setToast("No compose file path recorded for " + s.Name)
			}
			b, err := os.ReadFile(s.Config)
			if err != nil {
				return a.setToast("Cannot read compose file: " + err.Error())
			}
			a.openDetailStyled("Stack — "+s.Name, append([]string{fgTitle(a, s.Config), ""}, plainLines(string(b))...), false)
		case "s", "R", "d":
			return a.setToast("Manage stacks from the Catalog (press c) or the stack's web UI")
		}
	case 2:
		img := ds.Images[idx]
		switch key {
		case "d":
			id, label := img.ID, img.Repository+":"+img.Tag
			a.openConfirm("Remove Image", fmt.Sprintf("Remove image %s (%s)? Containers using it must be stopped first.", label, img.Size), "docker_rmi:"+id)
		case "s", "R", "l":
			return a.setToast("Images have no start/stop commands — open Containers to manage containers")
		}
	}
	return nil
}

// fgTitle is a tiny helper to label file content in a detail overlay.
func fgTitle(a *App, s string) string { return boldFG(a.palette().Secondary).Render(s) }

func (a *App) dockerSummaryLines(inner int) []string {
	p := a.palette()
	ds := a.snap.Docker
	if !ds.Installed {
		return []string{
			a.styleWarn("Docker is not installed.") + " " + fg(p.Muted).Render("Open the Catalog (press c) to install Docker."),
		}
	}
	if !ds.Daemon {
		return []string{
			a.statusPill("Docker daemon is not running", "err") + fg(p.Muted).Render("  "+a.trunc(ds.Hint(), maxInt(8, inner-34))),
		}
	}
	compose := "Compose unavailable"
	if ds.Compose {
		compose = "Compose " + ds.ComposeVersion + " (" + ds.ComposeMode + ")"
	}
	line1 := boldFG(p.Text).Render("Docker "+a.trunc(ds.Version, 16)) + fg(p.Faint).Render("  ·  ") +
		fg(p.Muted).Render(compose)
	if ds.Context != "" {
		line1 += fg(p.Faint).Render("  ·  ") + fg(p.Muted).Render("context "+ds.Context)
	}
	running, stopped := ds.RunningCount(), len(ds.Containers)-ds.RunningCount()
	line2 := a.statusPill(fmt.Sprintf("%d running", running), "ok") + "  " +
		fg(p.Muted).Render(fmt.Sprintf("%d stopped", stopped)) + fg(p.Faint).Render("  ·  ") +
		fg(p.Muted).Render(plural(len(ds.Stacks), "stack", "stacks")) + fg(p.Faint).Render("  ·  ") +
		fg(p.Muted).Render(plural(len(ds.Images), "image", "images"))
	if !ds.Compose {
		line2 += fg(p.Faint).Render("  ·  ") + fg(p.Warn).Render("Compose v2 missing")
	}
	return []string{a.trunc(line1, inner), a.trunc(line2, inner)}
}

func (a *App) viewDocker(width, height int) []string {
	ds := a.snap.Docker
	body1 := a.dockerSummaryLines(a.boxInnerW(width))
	if height < 22 && len(body1) > 1 {
		// Compact terminals get a one-line summary so the list keeps room.
		body1 = body1[1:]
	}
	summary := a.box("Docker Engine", dockerSummaryMeta(ds), width, false, body1, len(body1))
	restH := height - len(summary)
	if restH < 4 {
		return fitLines(summary, height)
	}
	if !ds.Daemon {
		var body []string
		body = append(body, a.styleMuted("Containers, images and stacks will appear here once the Docker daemon is running."))
		body = append(body, "")
		if ds.Installed {
			body = append(body, a.styleText("Start Docker Desktop (Windows/macOS) or run:")+" "+fg(a.palette().Secondary).Render("sudo systemctl start docker"))
		} else {
			body = append(body, a.styleText("Press ")+boldFG(a.palette().Primary).Render("c")+a.styleText(" to open the Catalog and install Docker."))
			body = append(body, a.styleMuted("The Catalog also installs Tailscale, Pi-hole, Jellyfin and 27 other apps."))
		}
		return append(summary, a.box("Docker", DockerStateLabel(ds), width, true, body, maxInt(1, restH-a.boxChromeH()))...)
	}

	listW := width
	sideW := 0
	if width >= 92 {
		sideW = clampInt(width*34/100, 30, 40)
		listW = width - sideW - 1
	}
	list := a.dockerListPanel(listW, restH)
	if sideW == 0 {
		return append(summary, list...)
	}
	side := a.dockerSidePanel(sideW, restH)
	return append(summary, hjoin(1, list, side)...)
}

// DockerStateLabel is a tiny helper for panel metadata.
func DockerStateLabel(ds docker.Status) string {
	if !ds.Installed {
		return "Not installed"
	}
	if !ds.Daemon {
		return "Daemon down"
	}
	return fmt.Sprintf("%d containers", len(ds.Containers))
}

func dockerSummaryMeta(ds docker.Status) string {
	if !ds.Installed {
		return "not installed"
	}
	if !ds.Daemon {
		return "daemon down"
	}
	if !ds.Compose {
		return "compose missing"
	}
	return fmt.Sprintf("%d/%d up", ds.RunningCount(), len(ds.Containers))
}

func (a *App) dockerListPanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	ds := a.snap.Docker
	meta := fmt.Sprintf("tab %d/3", a.dockerTab+1)
	var body []string

	// Tab bar
	var tabs []string
	for i, name := range dockerTabs {
		count := 0
		switch i {
		case 0:
			count = len(ds.Containers)
		case 1:
			count = len(ds.Stacks)
		case 2:
			count = len(ds.Images)
		}
		label := fmt.Sprintf(" %s %d ", name, count)
		if i == a.dockerTab {
			tabs = append(tabs, bgFg(p.Primary, "#0B0D14").Bold(true).Render(label))
		} else {
			tabs = append(tabs, fg(p.Muted).Render(label))
		}
	}
	tabLine := " " + strings.Join(tabs, fg(p.Faint).Render(" "))
	body = append(body, a.trunc(tabLine, inner))
	body = append(body, fg(p.Faint).Render(strings.Repeat(a.sym("─", "-"), inner)))
	body = append(body, a.dockerTableHeader(inner))

	body = append(body, a.dockerRows(inner, bodyH-len(body))...)
	return a.box("Docker", meta, w, true, body, bodyH)
}

func (a *App) dockerTableHeader(inner int) string {
	p := a.palette()
	var head string
	switch a.dockerTab {
	case 0:
		w := dockerColWidths(inner, true)
		if w.image > 0 {
			head = "    " + padRight("NAME", w.name) + " " + padRight("IMAGE", w.image) + " " + padRight("STATE", w.state)
		} else {
			head = "    " + padRight("NAME", w.name) + " " + padRight("STATE", w.state)
		}
	case 1:
		w := dockerColWidths(inner, false)
		head = "    " + padRight("STACK", w.name) + " " + padRight("STATUS", w.image) + " " + padRight("UP", w.state)
	case 2:
		w := dockerColWidths(inner, false)
		head = "    " + padRight("REPOSITORY", w.name) + " " + padRight("TAG", 12) + " " + padRight("SIZE", 9) + " CREATED"
	}
	if head == "" {
		return fg(p.Faint).Render(strings.Repeat(" ", inner))
	}
	return fg(p.Faint).Render(padRight(a.trunc(head, inner), inner))
}

type dCols struct{ name, image, state int }

func dockerColWidths(inner int, container bool) dCols {
	if container {
		stateW := 9
		if inner >= 62 {
			nameW := clampInt(inner/3, 16, 24)
			imageW := inner - 4 - nameW - 1 - stateW - 1
			if imageW < 8 {
				imageW = 0
			}
			return dCols{name: nameW, image: imageW, state: stateW}
		}
		nameW := maxInt(8, inner-4-stateW-1)
		return dCols{name: nameW, image: 0, state: stateW}
	}
	// Stack/image layouts share name,image,state fields.
	stateW := 7
	nameW := inner/3 + 2
	if nameW < 10 {
		nameW = 10
	}
	imageW := inner - 4 - nameW - 1 - stateW - 1
	if imageW < 6 {
		imageW = 6
	}
	return dCols{name: nameW, image: imageW, state: stateW}
}

func (a *App) dockerRows(inner, listH int) []string {
	if listH < 1 {
		return nil
	}
	p := a.palette()
	ds := a.snap.Docker
	n := a.dockerListLen()
	if n == 0 {
		var msg string
		switch a.dockerTab {
		case 0:
			msg = "No containers yet. Press c to install an app from the Catalog."
		case 1:
			msg = "No Compose stacks found."
		case 2:
			msg = "No images found. Pull or install something first."
		}
		return fitLines([]string{" " + fg(p.Muted).Render(a.trunc(msg, inner-1))}, listH)
	}
	cur := clampInt(a.dockerCursor, 0, n-1)
	start := windowAround(cur, n, listH)
	end := minInt(n, start+listH)
	var out []string
	for i := start; i < end; i++ {
		selected := i == cur
		switch a.dockerTab {
		case 0:
			out = append(out, a.dockerContainerRow(ds.Containers[i], inner, selected))
		case 1:
			out = append(out, a.dockerStackRow(ds.Stacks[i], inner, selected))
		case 2:
			out = append(out, a.dockerImageRow(ds.Images[i], inner, selected))
		}
	}
	return fitLines(out, listH)
}

func containerStateLabel(c docker.Container) string {
	st := strings.ToLower(c.State)
	if st == "" {
		if c.Running {
			st = "running"
		} else {
			st = "exited"
		}
	}
	return st
}

func (a *App) dockerContainerRow(c docker.Container, inner int, selected bool) string {
	p := a.palette()
	w := dockerColWidths(inner, true)
	st := containerStateLabel(c)
	col := a.statusColor(st)
	dot := a.sym("●", "*")
	if !c.Running {
		dot = a.sym("○", "o")
	}
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	name := padRight(a.trunc(c.Name, w.name), w.name)
	state := padRight(a.trunc(st, w.state), w.state)
	if w.image > 0 {
		image := padRight(a.trunc(c.Image, w.image), w.image)
		plain := pointer + dot + " " + name + " " + image + " " + state
		plain = padRight(plain, inner)
		if selected {
			return a.selectedRow(plain, inner, true, true)
		}
		disp := fg(p.Faint).Render(pointer) + fg(col).Render(dot) + " " + boldFG(p.Text).Render(name) + " " +
			fg(p.Muted).Render(image) + " " + boldFG(col).Render(state)
		return padRight(disp, inner)
	}
	plain := padRight(pointer+dot+" "+name+" "+state, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	disp := fg(p.Faint).Render(pointer) + fg(col).Render(dot) + " " + boldFG(p.Text).Render(name) + " " + boldFG(col).Render(state)
	return padRight(disp, inner)
}

func (a *App) dockerStackRow(s docker.Stack, inner int, selected bool) string {
	p := a.palette()
	w := dockerColWidths(inner, false)
	col := a.statusColor(s.Status)
	if strings.HasPrefix(s.Status, "exited") || strings.HasPrefix(s.Status, "stopped") {
		col = p.Bad
	}
	dot := a.sym("●", "*")
	if s.Running == 0 {
		dot = a.sym("○", "o")
	}
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	name := padRight(a.trunc(s.Name, w.name), w.name)
	status := padRight(a.trunc(s.Status, w.image), w.image)
	up := padRight(fmt.Sprintf("%d/%d", s.Running, s.Total), w.state)
	plain := padRight(pointer+dot+" "+name+" "+status+" "+up, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	disp := fg(p.Faint).Render(pointer) + fg(col).Render(dot) + " " + boldFG(p.Text).Render(name) + " " +
		fg(p.Muted).Render(status) + " " + fg(col).Render(up)
	return padRight(disp, inner)
}

func (a *App) dockerImageRow(img docker.Image, inner int, selected bool) string {
	p := a.palette()
	w := dockerColWidths(inner, false)
	pointer := "  "
	if selected {
		pointer = a.sym("▸ ", "> ")
	}
	repoW := w.name
	tagW := 12
	sizeW := 9
	rest := inner - 2 - repoW - 1 - tagW - 1 - sizeW - 1
	if rest < 1 {
		rest = 1
	}
	repo := padRight(a.trunc(img.Repository, repoW), repoW)
	tag := padRight(a.trunc(img.Tag, tagW), tagW)
	size := padRight(a.trunc(img.Size, sizeW), sizeW)
	created := a.trunc(img.Created, rest)
	plain := padRight(pointer+repo+" "+tag+" "+size+" "+created, inner)
	if selected {
		return a.selectedRow(plain, inner, true, true)
	}
	disp := fg(p.Faint).Render(pointer) + boldFG(p.Text).Render(repo) + " " + fg(p.Secondary).Render(tag) + " " +
		fg(p.Muted).Render(size) + " " + fg(p.Muted).Render(created)
	return padRight(disp, inner)
}

func kvBlock(a *App, label, value string, width int) []string {
	labelW := 11
	if width < 34 {
		labelW = 8
	}
	valW := maxInt(6, width-labelW-1)
	rows := wrapText(value, valW)
	if len(rows) == 0 {
		return nil
	}
	var out []string
	for i, r := range rows {
		if i == 0 {
			out = append(out, boldFG(a.palette().Secondary).Render(padRight(label, labelW))+" "+fg(a.palette().Text).Render(r))
		} else {
			out = append(out, strings.Repeat(" ", labelW+1)+fg(a.palette().Text).Render(r))
		}
	}
	return out
}

func (a *App) dockerSidePanel(w, totalH int) []string {
	p := a.palette()
	inner := a.boxInnerW(w)
	bodyH := maxInt(1, totalH-a.boxChromeH())
	ds := a.snap.Docker
	title := "Details"
	meta := ""
	var body []string
	tab, idx, ok := a.dockerSelected()
	if !ok {
		body = append(body, fg(p.Muted).Render("Nothing selected."))
		return a.box(title, meta, w, false, fitLines(body, bodyH), bodyH)
	}
	switch a.dockerTab {
	case 0:
		c := ds.Containers[idx]
		st := containerStateLabel(c)
		title = "Container"
		meta = st
		body = append(body, boldFG(p.Text).Render(a.trunc(c.Name, inner)))
		body = append(body, fg(p.Muted).Render(a.trunc(c.Image, inner)))
		body = append(body, "")
		body = append(body, kvBlock(a, "State", c.Status, inner)...)
		body = append(body, kvBlock(a, "ID", shortID(c.ID), inner)...)
		if c.Project != "" {
			body = append(body, kvBlock(a, "Project", c.Project, inner)...)
		}
		if c.App != "" {
			body = append(body, kvBlock(a, "Catalog app", c.App, inner)...)
		}
		if c.Ports != "" {
			body = append(body, kvBlock(a, "Ports", strings.ReplaceAll(c.Ports, ", ", "\n"), inner)...)
		}
		if c.Created != "" {
			// Trim Go's monotonic zone suffix for readability.
			created := strings.TrimSuffix(c.Created, " +0000 UTC")
			body = append(body, kvBlock(a, "Created", created, inner)...)
		}
		body = append(body, "")
		body = append(body, fg(p.Muted).Render("s start/stop  R restart"))
		body = append(body, fg(p.Muted).Render("l logs  d remove  enter details"))
	case 1:
		s := ds.Stacks[idx]
		title = "Stack"
		meta = s.Status
		body = append(body, boldFG(p.Text).Render(a.trunc(s.Name, inner)))
		body = append(body, "")
		body = append(body, kvBlock(a, "Status", s.Status, inner)...)
		body = append(body, kvBlock(a, "Services", fmt.Sprintf("%d running of %d", s.Running, s.Total), inner)...)
		if s.Managed {
			body = append(body, kvBlock(a, "Managed by", "Tash Catalog (tash.managed=true)", inner)...)
		}
		if s.Config != "" {
			body = append(body, kvBlock(a, "Compose", s.Config, inner)...)
		}
		body = append(body, "")
		body = append(body, fg(p.Muted).Render("l view compose file"))
		body = append(body, fg(p.Muted).Render("enter details"))
	case 2:
		title = tab
		meta = "image"
		body = append(body, kvBlock(a, "Repository", idxLabel(idx, ds.Images), inner)...)
		// replaced below; keep a rich, simple block
		body = body[:0]
		img := ds.Images[idx]
		body = append(body, boldFG(p.Text).Render(a.trunc(img.Repository, inner)))
		body = append(body, fg(p.Secondary).Render(a.trunc(img.Tag, inner)))
		body = append(body, "")
		body = append(body, kvBlock(a, "ID", shortID(img.ID), inner)...)
		body = append(body, kvBlock(a, "Size", img.Size, inner)...)
		body = append(body, kvBlock(a, "Created", img.Created, inner)...)
		if img.Containers != "" {
			body = append(body, kvBlock(a, "Containers", img.Containers, inner)...)
		}
		body = append(body, "")
		body = append(body, fg(p.Muted).Render("d remove image"))
	}
	return a.box(title, meta, w, false, fitLines(body, bodyH), bodyH)
}

func idxLabel(idx int, imgs []docker.Image) string {
	if idx >= 0 && idx < len(imgs) {
		return imgs[idx].Repository + ":" + imgs[idx].Tag
	}
	return ""
}

func (a *App) openDockerDetail() tea.Cmd {
	ds := a.snap.Docker
	tab, idx, ok := a.dockerSelected()
	if !ok {
		return a.setToast("Nothing selected")
	}
	p := a.palette()
	inner := a.overlayInnerWidth(86)
	var lines []string
	addKV := func(label, value string) {
		if value == "" {
			return
		}
		lines = append(lines, boldFG(p.Secondary).Render(padRight(label, 14))+fg(p.Text).Render(a.trunc(value, maxInt(8, inner-14))))
	}
	switch a.dockerTab {
	case 0:
		c := ds.Containers[idx]
		title := "Container — " + c.Name
		addKV("Name", c.Name)
		addKV("Image", c.Image)
		addKV("State", fmt.Sprintf("%s (%s)", containerStateLabel(c), c.Status))
		addKV("ID", c.ID)
		addKV("Created", c.Created)
		if c.Ports != "" {
			addKV("Ports", strings.ReplaceAll(c.Ports, ", ", "\n"))
		}
		addKV("Project", c.Project)
		addKV("Service", c.Service)
		addKV("Catalog app", c.App)
		addKV("Managed", fmt.Sprintf("%v", c.Managed))
		if len(c.Labels) > 0 {
			var keys []string
			for k := range c.Labels {
				keys = append(keys, k)
			}
			sortStrings(keys)
			for _, k := range keys {
				addKV("Label "+a.trunc(k, 20), c.Labels[k])
			}
		}
		lines = append(lines, "", fg(p.Muted).Render("Press l for logs, s to start/stop, R to restart, d to remove, esc to close."))
		a.openDetail(title, lines)
	case 1:
		s := ds.Stacks[idx]
		title := "Stack — " + s.Name
		addKV("Name", s.Name)
		addKV("Status", s.Status)
		addKV("Services", fmt.Sprintf("%d running / %d total", s.Running, s.Total))
		addKV("Managed by Tash", fmt.Sprintf("%v", s.Managed))
		addKV("Compose file", s.Config)
		lines = append(lines, "")
		if s.Config != "" {
			if b, err := os.ReadFile(s.Config); err == nil {
				lines = append(lines, boldFG(p.Primary).Render("Compose file"))
				content := strings.Split(strings.TrimRight(string(b), "\r\n"), "\n")
				for _, l := range content {
					lines = append(lines, fg(p.Text).Render(l))
				}
			} else {
				lines = append(lines, fg(p.Muted).Render("Compose file not readable: "+err.Error()))
			}
		}
		a.openDetail(title, lines)
	case 2:
		img := ds.Images[idx]
		title := "Image — " + img.Repository + ":" + img.Tag
		addKV("Repository", img.Repository)
		addKV("Tag", img.Tag)
		addKV("ID", img.ID)
		addKV("Size", img.Size)
		addKV("Created", img.Created)
		addKV("Containers", img.Containers)
		lines = append(lines, "", fg(p.Muted).Render("Press d to remove this image, esc to close."))
		a.openDetail(title, lines)
	default:
		return a.setToast("Unknown tab " + tab)
	}
	return nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

var _ = ansi.StringWidth
