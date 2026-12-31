package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAboutLogoViewHidesKeybindHint(t *testing.T) {
	cfg := demoCfg()
	cfg.UseUnicode = true
	cfg.Animations = false
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)
	a.active = PageAbout
	a.aboutLogo = true

	out := ansi.Strip(a.view())
	if !strings.Contains(out, "Logo") {
		t.Fatalf("Logo view is not labelled Logo:\n%s", out)
	}
	if strings.Contains(out, "press") || strings.Contains(strings.ToLower(out), "esc") {
		t.Fatalf("Logo view still shows a keybind hint:\n%s", out)
	}
}
