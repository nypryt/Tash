package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/config"
)

// searchItem is one entry in the global search index.
type searchItem struct {
	kind   string // page, command, setting, app, plugin, container, stack, image, nas, peer
	id     string
	title  string
	detail string
	extra  string // additional searchable text (description, tags, etc.)
	page   Page
	index  int
}

// searchItems builds the live index across every page, setting, app, plugin,
// container, NAS entry and command. Building it on demand keeps results fresh
// after installs, refreshes and config changes.
func (a *App) searchItems() []searchItem {
	var items []searchItem
	for _, n := range a.navItems() {
		items = append(items, searchItem{
			kind:   "page",
			title:  n.Label,
			detail: fmt.Sprintf("Page · press %s", navKeyLabel(n.Num)),
			page:   n.Page,
			extra:  "page open go to",
		})
	}
	for _, c := range paletteCommands {
		items = append(items, searchItem{
			kind:   "command",
			id:     c.ID,
			title:  c.ID,
			detail: "Command · " + c.Summary,
			extra:  c.Summary,
		})
	}
	rows := a.settingItems()
	sel := a.settingSelectableIndices(rows)
	for si, ri := range sel {
		row := rows[ri]
		group := row.group
		if group == "" {
			for i := ri; i >= 0; i-- {
				if rows[i].kind == setSection {
					group = rows[i].label
					break
				}
			}
		}
		items = append(items, searchItem{
			kind:   "setting",
			id:     row.id,
			title:  row.label,
			detail: fmt.Sprintf("Setting · %s · %s", group, row.value),
			extra:  row.desc + " " + row.id,
			page:   PageSettings,
			index:  si,
		})
	}
	if a.catalog != nil {
		for i, app := range a.catalog.Apps {
			items = append(items, searchItem{
				kind:   "app",
				id:     app.ID,
				title:  app.Name,
				detail: fmt.Sprintf("Catalog app · %s · %s", app.Category, app.Tagline),
				extra:  app.Description + " " + strings.Join(app.Tags, " ") + " " + app.ID,
				page:   PageCatalog,
				index:  i,
			})
		}
	}
	for i, st := range a.pluginStatuses() {
		title := st.Name
		if title == "" {
			title = st.ID
		}
		items = append(items, searchItem{
			kind:   "plugin",
			id:     st.ID,
			title:  title,
			detail: "Plugin · " + st.Description,
			extra:  st.ID + " " + st.Description,
			page:   PagePlugins,
			index:  i,
		})
	}
	ds := a.snap.Docker
	for i, c := range ds.Containers {
		items = append(items, searchItem{
			kind:   "container",
			id:     c.ID,
			title:  c.Name,
			detail: "Docker container · " + c.Image,
			extra:  c.Image + " " + c.Status + " " + c.State,
			page:   PageDocker,
			index:  i,
		})
	}
	for i, s := range ds.Stacks {
		items = append(items, searchItem{
			kind:   "stack",
			id:     s.Name,
			title:  s.Name,
			detail: "Docker stack · " + s.Config,
			extra:  s.Config,
			page:   PageDocker,
			index:  i,
		})
	}
	for i, img := range ds.Images {
		items = append(items, searchItem{
			kind:   "image",
			id:     img.ID,
			title:  img.Repository + ":" + img.Tag,
			detail: "Docker image · " + img.Size,
			extra:  img.ID,
			page:   PageDocker,
			index:  i,
		})
	}
	for i, e := range a.nasEntries() {
		kind := "file"
		if e.Dir {
			kind = "folder"
		}
		items = append(items, searchItem{
			kind:   "nas",
			id:     e.Path,
			title:  e.Name,
			detail: "NAS " + kind + " · " + e.Path,
			extra:  e.Path + " nas shared storage",
			page:   PageNAS,
			index:  i,
		})
	}
	for i, p := range a.snap.Tashnet.Peers {
		name := p.Name
		if name == "" {
			name = p.Host
		}
		items = append(items, searchItem{
			kind:   "peer",
			id:     p.AgentID,
			title:  name,
			detail: "Tashnet peer · " + p.IP,
			extra:  p.Host + " " + p.DNS + " " + p.IP + " " + p.OS,
			page:   PageNetwork,
			index:  i,
		})
	}
	return items
}

// searchResults returns the index entries matching the current input. Every
// entry is shown while the query is empty.
func (a *App) searchResults() []searchItem {
	items := a.searchItems()
	q := strings.ToLower(strings.TrimSpace(a.searchInput))
	if q == "" {
		return items
	}
	tokens := strings.Fields(q)
	var out []searchItem
	for _, it := range items {
		hay := strings.ToLower(it.kind + " " + it.title + " " + it.detail + " " + it.extra)
		ok := true
		for _, tok := range tokens {
			if !strings.Contains(hay, tok) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, it)
		}
	}
	return out
}

func (a *App) openSearch() {
	a.overlay = overlaySearch
	a.searchInput = ""
	a.searchCursor = 0
}

func (a *App) updateSearchKey(msg tea.KeyMsg) tea.Cmd {
	results := a.searchResults()
	n := len(results)
	switch msg.Type {
	case tea.KeyEsc:
		a.overlay = overlayNone
		return nil
	case tea.KeyEnter:
		if n == 0 {
			return nil
		}
		item := results[clampInt(a.searchCursor, 0, n-1)]
		a.overlay = overlayNone
		return a.activateSearchItem(item)
	case tea.KeyUp:
		if n > 0 {
			a.searchCursor = (clampInt(a.searchCursor, 0, n-1) - 1 + n) % n
		}
		return nil
	case tea.KeyDown:
		if n > 0 {
			a.searchCursor = (clampInt(a.searchCursor, 0, n-1) + 1) % n
		}
		return nil
	case tea.KeyPgUp:
		a.searchCursor = maxInt(0, a.searchCursor-maxInt(4, 6))
		return nil
	case tea.KeyPgDown:
		a.searchCursor = minInt(maxInt(0, n-1), a.searchCursor+maxInt(4, 6))
		return nil
	}
	if msg.String() == "ctrl+p" {
		if n > 0 {
			a.searchCursor = (clampInt(a.searchCursor, 0, n-1) - 1 + n) % n
		}
		return nil
	}
	if msg.String() == "ctrl+n" {
		if n > 0 {
			a.searchCursor = (clampInt(a.searchCursor, 0, n-1) + 1) % n
		}
		return nil
	}
	if msg.String() == "home" {
		a.searchCursor = 0
		return nil
	}
	if msg.String() == "end" {
		a.searchCursor = maxInt(0, n-1)
		return nil
	}
	a.searchInput, _ = editText(a.searchInput, msg)
	a.searchCursor = 0
	return nil
}

// activateSearchItem navigates to (or opens) the selected search result.
func (a *App) activateSearchItem(it searchItem) tea.Cmd {
	switch it.kind {
	case "page":
		return a.gotoPage(it.page)
	case "command":
		return a.runCommand(it.id)
	case "setting":
		if cmd := a.gotoPage(PageSettings); cmd != nil {
			return cmd
		}
		rows := a.settingItems()
		sel := a.settingSelectableIndices(rows)
		for si, ri := range sel {
			if rows[ri].id == it.id {
				a.settingsCursor = si
				break
			}
		}
		return nil
	case "app":
		if a.catalog != nil {
			if app, ok := a.catalog.Get(it.id); ok {
				if cmd := a.gotoPage(PageCatalog); cmd != nil {
					return cmd
				}
				a.openCatalogDetail(app)
				return nil
			}
		}
		return a.gotoPage(PageCatalog)
	case "plugin":
		a.pluginCursor = it.index
		return a.gotoPage(PagePlugins)
	case "container":
		a.dockerTab = 0
		a.dockerCursor = it.index
		return a.gotoPage(PageDocker)
	case "stack":
		a.dockerTab = 1
		a.dockerCursor = it.index
		return a.gotoPage(PageDocker)
	case "image":
		a.dockerTab = 2
		a.dockerCursor = it.index
		return a.gotoPage(PageDocker)
	case "nas":
		if cmd := a.gotoPage(PageNAS); cmd != nil {
			a.nasCursor = it.index
			return cmd
		}
		a.nasCursor = it.index
		a.clampCursors()
		return nil
	case "peer":
		return a.gotoPage(PageNetwork)
	}
	return nil
}

func (a *App) searchBoxLines(mainW, mainH int) []string {
	p := a.palette()
	w := minInt(88, maxInt(32, mainW-2))
	inner := a.boxInnerW(w)
	items := a.searchResults()
	bodyH := maxInt(6, mainH-a.boxChromeH()-2)
	listH := maxInt(3, bodyH-2)
	if a.searchCursor >= len(items) {
		a.searchCursor = maxInt(0, len(items)-1)
	}
	start := 0
	if len(items) > listH {
		start = windowAround(a.searchCursor, len(items), listH)
	}
	body := make([]string, 0, bodyH)
	body = append(body, a.inputLine(a.searchInput, a.txt("Search pages, settings, apps, plugins, containers, files and commands…"), inner))
	rule := fg(p.Faint).Render(strings.Repeat(a.sym("─", "-"), inner))
	body = append(body, rule)
	if len(items) == 0 {
		body = append(body, padRight(fg(p.Muted).Render(" No matches. Press esc to close."), inner))
		for len(body) < bodyH {
			body = append(body, "")
		}
		return a.box("Global Search", "0 results", w, true, body, bodyH)
	}
	for i := 0; i < listH; i++ {
		idx := start + i
		if idx >= len(items) {
			body = append(body, "")
			continue
		}
		it := items[idx]
		selected := idx == a.searchCursor
		badgeW := 9
		titleW := clampInt(inner/2-6, 12, 30)
		if selected {
			row := fmt.Sprintf(" %s %s %s", padRight(it.kind, badgeW), padRight(it.title, titleW), it.detail)
			body = append(body, a.selectedRow(row, inner, true, true))
		} else {
			badge := fg(p.Accent).Render(padRight(it.kind, badgeW))
			title := boldFG(p.Text).Render(padRight(a.trunc(it.title, titleW), titleW))
			detail := fg(p.Muted).Render(it.detail)
			row := " " + badge + " " + title + " " + detail
			body = append(body, padRight(truncASCII(row, inner, !a.cfg.UseUnicode), inner))
		}
	}
	for len(body) < bodyH {
		body = append(body, "")
	}
	meta := fmt.Sprintf("%d results", len(items))
	if strings.TrimSpace(a.searchInput) != "" {
		meta = fmt.Sprintf("%d of %d", len(items), len(a.searchItems()))
	}
	return a.box("Global Search", meta, w, true, body, bodyH)
}

// Keep config imported for future keyword documentation links.
var _ = config.KeyLabel
