package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tashnet"
)

func nasPreviewTestApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("TASH_HOME", t.TempDir())
	cfg := demoCfg()
	cfg.TermsAccepted = true
	cfg.Modules.NAS = true
	cfg.NAS.Enabled = true
	cfg.NAS.Directory = filepath.Join(t.TempDir(), "nasroot")
	a := NewApp(cfg, "", false)
	t.Cleanup(a.cancel)
	return a
}

func stubNASGUI(t *testing.T, command func(string) (string, []string, bool), launch func(string, ...string) error) {
	t.Helper()
	origCmd, origLaunch := nasGUICommand, nasLaunch
	nasGUICommand, nasLaunch = command, launch
	t.Cleanup(func() { nasGUICommand, nasLaunch = origCmd, origLaunch })
}

func TestNASFileKindsAndDemoMedia(t *testing.T) {
	cases := map[string]string{
		"notes.md": "text", "readme.txt": "text", "config.json": "text",
		"sunset.jpg": "image", "logo.png": "image", "anim.gif": "gif",
		"demo-clip.mp4": "video", "movie.mkv": "video",
		"podcast-ep12.mp3": "audio", "archive.zip": "other", "noext": "other",
	}
	for name, want := range cases {
		if got := nasFileKind(name); got != want {
			t.Errorf("nasFileKind(%q)=%q want %q", name, got, want)
		}
	}

	root := demoNASList("/")
	media := demoNASList("/media")
	byPath := map[string]tashnet.NASEntry{}
	for _, e := range append(root.Entries, media.Entries...) {
		byPath[e.Path] = e
	}
	for p, kind := range map[string]string{
		"/notes.md": "text", "/media/sunset.jpg": "image", "/media/demo-clip.mp4": "video", "/media/podcast-ep12.mp3": "audio",
	} {
		e, ok := byPath[p]
		if !ok {
			t.Errorf("demo NAS is missing %s", p)
			continue
		}
		if got := nasFileKind(e.Name); got != kind {
			t.Errorf("demo %s kind = %q, want %q", p, got, kind)
		}
	}
}

func TestPreviewLocalNASTextOpensDetail(t *testing.T) {
	a := nasPreviewTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(path, []byte("# Notes\nhello from the NAS\r\nsecond line"), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	stubNASGUI(t,
		func(string) (string, []string, bool) { called = true; return "open", nil, true },
		func(string, ...string) error { return nil })
	cmd := a.previewLocalNASFile(path)
	if cmd != nil {
		t.Errorf("text preview returned unexpected command")
	}
	if called {
		t.Error("text preview should not launch a GUI opener")
	}
	if a.overlay != overlayDetail {
		t.Fatalf("text preview did not open detail overlay: %v", a.overlay)
	}
	body := strings.Join(a.detailLines, "\n")
	if !strings.Contains(body, "# Notes") || !strings.Contains(body, "second line") {
		t.Errorf("preview body missing content:\n%s", body)
	}
	if !strings.Contains(a.detailTitle, "notes.md") {
		t.Errorf("detail title = %q", a.detailTitle)
	}
}

func TestPreviewLocalNASImageVideoOpenWithGUI(t *testing.T) {
	for _, name := range []string{"sunset.jpg", "demo-clip.mp4", "anim.gif", "podcast.mp3"} {
		t.Run(name, func(t *testing.T) {
			a := nasPreviewTestApp(t)
			dir := t.TempDir()
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, []byte("binary-data"), 0o600); err != nil {
				t.Fatal(err)
			}
			var gotName string
			var gotArgs []string
			stubNASGUI(t,
				func(p string) (string, []string, bool) {
					if p != path {
						t.Errorf("opener path = %q, want %q", p, path)
					}
					return "viewer", []string{p}, true
				},
				func(n string, args ...string) error {
					gotName, gotArgs = n, args
					return nil
				})
			cmd := a.previewLocalNASFile(path)
			if cmd != nil {
				t.Errorf("media preview returned unexpected command")
			}
			if gotName != "viewer" || len(gotArgs) != 1 || gotArgs[0] != path {
				t.Errorf("launched %q %v", gotName, gotArgs)
			}
			if a.overlay != overlayNone {
				t.Errorf("media preview should not open text detail overlay: %v", a.overlay)
			}
		})
	}
}

func TestPreviewLocalNASMediaFallsBackToToastWhenNoViewer(t *testing.T) {
	a := nasPreviewTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "sunset.jpg")
	if err := os.WriteFile(path, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	stubNASGUI(t,
		func(string) (string, []string, bool) { return "", nil, false },
		func(string, ...string) error { t.Fatal("launch should not be called"); return nil })
	cmd := a.previewLocalNASFile(path)
	if cmd == nil {
		t.Fatal("expected a toast command")
	}
	_ = cmd()
	if !strings.Contains(a.toast, "No desktop viewer available") || !strings.Contains(a.toast, path) {
		t.Errorf("toast = %q", a.toast)
	}
}

func TestPreviewLocalNASUnknownBinaryUsesGUI(t *testing.T) {
	a := nasPreviewTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "blob.bin")
	// Contains a NUL byte so it is not treated as text.
	if err := os.WriteFile(path, []byte{0x00, 0x01, 0x02, 0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	launched := false
	stubNASGUI(t,
		func(p string) (string, []string, bool) { return "viewer", []string{p}, true },
		func(string, ...string) error { launched = true; return nil })
	_ = a.previewLocalNASFile(path)
	if !launched {
		t.Error("binary unknown-kind file should open in the GUI viewer")
	}
}

func TestPreviewNASSelectedLocalTextAndMedia(t *testing.T) {
	a := nasPreviewTestApp(t)
	root := a.cfg.NAS.Directory
	if err := os.MkdirAll(filepath.Join(root, "media"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("NAS note body"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "media", "sunset.jpg"), []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Local text file.
	a.nasDir = "/"
	a.nasTarget = 0
	a.nasPeerKey = a.nasTargetKey()
	a.nasList = &tashnet.NASList{Path: "/", Entries: []tashnet.NASEntry{
		{Name: "notes.md", Path: "/notes.md"},
		{Name: "media", Path: "/media", Dir: true},
	}}
	a.nasCursor = 0
	stubNASGUI(t,
		func(string) (string, []string, bool) { return "", nil, false },
		func(string, ...string) error { return nil })
	_ = a.previewNASSelected()
	if a.overlay != overlayDetail {
		t.Fatalf("local text NAS entry did not open detail preview")
	}
	if body := strings.Join(a.detailLines, "\n"); !strings.Contains(body, "NAS note body") {
		t.Errorf("preview body = %q", body)
	}

	// Local image file launches the GUI viewer.
	a.overlay = overlayNone
	a.nasDir = "/media"
	a.nasPeerKey = a.nasTargetKey()
	a.nasList = &tashnet.NASList{Path: "/media", Entries: []tashnet.NASEntry{
		{Name: "sunset.jpg", Path: "/media/sunset.jpg"},
	}}
	a.nasCursor = 0
	launchedPath := ""
	stubNASGUI(t,
		func(p string) (string, []string, bool) { return "viewer", []string{p}, true },
		func(_ string, args ...string) error {
			if len(args) > 0 {
				launchedPath = args[0]
			}
			return nil
		})
	_ = a.previewNASSelected()
	if launchedPath != filepath.Join(root, "media", "sunset.jpg") {
		t.Errorf("launched path = %q", launchedPath)
	}

	// Demo mode reports the simulated file instead of touching disk.
	demo := NewApp(demoCfg(), "", true)
	t.Cleanup(demo.cancel)
	demo.nasDir = "/media"
	demo.nasApplyDemo()
	demo.nasCursor = 0
	_ = demo.previewNASSelected()
	if !strings.Contains(demo.toast, "Demo mode") {
		t.Errorf("demo toast = %q", demo.toast)
	}
}

func TestPreviewNASRemoteMediaWithoutGUIQueuesDownload(t *testing.T) {
	a := nasPreviewTestApp(t)
	a.snap.Tashnet.Peers = []tashnet.Peer{{Name: "peer", IP: "100.64.0.9", SameNetwork: true}}
	a.nasTarget = 1
	a.nasDir = "/media"
	a.nasPeerKey = a.nasTargetKey()
	a.nasList = &tashnet.NASList{Path: "/media", Entries: []tashnet.NASEntry{
		{Name: "demo-clip.mp4", Path: "/media/demo-clip.mp4", Size: 1024},
	}}
	a.nasCursor = 0
	stubNASGUI(t,
		func(string) (string, []string, bool) { return "", nil, false },
		func(string, ...string) error { return nil })
	cmd := a.previewNASSelected()
	if cmd == nil {
		t.Fatal("expected download batch command")
	}
	if !strings.Contains(a.toast, "Downloading demo-clip.mp4 to Downloads") {
		t.Errorf("toast = %q", a.toast)
	}
}

func TestNASBackupDemoAndAlertClear(t *testing.T) {
	a := NewApp(demoCfg(), "", true)
	t.Cleanup(a.cancel)
	cmd := a.nasBackupCommand()
	if cmd == nil {
		t.Fatal("expected demo backup toast")
	}
	_ = cmd()
	if !strings.Contains(a.toast, "Demo mode") {
		t.Errorf("backup demo toast = %q", a.toast)
	}
	a.addAlert(snapshot.Alert{ID: "nas-corruption", Severity: "err", Title: "NAS", At: time.Now()})
	found := false
	for _, al := range a.snap.Alerts {
		if al.ID == "nas-corruption" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected alert after add")
	}
	a.clearAlert("nas-corruption")
	for _, al := range a.snap.Alerts {
		if al.ID == "nas-corruption" {
			t.Fatal("alert was not cleared")
		}
	}
}
