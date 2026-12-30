// Package catalog is Tash's embedded app store: curated Docker Compose
// templates and native install plans, with no remote catalog fetch.
package catalog

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/execx"
	"tash.dev/tash/internal/platform"
)

//go:embed catalog.json
var catalogJSON []byte

//go:embed compose/*.yaml
var composeFS embed.FS

type Port struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Port  int    `json:"port"`
	Proto string `json:"proto,omitempty"`
}

type App struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Icon        string              `json:"icon,omitempty"`
	Tagline     string              `json:"tagline"`
	Description string              `json:"description"`
	Category    string              `json:"category"`
	Tags        []string            `json:"tags,omitempty"`
	Homepage    string              `json:"homepage,omitempty"`
	Kind        string              `json:"kind"` // docker or system
	Popular     bool                `json:"popular,omitempty"`
	Ports       []Port              `json:"ports,omitempty"`
	WebUI       string              `json:"webui,omitempty"`
	Notes       []string            `json:"notes,omitempty"`
	Requires    []string            `json:"requires,omitempty"`
	Detect      []string            `json:"detect,omitempty"`
	Install     map[string][]string `json:"install,omitempty"`
	Uninstall   map[string][]string `json:"uninstall,omitempty"`
	Compose     string              `json:"-"`
}

func (a App) IsDocker() bool { return a.Kind == "docker" }
func (a App) IsSystem() bool { return a.Kind == "system" }

func (a App) PortValue(key string) int {
	for _, p := range a.Ports {
		if p.Key == key {
			return p.Port
		}
	}
	return 0
}

func (a App) PrimaryPort() (Port, bool) {
	for _, p := range a.Ports {
		if p.Key == "web" {
			return p, true
		}
	}
	if len(a.Ports) > 0 {
		return a.Ports[0], true
	}
	return Port{}, false
}

func (a App) WebURL() string {
	if a.WebUI == "" {
		return ""
	}
	out := a.WebUI
	for _, p := range a.Ports {
		out = strings.ReplaceAll(out, "{{"+p.Key+"}}", strconv.Itoa(p.Port))
	}
	return out
}

func (a App) Plan(goos string) []string {
	if a.Install == nil {
		return nil
	}
	if p, ok := a.Install[goos]; ok && len(p) > 0 {
		return p
	}
	if goos == "freebsd" {
		return a.Install["linux"]
	}
	return nil
}

func (a App) UninstallPlan(goos string) []string {
	if a.Uninstall == nil {
		return nil
	}
	if p, ok := a.Uninstall[goos]; ok && len(p) > 0 {
		return p
	}
	if goos == "freebsd" {
		return a.Uninstall["linux"]
	}
	return nil
}

type Manager struct {
	Apps   []App
	byID   map[string]App
	base   []App
	baseID map[string]App
}

type catalogFile struct {
	Version int   `json:"version"`
	Apps    []App `json:"apps"`
}

// Load parses and validates the embedded catalog.
func Load() (*Manager, error) {
	var cf catalogFile
	if err := json.Unmarshal(catalogJSON, &cf); err != nil {
		return nil, fmt.Errorf("parse catalog.json: %w", err)
	}
	m := &Manager{byID: map[string]App{}}
	for _, app := range cf.Apps {
		app := app
		if app.IsDocker() {
			b, err := composeFS.ReadFile("compose/" + app.ID + ".yaml")
			if err != nil {
				return nil, fmt.Errorf("catalog %s: missing compose template: %w", app.ID, err)
			}
			app.Compose = string(b)
		}
		if err := validate(app); err != nil {
			return nil, err
		}
		if _, exists := m.byID[app.ID]; exists {
			return nil, fmt.Errorf("catalog: duplicate app id %q", app.ID)
		}
		m.byID[app.ID] = app
		m.Apps = append(m.Apps, app)
	}
	m.base = append([]App(nil), m.Apps...)
	m.baseID = make(map[string]App, len(m.byID))
	for id, app := range m.byID {
		m.baseID[id] = app
	}
	return m, nil
}

// SetPluginApps replaces the extra apps contributed by plugins. Built-in apps
// always win on ID conflicts and invalid entries are ignored. It returns the
// number of plugin apps accepted.
func (m *Manager) SetPluginApps(extra []App) int {
	apps := append([]App(nil), m.base...)
	byID := make(map[string]App, len(m.baseID)+len(extra))
	for id, app := range m.baseID {
		byID[id] = app
	}
	added := 0
	for _, app := range extra {
		app.ID = strings.ToLower(strings.TrimSpace(app.ID))
		if app.ID == "" {
			continue
		}
		if _, exists := byID[app.ID]; exists {
			continue
		}
		if app.IsSystem() && len(app.Detect) == 0 {
			app.Detect = []string{app.ID}
		}
		if err := validate(app); err != nil {
			continue
		}
		byID[app.ID] = app
		apps = append(apps, app)
		added++
	}
	m.Apps = apps
	m.byID = byID
	return added
}

func (m *Manager) Get(id string) (App, bool) {
	a, ok := m.byID[strings.ToLower(strings.TrimSpace(id))]
	return a, ok
}

func (m *Manager) Categories() []string {
	out := []string{"All"}
	seen := map[string]bool{"All": true}
	for _, a := range m.Apps {
		if a.Category == "" || seen[a.Category] {
			continue
		}
		seen[a.Category] = true
		out = append(out, a.Category)
	}
	return out
}

// Search filters by category and a case-insensitive substring across name,
// tagline, tags and id.
func (m *Manager) Search(query, category string) []App {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []App
	for _, a := range m.Apps {
		if category != "" && category != "All" && !strings.EqualFold(a.Category, category) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(a.ID + " " + a.Name + " " + a.Tagline + " " + a.Description + " " + strings.Join(a.Tags, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Popular != out[j].Popular {
			return out[i].Popular
		}
		return false
	})
	return out
}

var tokenRe = regexp.MustCompile(`\{\{([a-z0-9_]+)\}\}`)

func validate(a App) error {
	if a.ID == "" || !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`).MatchString(a.ID) {
		return fmt.Errorf("catalog: invalid app id %q", a.ID)
	}
	if a.Name == "" || a.Description == "" || a.Category == "" {
		return fmt.Errorf("catalog %s: name, description and category are required", a.ID)
	}
	switch a.Kind {
	case "docker":
		if a.Compose == "" {
			return fmt.Errorf("catalog %s: empty compose template", a.ID)
		}
	case "system":
		if len(a.Install) == 0 {
			return fmt.Errorf("catalog %s: system app needs install plans", a.ID)
		}
		if len(a.Detect) == 0 {
			return fmt.Errorf("catalog %s: system app needs detect entries", a.ID)
		}
	default:
		return fmt.Errorf("catalog %s: unknown kind %q", a.ID, a.Kind)
	}
	portKeys := map[string]bool{}
	for _, p := range a.Ports {
		if p.Key == "" || !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(p.Key) {
			return fmt.Errorf("catalog %s: invalid port key %q", a.ID, p.Key)
		}
		if portKeys[p.Key] {
			return fmt.Errorf("catalog %s: duplicate port key %q", a.ID, p.Key)
		}
		portKeys[p.Key] = true
		if p.Port < 1 || p.Port > 65535 {
			return fmt.Errorf("catalog %s: port %d out of range", a.ID, p.Port)
		}
		switch strings.ToLower(strings.TrimSpace(p.Proto)) {
		case "", "tcp", "udp", "both", "tcp+udp", "tcp/udp":
		default:
			return fmt.Errorf("catalog %s: invalid port protocol %q", a.ID, p.Proto)
		}
	}
	allowed := map[string]bool{"data": true, "tz": true, "puid": true, "pgid": true, "name": true, "app": true}
	for k := range portKeys {
		allowed[k] = true
	}
	for _, token := range tokenRe.FindAllStringSubmatch(a.Compose, -1) {
		if !allowed[token[1]] {
			return fmt.Errorf("catalog %s: unknown compose token {{%s}}", a.ID, token[1])
		}
	}
	for _, token := range tokenRe.FindAllStringSubmatch(a.WebUI, -1) {
		if !portKeys[token[1]] {
			return fmt.Errorf("catalog %s: unknown webui token {{%s}}", a.ID, token[1])
		}
	}
	return nil
}

// RenderCompose substitutes catalog tokens with local paths and ports.
func (m *Manager) RenderCompose(app App, cfg config.Config) (string, error) {
	if !app.IsDocker() {
		return "", fmt.Errorf("%s is not a Docker app", app.ID)
	}
	tpl := app.Compose
	repl := map[string]string{
		"data": filepath.ToSlash(filepath.Join(cfg.DataDir(), app.ID)),
		"tz":   timezone(),
		"puid": strconv.Itoa(uid()),
		"pgid": strconv.Itoa(gid()),
		"name": app.Name,
		"app":  app.ID,
	}
	for _, p := range app.Ports {
		repl[p.Key] = strconv.Itoa(p.Port)
	}
	pairs := make([]string, 0, len(repl)*2)
	for k, v := range repl {
		pairs = append(pairs, "{{"+k+"}}", v)
	}
	out := strings.NewReplacer(pairs...).Replace(tpl)
	if tokenRe.MatchString(out) {
		return "", fmt.Errorf("catalog %s: unresolved template tokens", app.ID)
	}
	return out, nil
}

func timezone() string {
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" {
		return tz
	}
	name := time.Now().Location().String()
	if name == "" || name == "Local" {
		return "UTC"
	}
	return name
}

func uid() int {
	if platform.IsWindows() {
		return 1000
	}
	return os.Getuid()
}

func gid() int {
	if platform.IsWindows() {
		return 1000
	}
	return os.Getgid()
}

// Installer performs catalog installs/uninstalls.
type Installer struct {
	Cfg config.Config
}

func NewInstaller(cfg config.Config) *Installer { return &Installer{Cfg: cfg} }

func (i *Installer) ComposePath(app App) string {
	return filepath.Join(i.Cfg.StacksDir(), app.ID, "compose.yaml")
}

// Seams for tests so compose deployment and port probing can be exercised
// without Docker or real listeners.
var (
	findDockerBinary     = docker.FindBinary
	dockerComposeCommand = docker.ComposeCommand
	catalogExec          = execx.Run
	probeTCP             = func(addr string) error {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		return ln.Close()
	}
	probeUDP = func(addr string) error {
		pc, err := net.ListenPacket("udp", addr)
		if err != nil {
			return err
		}
		return pc.Close()
	}
)

func validateRenderedCompose(content string) error {
	s := strings.ReplaceAll(content, "\r\n", "\n")
	if strings.TrimSpace(s) == "" {
		return errors.New("rendered compose file is empty")
	}
	if strings.IndexByte(s, 0) >= 0 {
		return errors.New("rendered compose file contains NUL bytes")
	}
	if tokenRe.MatchString(s) {
		return errors.New("rendered compose file contains unresolved template tokens")
	}
	if !strings.Contains("\n"+s, "\nservices:") {
		return errors.New("rendered compose file has no services section")
	}
	return nil
}

func replaceFile(tmpName, path string) error {
	if err := os.Rename(tmpName, path); err != nil {
		// Windows can refuse replacement if a scanner has the file open.
		time.Sleep(30 * time.Millisecond)
		if err2 := os.Rename(tmpName, path); err2 != nil {
			return err
		}
	}
	return nil
}

// writeTempFile writes content to a synced owner-only temp file in dir and
// returns its path.
func writeTempFile(dir, pattern string, content []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		// Windows has limited POSIX permission support; not fatal.
		_ = err
	}
	if _, err := tmp.Write(content); err != nil {
		cleanup()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	return tmpName, nil
}

// prepareCompose renders the compose file to a temporary sibling file and
// validates the bytes that actually landed on disk. The caller must remove
// the temporary file if it is not renamed into place.
func (i *Installer) prepareCompose(app App) (tmpPath, path string, err error) {
	rendered, err := i.ComposePreview(app)
	if err != nil {
		return "", "", err
	}
	if err := validateRenderedCompose(rendered); err != nil {
		return "", "", err
	}
	path = i.ComposePath(app)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	tmpPath, err = writeTempFile(dir, ".compose-*.tmp", []byte(rendered))
	if err != nil {
		return "", "", err
	}
	got, err := os.ReadFile(tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", "", err
	}
	if string(got) != rendered {
		_ = os.Remove(tmpPath)
		return "", "", errors.New("temporary compose file verification failed")
	}
	if err := validateRenderedCompose(string(got)); err != nil {
		_ = os.Remove(tmpPath)
		return "", "", err
	}
	return tmpPath, path, nil
}

// WriteCompose renders and atomically writes the app's compose file. The
// previous file is only replaced after the new content has been written and
// validated in a temporary file.
func (i *Installer) WriteCompose(app App) (string, error) {
	tmpPath, path, err := i.prepareCompose(app)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpPath)
	if err := replaceFile(tmpPath, path); err != nil {
		return "", err
	}
	return path, nil
}

// PortConflict describes a host port that is occupied or could not be
// verified before installation. Detected conflicts are definite bind
// failures (address already in use); possible conflicts are probes that could
// not complete for another reason, such as a permission error.
type PortConflict struct {
	Port     Port
	Proto    string
	Address  string
	Detected bool
	Reason   string
}

func (c PortConflict) String() string {
	label := strings.TrimSpace(c.Port.Label)
	if label == "" {
		label = strings.TrimSpace(c.Port.Key)
	}
	if label == "" {
		label = "Port"
	}
	where := fmt.Sprintf(":%d/%s", c.Port.Port, c.Proto)
	if c.Detected {
		return fmt.Sprintf("%s %s is already in use", label, where)
	}
	reason := strings.TrimSpace(c.Reason)
	if reason == "" {
		reason = "probe failed"
	}
	return fmt.Sprintf("%s %s could not be verified (%s)", label, where, reason)
}

func intendedProtos(proto string) []string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "", "tcp":
		return []string{"tcp"}
	case "udp":
		return []string{"udp"}
	case "both", "tcp+udp", "tcp/udp":
		return []string{"tcp", "udp"}
	default:
		return nil
	}
}

func isAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "only one usage of each socket address") ||
		strings.Contains(msg, "eaddrinuse")
}

// CheckPortsDetailed probes each declared host port on the address Docker
// will publish it on: all interfaces (Compose templates do not specify a
// host IP). TCP and UDP are checked independently and failures are
// classified as detected conflicts or inconclusive probes.
func (i *Installer) CheckPortsDetailed(app App) []PortConflict {
	var conflicts []PortConflict
	for _, p := range app.Ports {
		if p.Port < 1 || p.Port > 65535 {
			continue
		}
		addr := net.JoinHostPort("", strconv.Itoa(p.Port))
		for _, proto := range intendedProtos(p.Proto) {
			var err error
			switch proto {
			case "tcp":
				err = probeTCP(addr)
			case "udp":
				err = probeUDP(addr)
			}
			if err == nil {
				continue
			}
			conflicts = append(conflicts, PortConflict{
				Port:     p,
				Proto:    proto,
				Address:  addr,
				Detected: isAddrInUse(err),
				Reason:   strings.TrimSpace(err.Error()),
			})
		}
	}
	return conflicts
}

// CheckPorts returns human-readable conflicts for the app's host ports.
func (i *Installer) CheckPorts(app App) []string {
	conflicts := i.CheckPortsDetailed(app)
	if len(conflicts) == 0 {
		return nil
	}
	out := make([]string, 0, len(conflicts))
	for _, c := range conflicts {
		out = append(out, c.String())
	}
	return out
}

func composeArgs(prefix []string, project, file string, rest ...string) []string {
	args := append([]string{}, prefix...)
	args = append(args, "-p", project, "-f", file)
	args = append(args, rest...)
	return args
}

// restoreCompose restores the previous compose file after a failed deploy.
func restoreCompose(path string, prev []byte, existed bool) error {
	if !existed {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(path)
	tmpName, err := writeTempFile(dir, ".compose-restore-*.tmp", prev)
	if err != nil {
		return err
	}
	defer os.Remove(tmpName)
	return replaceFile(tmpName, path)
}

// InstallDocker writes the compose file and brings the stack up. It validates
// the rendered compose in a temporary file before replacing any previous
// file, rechecks ports right before deployment, and restores the previous
// compose file and stack if deployment fails.
func (i *Installer) InstallDocker(ctx context.Context, app App, log func(string)) error {
	if !app.IsDocker() {
		return fmt.Errorf("%s is not a Docker app", app.ID)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	bin := findDockerBinary()
	if bin == "" {
		return fmt.Errorf("docker is not installed")
	}
	composeBin, prefix, _, _, ok := dockerComposeCommand(ctx, bin)
	if !ok {
		return fmt.Errorf("Docker Compose v2 is not available")
	}

	path := i.ComposePath(app)
	prev, prevErr := os.ReadFile(path)
	prevExists := prevErr == nil
	if prevErr != nil && !os.IsNotExist(prevErr) {
		return prevErr
	}

	tmpPath, path, err := i.prepareCompose(app)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	// Let Docker Compose validate the temporary file before it replaces the
	// live compose file.
	valArgs := composeArgs(prefix, "tash-"+app.ID, tmpPath, "config", "--quiet")
	vres := catalogExec(ctx, 30*time.Second, composeBin, valArgs...)
	if !vres.OK() {
		return fmt.Errorf("compose validation failed: %s", vres.Summary())
	}

	// Another process may claim a port between the UI's precheck and the
	// deploy; check again as late as possible.
	for _, c := range i.CheckPortsDetailed(app) {
		if c.Detected {
			return fmt.Errorf("port conflict: %s", c.String())
		}
		if log != nil {
			log("warning: " + c.String())
		}
	}

	if err := replaceFile(tmpPath, path); err != nil {
		return err
	}

	args := composeArgs(prefix, "tash-"+app.ID, path, "up", "-d", "--remove-orphans")
	if log != nil {
		log("docker " + strings.Join(args, " "))
	}
	res := catalogExec(ctx, 20*time.Minute, composeBin, args...)
	if log != nil && res.Output() != "" {
		log(res.Output())
	}
	if res.OK() {
		return nil
	}
	upErr := fmt.Errorf("compose up failed: %s", res.Summary())
	if err := restoreCompose(path, prev, prevExists); err != nil {
		return fmt.Errorf("%w; restoring previous compose failed: %v", upErr, err)
	}
	if !prevExists {
		return upErr
	}
	// Bring the previous version back up so the machine matches the restored
	// compose file.
	rctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rargs := composeArgs(prefix, "tash-"+app.ID, path, "up", "-d", "--remove-orphans")
	if log != nil {
		log("restoring previous compose: docker " + strings.Join(rargs, " "))
	}
	rres := catalogExec(rctx, 10*time.Minute, composeBin, rargs...)
	if log != nil && rres.Output() != "" {
		log(rres.Output())
	}
	if !rres.OK() {
		return fmt.Errorf("%w; previous compose restored but redeploy failed: %s", upErr, rres.Summary())
	}
	return fmt.Errorf("%w (previous compose restored)", upErr)
}

// UninstallDocker brings the stack down. Data is kept unless removeData.
func (i *Installer) UninstallDocker(ctx context.Context, app App, removeData bool, log func(string)) error {
	path := i.ComposePath(app)
	bin := docker.FindBinary()
	if bin == "" {
		return fmt.Errorf("docker is not installed")
	}
	composeBin, prefix, _, _, ok := docker.ComposeCommand(ctx, bin)
	if !ok {
		return fmt.Errorf("Docker Compose v2 is not available")
	}
	if _, err := os.Stat(path); err == nil {
		args := composeArgs(prefix, "tash-"+app.ID, path, "down", "--remove-orphans")
		res := execx.Run(ctx, 3*time.Minute, composeBin, args...)
		if log != nil && res.Output() != "" {
			log(res.Output())
		}
		if !res.OK() {
			return fmt.Errorf("compose down failed: %s", res.Summary())
		}
	}
	if removeData {
		if err := os.RemoveAll(filepath.Join(i.Cfg.DataDir(), app.ID)); err != nil {
			return err
		}
		_ = os.RemoveAll(filepath.Join(i.Cfg.StacksDir(), app.ID))
	}
	return nil
}

// DockerState inspects a collected docker snapshot for a catalog app.
func DockerState(app App, ds docker.Status) (installed, running bool) {
	for _, c := range ds.Containers {
		if c.App == app.ID || c.Project == "tash-"+app.ID {
			installed = true
			if c.Running {
				running = true
			}
		}
	}
	for _, s := range ds.Stacks {
		if s.Name == "tash-"+app.ID {
			installed = true
			if s.Running > 0 || strings.HasPrefix(s.Status, "running") {
				running = true
			}
		}
	}
	return installed, running
}

// SystemInstalled checks native app detection paths.
func SystemInstalled(app App) bool {
	if !app.IsSystem() {
		return false
	}
	return platform.Which(app.Detect...) != ""
}

// Installed is the generic detection helper for both app kinds.
func Installed(app App, ds docker.Status) (installed, running bool) {
	if app.IsDocker() {
		return DockerState(app, ds)
	}
	ok := SystemInstalled(app)
	return ok, ok
}

// RunSystemCommands runs native install/uninstall plans in the user's
// terminal, allowing sudo/UAC prompts.
func RunSystemCommands(ctx context.Context, cmds []string) error {
	for _, line := range cmds {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err := execx.RunShellInteractive(ctx, line); err != nil {
			return fmt.Errorf("command failed: %s: %w", line, err)
		}
	}
	return nil
}

func CurrentGOOS() string { return runtime.GOOS }

// ComposePreview returns the rendered compose file without writing it.
func (i *Installer) ComposePreview(app App) (string, error) {
	mgr, err := Load()
	if err != nil {
		return "", err
	}
	return mgr.RenderCompose(app, i.Cfg)
}
