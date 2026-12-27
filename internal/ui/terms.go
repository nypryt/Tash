package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/legal"
	"tash.dev/tash/internal/version"
)

// termsModel is the blocking first-run Terms & Conditions screen. The user
// has to scroll to the end of the embedded terms before they can accept them.
type termsModel struct {
	app     *App
	cfg     config.Config
	cfgPath string
	width   int
	height  int

	lines   []string
	wrapW   int
	offset  int
	readAll bool

	accepted bool
	declined bool
}

func newTermsModel(cfg config.Config, cfgPath string) *termsModel {
	renderer := &App{cfg: cfg}
	m := &termsModel{app: renderer, cfg: cfg, cfgPath: cfgPath, width: 100, height: 32}
	m.reflow()
	return m
}

// reflow wraps the embedded terms text to the current text width.
func (m *termsModel) reflow() {
	w := m.width
	if w <= 0 {
		w = 100
	}
	inner := m.app.boxInnerW(maxInt(1, w-1))
	if inner > 2 {
		inner -= 2
	}
	if inner < 20 {
		inner = maxInt(12, inner)
	}
	if inner == m.wrapW && len(m.lines) > 0 {
		return
	}
	m.wrapW = inner
	text := m.app.txt(legal.Text)
	// Keep paragraph breaks readable while wrapping long lines.
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		raw = strings.TrimRight(raw, " \t\r")
		if strings.TrimSpace(raw) == "" {
			lines = append(lines, "")
			continue
		}
		for _, l := range wrapText(raw, inner) {
			lines = append(lines, l)
		}
	}
	m.lines = lines
}

func (m *termsModel) bodyH() int {
	return maxInt(3, m.height-6) // header + box chrome + footer
}

func (m *termsModel) maxOffset() int {
	return maxInt(0, len(m.lines)-m.bodyH())
}

func (m *termsModel) clampOffset() {
	max := m.maxOffset()
	if m.offset > max {
		m.offset = max
	}
	if m.offset < 0 {
		m.offset = 0
	}
	if m.offset >= max {
		m.readAll = true
	}
}

func (m *termsModel) Init() tea.Cmd { return nil }

func (m *termsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.reflow()
		m.clampOffset()
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			m.declined = true
			return m, tea.Quit
		case "a", "y", "enter":
			if m.offset >= m.maxOffset() {
				m.readAll = true
			}
			if !m.readAll {
				// Nudge the user to read to the end first.
				return m, nil
			}
			m.cfg.AcceptTerms(legal.Version)
			if m.cfgPath != "" {
				_ = os.MkdirAll(filepath.Dir(m.cfgPath), 0o700)
				if err := config.SaveTo(m.cfgPath, m.cfg); err != nil {
					// Keep the screen open; the caller will re-check acceptance.
					m.readAll = false
					return m, nil
				}
			}
			m.accepted = true
			return m, tea.Quit
		case "up", "k":
			m.offset--
		case "down", "j":
			m.offset++
		case "pgup", "b":
			m.offset -= maxInt(1, m.bodyH()-1)
		case "pgdown", " ", "f":
			m.offset += maxInt(1, m.bodyH()-1)
		case "home", "g":
			m.offset = 0
		case "end", "G":
			m.offset = m.maxOffset()
		}
		m.clampOffset()
	}
	return m, nil
}

func (m *termsModel) View() string {
	w, h := m.width, m.height
	if w <= 0 || h <= 0 {
		w, h = 100, 32
	}
	// Leave the terminal's final column empty so Bubble Tea's renderer never
	// writes into the pending-wrap cell (see App.layoutWidth).
	lw := w - 1
	if lw < 1 {
		lw = 1
	}
	m.app.width, m.app.height = w, h
	if w < 48 || h < 14 {
		out := "Tash Terms & Conditions v" + legal.Version + "\n\nPlease enlarge the terminal to read and accept the Terms."
		lines := make([]string, 0, h)
		for _, l := range strings.Split(out, "\n") {
			lines = append(lines, hardClip(m.app.txt(l), lw))
		}
		for len(lines) < h {
			lines = append(lines, "")
		}
		out2 := strings.Join(lines[:h], "\n")
		if !m.cfg.UseUnicode {
			out2 = asciiOnlyFrame(out2)
		}
		return out2
	}

	p := m.app.palette()
	from, to := m.app.gradientEndpoints(p.Primary, p.Secondary)
	logo := gradientText(m.app.sym("◆ TASH", "TASH"), from, to, true)
	crumb := boldFG(p.Text).Render(m.app.txt("Terms & Conditions"))
	header := hardClip(" "+logo+"  "+fg(p.Faint).Render(m.app.sym("›", ">"))+"  "+crumb, lw)

	bodyH := m.bodyH()
	inner := m.app.boxInnerW(lw)
	max := m.maxOffset()
	// Keep the view in range even if the window changed between calls.
	off := clampInt(m.offset, 0, max)
	m.offset = off
	if off >= max {
		m.readAll = true
	}
	end := minInt(len(m.lines), off+bodyH)
	body := make([]string, 0, bodyH)
	for _, l := range m.lines[off:end] {
		if l == "" {
			body = append(body, "")
			continue
		}
		col := p.Text
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			body = append(body, boldFG(p.Secondary).Render(a2trunc(m.app, l, inner)))
			continue
		}
		body = append(body, fg(col).Render(a2trunc(m.app, l, inner)))
	}
	for len(body) < bodyH {
		body = append(body, "")
	}
	meta := "v" + legal.Version
	if max > 0 {
		meta += fmt.Sprintf(" · %d-%d of %d", off+1, end, len(m.lines))
	}
	box := m.app.box("Tash Terms & Conditions", meta, lw, true, body, bodyH)

	var foot string
	if m.readAll {
		yes := bgFg(p.Good, "#0B140D").Bold(true).Render(" A  Accept Terms ")
		no := bgFg(p.Border, p.Text).Bold(true).Render(" Q  Decline ")
		foot = " " + yes + "   " + no + "   " + fg(p.Muted).Render(m.app.txt("You must accept the Terms to use Tash."))
	} else {
		keys := boldFG(p.Secondary).Render("↑/↓ PgUp PgDn End") + fg(p.Text).Render(m.app.txt(" scroll to the end to accept")) + fg(p.Faint).Render("  ·  ") + boldFG(p.Secondary).Render("Q") + fg(p.Text).Render(" decline")
		foot = " " + keys
	}
	foot = padRight(hardClip(foot, lw), lw)

	lines := make([]string, 0, h)
	lines = append(lines, padRight(header, lw))
	lines = append(lines, fitViewLines(box, lw, h-2)...)
	lines = append(lines, foot)
	out := strings.Join(fitViewLines(lines, lw, h), "\n")
	if !m.cfg.UseUnicode {
		out = asciiOnlyFrame(out)
	}
	return out
}

// a2trunc shortens plain text to w cells using the app's ASCII-aware ellipsis.
func a2trunc(a *App, s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= w {
		return s
	}
	return a.trunc(s, w)
}

// RunTerms shows the blocking Terms & Conditions acceptance screen. It returns
// true once the user has read and accepted the current Terms version (which is
// persisted to cfgPath); declining returns false.
func RunTerms(cfg config.Config, cfgPath string) (bool, error) {
	m := newTermsModel(cfg, cfgPath)
	prog := tea.NewProgram(m, tea.WithAltScreen())
	res, err := prog.Run()
	if err != nil {
		return false, err
	}
	final, ok := res.(*termsModel)
	if !ok {
		return false, nil
	}
	return final.accepted, nil
}

// openLegal shows the embedded Terms & Conditions in a scrollable overlay.
func (a *App) openLegal() {
	w := maxInt(24, a.overlayInnerWidth(88)-2)
	var lines []string
	for _, raw := range strings.Split(a.txt(legal.Text), "\n") {
		raw = strings.TrimRight(raw, " \t\r")
		if strings.TrimSpace(raw) == "" {
			lines = append(lines, "")
			continue
		}
		if strings.HasPrefix(raw, "#") {
			lines = append(lines, boldFG(a.palette().Secondary).Render(a.trunc(raw, w)))
			continue
		}
		for _, l := range wrapText(raw, w) {
			lines = append(lines, fg(a.palette().Text).Render(l))
		}
	}
	a.openDetail("Terms & Conditions v"+version.TermsVer, lines)
}
