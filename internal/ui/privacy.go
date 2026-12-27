package ui

import (
	"net"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/plugins"
	"tash.dev/tash/internal/tashnet"
)

// Privacy mode is implemented as a final, ANSI-aware pass over the rendered
// frame plus a lexicon of sensitive values harvested from the snapshot, config
// and plugin data. Values that look like secrets on their own (emails, IP
// addresses, paths, file names, coordinates) are matched with patterns; names
// that only the running application knows (hostnames, locations, network
// identifiers, plugin labels and output) are matched as literals so they are
// found no matter which page, overlay or styled run happens to contain them.
//
// Replacing each matched visible rune with a width-preserving run of '#' keeps
// every cell in place: layout widths, borders and ANSI styling stay identical
// while the sensitive text disappears.

type privacyCategory uint16

const (
	privacyEmail privacyCategory = 1 << iota
	privacyHostnames
	privacyLocations
	privacyIPs
	privacyPaths
	privacyNetwork
	privacyFiles
	privacyPlugins
)

// privacyCategories converts the configuration into a bitset, returning zero
// when privacy mode is disabled so callers can skip work entirely.
func privacyCategories(p config.Privacy) privacyCategory {
	if !p.Enabled {
		return 0
	}
	var cats privacyCategory
	if p.Email {
		cats |= privacyEmail
	}
	if p.Hostnames {
		cats |= privacyHostnames
	}
	if p.Locations {
		cats |= privacyLocations
	}
	if p.IPs {
		cats |= privacyIPs
	}
	if p.Paths {
		cats |= privacyPaths
	}
	if p.Network {
		cats |= privacyNetwork
	}
	if p.Files {
		cats |= privacyFiles
	}
	if p.Plugins {
		cats |= privacyPlugins
	}
	return cats
}

var (
	privacyEmailRe    = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	privacyIPv4Re     = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	privacyIPv6Re     = regexp.MustCompile(`[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]+`)
	privacyCoordRe    = regexp.MustCompile(`-?\d{1,3}\.\d+\s*,\s*-?\d{1,3}\.\d+`)
	privacyWinPathRe  = regexp.MustCompile(`[A-Za-z]:[\\/][^\s"'<>|]+`)
	privacyUNCPathRe  = regexp.MustCompile(`\\\\[A-Za-z0-9._$-]+\\[^\s"'<>|]+`)
	privacyHomeRe     = regexp.MustCompile(`~[\\/][^\s"'<>|,;:)\]]+`)
	privacyPosixRe    = regexp.MustCompile(`/(?:[A-Za-z0-9._~-]+/)*[A-Za-z0-9._~-]+`)
	privacyFileRe     = regexp.MustCompile(`(?i)[A-Za-z0-9_~][A-Za-z0-9._~-]*\.(?:tar\.gz|tar\.zst|tar\.bz2|tar\.xz|tgz|zip|gz|bz2|xz|zst|7z|rar|md|txt|json|yaml|yml|toml|ini|cfg|conf|log|csv|xml|html|htm|css|scss|js|mjs|cjs|ts|tsx|jsx|sh|bash|zsh|ps1|bat|cmd|py|rb|pl|go|rs|java|class|jar|exe|dll|so|dylib|bin|img|iso|dmg|msi|deb|rpm|apk|mp3|mp4|mkv|mov|wav|flac|ogg|png|jpg|jpeg|gif|webp|svg|bmp|pdf|doc|docx|xls|xlsx|ppt|pptx|sql|db|sqlite|lock|env|bak|tmp|pem|key|crt|cer|pub|asc|gpg)\b`)
	privacyDotEnvRe   = regexp.MustCompile(`\.env\b`)
	privacyKeyChunkRe = regexp.MustCompile(`[A-Za-z0-9_\-+/=]{6,}`)
)

// privacyStopWords are very common English function words that carry no
// identifying information on their own. They are skipped when a multi-word
// plugin description or widget detail is broken into word tokens for wrapped
// lines, so masking a description does not rewrite ordinary prose such as
// "the" or "and" everywhere else in the interface. Full values are still
// masked as literals.
var privacyStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true,
	"that": true, "this": true, "into": true, "onto": true, "over": true,
	"under": true, "when": true, "then": true, "than": true, "they": true,
	"them": true, "their": true, "there": true, "these": true, "those": true,
	"your": true, "you": true, "our": true, "out": true, "not": true,
	"but": true, "are": true, "was": true, "were": true, "has": true,
	"have": true, "had": true, "will": true, "would": true, "can": true,
	"could": true, "should": true, "may": true, "might": true, "must": true,
	"all": true, "any": true, "each": true, "every": true, "some": true,
	"more": true, "most": true, "other": true, "also": true, "just": true,
	"like": true, "only": true, "very": true, "much": true, "many": true,
	"its": true, "about": true, "after": true, "before": true,
	"between": true, "through": true, "during": true, "without": true,
	"within": true, "along": true, "across": true, "around": true,
	"because": true, "while": true, "where": true, "which": true,
	"who": true, "what": true, "how": true, "why": true, "using": true,
	"used": true, "uses": true, "use": true, "make": true, "makes": true,
	"made": true, "found": true, "shows": true, "show": true, "shown": true,
}

type privacyLiteral struct {
	runes     []rune
	fold      bool
	minPrefix int
}

// privacyFragmentLen is the shortest rune window used to detect a sensitive
// literal that was wrapped across lines. Word wrapping hard-breaks long paths,
// hostnames and file names at arbitrary columns, so continuation lines contain
// interior slices of the literal that full-value and prefix matching miss.
const privacyFragmentLen = 8

type privacyFragRef struct {
	lit int
	pos int
}

type privacyLexicon struct {
	literals  []privacyLiteral
	seen      map[string]struct{}
	keys      []string
	fragExact map[string][]privacyFragRef
	fragFold  map[string][]privacyFragRef
	fragBuilt bool
}

func (l *privacyLexicon) add(s string, fold bool) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) < 2 {
		return
	}
	key := "e\x00" + s
	if fold {
		key = "f\x00" + strings.ToLower(s)
	}
	if l.seen == nil {
		l.seen = make(map[string]struct{})
	}
	if _, ok := l.seen[key]; ok {
		return
	}
	l.seen[key] = struct{}{}
	tr := []rune(s)
	l.literals = append(l.literals, privacyLiteral{
		runes:     tr,
		fold:      fold,
		minPrefix: privacyMinPrefix(tr),
	})
}

// addWords adds the individual words of a longer value. Wrapped descriptions
// and errors split sentences across lines, so whole-value literals cannot
// match there; word tokens close that gap while stop words keep ordinary
// prose intact.
func (l *privacyLexicon) addWords(s string, minLen int) {
	for _, raw := range strings.Fields(s) {
		w := strings.Trim(raw, ".,;:!?()[]{}\"'`“”‘’…—–·•*+")
		if utf8.RuneCountInString(w) < minLen {
			continue
		}
		hasAlnum := false
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				hasAlnum = true
				break
			}
		}
		if !hasAlnum {
			continue
		}
		if privacyStopWords[strings.ToLower(w)] {
			continue
		}
		l.add(w, false)
	}
}

func privacyMinPrefix(tr []rune) int {
	n := len(tr)
	if n <= 3 {
		return n
	}
	multi := false
	for _, r := range tr {
		if unicode.IsSpace(r) {
			multi = true
			break
		}
	}
	if multi {
		if n < 5 {
			return n
		}
		return 5
	}
	return 4
}

// privacyLexicon harvests the sensitive values known to this frame. Each value
// is only added for the categories that are currently enabled.
func (a *App) privacyLexicon(cats privacyCategory) *privacyLexicon {
	lex := &privacyLexicon{}
	if cats == 0 {
		return lex
	}

	// Hostnames ---------------------------------------------------------------
	if cats&privacyHostnames != 0 {
		lex.add(a.snap.Sys.Hostname, true)
		lex.add(a.headerHost(), true)
		addDev := func(host, dns string) {
			lex.add(strings.TrimSuffix(strings.TrimSpace(host), "."), true)
			lex.add(strings.TrimSuffix(strings.TrimSpace(dns), "."), true)
		}
		if self := a.snap.Tailscale.Self; self != nil {
			addDev(self.Host, self.DNS)
		}
		for _, d := range a.snap.Tailscale.Devices {
			addDev(d.Host, d.DNS)
		}
		for _, p := range a.snap.Tashnet.Peers {
			addDev(p.Host, p.DNS)
		}
		for name := range a.cfg.Locations {
			lex.add(name, true)
		}
	}

	// Locations ---------------------------------------------------------------
	if cats&privacyLocations != 0 {
		addPlace := func(loc *geo.Location) {
			if loc == nil {
				return
			}
			lex.add(loc.City, false)
			lex.add(loc.Country, false)
			if strings.TrimSpace(loc.City) != "" || strings.TrimSpace(loc.Country) != "" {
				lex.add(loc.Short(), false)
			}
		}
		ts := a.snap.Tailscale
		if ts.Self != nil {
			addPlace(ts.Self.Location)
		}
		for i := range ts.Devices {
			d := &ts.Devices[i]
			addPlace(d.Location)
			lex.add(d.RelayName, false)
			if d.Relay != "" {
				lex.add(d.Relay, false)
				lex.add(strings.ToUpper(d.Relay), false)
			}
		}
		for i := range ts.Relays {
			r := &ts.Relays[i]
			addPlace(&r.Location)
			lex.add(r.Name, false)
			if r.Code != "" {
				lex.add(r.Code, false)
				lex.add(strings.ToUpper(r.Code), false)
			}
		}
		for i := range a.snap.Tashnet.Peers {
			addPlace(a.snap.Tashnet.Peers[i].Location)
		}
		for _, loc := range a.cfg.Locations {
			loc := loc
			addPlace(&loc)
		}
	}

	// IP addresses ------------------------------------------------------------
	if cats&privacyIPs != 0 {
		addIP := func(s string) {
			s = strings.TrimSpace(s)
			if s == "" {
				return
			}
			lex.add(s, false)
			if host, _, err := net.SplitHostPort(s); err == nil {
				lex.add(host, false)
			}
		}
		ts := a.snap.Tailscale
		if ts.Self != nil {
			for _, ip := range ts.Self.IPs {
				addIP(ip)
			}
		}
		for _, d := range ts.Devices {
			for _, ip := range d.IPs {
				addIP(ip)
			}
		}
		tn := a.snap.Tashnet
		addIP(tn.AgentAddr)
		for _, p := range tn.Peers {
			addIP(p.IP)
		}
	}

	// Network names, IDs and keys --------------------------------------------
	if cats&privacyNetwork != 0 {
		ts := a.snap.Tailscale
		lex.add(ts.Tailnet, true)
		lex.add(ts.MagicDNS, true)
		tn := a.snap.Tashnet
		lex.add(tn.NetworkID, true)
		lex.add(a.cfg.Tashnet.Name, true)
		lex.add(a.cfg.Tashnet.AgentID, true)
		key := strings.TrimSpace(a.cfg.Tashnet.Key)
		if key != "" {
			lex.add(key, false)
			lex.keys = append(lex.keys, key)
			if id := tashnet.NetworkID(key); id != "" {
				lex.add(id, true)
			}
		}
		if ts.Self != nil {
			lex.add(ts.Self.ID, true)
		}
		for _, d := range ts.Devices {
			lex.add(d.ID, true)
		}
		for _, p := range tn.Peers {
			lex.add(p.Name, true)
			lex.add(p.Host, true)
			lex.add(p.AgentID, true)
			lex.add(p.NetworkID, true)
		}
		for _, m := range tn.Messages {
			lex.add(m.From, true)
			lex.add(m.FromID, true)
		}
	}

	// Files, paths and plugin details need the current plugin statuses.
	var statuses []plugins.PluginStatus
	if cats&(privacyPaths|privacyFiles|privacyPlugins) != 0 {
		statuses = a.pluginStatuses()
	}

	// Paths -------------------------------------------------------------------
	if cats&privacyPaths != 0 {
		themesDir, _ := config.ThemesDir()
		for _, p := range []string{
			a.cfg.PluginDir(), a.cfg.InboxDir(), a.cfg.DataDir(), a.cfg.NASDir(),
			a.cfg.StacksDir(), a.cfg.NAS.Directory, a.cfg.Plugins.Directory,
			a.cfg.Tashnet.Inbox, a.cfgPath, a.nasDir, themesDir, platform.HomeDir(),
		} {
			lex.add(p, false)
		}
		for _, st := range statuses {
			lex.add(st.Dir, false)
			lex.add(st.Entry, false)
		}
		if a.nasList != nil {
			lex.add(a.nasList.Path, false)
			for _, e := range a.nasList.Entries {
				lex.add(e.Path, false)
			}
		}
		if a.demo {
			for _, dir := range []string{"/", "/backups", "/media"} {
				if list := demoNASList(dir); list != nil {
					lex.add(list.Path, false)
					for _, e := range list.Entries {
						lex.add(e.Path, false)
					}
				}
			}
		}
	}

	// File names --------------------------------------------------------------
	if cats&privacyFiles != 0 {
		if a.nasList != nil {
			for _, e := range a.nasList.Entries {
				lex.add(e.Name, false)
			}
		}
		if a.demo {
			for _, dir := range []string{"/", "/backups", "/media"} {
				if list := demoNASList(dir); list != nil {
					for _, e := range list.Entries {
						lex.add(e.Name, false)
					}
				}
			}
		}
		for _, st := range statuses {
			lex.add(st.Entry, false)
		}
	}

	// Plugin names, details and widget output --------------------------------
	if cats&privacyPlugins != 0 {
		addWidget := func(title, value, detail string) {
			lex.add(title, false)
			lex.add(value, false)
			lex.add(detail, false)
			lex.addWords(title, 3)
			lex.addWords(value, 3)
			lex.addWords(detail, 3)
		}
		for _, wd := range a.snap.Plugins {
			addWidget(wd.Title, wd.Value, wd.Detail)
		}
		for _, st := range statuses {
			lex.add(st.Name, false)
			lex.add(st.ID, false)
			lex.add(st.Author, false)
			lex.add(st.Description, false)
			lex.add(st.Entry, false)
			lex.addWords(st.Name, 3)
			lex.addWords(st.ID, 3)
			lex.addWords(st.Author, 3)
			lex.addWords(st.Description, 4)
			lex.addWords(st.Entry, 3)
			for _, wd := range st.Last.Widgets {
				addWidget(wd.Title, wd.Value, wd.Detail)
			}
			if st.Last.Error != "" {
				lex.add(st.Last.Error, false)
				lex.addWords(st.Last.Error, 4)
			}
			for _, arg := range st.Args {
				lex.add(arg, false)
				lex.addWords(arg, 4)
			}
			for _, val := range st.Env {
				lex.add(val, false)
				lex.addWords(val, 4)
			}
		}
		for _, id := range a.cfg.DisabledPlugins {
			lex.add(id, false)
			lex.addWords(id, 3)
		}
		for id := range a.cfg.PluginConfig {
			lex.add(id, false)
			lex.addWords(id, 3)
		}
	}

	lex.buildFragments()
	return lex
}

// privacyFragmentable reports whether a literal can be wrapped mid-token and
// therefore needs interior-slice matching. Structured tokens (paths, hostnames,
// file names, emails) and long single-token identifiers qualify; ordinary
// multi-word prose is already covered word-by-word via addWords.
func privacyFragmentable(s string, tr []rune) bool {
	if len(tr) < privacyFragmentLen {
		return false
	}
	hasSep := strings.ContainsAny(s, `\/`)
	if !hasSep && !strings.ContainsAny(s, "._@") {
		if len(tr) < 12 {
			return false
		}
	}
	for _, r := range tr {
		if unicode.IsSpace(r) && !hasSep {
			return false
		}
	}
	return true
}

// buildFragments indexes fixed-width interior windows of structured literals.
// Marks are extended to the full common contiguous run, so an entire wrapped
// continuation slice is masked rather than just the matched window.
func (l *privacyLexicon) buildFragments() {
	if l == nil || l.fragBuilt {
		return
	}
	l.fragBuilt = true
	l.fragExact = make(map[string][]privacyFragRef)
	l.fragFold = make(map[string][]privacyFragRef)
	for idx := range l.literals {
		lit := &l.literals[idx]
		tr := lit.runes
		if !privacyFragmentable(string(tr), tr) {
			continue
		}
		local := make(map[string]bool)
		for start := 0; start+privacyFragmentLen <= len(tr); start++ {
			gram := string(tr[start : start+privacyFragmentLen])
			key := gram
			if lit.fold {
				key = strings.ToLower(gram)
			}
			if local[key] {
				continue
			}
			local[key] = true
			ref := privacyFragRef{lit: idx, pos: start}
			if lit.fold {
				l.fragFold[key] = append(l.fragFold[key], ref)
			} else {
				l.fragExact[key] = append(l.fragExact[key], ref)
			}
		}
	}
}

// privacyFrame redacts every line in a rendered frame.
func (a *App) privacyFrame(frame string) string {
	cats := privacyCategories(a.cfg.Privacy)
	if cats == 0 || frame == "" {
		return frame
	}
	lex := a.privacyLexicon(cats)
	lines := strings.Split(frame, "\n")
	for i, line := range lines {
		lines[i] = privacyRedactLine(line, cats, lex)
	}
	return strings.Join(lines, "\n")
}

// privacyRedactText masks sensitive values in an arbitrary string (which may
// contain newlines and ANSI styling). It is available to data-render helpers
// that want to redact before measuring layout; View applies the same pass to
// the final frame, so pages and overlays are covered even without calling it.
func (a *App) privacyRedactText(s string) string {
	cats := privacyCategories(a.cfg.Privacy)
	if cats == 0 || s == "" {
		return s
	}
	lex := a.privacyLexicon(cats)
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = privacyRedactLine(line, cats, lex)
	}
	return strings.Join(lines, "\n")
}

// privacyBadge renders the header badge shown while privacy mode is active.
func (a *App) privacyBadge() string {
	p := a.palette()
	return a.styleBadge("PRIVATE", p.Primary, "#0B0D14")
}

type privacySegment struct {
	raw    string
	escape bool
	width  int
	plain  int
}

// privacyEscapeLen returns the length in bytes of the ANSI escape sequence
// starting at s[i] (which must be ESC).
func privacyEscapeLen(s string, i int) int {
	if i+1 >= len(s) {
		return 1
	}
	switch s[i+1] {
	case '[':
		j := i + 2
		for j < len(s) {
			c := s[j]
			j++
			if c >= 0x40 && c <= 0x7e {
				break
			}
		}
		return j - i
	case ']', 'P', '^', '_':
		// OSC, DCS, PM and APC strings end at BEL or ST (ESC \).
		j := i + 2
		for j < len(s) {
			if s[j] == 0x07 {
				j++
				break
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				j += 2
				break
			}
			j++
		}
		return j - i
	default:
		j := i + 2
		// Charset designation sequences are three bytes (ESC ( B).
		switch s[i+1] {
		case '(', ')', '*', '+', '#', ' ':
			if j < len(s) {
				j++
			}
		}
		return j - i
	}
}

// privacyParseLine splits a styled line into escape sequences and visible
// runes while keeping the plain rune sequence for matching.
func privacyParseLine(line string) ([]privacySegment, []rune) {
	segs := make([]privacySegment, 0, len(line))
	plain := make([]rune, 0, len(line))
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			n := privacyEscapeLen(line, i)
			segs = append(segs, privacySegment{raw: line[i : i+n], escape: true, plain: -1})
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		if size <= 0 {
			break
		}
		idx := len(plain)
		plain = append(plain, r)
		segs = append(segs, privacySegment{
			raw:   line[i : i+size],
			width: ansi.StringWidth(string(r)),
			plain: idx,
		})
		i += size
	}
	return segs, plain
}

// privacyRedactLine applies all active rules to one line. Escape sequences are
// retained verbatim and matched runes become width-preserving '#' characters.
func privacyRedactLine(line string, cats privacyCategory, lex *privacyLexicon) string {
	segs, plain := privacyParseLine(line)
	if len(plain) == 0 {
		return line
	}
	mask := make([]bool, len(plain))
	privacyMarkLine(plain, mask, cats, lex)
	marked := false
	for _, m := range mask {
		if m {
			marked = true
			break
		}
	}
	if !marked {
		return line
	}
	var sb strings.Builder
	sb.Grow(len(line) + 8)
	for _, seg := range segs {
		if seg.escape {
			sb.WriteString(seg.raw)
			continue
		}
		if seg.plain >= 0 && seg.plain < len(mask) && mask[seg.plain] {
			if seg.width > 0 {
				sb.WriteString(strings.Repeat("#", seg.width))
			}
			continue
		}
		sb.WriteString(seg.raw)
	}
	return sb.String()
}

func privacyMarkLine(plain []rune, mask []bool, cats privacyCategory, lex *privacyLexicon) {
	if len(plain) == 0 {
		return
	}
	if lex != nil {
		for i := range lex.literals {
			privacyMarkLiteral(plain, mask, lex.literals[i])
		}
		privacyMarkFragments(plain, mask, lex)
	}

	text := string(plain)
	b2r := privacyByteToRune(text)
	if len(b2r) == 0 {
		return
	}

	if cats&privacyEmail != 0 {
		privacyMarkRegex(mask, text, b2r, privacyEmailRe, nil)
	}
	if cats&privacyIPs != 0 {
		privacyMarkRegex(mask, text, b2r, privacyIPv4Re, privacyFixIPv4)
		privacyMarkRegex(mask, text, b2r, privacyIPv6Re, privacyFixIPv6)
	}
	if cats&privacyLocations != 0 {
		privacyMarkRegex(mask, text, b2r, privacyCoordRe, nil)
	}
	if cats&privacyPaths != 0 {
		privacyMarkRegex(mask, text, b2r, privacyWinPathRe, privacyFixWinPath)
		privacyMarkRegex(mask, text, b2r, privacyUNCPathRe, privacyFixUNCPath)
		privacyMarkRegex(mask, text, b2r, privacyHomeRe, privacyFixHomePath)
		privacyMarkRegex(mask, text, b2r, privacyPosixRe, privacyFixPosixPath)
	}
	if cats&privacyFiles != 0 {
		privacyMarkRegex(mask, text, b2r, privacyFileRe, privacyFixFile)
		privacyMarkRegex(mask, text, b2r, privacyDotEnvRe, privacyFixDotEnv)
	}
	if cats&privacyNetwork != 0 && lex != nil && len(lex.keys) > 0 {
		for _, loc := range privacyKeyChunkRe.FindAllStringIndex(text, -1) {
			chunk := text[loc[0]:loc[1]]
			if len(chunk) < 6 {
				continue
			}
			for _, key := range lex.keys {
				if strings.Contains(key, chunk) {
					privacyMarkRange(mask, b2r[loc[0]], b2r[loc[1]])
					break
				}
			}
		}
	}
}

func privacyRuneEqual(a, b rune, fold bool) bool {
	if a == b {
		return true
	}
	if !fold {
		return false
	}
	return unicode.ToLower(a) == unicode.ToLower(b)
}

func privacyIsWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func privacyMarkRange(mask []bool, s, e int) {
	if s < 0 {
		s = 0
	}
	if e > len(mask) {
		e = len(mask)
	}
	for i := s; i < e; i++ {
		mask[i] = true
	}
}

// privacyMarkLiteral finds byte-bounded occurrences of a secret value, plus
// matched prefixes for values that a narrow column or line cut short. Prefix
// matching lets truncated hostnames, plugin names and labels stay masked.
// privacyMarkFragments masks interior slices of structured literals that
// survive word wrapping (for example a path continuation line starting with
// "\Temp\..." after the drive prefix landed on the previous line).
func privacyMarkFragments(plain []rune, mask []bool, lex *privacyLexicon) {
	if lex == nil || !lex.fragBuilt || len(plain) < privacyFragmentLen {
		return
	}
	// Matches can extend past the current window, so scanning every position
	// keeps overlapping windows from another literal from being skipped.
	n := len(plain)
	checkFold := len(lex.fragFold) > 0
	for i := 0; i+privacyFragmentLen <= n; i++ {
		gram := string(plain[i : i+privacyFragmentLen])
		for _, ref := range lex.fragExact[gram] {
			privacyMarkFragMatch(plain, mask, i, lex.literals[ref.lit], ref.pos)
		}
		if !checkFold {
			continue
		}
		low := strings.ToLower(gram)
		for _, ref := range lex.fragFold[low] {
			privacyMarkFragMatch(plain, mask, i, lex.literals[ref.lit], ref.pos)
		}
	}
}

func privacyMarkFragMatch(plain []rune, mask []bool, linePos int, lit privacyLiteral, litPos int) {
	tr := lit.runes
	if len(tr) < privacyFragmentLen || litPos < 0 || litPos+privacyFragmentLen > len(tr) {
		return
	}
	ls, ps := litPos, linePos
	for ls > 0 && ps > 0 && privacyRuneEqual(plain[ps-1], tr[ls-1], lit.fold) {
		ls--
		ps--
	}
	le, pe := litPos+privacyFragmentLen, linePos+privacyFragmentLen
	for le < len(tr) && pe < len(plain) && privacyRuneEqual(plain[pe], tr[le], lit.fold) {
		le++
		pe++
	}
	privacyMarkRange(mask, ps, pe)
}

func privacyMarkLiteral(plain []rune, mask []bool, lit privacyLiteral) {
	tr := lit.runes
	tn := len(tr)
	if tn == 0 {
		return
	}
	n := len(plain)
	first, last := tr[0], tr[tn-1]
	for i := 0; i < n; i++ {
		if !privacyRuneEqual(plain[i], first, lit.fold) {
			continue
		}
		if privacyIsWordRune(first) && i > 0 && privacyIsWordRune(plain[i-1]) {
			continue
		}
		if i+tn <= n {
			ok := true
			for k := 1; k < tn; k++ {
				if !privacyRuneEqual(plain[i+k], tr[k], lit.fold) {
					ok = false
					break
				}
			}
			if ok {
				end := i + tn
				if !privacyIsWordRune(last) || end == n || !privacyIsWordRune(plain[end]) {
					privacyMarkRange(mask, i, end)
					i = end - 1
					continue
				}
			}
		}
		if lit.minPrefix < tn {
			k := 1
			for k < tn && i+k < n && privacyRuneEqual(plain[i+k], tr[k], lit.fold) {
				k++
			}
			if k >= lit.minPrefix && k < tn && privacyIsWordRune(tr[k-1]) {
				if i+k == n || !privacyIsWordRune(plain[i+k]) {
					privacyMarkRange(mask, i, i+k)
					i = i + k - 1
				}
			}
		}
	}
}

func privacyByteToRune(text string) []int {
	b2r := make([]int, len(text)+1)
	ri := 0
	for bi := 0; bi < len(text); {
		_, size := utf8.DecodeRuneInString(text[bi:])
		if size <= 0 {
			size = 1
		}
		for k := bi; k < bi+size && k < len(b2r); k++ {
			b2r[k] = ri
		}
		bi += size
		ri++
	}
	b2r[len(text)] = ri
	return b2r
}

func privacyMarkRegex(mask []bool, text string, b2r []int, re *regexp.Regexp, fix func(text string, s, e int) (int, int, bool)) {
	for _, loc := range re.FindAllStringIndex(text, -1) {
		s, e := loc[0], loc[1]
		if fix != nil {
			var ok bool
			s, e, ok = fix(text, s, e)
			if !ok || e <= s {
				continue
			}
		}
		if s < 0 || s >= len(b2r) {
			continue
		}
		if e > len(text) {
			e = len(text)
		}
		rs, reIdx := b2r[s], b2r[e]
		if reIdx > len(mask) {
			reIdx = len(mask)
		}
		privacyMarkRange(mask, rs, reIdx)
	}
}

func privacyPrevRune(text string, s int) (rune, bool) {
	if s <= 0 {
		return 0, false
	}
	r, _ := utf8.DecodeLastRuneInString(text[:s])
	return r, true
}

func privacyNextRune(text string, e int) (rune, int, bool) {
	if e >= len(text) {
		return 0, 0, false
	}
	r, size := utf8.DecodeRuneInString(text[e:])
	return r, size, true
}

func privacyTrimEnd(text string, s, e int, cut string) (int, int, bool) {
	frag := text[s:e]
	trimmed := strings.TrimRight(frag, cut)
	if trimmed == "" {
		return s, s, false
	}
	return s, s + len(trimmed), true
}

func privacyFixWinPath(text string, s, e int) (int, int, bool) {
	// Reject the "p:/" inside "http://": a drive letter must start a token.
	if prev, ok := privacyPrevRune(text, s); ok && (privacyIsWordRune(prev) || prev == '-') {
		return 0, 0, false
	}
	return privacyTrimEnd(text, s, e, ".,;:!?)]}")
}

func privacyFixUNCPath(text string, s, e int) (int, int, bool) {
	return privacyTrimEnd(text, s, e, ".,;:!?)]}")
}

func privacyFixHomePath(text string, s, e int) (int, int, bool) {
	if prev, ok := privacyPrevRune(text, s); ok && privacyIsWordRune(prev) {
		return 0, 0, false
	}
	return privacyTrimEnd(text, s, e, ".,;:!?)]}")
}

func privacyFixPosixPath(text string, s, e int) (int, int, bool) {
	if prev, ok := privacyPrevRune(text, s); ok {
		switch prev {
		case ' ', '\t', '\n', '(', '[', '{', '"', '\'', '=', '·', '•', '›', ',', '|', '>', '→':
		default:
			return 0, 0, false
		}
	}
	// Drop a trailing period that belongs to the surrounding sentence.
	frag := text[s:e]
	trimmed := strings.TrimRight(frag, ".")
	if trimmed == "" {
		return s, s, false
	}
	return s, s + len(trimmed), true
}

func privacyFixIPv4(text string, s, e int) (int, int, bool) {
	if prev, ok := privacyPrevRune(text, s); ok {
		if prev == '.' || privacyIsWordRune(prev) {
			return 0, 0, false
		}
	}
	if next, size, ok := privacyNextRune(text, e); ok {
		if next == '.' {
			// A trailing sentence period is fine; a dotted continuation is not
			// an IPv4 address.
			if nn, _, ok2 := privacyNextRune(text, e+size); ok2 && privacyIsWordRune(nn) {
				return 0, 0, false
			}
		} else if privacyIsWordRune(next) || next == ':' {
			return 0, 0, false
		}
	}
	ip := text[s:e]
	if net.ParseIP(ip) == nil {
		return 0, 0, false
	}
	return s, e, true
}

func privacyFixIPv6(text string, s, e int) (int, int, bool) {
	// The candidate pattern can swallow a trailing sentence period.
	trimmed := strings.TrimRight(text[s:e], ".")
	if trimmed == "" || !strings.Contains(trimmed, ":") {
		return 0, 0, false
	}
	e2 := s + len(trimmed)
	if prev, ok := privacyPrevRune(text, s); ok {
		if privacyIsWordRune(prev) || prev == ':' || prev == '.' {
			return 0, 0, false
		}
	}
	if next, size, ok := privacyNextRune(text, e2); ok {
		if privacyIsWordRune(next) || next == ':' {
			return 0, 0, false
		}
		if next == '.' {
			if nn, _, ok2 := privacyNextRune(text, e2+size); ok2 && privacyIsWordRune(nn) {
				return 0, 0, false
			}
		}
	}
	if net.ParseIP(trimmed) == nil {
		return 0, 0, false
	}
	return s, e2, true
}

func privacyFixFile(text string, s, e int) (int, int, bool) {
	// Reject the first pieces of longer dotted names such as host.tail.ts.net.
	if next, size, ok := privacyNextRune(text, e); ok {
		if privacyIsWordRune(next) {
			return 0, 0, false
		}
		if next == '.' {
			if nn, _, ok2 := privacyNextRune(text, e+size); ok2 && privacyIsWordRune(nn) {
				return 0, 0, false
			}
		}
	}
	return s, e, true
}

func privacyFixDotEnv(text string, s, e int) (int, int, bool) {
	if prev, ok := privacyPrevRune(text, s); ok {
		if privacyIsWordRune(prev) || prev == '.' || prev == '-' || prev == '_' || prev == '~' || prev == '/' || prev == '\\' {
			// A leading path separator is handled by the path rules; only a
			// standalone .env token belongs to the file rules.
			if prev != '/' && prev != '\\' {
				return 0, 0, false
			}
		}
	}
	if next, _, ok := privacyNextRune(text, e); ok && (privacyIsWordRune(next) || next == '.') {
		return 0, 0, false
	}
	return s, e, true
}

// Ensure the geo import is retained if future location collectors move.
var _ = geo.Location{}
