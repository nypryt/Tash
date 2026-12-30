package ui

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/tashnet"
)

// nasPreviewMsg is delivered after a remote NAS file has been fetched to a
// temporary local copy so it can be previewed with the platform application.
type nasPreviewMsg struct {
	path string
	err  error
}

var (
	nasVideoExts = map[string]bool{
		".mp4": true, ".m4v": true, ".mkv": true, ".avi": true, ".mov": true,
		".webm": true, ".wmv": true, ".flv": true, ".mpg": true, ".mpeg": true,
		".ts": true, ".m2ts": true, ".3gp": true, ".ogv": true,
	}
	nasImageExts = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".bmp": true,
		".tif": true, ".tiff": true, ".svg": true, ".ico": true, ".avif": true, ".heic": true,
	}
	nasGIFExts = map[string]bool{
		".gif": true,
	}
	nasAudioExts = map[string]bool{
		".mp3": true, ".wav": true, ".flac": true, ".ogg": true, ".oga": true,
		".m4a": true, ".aac": true, ".opus": true, ".wma": true, ".aiff": true,
	}
	nasTextExts = map[string]bool{
		".txt": true, ".text": true, ".md": true, ".markdown": true, ".log": true,
		".json": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true,
		".cfg": true, ".conf": true, ".csv": true, ".tsv": true, ".xml": true,
		".html": true, ".htm": true, ".css": true, ".js": true, ".ts": true,
		".jsx": true, ".tsx": true, ".go": true, ".py": true, ".rb": true,
		".java": true, ".c": true, ".h": true, ".cpp": true, ".hpp": true,
		".cs": true, ".rs": true, ".sh": true, ".bash": true, ".zsh": true,
		".ps1": true, ".bat": true, ".cmd": true, ".sql": true, ".env": true,
		".gitignore": true, ".dockerfile": true, "dockerfile": true, "makefile": true,
		"readme": true, "license": true,
	}
)

// nasFileKind classifies a NAS file by extension so preview can pick the
// default GUI application or Tash's built-in text viewer.
func nasFileKind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		ext = strings.ToLower(filepath.Base(name))
	}
	switch {
	case nasGIFExts[ext]:
		return "gif"
	case nasVideoExts[ext]:
		return "video"
	case nasImageExts[ext]:
		return "image"
	case nasAudioExts[ext]:
		return "audio"
	case nasTextExts[ext]:
		return "text"
	}
	return "other"
}

func nasIsMediaKind(kind string) bool {
	switch kind {
	case "video", "gif", "image", "audio":
		return true
	}
	return false
}

// launchDetached starts a GUI application without tying it to Tash's lifetime.
func launchDetached(name string, args ...string) error {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}

// Test seams: tests replace these to observe launches without starting GUI
// applications.
var (
	nasGUICommand = platform.GUIOpenCommand
	nasLaunch     = launchDetached
)

// openGUIFile starts the platform GUI opener for path. It returns false when
// no GUI opener is available or starting it failed, so callers can silently
// skip previews on headless systems.
func openGUIFile(path string) bool {
	name, args, ok := nasGUICommand(path)
	if !ok {
		return false
	}
	return nasLaunch(name, args...) == nil
}

// previewLocalNASFile opens path according to its type:
//   - video, GIF, images and audio: default GUI application when available,
//     otherwise silently do nothing;
//   - text files: Tash's scrollable text preview;
//   - other files: Tash's text preview when the content is text, otherwise
//     the default GUI application when available (silently otherwise).
func (a *App) previewLocalNASFile(path string) tea.Cmd {
	kind := nasFileKind(path)
	if kind == "text" {
		data, err := readTextPreview(path)
		if err != nil {
			return a.setToast("Could not preview " + filepath.Base(path) + ": " + err.Error())
		}
		a.openDetail(filepath.Base(path), textPreviewLines(data, path))
		a.detailScroll = 0
		return nil
	}
	if kind == "other" {
		// Plain-text files without a recognized extension are still text.
		if data, err := readTextPreview(path); err == nil {
			a.openDetail(filepath.Base(path), textPreviewLines(data, path))
			a.detailScroll = 0
			return nil
		}
	}
	// Media types (video, GIF, image, audio) open in the desktop default
	// application when one is available. On headless systems or when no
	// opener exists, fall back to a toast so the open action never feels dead.
	if !openGUIFile(path) {
		return a.setToast("No desktop viewer available for " + filepath.Base(path) + " — saved at " + path)
	}
	return nil
}

const maxTextPreviewBytes = 512 * 1024

func readTextPreview(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, os.ErrInvalid
	}
	limit := int64(maxTextPreviewBytes)
	if info.Size() < limit {
		limit = info.Size()
	}
	buf := make([]byte, limit)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return nil, err
	}
	buf = buf[:n]
	if bytes.IndexByte(buf, 0) >= 0 {
		return nil, os.ErrInvalid
	}
	return buf, nil
}

func textPreviewLines(data []byte, path string) []string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 || (len(lines) == 1 && lines[0] == "") {
		lines = []string{"(empty file)"}
	}
	return lines
}

// previewNASSelected handles the nas_open binding on the selected NAS entry.
func (a *App) previewNASSelected() tea.Cmd {
	e, ok := a.nasSelected()
	if !ok {
		return nil
	}
	if e.Dir {
		if _, isPeer := a.nasTargetPeer(); isPeer {
			return a.setToast("Remote folders stay on their device — press enter to browse or download files")
		}
		if a.demo {
			return a.setToast("Demo mode — " + e.Path + " is simulated")
		}
		p, err := tashnet.LocalNASPath(a.cfg, e.Path)
		if err != nil {
			return a.setToast("Could not open: " + err.Error())
		}
		return a.openTarget(p)
	}
	if a.demo {
		return a.setToast("Demo mode — " + e.Path + " is simulated")
	}
	if peer, isPeer := a.nasTargetPeer(); isPeer {
		dest := filepath.Join(os.TempDir(), "tash-nas-preview", platform.SafeName(e.Name))
		kind := nasFileKind(e.Name)
		if kind != "text" && kind != "other" {
			if _, _, ok := nasGUICommand(dest); !ok {
				// No desktop viewer: save a copy to Downloads so the file can
				// still be opened there.
				cmd := a.nasDownload(e)
				return tea.Batch(a.setToast("Downloading "+e.Name+" to Downloads — no desktop viewer is available"), cmd)
			}
		}
		cfg, ctx := a.cfg, a.ctx
		port := nasPeerPort(peer, cfg.Tashnet.Port)
		entryPath := e.Path
		return func() tea.Msg {
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return nasPreviewMsg{err: err}
			}
			_, err := tashnet.NASDownload(ctx, peer.IP, port, cfg.Tashnet.Key, entryPath, dest, 8*time.Second)
			if err != nil {
				return nasPreviewMsg{err: err}
			}
			return nasPreviewMsg{path: dest}
		}
	}
	p, err := tashnet.LocalNASPath(a.cfg, e.Path)
	if err != nil {
		return a.setToast("Could not open: " + err.Error())
	}
	return a.previewLocalNASFile(p)
}
