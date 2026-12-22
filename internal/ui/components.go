package ui

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// text helpers --------------------------------------------------------------

func trunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}

func truncASCII(s string, w int, ascii bool) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= w {
		return s
	}
	tail := "…"
	if ascii {
		tail = "..."
	}
	return ansi.Truncate(s, w, tail)
}

// trunc shortens text to w cells, using an ASCII ellipsis when Unicode symbols
// are disabled. Unlike the package-level trunc it accounts for the active
// display mode, so measuring the result keeps panels aligned.
func (a *App) trunc(s string, w int) string {
	return truncASCII(s, w, !a.cfg.UseUnicode)
}

// asciiTextReplacer converts punctuation that commonly appears in UI copy to
// single-line ASCII equivalents. Callers apply it with a.txt before measuring
// or wrapping text, because some replacements change the cell width.
var asciiTextReplacer = strings.NewReplacer(
	"…", "...",
	"—", "-",
	"–", "-",
	"·", "|",
	"×", "x",
	"›", ">",
	"‹", "<",
	"•", "-",
	"©", "(c)",
	"→", "->",
	"←", "<-",
	"↑", "^",
	"↓", "v",
)

// txt converts non-ASCII punctuation in plain copy to ASCII when Unicode
// symbols are disabled. Widths are preserved for single-cell substitutions;
// multi-character ones ("...", "(c)") must be applied before layout, which is
// why this lives at the call site instead of in the final frame pass.
func (a *App) txt(s string) string {
	if a.cfg.UseUnicode {
		return s
	}
	return asciiTextReplacer.Replace(s)
}

// asciiOnlyFrame is a final safety net for ASCII mode: it rewrites any
// non-ASCII rune left in live data (host names, plugin output, relay names,
// file paths) to ASCII while preserving cell widths and ANSI escape sequences,
// so borders and columns stay aligned on legacy terminals.
func asciiOnlyFrame(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); {
		b := s[i]
		if b == 0x1b {
			start := i
			i++
			if i < len(s) && s[i] == '[' {
				i++
				for i < len(s) {
					c := s[i]
					i++
					if c >= 0x40 && c <= 0x7e {
						break
					}
				}
			} else if i < len(s) && s[i] == ']' {
				i++
				for i < len(s) {
					if s[i] == 0x07 {
						i++
						break
					}
					if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
			} else if i < len(s) {
				i++
			}
			sb.WriteString(s[start:i])
			continue
		}
		if b < 0x80 {
			sb.WriteByte(b)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if repl, ok := asciiRuneFallback(r); ok {
			sb.WriteString(repl)
			continue
		}
		if letter, ok := asciiLatinLetter(r); ok {
			sb.WriteByte(letter)
			continue
		}
		// Unknown rune: keep the cell count stable so borders stay aligned.
		switch w := ansi.StringWidth(string(r)); {
		case w <= 0:
			// Combining marks and zero-width joiners disappear with their base.
		case w == 1:
			sb.WriteByte('?')
		default:
			sb.WriteString(strings.Repeat("?", w))
		}
	}
	return sb.String()
}

var asciiRuneSymbols = map[rune]string{
	'·': "|", '•': "-", '‣': "-", '…': ".", '—': "-", '–': "-", '−': "-",
	'×': "x", '÷': "/", '›': ">", '‹': "<", '»': ">", '«': "<",
	'“': "\"", '”': "\"", '‘': "'", '’': "'", '‚': ",", '„': "\"",
	'©': "c", '®': "R", '™': "T", '°': " ", '′': "'", '″': "\"",
	'→': ">", '←': "<", '↑': "^", '↓': "v", '↔': "-", '⇄': "~", '⇒': ">",
	'✓': "v", '✔': "v", '✗': "x", '✘': "x", '⚠': "!", '❯': ">", '⌂': "@",
	'≥': ">", '≤': "<", '≈': "~", '≠': "!", '€': "E", '£': "L", '¥': "Y",
	'§': "S", '¶': "P", '†': "+", '‡': "+", '‰': "%", '½': "1", '¼': "1", '¾': "3",
	'█': "#", '▓': "#", '▒': "#", '░': "#", '▁': "_", '▂': "_", '▃': "_",
	'▄': "_", '▅': "_", '▆': "_", '▇': "_", '▸': ">", '▹': ">", '▶': ">",
	'◀': "<", '●': "*", '○': "o", '◉': "@", '◈': "*", '◆': "*", '◇': "*",
	'◎': "@", '▣': "#", '▤': "#", '▦': "#", '✦': "+", '⚙': "%", 'ⓘ': "i", '⌁': ">",
	'◔': "o", '◫': ">", '△': "!", '✉': ">", '─': "-", '━': "-", '═': "-", '│': "|", '┃': "|",
	'║': "|", '╭': "+", '╮': "+", '╰': "+", '╯': "+", '┌': "+", '┐': "+",
	'└': "+", '┘': "+", '├': "+", '┤': "+", '┬': "+", '┴': "+", '┼': "+",
	'╔': "+", '╗': "+", '╚': "+", '╝': "+", '╠': "+", '╣': "+", '╦': "+",
	'╩': "+", '╬': "+",
}

func asciiRuneFallback(r rune) (string, bool) {
	if repl, ok := asciiRuneSymbols[r]; ok {
		return repl, true
	}
	if r >= 0x2800 && r <= 0x28ff { // braille spinner frames
		return "*", true
	}
	return "", false
}

// asciiLatinLetter folds common Latin letters with diacritics to their base
// ASCII letter (São Paulo -> Sao Paulo).
func asciiLatinLetter(r rune) (byte, bool) {
	lower := unicode.ToLower(r)
	var c byte
	switch lower {
	case 'à', 'á', 'â', 'ã', 'ä', 'å', 'ā', 'ă', 'ą', 'æ':
		c = 'a'
	case 'ç', 'ć', 'ĉ', 'ċ', 'č':
		c = 'c'
	case 'ď', 'đ', 'ð':
		c = 'd'
	case 'è', 'é', 'ê', 'ë', 'ē', 'ĕ', 'ė', 'ę', 'ě':
		c = 'e'
	case 'ĝ', 'ğ', 'ġ', 'ģ':
		c = 'g'
	case 'ì', 'í', 'î', 'ï', 'ĩ', 'ī', 'ĭ', 'į', 'ı':
		c = 'i'
	case 'ĺ', 'ļ', 'ľ', 'ł':
		c = 'l'
	case 'ñ', 'ń', 'ņ', 'ň':
		c = 'n'
	case 'ò', 'ó', 'ô', 'õ', 'ö', 'ø', 'ō', 'ŏ', 'ő', 'œ':
		c = 'o'
	case 'ŕ', 'ŗ', 'ř':
		c = 'r'
	case 'ś', 'ŝ', 'ş', 'š', 'ß':
		c = 's'
	case 'ţ', 'ť', 'ŧ', 'þ':
		c = 't'
	case 'ù', 'ú', 'û', 'ü', 'ũ', 'ū', 'ŭ', 'ů', 'ű', 'ų':
		c = 'u'
	case 'ý', 'ÿ', 'ŷ':
		c = 'y'
	case 'ź', 'ż', 'ž':
		c = 'z'
	default:
		return 0, false
	}
	if unicode.IsUpper(r) {
		c = byte(unicode.ToUpper(rune(c)))
	}
	return c, true
}

func padRight(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-sw)
}

func centerText(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return trunc(s, w)
	}
	left := (w - sw) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", w-sw-left)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// wrapText word-wraps plain text to width and returns lines.
func wrapText(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, paragraph := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		paragraph = strings.TrimRight(paragraph, " \t")
		if paragraph == "" {
			out = append(out, "")
			continue
		}
		words := strings.Fields(paragraph)
		line := ""
		flush := func() {
			if line != "" {
				out = append(out, line)
				line = ""
			}
		}
		for _, word := range words {
			for ansi.StringWidth(word) > width {
				flush()
				// Hard-break a very long word.
				r := []rune(word)
				cut := 0
				wAcc := 0
				for cut < len(r) {
					rw := ansi.StringWidth(string(r[cut]))
					if wAcc+rw > width {
						break
					}
					wAcc += rw
					cut++
				}
				if cut == 0 {
					cut = 1
				}
				out = append(out, string(r[:cut]))
				word = string(r[cut:])
			}
			candidate := word
			if line != "" {
				candidate = line + " " + word
			}
			if ansi.StringWidth(candidate) <= width {
				line = candidate
			} else {
				flush()
				line = word
			}
		}
		flush()
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

// fitLines truncates/pads a slice of lines to exactly n lines.
func fitLines(lines []string, n int) []string {
	if n < 0 {
		n = 0
	}
	if len(lines) > n {
		lines = lines[:n]
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

// box draws a titled panel with deterministic width. It returns lines that
// are each exactly width cells wide.
func (a *App) box(title, meta string, width int, focused bool, body []string, height int) []string {
	width = maxInt(width, 12)
	if height < 0 {
		height = 0
	}
	if len(body) < height {
		body = append(body, make([]string, height-len(body))...)
	}
	if len(body) > height && height > 0 {
		body = body[:height]
	}
	if len(body) == 0 {
		body = []string{""}
	}
	p := a.palette()
	if !a.cfg.ShowBorders {
		inner := width
		head := a.stylePrimary(truncASCII(title, inner, !a.cfg.UseUnicode))
		if meta != "" {
			metaW := ansi.StringWidth(meta) + 1
			titleW := ansi.StringWidth(title)
			if titleW+metaW+2 <= inner {
				head += strings.Repeat(" ", inner-titleW-metaW) + a.styleMuted(meta)
			}
		}
		lines := []string{head}
		for _, l := range body {
			lines = append(lines, padRight(truncASCII(l, inner, !a.cfg.UseUnicode), inner))
		}
		return lines
	}

	border := p.Border
	titleCol := p.Text
	if focused {
		border = p.Focus
		titleCol = p.Primary
	}
	bStyle := fg(border)
	pad := 1
	inner := width - 4
	tl, tr, bl, br, hz, vt := "╭", "╮", "╰", "╯", "─", "│"
	if a.cfg.Compact {
		pad = 0
		inner = width - 2
	}
	if !a.cfg.UseUnicode {
		tl, tr, bl, br, hz, vt = "+", "+", "+", "+", "-", "|"
	}
	if inner < 4 {
		inner = maxInt(4, width-2)
		pad = 0
	}

	// Top border: ─ title ─────── meta ─
	tPlain := truncASCII(title, maxInt(4, width-8), !a.cfg.UseUnicode)
	mPlain := meta
	titlePart := " " + tPlain + " "
	metaPart := ""
	if mPlain != "" {
		metaPart = " " + mPlain + " "
	}
	if ansi.StringWidth(titlePart)+ansi.StringWidth(metaPart)+2 > width-2 {
		metaPart = ""
	}
	fill := width - 2 - 1 - ansi.StringWidth(titlePart) - ansi.StringWidth(metaPart)
	if ansi.StringWidth(metaPart) > 0 {
		fill-- // trailing dash before meta
	}
	if fill < 0 {
		metaPart = ""
		fill = width - 2 - 1 - ansi.StringWidth(titlePart)
	}
	if fill < 0 {
		titlePart = truncASCII(titlePart, width-3, !a.cfg.UseUnicode)
		fill = 0
	}
	top := bStyle.Render(tl+hz) + boldFG(titleCol).Render(titlePart)
	if metaPart != "" {
		top += bStyle.Render(strings.Repeat(hz, fill)) + fg(p.Muted).Render(metaPart) + bStyle.Render(hz+tr)
	} else {
		top += bStyle.Render(strings.Repeat(hz, fill) + tr)
	}

	rows := make([]string, 0, len(body)+2)
	rows = append(rows, top)
	padStr := strings.Repeat(" ", pad)
	for _, l := range body {
		line := truncASCII(l, inner, !a.cfg.UseUnicode)
		line = padRight(line, inner)
		rows = append(rows, bStyle.Render(vt)+padStr+line+padStr+bStyle.Render(vt))
	}
	rows = append(rows, bStyle.Render(bl+strings.Repeat(hz, width-2)+br))
	return rows
}

// hjoin places fixed-width line blocks side by side with a gap.
func hjoin(gap int, blocks ...[]string) []string {
	h := 0
	widths := make([]int, len(blocks))
	for i, b := range blocks {
		if len(b) > h {
			h = len(b)
		}
		for _, l := range b {
			if w := ansi.StringWidth(l); w > widths[i] {
				widths[i] = w
			}
		}
	}
	out := make([]string, h)
	gapStr := strings.Repeat(" ", gap)
	for y := 0; y < h; y++ {
		var sb strings.Builder
		for i, b := range blocks {
			if i > 0 {
				sb.WriteString(gapStr)
			}
			line := ""
			if y < len(b) {
				line = b[y]
			}
			sb.WriteString(padRight(line, widths[i]))
		}
		out[y] = sb.String()
	}
	return out
}

// vstack appends blocks vertically.
func vstack(blocks ...[]string) []string {
	var out []string
	for _, b := range blocks {
		out = append(out, b...)
	}
	return out
}

// selectedRow styles a full-width selectable row.
func (a *App) selectedRow(text string, width int, selected bool, focused bool) string {
	text = truncASCII(text, width, !a.cfg.UseUnicode)
	text = padRight(text, width)
	if selected {
		p := a.palette()
		bg := p.Selection
		fgc := p.OnSelection
		if focused {
			bg = p.Primary
			fgc = "#0B0D14"
			if p.Primary == "#FFFFFF" {
				fgc = "#000000"
			}
		}
		return bgFg(bg, fgc).Bold(true).Render(text)
	}
	return text
}

// gauge renders a horizontal percent bar exactly width cells wide.
func (a *App) gauge(percent float64, width int, color string) string {
	if width < 1 {
		return ""
	}
	percent = clampFloat(percent, 0, 100)
	filled := int(math.Round(percent / 100 * float64(width)))
	if filled > width {
		filled = width
	}
	p := a.palette()
	if color == "" {
		color = p.Primary
	}
	full, empty := "█", "░"
	if !a.cfg.UseUnicode {
		full, empty = "#", "-"
	}
	bar := fg(color).Render(strings.Repeat(full, filled)) + fg(p.Track).Render(strings.Repeat(empty, width-filled))
	return bar
}

// gaugeColor picks good/warn/bad based on utilization.
func (a *App) gaugeColor(percent float64) string {
	p := a.palette()
	switch {
	case percent >= 90:
		return p.Bad
	case percent >= 72:
		return p.Warn
	default:
		return p.Good
	}
}

var sparkBlocks = []rune("▁▂▃▄▅▆▇█")
var sparkASCII = []rune("_.-~^=*#")

// sparkline renders values (oldest to newest) as a compact chart.
func (a *App) sparkline(values []float64, width int, color string) string {
	if width < 1 {
		return ""
	}
	p := a.palette()
	if color == "" {
		color = p.Primary
	}
	levels := sparkBlocks
	if !a.cfg.UseUnicode {
		levels = sparkASCII
	}
	if len(values) == 0 {
		return fg(p.Faint).Render(strings.Repeat(a.sym("·", "."), width))
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	minV, maxV := values[0], values[0]
	for _, v := range values {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	span := maxV - minV
	if span <= 0 {
		span = 1
	}
	var sb strings.Builder
	for _, v := range values {
		idx := int(math.Round((v - minV) / span * float64(len(levels)-1)))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(levels) {
			idx = len(levels) - 1
		}
		sb.WriteRune(levels[idx])
	}
	// left-pad short series with faint dots
	pre := ""
	if len(values) < width {
		pre = fg(p.Faint).Render(strings.Repeat(a.sym("·", "."), width-len(values)))
	}
	return pre + fg(color).Render(sb.String())
}

// format helpers ------------------------------------------------------------

func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit && exp < 5; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func humanBytesSigned(n int64) string {
	if n < 0 {
		return "-" + humanBytes(uint64(-n))
	}
	return humanBytes(uint64(n))
}

func humanRate(bps float64) string {
	if bps <= 0 {
		return "0 B/s"
	}
	return humanBytes(uint64(bps)) + "/s"
}

func humanCount(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	var s string
	switch {
	case n >= 1_000_000_000:
		s = fmt.Sprintf("%.1fB", float64(n)/1_000_000_000)
	case n >= 1_000_000:
		s = fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		s = fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		s = fmt.Sprintf("%d", n)
	}
	if neg {
		return "-" + s
	}
	return s
}

func humanUptime(sec uint64) string {
	if sec == 0 {
		return "—"
	}
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	if d > 0 {
		return fmt.Sprintf("%dd %dh %dm", d, h, m)
	}
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func relTime(t time.Time, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := now.Sub(t)
	if d < 0 {
		d = -d
	}
	switch {
	case d < 10*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func plural(n int, singular, pluralForm string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, pluralForm)
}

func titleCase(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(strings.ToLower(s))
	r[0] = []rune(strings.ToUpper(string(r[0])))[0]
	return string(r)
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// initials returns up to two leading letters for compact avatar-like chips.
func initials(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "?"
	}
	if len(fields) == 1 {
		r := []rune(fields[0])
		if len(r) > 1 {
			return strings.ToUpper(string(r[:2]))
		}
		return strings.ToUpper(string(r))
	}
	r1 := []rune(fields[0])
	r2 := []rune(fields[1])
	return strings.ToUpper(string(r1[0]) + string(r2[0]))
}

// dotLine returns "● text" colored by status.
func (a *App) dotLine(status, text string) string {
	return a.statusDot(status) + " " + a.styleText(text)
}

// keyHints renders a footer hint bar from pairs of key + label.
func (a *App) keyHints(pairs ...string) string {
	p := a.palette()
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		k := boldFG(p.Primary).Render(a.arrowsText(pairs[i]))
		l := fg(p.Muted).Render(a.txt(pairs[i+1]))
		parts = append(parts, k+" "+l)
	}
	sep := fg(p.Faint).Render(a.sym("  ·  ", "  |  "))
	return strings.Join(parts, sep)
}

var arrowReplacer = strings.NewReplacer(
	"←↑↓→", "arrows",
	"↑↓ j/k", "j/k",
	"↑↓", "up/down",
	"←→", "left/right",
	"← / →", "left/right",
	"↑ / ↓", "up/down",
	"↑", "up",
	"↓", "down",
	"←", "left",
	"→", "right",
)

// arrowsText replaces arrow symbols with words when Unicode is disabled so
// ASCII mode stays readable on terminals without those glyphs.
func (a *App) arrowsText(s string) string {
	if a.cfg.UseUnicode {
		return s
	}
	return asciiTextReplacer.Replace(arrowReplacer.Replace(s))
}

// gradientText applies a simple two-color horizontal blend to plain text.
func gradientText(s string, from, to string, enabled bool) string {
	if !enabled {
		return s
	}
	c1 := lipgloss.Color(from)
	c2 := lipgloss.Color(to)
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, ch := range r {
		t := float64(i) / float64(maxInt(1, len(r)-1))
		c := lipgloss.Color(blendHex(string(c1), string(c2), t))
		sb.WriteString(lipgloss.NewStyle().Foreground(c).Bold(true).Render(string(ch)))
	}
	return sb.String()
}

func blendHex(a, b string, t float64) string {
	ar, ag, ab := hexRGB(a)
	br, bg, bb := hexRGB(b)
	t = clampFloat(t, 0, 1)
	return fmt.Sprintf("#%02X%02X%02X",
		int(math.Round(float64(ar)+(float64(br)-float64(ar))*t)),
		int(math.Round(float64(ag)+(float64(bg)-float64(ag))*t)),
		int(math.Round(float64(ab)+(float64(bb)-float64(ab))*t)))
}

func hexRGB(s string) (int, int, int) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return 255, 255, 255
	}
	var r, g, b int
	_, _ = fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b)
	return r, g, b
}

// remapColor adjusts a map cell color for the active theme.
func (a *App) mapCellColor(kind, source string) string {
	p := a.palette()
	switch source {
	case "ocean":
		return p.Ocean
	case "grid":
		return p.Grid
	case "relay":
		return p.Relay
	case "online":
		return p.Primary
	case "offline":
		return p.Muted
	case "self":
		return p.Secondary
	case "selected":
		return p.Accent
	case "label":
		return p.Text
	}
	switch kind {
	case "land":
		return p.Land
	case "label":
		return p.Text
	}
	return p.Muted
}
