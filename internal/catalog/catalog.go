// Package catalog is Tash's embedded app store: curated Docker Compose
// templates and native install plans, with no remote catalog fetch.
package catalog

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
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
	Apps []App
	byID map[string]App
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
	return m, nil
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

// WriteCompose renders and writes the app's compose file.
func (i *Installer) WriteCompose(app App) (string, error) {
	mgr, err := Load()
	if err != nil {
		return "", err
	}
	rendered, err := mgr.RenderCompose(app, i.Cfg)
	if err != nil {
		return "", err
	}
	path := i.ComposePath(app)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(rendered), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// CheckPorts returns human-readable conflicts for the app's host ports.
func (i *Installer) CheckPorts(app App) []string {
	var conflicts []string
	for _, p := range app.Ports {
		if p.Port < 1 {
			continue
		}
		network := strings.ToLower(p.Proto)
		if network == "" {
			network = "tcp"
		}
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Port))
		conn, err := net.Listen(network, addr)
		if err != nil {
			conflicts = append(conflicts, fmt.Sprintf("%s :%d (%s)", p.Label, p.Port, network))
			continue
		}
		_ = conn.Close()
	}
	return conflicts
}

func composeArgs(prefix []string, project, file string, rest ...string) []string {
	args := append([]string{}, prefix...)
	args = append(args, "-p", project, "-f", file)
	args = append(args, rest...)
	return args
}

// InstallDocker writes the compose file and brings the stack up.
func (i *Installer) InstallDocker(ctx context.Context, app App, log func(string)) error {
	if !app.IsDocker() {
		return fmt.Errorf("%s is not a Docker app", app.ID)
	}
	path, err := i.WriteCompose(app)
	if err != nil {
		return err
	}
	bin := docker.FindBinary()
	if bin == "" {
		return fmt.Errorf("docker is not installed")
	}
	composeBin, prefix, _, _, ok := docker.ComposeCommand(ctx, bin)
	if !ok {
		return fmt.Errorf("Docker Compose v2 is not available")
	}
	args := composeArgs(prefix, "tash-"+app.ID, path, "up", "-d", "--remove-orphans")
	if log != nil {
		log("docker " + strings.Join(args, " "))
	}
	res := execx.Run(ctx, 20*time.Minute, composeBin, args...)
	if log != nil && res.Output() != "" {
		log(res.Output())
	}
	if !res.OK() {
		return fmt.Errorf("compose up failed: %s", res.Summary())
	}
	return nil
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
