package ui

import (
	"context"
	"errors"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/webterm"
)

// webtermController owns the optional in-process WebTerm server started from
// Settings. Keeping it in its own file/type keeps the App wiring minimal.
type webtermController struct {
	mu   sync.Mutex
	srv  *webterm.Server
	busy bool
}

func newWebtermController() *webtermController {
	return &webtermController{}
}

func (c *webtermController) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.srv != nil
}

func (c *webtermController) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.busy
}

func (c *webtermController) setBusy(v bool) {
	c.mu.Lock()
	c.busy = v
	c.mu.Unlock()
}

func (c *webtermController) Addr() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.srv == nil {
		return ""
	}
	return c.srv.Addr()
}

func (c *webtermController) URL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.srv == nil {
		return ""
	}
	return c.srv.URL()
}

func (c *webtermController) Start(ctx context.Context, cfg config.Config) (string, error) {
	c.mu.Lock()
	if c.srv != nil {
		u := c.srv.URL()
		c.mu.Unlock()
		return u, nil
	}
	c.mu.Unlock()
	opts := webterm.Options{
		Addr: cfg.WebTerm.Addr,
		Port: cfg.WebTerm.Port,
	}
	srv, err := webterm.Start(ctx, opts)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	if c.srv != nil {
		c.mu.Unlock()
		_ = srv.Close()
		return "", errors.New("WebTerm is already running")
	}
	c.srv = srv
	c.mu.Unlock()
	return srv.URL(), nil
}

func (c *webtermController) Stop() error {
	c.mu.Lock()
	srv := c.srv
	c.srv = nil
	c.mu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Close()
}

type webtermDoneMsg struct {
	action string
	url    string
	err    error
	auto   bool
}

// webtermAutoStart launches the server at TUI start when the persisted config
// has web_term.enabled set. Errors are reported as a toast, never fatal.
func (a *App) webtermAutoStart() tea.Cmd {
	if a.demo || a.webterm == nil || !a.cfg.WebTerm.Enabled || a.webterm.Running() || a.webterm.Busy() {
		return nil
	}
	a.webterm.setBusy(true)
	cfg := a.cfg
	ctx := a.ctx
	return func() tea.Msg {
		url, err := a.webterm.Start(ctx, cfg)
		return webtermDoneMsg{action: "start", url: url, err: err, auto: true}
	}
}

func (a *App) toggleWebTerm() tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — the WebTerm server is simulated")
	}
	if a.webterm == nil {
		return a.setToast("WebTerm is not available")
	}
	if a.webterm.Busy() {
		return a.setToast("WebTerm is already changing state")
	}
	if a.webterm.Running() {
		a.webterm.setBusy(true)
		return func() tea.Msg {
			err := a.webterm.Stop()
			return webtermDoneMsg{action: "stop", err: err}
		}
	}
	a.webterm.setBusy(true)
	cfg := a.cfg
	ctx := a.ctx
	return func() tea.Msg {
		url, err := a.webterm.Start(ctx, cfg)
		return webtermDoneMsg{action: "start", url: url, err: err}
	}
}

func (a *App) updateWebTerm(msg webtermDoneMsg) tea.Cmd {
	if a.webterm != nil {
		a.webterm.setBusy(false)
	}
	if msg.err != nil {
		return a.setToast("WebTerm: " + msg.err.Error())
	}
	if msg.action == "start" {
		a.cfg.WebTerm.Enabled = true
		if !msg.auto {
			a.openWebTermDetail(msg.url)
		}
		toast := "Tash WebTerm started"
		if msg.auto {
			if addr := a.webterm.Addr(); addr != "" {
				toast = "Tash WebTerm running on " + addr
			}
		}
		return a.settingsChanged(toast)
	}
	a.cfg.WebTerm.Enabled = false
	return a.settingsChanged("Tash WebTerm stopped")
}

func (a *App) openWebTermDetail(rawURL string) {
	w := maxInt(24, a.overlayInnerWidth(88))
	var lines []string
	lines = append(lines, a.stylePrimary("Open this URL on your phone or another tailnet device"))
	lines = append(lines, "")
	for _, l := range wrapText(rawURL, w) {
		lines = append(lines, l)
	}
	lines = append(lines, "")
	lines = append(lines, a.styleMuted("The URL contains a per-session token. Anyone with it can open a shell on this"))
	lines = append(lines, a.styleMuted("machine, so share it only over a trusted channel. Keyboard input and touch keys"))
	lines = append(lines, a.styleMuted("(Ctrl, Alt, Esc, Tab, arrows, Paste) work in the browser. Return to Settings →"))
	lines = append(lines, a.styleMuted("Web terminal to stop the server."))
	if addr := a.webterm.Addr(); addr != "" {
		lines = append(lines, "")
		lines = append(lines, a.stylePrimary("Listening on")+"  "+addr+" (Tailscale IPv4 by default)")
	}
	a.openDetail("Tash WebTerm", lines)
	a.detailScroll = 0
}
