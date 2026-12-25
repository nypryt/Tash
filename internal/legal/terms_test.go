package legal

import (
	"os"
	"strings"
	"testing"
)

func TestTermsMarkdownMatches(t *testing.T) {
	b, err := os.ReadFile("../../TERMS.md")
	if err != nil {
		t.Fatalf("read TERMS.md: %v", err)
	}
	file := strings.ReplaceAll(string(b), "\r\n", "\n")
	if strings.TrimSpace(file) != strings.TrimSpace(Text) {
		t.Error("TERMS.md and legal.Text are out of sync")
	}
}

func TestTermsContent(t *testing.T) {
	for _, want := range []string{
		"Nypr Studioz", "Opencode", "Nypr", "PolyForm Noncommercial License 1.0.0",
		"NOT BE LIABLE OR RESPONSIBLE FOR ANY DAMAGE", "AT YOUR OWN RISK",
	} {
		if !strings.Contains(Text, want) {
			t.Errorf("Terms text is missing %q", want)
		}
	}
	for i, r := range Text {
		if r > 0x7f {
			t.Fatalf("Terms text must stay ASCII so the TUI terms screen is terminal-safe; byte %d is %q", i, r)
		}
	}
}
