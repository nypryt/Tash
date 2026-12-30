package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/platform"
)

const (
	// CatalogRepo is the GitHub repository that hosts the downloadable plugin
	// catalog. Only folders with a valid plugin.json are shown.
	CatalogRepo = "nypryt/Tash-Plugins"
)

// CatalogEntry is a validated plugin listed in the remote Tash-Plugins repo.
type CatalogEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	Entry       string `json:"entry"`
	Interval    int    `json:"interval"`
	Timeout     int    `json:"timeout"`
	Dir         string `json:"dir"`
	Installed   bool   `json:"installed"`
	LocalState  string `json:"local_state,omitempty"` // enabled, disabled, broken, ""
}

// CatalogClient fetches and installs plugins from the Tash-Plugins GitHub repo.
// The fields are exported so tests and mirrors can point at another server.
type CatalogClient struct {
	APIBase string
	RawBase string
	Repo    string
	Branch  string
	Client  *http.Client
}

// DefaultCatalogClient returns a client for github.com/nypryt/Tash-Plugins.
func DefaultCatalogClient() *CatalogClient {
	return &CatalogClient{
		APIBase: "https://api.github.com",
		RawBase: "https://raw.githubusercontent.com",
		Repo:    CatalogRepo,
		Branch:  "main",
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *CatalogClient) normalized() *CatalogClient {
	out := *c
	if out.APIBase == "" {
		out.APIBase = "https://api.github.com"
	}
	if out.RawBase == "" {
		out.RawBase = "https://raw.githubusercontent.com"
	}
	if out.Repo == "" {
		out.Repo = CatalogRepo
	}
	if out.Branch == "" {
		out.Branch = "main"
	}
	if out.Client == nil {
		out.Client = &http.Client{Timeout: 15 * time.Second}
	}
	return &out
}

type githubContent struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Type        string `json:"type"`
	Size        int64  `json:"size"`
	DownloadURL string `json:"download_url"`
}

func (c *CatalogClient) contentsURL(path string) string {
	escaped := make([]string, 0)
	for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
		if part == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(part))
	}
	u := strings.TrimRight(c.APIBase, "/") + "/repos/" + c.Repo + "/contents"
	if len(escaped) > 0 {
		u += "/" + strings.Join(escaped, "/")
	}
	return u + "?ref=" + url.QueryEscape(c.Branch)
}

func (c *CatalogClient) rawURL(path string) string {
	escaped := make([]string, 0)
	for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
		if part == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(part))
	}
	return strings.TrimRight(c.RawBase, "/") + "/" + c.Repo + "/" + url.PathEscape(c.Branch) + "/" + strings.Join(escaped, "/")
}

func (c *CatalogClient) get(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json, application/json, */*")
	req.Header.Set("User-Agent", "Tash/"+versionString())
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(body))
		if len(msg) > 120 {
			msg = msg[:120]
		}
		if msg != "" {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("response is too large")
	}
	return data, nil
}

func (c *CatalogClient) listContents(ctx context.Context, path string) ([]githubContent, error) {
	data, err := c.get(ctx, c.contentsURL(path), 1<<20)
	if err != nil {
		return nil, err
	}
	var entries []githubContent
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse directory listing: %w", err)
	}
	return entries, nil
}

var errNotFound = errors.New("not found")

func versionString() string {
	// Kept local so this file doesn't create a dependency cycle through version.
	return "1"
}

// FetchCatalog lists plugin folders in the remote repository and returns only
// entries whose plugin.json is valid plugin format. Invalid or missing
// manifests (for example placeholder folders) are skipped.
func (c *CatalogClient) FetchCatalog(ctx context.Context, cfg config.Config, local []PluginStatus) ([]CatalogEntry, error) {
	cc := c.normalized()
	roots, err := cc.listContents(ctx, "")
	if err != nil {
		return nil, err
	}
	var dirs []githubContent
	seen := map[string]bool{}
	for _, e := range roots {
		if e.Type != "dir" || strings.HasPrefix(e.Name, ".") {
			continue
		}
		if !extIDRe.MatchString(e.Name) || seen[e.Name] {
			continue
		}
		seen[e.Name] = true
		dirs = append(dirs, e)
		if len(dirs) >= 64 {
			break
		}
	}
	localState := map[string]PluginStatus{}
	for _, st := range local {
		localState[st.ID] = st
	}
	type result struct {
		entry CatalogEntry
		ok    bool
	}
	results := make([]result, len(dirs))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, d := range dirs {
		wg.Add(1)
		go func(i int, d githubContent) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			manifestPath := strings.Trim(d.Path, "/") + "/plugin.json"
			data, err := cc.get(ctx, cc.rawURL(manifestPath), 128<<10)
			if err != nil {
				return
			}
			mf, err := validateRemoteManifest(data, cfg)
			if err != nil {
				return
			}
			e := CatalogEntry{
				ID: mf.ID, Name: mf.Name, Version: mf.Version,
				Description: mf.Description, Author: mf.Author, Entry: mf.Entry,
				Interval: mf.Interval, Timeout: mf.Timeout, Dir: d.Path,
			}
			if st, ok := localState[mf.ID]; ok {
				e.Installed = true
				switch {
				case st.Broken:
					e.LocalState = "broken"
				case !st.Enabled:
					e.LocalState = "disabled"
				default:
					e.LocalState = "enabled"
				}
			}
			results[i] = result{entry: e, ok: true}
		}(i, d)
	}
	wg.Wait()
	var out []CatalogEntry
	for _, r := range results {
		if r.ok {
			out = append(out, r.entry)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].ID) < strings.ToLower(out[j].ID) })
	return out, nil
}

func validateRemoteManifest(data []byte, cfg config.Config) (Manifest, error) {
	var mf Manifest
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if err := dec.Decode(&mf); err != nil {
		return Manifest{}, fmt.Errorf("invalid plugin.json: %w", err)
	}
	mf.ID = strings.TrimSpace(mf.ID)
	if !idRe.MatchString(mf.ID) {
		return Manifest{}, fmt.Errorf("invalid id %q", mf.ID)
	}
	if strings.TrimSpace(mf.Name) == "" {
		return Manifest{}, errors.New("name is required")
	}
	entry := strings.TrimSpace(mf.Entry)
	if entry == "" || filepath.IsAbs(entry) {
		return Manifest{}, errors.New("entry must be a relative path")
	}
	clean := filepath.Clean(entry)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return Manifest{}, errors.New("entry escapes the plugin folder")
	}
	mf.Entry = entry
	mf.Version = strings.TrimSpace(mf.Version)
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
	for k := range mf.Env {
		if err := validateEnvName(k); err != nil {
			return Manifest{}, err
		}
	}
	if err := validateExtensions(&mf); err != nil {
		return Manifest{}, err
	}
	return mf, nil
}

// Install downloads a catalog plugin into the local plugins folder. Files are
// written to a temporary folder first, validated, then swapped into place so a
// failed download or invalid manifest never leaves a half-installed plugin.
func (c *CatalogClient) Install(ctx context.Context, cfg config.Config, id string) (Manifest, error) {
	cc := c.normalized()
	id = strings.ToLower(strings.TrimSpace(id))
	if !idRe.MatchString(id) {
		return Manifest{}, fmt.Errorf("invalid plugin id %q", id)
	}
	roots, err := cc.listContents(ctx, "")
	if err != nil {
		return Manifest{}, err
	}
	var dir *githubContent
	// Prefer a folder whose name matches the requested id; fall back to any
	// valid catalog entry whose manifest declares that id.
	var candidates []githubContent
	for i := range roots {
		e := &roots[i]
		if e.Type != "dir" || strings.HasPrefix(e.Name, ".") || !extIDRe.MatchString(e.Name) {
			continue
		}
		if e.Name == id {
			dir = e
			break
		}
		candidates = append(candidates, *e)
	}
	if dir == nil {
		for _, cand := range candidates {
			data, gerr := cc.get(ctx, cc.rawURL(strings.Trim(cand.Path, "/")+"/plugin.json"), 128<<10)
			if gerr != nil {
				continue
			}
			mf, verr := validateRemoteManifest(data, cfg)
			if verr == nil && mf.ID == id {
				c := cand
				dir = &c
				break
			}
		}
	}
	if dir == nil {
		return Manifest{}, fmt.Errorf("plugin %q was not found in the catalog (run `tash plugins catalog` to see valid entries)", id)
	}
	// Collect files recursively.
	var files []githubContent
	var walk func(path string, depth int) error
	walk = func(path string, depth int) error {
		if depth > 4 {
			return errors.New("plugin folder is nested too deeply")
		}
		entries, lerr := cc.listContents(ctx, path)
		if lerr != nil {
			return lerr
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name, ".") || strings.Contains(e.Name, "\\") || strings.Contains(e.Name, "/") {
				continue
			}
			switch e.Type {
			case "dir":
				if err := walk(e.Path, depth+1); err != nil {
					return err
				}
			case "file":
				if len(files) >= 200 {
					return errors.New("plugin has too many files")
				}
				files = append(files, e)
			}
		}
		return nil
	}
	if err := walk(strings.Trim(dir.Path, "/"), 0); err != nil {
		return Manifest{}, fmt.Errorf("list plugin files: %w", err)
	}
	if len(files) == 0 {
		return Manifest{}, errors.New("plugin folder has no files")
	}
	root := cfg.PluginDir()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return Manifest{}, err
	}
	tmpDir, err := os.MkdirTemp(root, ".install-*")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(tmpDir)
	basePrefix := strings.Trim(dir.Path, "/") + "/"
	var total int64
	const maxTotal = 16 << 20
	for _, f := range files {
		if f.Size > maxTotal {
			return Manifest{}, fmt.Errorf("file %s is too large", f.Name)
		}
		total += f.Size
		if total > maxTotal {
			return Manifest{}, errors.New("plugin download is too large")
		}
		rel := strings.TrimPrefix(f.Path, basePrefix)
		rel = strings.TrimPrefix(rel, "/")
		clean := filepath.Clean(filepath.FromSlash(rel))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.IsAbs(clean) {
			continue
		}
		dl := f.DownloadURL
		if dl == "" {
			dl = cc.rawURL(f.Path)
		}
		if !strings.HasPrefix(dl, "http://") && !strings.HasPrefix(dl, "https://") {
			return Manifest{}, fmt.Errorf("unsupported download URL for %s", f.Name)
		}
		data, derr := cc.get(ctx, dl, 4<<20)
		if derr != nil {
			return Manifest{}, fmt.Errorf("download %s: %w", f.Name, derr)
		}
		dest := filepath.Join(tmpDir, clean)
		if derr := os.MkdirAll(filepath.Dir(dest), 0o700); derr != nil {
			return Manifest{}, derr
		}
		mode := os.FileMode(0o600)
		if err := os.WriteFile(dest, data, mode); err != nil {
			return Manifest{}, err
		}
	}
	manifestPath := filepath.Join(tmpDir, "plugin.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return Manifest{}, errors.New("downloaded plugin is missing plugin.json")
	}
	mf, err := validateRemoteManifest(data, cfg)
	if err != nil {
		return Manifest{}, err
	}
	if mf.ID != id {
		return Manifest{}, fmt.Errorf("plugin manifest id %q does not match requested id %q", mf.ID, id)
	}
	mf.Dir = tmpDir
	if err := validateManifest(&mf, tmpDir, cfg); err != nil {
		return Manifest{}, err
	}
	// Mark the entry script executable on Unix when it is launched directly.
	entryPath := filepath.Join(tmpDir, filepath.FromSlash(mf.Entry))
	if !platform.IsWindows() {
		if st, serr := os.Stat(entryPath); serr == nil && st.Mode().IsRegular() {
			_ = os.Chmod(entryPath, 0o755)
		}
	}
	target := filepath.Join(root, id)
	backup := target + ".old-" + time.Now().Format("20060102150405")
	hadOld := false
	if _, serr := os.Stat(target); serr == nil {
		if err := os.Rename(target, backup); err != nil {
			return Manifest{}, fmt.Errorf("prepare install: %w", err)
		}
		hadOld = true
	}
	mf.Dir = target
	if err := os.Rename(tmpDir, target); err != nil {
		if hadOld {
			_ = os.Rename(backup, target)
		}
		return Manifest{}, fmt.Errorf("install plugin: %w", err)
	}
	if hadOld {
		_ = os.RemoveAll(backup)
	}
	// Validate from the final location.
	b, err := os.ReadFile(filepath.Join(target, "plugin.json"))
	if err != nil {
		return Manifest{}, err
	}
	if err := json.Unmarshal(b, &mf); err != nil {
		return Manifest{}, err
	}
	mf.Dir = target
	if err := validateManifest(&mf, target, cfg); err != nil {
		_ = os.RemoveAll(target)
		if hadOld {
			_ = os.Rename(backup, target)
		}
		return Manifest{}, err
	}
	return mf, nil
}

// FetchCatalog lists valid downloadable plugins from the default repo.
func (m *Manager) FetchCatalog(ctx context.Context) ([]CatalogEntry, error) {
	m.mu.Lock()
	cfg := m.cfg
	statuses := m.StatusesLocked()
	m.mu.Unlock()
	return DefaultCatalogClient().FetchCatalog(ctx, cfg, statuses)
}

// StatusesLocked returns statuses without locking (caller holds m.mu).
func (m *Manager) StatusesLocked() []PluginStatus {
	_, statuses := m.collectLocked(m.cfg)
	return statuses
}

// InstallFromCatalog downloads and installs one valid catalog plugin, then
// rescans the local plugins folder.
func (m *Manager) InstallFromCatalog(ctx context.Context, id string) (Manifest, error) {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	mf, err := DefaultCatalogClient().Install(ctx, cfg, id)
	if err != nil {
		return Manifest{}, err
	}
	if err := m.Reload(); err != nil {
		return Manifest{}, err
	}
	return mf, nil
}

// Remove deletes an installed plugin folder after checking it is contained in
// the plugins directory, then rescans.
func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	cfg := m.cfg
	m.mu.Unlock()
	id = strings.TrimSpace(id)
	if !idRe.MatchString(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	root := cfg.PluginDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realRoot, err = filepath.Abs(realRoot)
	if err != nil {
		return err
	}
	target := filepath.Join(realRoot, id)
	// Refuse to follow a symlinked plugin folder out of the plugins directory.
	if st, lerr := os.Lstat(target); lerr != nil {
		return lerr
	} else if st.Mode()&os.ModeSymlink != 0 {
		return errors.New("refusing to remove a symlinked plugin folder")
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return m.Reload()
}
