// Package plugins discovers and runs user plugins. A plugin is a folder with
// a plugin.json manifest and an executable or script. Plugins receive context
// as JSON on stdin and return widgets as JSON on stdout.
package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/execx"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/version"
)

type Manifest struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Version     string            `json:"version,omitempty"`
	Description string            `json:"description,omitempty"`
	Author      string            `json:"author,omitempty"`
	Entry       string            `json:"entry"`
	Args        []string          `json:"args,omitempty"`
	Interval    int               `json:"interval,omitempty"`
	Timeout     int               `json:"timeout,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Dir         string            `json:"-"`

	// Extension points. All fields are optional and older manifests remain
	// valid unchanged.
	Modules        []ModuleSpec      `json:"modules,omitempty"`
	Settings       []SettingSpec     `json:"settings,omitempty"`
	Tabs           []TabSpec         `json:"tabs,omitempty"`
	Cards          []CardSpec        `json:"cards,omitempty"`
	CatalogApps    []CatalogAppSpec  `json:"catalog_apps,omitempty"`
	Permissions    []string          `json:"permissions,omitempty"`
	Concurrency    int               `json:"concurrency,omitempty"`
	RenameModules  map[string]string `json:"rename_modules,omitempty"`
	RemoveModules  []string          `json:"remove_modules,omitempty"`
	RenameSettings map[string]string `json:"rename_settings,omitempty"`
	RemoveSettings []string          `json:"remove_settings,omitempty"`
}

// Widget is one piece of plugin output shown on the Deck and Plugins pages.
type Widget struct {
	Title  string    `json:"title"`
	Value  string    `json:"value"`
	Detail string    `json:"detail,omitempty"`
	Status string    `json:"status,omitempty"`
	Spark  []float64 `json:"sparkline,omitempty"`
	Tab    string    `json:"tab,omitempty"`
}

type Result struct {
	Widgets    []Widget  `json:"widgets,omitempty"`
	Error      string    `json:"error,omitempty"`
	At         time.Time `json:"at"`
	DurationMS int64     `json:"duration_ms"`
}

type PluginStatus struct {
	Manifest
	Enabled bool
	Broken  bool
	Last    Result
}

// Input is passed to plugins as JSON on stdin.
type Input struct {
	Protocol    int            `json:"protocol"`
	Plugin      string         `json:"plugin"`
	Hostname    string         `json:"hostname"`
	OS          string         `json:"os"`
	Arch        string         `json:"arch"`
	Version     string         `json:"tash_version"`
	Time        time.Time      `json:"time"`
	Config      map[string]any `json:"config,omitempty"`
	Permissions []string       `json:"permissions,omitempty"`
}

type cached struct {
	widgets []Widget
	errText string
	at      time.Time
	dur     time.Duration
}

type pluginFlight struct {
	done chan struct{}
	res  Result
}

type Manager struct {
	mu        sync.Mutex
	cfg       config.Config
	manifests []Manifest
	broken    []PluginStatus
	cache     map[string]cached
	flights   map[string][]*pluginFlight
}

var (
	idRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func NewManager(cfg config.Config) *Manager {
	m := &Manager{cfg: cfg, cache: map[string]cached{}, flights: map[string][]*pluginFlight{}}
	_ = m.Reload()
	return m
}

// SetConfig updates the manager's view of configuration (enabled plugins,
// auto-run, timeout defaults and the plugin directory).
func (m *Manager) SetConfig(cfg config.Config) {
	m.mu.Lock()
	oldDir := m.cfg.PluginDir()
	m.cfg = cfg
	newDir := cfg.PluginDir()
	m.mu.Unlock()
	if oldDir != newDir {
		_ = m.Reload()
	}
}

func (m *Manager) Dir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg.PluginDir()
}

// Reload rescans the plugin directory.
func (m *Manager) Reload() error {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	dir := cfg.PluginDir()

	var manifests []Manifest
	var broken []PluginStatus
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		_ = os.MkdirAll(dir, 0o700)
		entries = nil
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pdir := filepath.Join(dir, e.Name())
		brokenEntry := func(msg string) PluginStatus {
			return PluginStatus{
				Manifest: Manifest{ID: e.Name(), Name: e.Name(), Dir: pdir},
				Broken:   true,
				Last:     Result{Error: msg, At: time.Now()},
			}
		}
		b, err := os.ReadFile(filepath.Join(pdir, "plugin.json"))
		if err != nil {
			broken = append(broken, brokenEntry("plugin.json: "+err.Error()))
			continue
		}
		var mf Manifest
		if err := json.Unmarshal(b, &mf); err != nil {
			broken = append(broken, brokenEntry("plugin.json: "+err.Error()))
			continue
		}
		mf.Dir = pdir
		if err := validateManifest(&mf, pdir, cfg); err != nil {
			st := brokenEntry(err.Error())
			if mf.ID != "" {
				st.ID = mf.ID
			}
			if mf.Name != "" {
				st.Name = mf.Name
			}
			broken = append(broken, st)
			continue
		}
		manifests = append(manifests, mf)
	}
	sort.SliceStable(manifests, func(i, j int) bool { return manifests[i].ID < manifests[j].ID })
	sort.SliceStable(broken, func(i, j int) bool { return broken[i].ID < broken[j].ID })

	m.mu.Lock()
	m.manifests = manifests
	m.broken = broken
	alive := map[string]bool{}
	for _, mf := range manifests {
		alive[mf.ID] = true
	}
	for id := range m.cache {
		if !alive[id] {
			delete(m.cache, id)
		}
	}
	m.mu.Unlock()
	return nil
}

func validateManifest(mf *Manifest, dir string, cfg config.Config) error {
	mf.ID = strings.TrimSpace(mf.ID)
	if !idRe.MatchString(mf.ID) {
		return fmt.Errorf("invalid id %q (use lowercase letters, digits, - and _)", mf.ID)
	}
	if strings.TrimSpace(mf.Name) == "" {
		mf.Name = mf.ID
	}
	if mf.Version == "" {
		mf.Version = "0.0.0"
	}
	if mf.Interval == 0 {
		mf.Interval = 60
	}
	if mf.Interval < 5 {
		mf.Interval = 5
	}
	if mf.Interval > 86400 {
		mf.Interval = 86400
	}
	if mf.Timeout == 0 {
		mf.Timeout = cfg.Plugins.TimeoutSeconds
		if mf.Timeout <= 0 {
			mf.Timeout = 15
		}
	}
	if mf.Timeout < 1 {
		mf.Timeout = 1
	}
	if mf.Timeout > 120 {
		mf.Timeout = 120
	}
	envKeys := make([]string, 0, len(mf.Env))
	for k := range mf.Env {
		envKeys = append(envKeys, k)
	}
	sort.Strings(envKeys)
	for _, k := range envKeys {
		if err := validateEnvName(k); err != nil {
			return err
		}
	}
	if _, err := resolveEntry(dir, mf.Entry); err != nil {
		return err
	}
	if err := validateExtensions(mf); err != nil {
		return err
	}
	return nil
}

// validateEnvName rejects malformed environment variable names and the
// reserved TASH_* prefix. Plugins cannot override the variables Tash injects
// into every run (TASH_PLUGIN_ID, TASH_HOSTNAME, ...).
func validateEnvName(k string) error {
	if !envNameRe.MatchString(k) {
		return fmt.Errorf("invalid environment variable name %q", k)
	}
	if strings.HasPrefix(strings.ToUpper(k), "TASH_") {
		return fmt.Errorf("environment variable %q uses reserved TASH_ prefix", k)
	}
	return nil
}

func resolveEntry(dir, entry string) (string, error) {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return "", errors.New("entry is required")
	}
	if filepath.IsAbs(entry) {
		return "", errors.New("entry must be a relative path inside the plugin folder")
	}
	clean := filepath.Clean(entry)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("entry escapes the plugin folder")
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("resolve plugin folder: %w", err)
	}
	realDir, err = filepath.Abs(realDir)
	if err != nil {
		return "", fmt.Errorf("resolve plugin folder: %w", err)
	}
	full := filepath.Join(realDir, clean)
	// Resolve every symlink in the entry path before checking containment, so
	// a link placed inside the plugin folder cannot point at a script or
	// secret outside it.
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("entry not found: %s", entry)
		}
		return "", fmt.Errorf("resolve entry: %w", err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve entry: %w", err)
	}
	rel, err := filepath.Rel(realDir, resolved)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errors.New("entry escapes the plugin folder")
	}
	st, err := os.Stat(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("entry not found: %s", entry)
		}
		return "", fmt.Errorf("stat entry: %w", err)
	}
	if st.IsDir() {
		return "", fmt.Errorf("entry is a directory: %s", entry)
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("entry is not a regular file: %s", entry)
	}
	return resolved, nil
}

func commandFor(mf Manifest) (string, []string, error) {
	entry, err := resolveEntry(mf.Dir, mf.Entry)
	if err != nil {
		return "", nil, err
	}
	ext := strings.ToLower(filepath.Ext(entry))
	extra := append([]string{}, mf.Args...)
	switch ext {
	case ".ps1":
		ps := platform.Which("pwsh", "powershell.exe", "powershell")
		if ps == "" {
			return "", nil, errors.New("PowerShell is required to run " + filepath.Base(entry))
		}
		args := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", entry}
		return ps, append(args, extra...), nil
	case ".sh":
		sh := platform.Which("/bin/sh", "sh", "bash")
		if sh == "" {
			return "", nil, errors.New("sh is required to run " + filepath.Base(entry))
		}
		return sh, append([]string{entry}, extra...), nil
	case ".bat", ".cmd":
		if !platform.IsWindows() {
			return "", nil, errors.New("batch files only run on Windows")
		}
		return "cmd.exe", append([]string{"/c", entry}, extra...), nil
	case ".py":
		py := platform.Which("python3", "python", "py")
		if py == "" {
			return "", nil, errors.New("Python is required to run " + filepath.Base(entry))
		}
		return py, append([]string{entry}, extra...), nil
	case ".js":
		node := platform.Which("node", "node.exe")
		if node == "" {
			return "", nil, errors.New("Node.js is required to run " + filepath.Base(entry))
		}
		return node, append([]string{entry}, extra...), nil
	default:
		return entry, extra, nil
	}
}

func (m *Manager) RunNow(ctx context.Context, id string) (Result, error) {
	m.mu.Lock()
	cfg := m.cfg
	var mf Manifest
	found := false
	for _, candidate := range m.manifests {
		if candidate.ID == id {
			mf = candidate
			found = true
			break
		}
	}
	m.mu.Unlock()
	if !found {
		return Result{}, fmt.Errorf("plugin %q not found or invalid", id)
	}
	res := m.runShared(ctx, cfg, mf)
	return res, nil
}

// runShared ensures at most one plugin process runs per plugin id at a time.
// Callers that overlap with an in-flight run join it instead of starting a
// duplicate process; only the leader stores the result, so a slower older run
// can never overwrite a result from a newer one.
func (m *Manager) runShared(ctx context.Context, cfg config.Config, mf Manifest) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	limit := mf.Concurrency
	if limit < 1 {
		limit = 1
	}
	m.mu.Lock()
	if m.flights == nil {
		m.flights = map[string][]*pluginFlight{}
	}
	if active := m.flights[mf.ID]; len(active) > 0 && (limit == 1 || len(active) >= limit) {
		f := active[0]
		m.mu.Unlock()
		select {
		case <-f.done:
			return f.res
		case <-ctx.Done():
			return Result{At: time.Now(), Error: ctx.Err().Error()}
		}
	}
	f := &pluginFlight{done: make(chan struct{})}
	m.flights[mf.ID] = append(m.flights[mf.ID], f)
	m.mu.Unlock()

	res := m.run(ctx, cfg, mf)
	f.res = res
	m.store(mf.ID, res)
	m.mu.Lock()
	list := m.flights[mf.ID]
	for i, candidate := range list {
		if candidate == f {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(m.flights, mf.ID)
	} else {
		m.flights[mf.ID] = list
	}
	m.mu.Unlock()
	close(f.done)
	return res
}

func (m *Manager) store(id string, res Result) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cache[id] = cached{
		widgets: append([]Widget(nil), res.Widgets...),
		errText: res.Error,
		at:      res.At,
		dur:     time.Duration(res.DurationMS) * time.Millisecond,
	}
}

func (m *Manager) run(ctx context.Context, cfg config.Config, mf Manifest) Result {
	start := time.Now()
	res := Result{At: start}
	timeout := time.Duration(mf.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmdName, args, err := commandFor(mf)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	host, _ := os.Hostname()
	input := Input{
		Protocol:    1,
		Plugin:      mf.ID,
		Hostname:    host,
		OS:          platform.Current(),
		Arch:        platform.ArchLabel(),
		Version:     version.Version,
		Time:        start,
		Config:      EffectiveConfig(mf, cfg, mf.ID),
		Permissions: append([]string(nil), mf.Permissions...),
	}
	inputJSON, _ := json.Marshal(input)
	env, replaceEnv := pluginEnvironment(cfg, mf, host)
	r := execx.RunOpts(rctx, execx.Options{
		Timeout:    timeout + time.Second,
		Dir:        mf.Dir,
		Env:        env,
		ReplaceEnv: replaceEnv,
		Stdin:      inputJSON,
	}, cmdName, args...)
	res.DurationMS = time.Since(start).Milliseconds()
	if !r.OK() {
		if r.TimedOut || errors.Is(rctx.Err(), context.DeadlineExceeded) {
			res.Error = fmt.Sprintf("timed out after %s", timeout)
			return res
		}
		msg := strings.TrimSpace(r.Stderr)
		if msg == "" {
			msg = r.Summary()
		}
		res.Error = condense(msg)
		return res
	}
	widgets, perr := parseOutput(r.Stdout, mf)
	if perr != nil {
		res.Error = perr.Error()
		return res
	}
	res.Widgets = widgets
	return res
}

// pluginEnvAllowlist is the base environment passed to plugins when
// plugins.inherit_env is false. It keeps ordinary interpreters and tools
// working while leaving host credentials and unrelated variables behind.
var pluginEnvAllowlist = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "SHELL": true,
	"TMPDIR": true, "TMP": true, "TEMP": true, "TZ": true, "LANG": true,
	"LC_ALL": true, "SystemRoot": true, "SYSTEMROOT": true, "windir": true,
	"ComSpec": true, "PATHEXT": true, "USERPROFILE": true, "HOMEDRIVE": true,
	"HOMEPATH": true, "APPDATA": true, "LOCALAPPDATA": true,
	"ProgramFiles": true, "ProgramFiles(x86)": true, "ProgramData": true,
	"NUMBER_OF_PROCESSORS": true, "PROCESSOR_ARCHITECTURE": true, "OS": true,
}

func restrictedBaseEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		i := strings.IndexByte(kv, '=')
		if i <= 0 {
			continue
		}
		key := kv[:i]
		check := key
		if platform.IsWindows() {
			check = strings.ToUpper(key)
		}
		allowed := false
		for candidate := range pluginEnvAllowlist {
			c := candidate
			if platform.IsWindows() {
				c = strings.ToUpper(c)
			}
			if c == check {
				allowed = true
				break
			}
		}
		if allowed {
			out = append(out, kv)
		}
	}
	return out
}

// pluginEnvironment builds the child environment. With inherit_env enabled
// the host environment is inherited and these values are appended. Otherwise
// the child starts from the allowlisted base environment only; plugins are
// never sandboxed and still run with the user's privileges.
func pluginEnvironment(cfg config.Config, mf Manifest, host string) ([]string, bool) {
	env := make([]string, 0, 8+len(mf.Env))
	if !cfg.Plugins.InheritEnv {
		env = append(env, restrictedBaseEnv()...)
	}
	env = append(env,
		"TASH_PLUGIN_ID="+mf.ID,
		"TASH_PLUGIN_DIR="+mf.Dir,
		"TASH_HOSTNAME="+host,
		"TASH_OS="+platform.Current(),
		"TASH_ARCH="+platform.ArchLabel(),
		"TASH_VERSION="+version.Version,
		"TASH_PLUGIN_PERMISSIONS="+strings.Join(mf.Permissions, ","),
	)
	keys := make([]string, 0, len(mf.Env))
	for k := range mf.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		// validateManifest rejects these, but stay defensive for callers that
		// build a Manifest directly.
		if validateEnvName(k) != nil {
			continue
		}
		env = append(env, k+"="+mf.Env[k])
	}
	return env, !cfg.Plugins.InheritEnv
}

func condense(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		return truncRunes(line, 200)
	}
	return "plugin failed"
}

// Collect runs due plugins and returns all cached widgets plus statuses.
func (m *Manager) Collect(ctx context.Context) ([]Widget, []PluginStatus) {
	m.mu.Lock()
	cfg := m.cfg
	manifests := append([]Manifest(nil), m.manifests...)
	m.mu.Unlock()

	var due []Manifest
	if cfg.Plugins.AutoRun {
		now := time.Now()
		for _, mf := range manifests {
			if cfg.IsPluginDisabled(mf.ID) {
				continue
			}
			m.mu.Lock()
			c, ok := m.cache[mf.ID]
			m.mu.Unlock()
			if !ok || now.Sub(c.at) >= time.Duration(mf.Interval)*time.Second {
				due = append(due, mf)
			}
		}
	}
	if len(due) > 0 {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for _, mf := range due {
			wg.Add(1)
			go func(mf Manifest) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				_ = m.runShared(ctx, cfg, mf)
			}(mf)
		}
		wg.Wait()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	return m.collectLocked(cfg)
}

func (m *Manager) collectLocked(cfg config.Config) ([]Widget, []PluginStatus) {
	var widgets []Widget
	statuses := make([]PluginStatus, 0, len(m.manifests)+len(m.broken))
	for _, mf := range m.manifests {
		enabled := !cfg.IsPluginDisabled(mf.ID)
		st := PluginStatus{Manifest: mf, Enabled: enabled}
		if c, ok := m.cache[mf.ID]; ok {
			st.Last = Result{
				Widgets:    append([]Widget(nil), c.widgets...),
				Error:      c.errText,
				At:         c.at,
				DurationMS: c.dur.Milliseconds(),
			}
		}
		statuses = append(statuses, st)
		if enabled && st.Last.Error == "" {
			widgets = append(widgets, st.Last.Widgets...)
		}
	}
	statuses = append(statuses, m.broken...)
	return widgets, statuses
}

// Statuses returns plugin statuses without running anything.
func (m *Manager) Statuses() []PluginStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, statuses := m.collectLocked(m.cfg)
	return statuses
}

// Count returns enabled, broken and total plugin counts.
func (m *Manager) Count() (enabled, broken int) {
	for _, st := range m.Statuses() {
		if st.Broken {
			broken++
		} else if st.Enabled {
			enabled++
		}
	}
	return enabled, broken
}

func parseOutput(out string, mf Manifest) ([]Widget, error) {
	s := strings.TrimSpace(out)
	if s == "" {
		return nil, errors.New("plugin produced no output")
	}
	var wrap struct {
		Widgets []Widget `json:"widgets"`
	}
	if err := json.Unmarshal([]byte(s), &wrap); err == nil && wrap.Widgets != nil {
		if len(wrap.Widgets) == 0 {
			return nil, errors.New("plugin returned an empty widgets list")
		}
		return normalizeWidgets(wrap.Widgets, mf), nil
	}
	var single Widget
	if err := json.Unmarshal([]byte(s), &single); err == nil && (single.Title != "" || single.Value != "") {
		return normalizeWidgets([]Widget{single}, mf), nil
	}
	var many []Widget
	if err := json.Unmarshal([]byte(s), &many); err == nil && len(many) > 0 && (many[0].Title != "" || many[0].Value != "") {
		return normalizeWidgets(many, mf), nil
	}
	// Plain text is accepted as a single widget.
	lines := strings.Split(s, "\n")
	value := truncRunes(strings.TrimSpace(lines[0]), 120)
	detail := ""
	if len(lines) > 1 {
		detail = truncRunes(strings.Join(strings.Fields(strings.Join(lines[1:], " ")), " "), 300)
	}
	return []Widget{{
		Title:  mf.Name,
		Value:  value,
		Detail: detail,
		Status: "ok",
	}}, nil
}

func normalizeWidgets(in []Widget, mf Manifest) []Widget {
	if len(in) > 8 {
		in = in[:8]
	}
	out := make([]Widget, 0, len(in))
	for _, w := range in {
		w.Title = strings.TrimSpace(w.Title)
		if w.Title == "" {
			w.Title = mf.Name
		}
		w.Title = truncRunes(w.Title, 60)
		w.Value = truncRunes(strings.TrimSpace(w.Value), 160)
		w.Detail = truncRunes(strings.TrimSpace(w.Detail), 400)
		w.Status = strings.ToLower(strings.TrimSpace(w.Status))
		switch w.Status {
		case "ok", "warn", "err":
		default:
			w.Status = "ok"
		}
		w.Tab = truncRunes(strings.TrimSpace(w.Tab), 40)
		if len(w.Spark) > 64 {
			w.Spark = w.Spark[:64]
		}
		clean := w.Spark[:0]
		for _, f := range w.Spark {
			if !math.IsNaN(f) && !math.IsInf(f, 0) {
				clean = append(clean, f)
			}
		}
		if len(clean) == 0 {
			w.Spark = nil
		} else {
			w.Spark = append([]float64(nil), clean...)
		}
		if w.Value == "" {
			w.Value = "—"
		}
		out = append(out, w)
	}
	return out
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

// CreateSample installs a working sample plugin (idempotent). It returns the
// plugin folder and whether it was created.
func (m *Manager) CreateSample() (string, bool, error) {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	dir := filepath.Join(cfg.PluginDir(), "sample")
	manifestPath := filepath.Join(dir, "plugin.json")
	if _, err := os.Stat(manifestPath); err == nil {
		_ = m.Reload()
		return dir, false, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return dir, false, err
	}
	entry := "sample.sh"
	if platform.IsWindows() {
		entry = "sample.ps1"
	}
	mf := Manifest{
		ID:          "sample",
		Name:        "Sample Plugin",
		Version:     "1.0.0",
		Description: "Shows the current time. Copy this folder as a starting point for your own Tash plugins.",
		Author:      "you",
		Entry:       entry,
		Interval:    30,
		Timeout:     10,
	}
	b, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return dir, false, err
	}
	if err := os.WriteFile(manifestPath, append(b, '\n'), 0o600); err != nil {
		return dir, false, err
	}
	scriptPath := filepath.Join(dir, entry)
	var script string
	mode := os.FileMode(0o644)
	if platform.IsWindows() {
		script = `$now = Get-Date -Format "HH:mm:ss"
$payload = @{
  widgets = @(
    @{
      title = "Sample plugin"
      value = $now
      detail = "Edit sample.ps1 in the Tash plugins folder to build your own widget."
      status = "ok"
    }
  )
} | ConvertTo-Json -Depth 6
Write-Output $payload
`
	} else {
		mode = 0o755
		script = `#!/bin/sh
now=$(date +%H:%M:%S)
printf '{"widgets":[{"title":"Sample plugin","value":"%s","detail":"Edit sample.sh in the Tash plugins folder to build your own widget.","status":"ok"}]}\n' "$now"
`
	}
	if err := os.WriteFile(scriptPath, []byte(script), mode); err != nil {
		return dir, false, err
	}
	_ = os.Chmod(scriptPath, mode)
	if err := m.Reload(); err != nil {
		return dir, false, err
	}
	return dir, true, nil
}
