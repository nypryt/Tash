package ui

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/config"
)

type captureModel struct {
	a *App
}

func (c *captureModel) Init() tea.Cmd { return nil }
func (c *captureModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		return c, nil
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		if k.String() == "q" {
			return c, tea.Quit
		}
		c.a.Update(k)
		return c, nil
	}
	return c, nil
}
func (c *captureModel) View() string { return c.a.View() }

func TestScratchCaptureOutput(t *testing.T) {
	t.Setenv("TASH_DBG_FULLWIDTH", "1")
	cfg := config.Default()
	cfg.Validate()
	a := NewApp(cfg, "", true)
	a.now = time.Date(2026, 12, 21, 7, 34, 49, 0, time.Local)
	var buf bytes.Buffer
	m := &captureModel{a: a}
	p := tea.NewProgram(m, tea.WithOutput(&buf), tea.WithInput(nil), tea.WithAltScreen())
	go func() {
		time.Sleep(200 * time.Millisecond)
		p.Send(tea.WindowSizeMsg{Width: 120, Height: 30})
		time.Sleep(500 * time.Millisecond)
		p.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
		time.Sleep(500 * time.Millisecond)
		p.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	}()
	if _, err := p.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	out := buf.String()
	fmt.Printf("captured bytes=%d\n", len(out))
	// Print every CSI sequence in the stream along with the offset and a hint of what follows.
	for i := 0; i < len(out); i++ {
		if out[i] != 0x1b || i+1 >= len(out) || out[i+1] != '[' {
			continue
		}
		j := i + 2
		for j < len(out) && !(out[j] >= 0x40 && out[j] <= 0x7e) {
			j++
		}
		if j >= len(out) {
			break
		}
		seq := out[i : j+1]
		// Only print non-SGR sequences or sequences immediately after a newline/home.
		if seq[len(seq)-1] == 'm' {
			continue
		}
		// look ahead: first few non-escape chars after sequence
		rest := out[j+1:]
		k := 0
		for k < len(rest) && k < 50 {
			if rest[k] == 0x1b {
				break
			}
			k++
		}
		hint := strings.ReplaceAll(strings.ReplaceAll(rest[:k], "\r", "<CR>"), "\n", "<LF>")
		if i > 6280 { fmt.Printf("@%05d raw=%q next=%q\n", i, out[maxInt(0,i-12):minInt(len(out),j+12)], hint) }
		i = j
	}
}

