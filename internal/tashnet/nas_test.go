package tashnet

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tash.dev/tash/internal/config"
)

func TestParseNASQuota(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"10", 10 << 30},
		{"10GB", 10 << 30},
		{"10 GiB", 10 << 30},
		{"2TB", 2 << 40},
		{"2TiB", 2 << 40},
		{"512MiB", 512 << 20},
		{"512mb", 512 << 20},
		{"2MiB", 2 << 20},
		{"64K", config.MinNASQuotaBytes}, // clamped to the minimum
		{"1B", config.MinNASQuotaBytes},  // clamped to the minimum
		{"0.5G", 512 << 20},
	}
	for _, tc := range cases {
		got, err := ParseNASQuota(tc.in)
		if err != nil {
			t.Errorf("ParseNASQuota(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseNASQuota(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", " ", "abc", "-5G", "0", "10XB", "G", "1e99T", "99999999T"} {
		if got, err := ParseNASQuota(bad); err == nil {
			t.Errorf("ParseNASQuota(%q) = %d, want error", bad, got)
		}
	}
}

func TestFormatNASBytes(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{-5, "0 B"},
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{10 << 30, "10.0 GiB"},
		{1536 << 20, "1.5 GiB"},
		{3 << 40, "3.0 TiB"},
	}
	for _, tc := range cases {
		if got := FormatNASBytes(tc.in); got != tc.want {
			t.Errorf("FormatNASBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNASLocalLifecycle(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: 1 << 20} // 1 MiB for tests
	if got, want := cfg.NASDir(), filepath.Join(os.Getenv("TASH_HOME"), "nas"); got != want {
		t.Fatalf("NASDir = %q, want %q", got, want)
	}

	info, err := LocalNASInfo(cfg)
	if err != nil {
		t.Fatalf("LocalNASInfo: %v", err)
	}
	if !info.Enabled || info.UsedBytes != 0 || info.QuotaBytes != 1<<20 {
		t.Fatalf("unexpected fresh info: %+v", info)
	}

	if _, err := LocalNASMkdir(cfg, "/docs/notes"); err != nil {
		t.Fatalf("LocalNASMkdir: %v", err)
	}
	if _, err := LocalNASMkdir(cfg, "/docs/notes"); !errors.Is(err, ErrNASExists) {
		t.Fatalf("duplicate mkdir err = %v, want ErrNASExists", err)
	}

	payload := []byte("hello nas")
	entry, err := LocalNASUpload(cfg, "/docs/notes/hello.txt", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("LocalNASUpload: %v", err)
	}
	if entry.Size != int64(len(payload)) || entry.Dir || entry.Path != "/docs/notes/hello.txt" {
		t.Fatalf("unexpected entry: %+v", entry)
	}

	// Overwriting replaces the file instead of double counting it.
	payload = []byte("hello again, nas")
	if _, err := LocalNASUpload(cfg, "/docs/notes/hello.txt", bytes.NewReader(payload)); err != nil {
		t.Fatalf("overwrite upload: %v", err)
	}

	list, err := LocalNASList(cfg, "/docs/notes")
	if err != nil {
		t.Fatalf("LocalNASList: %v", err)
	}
	if list.Path != "/docs/notes" || len(list.Entries) != 1 || list.Entries[0].Name != "hello.txt" {
		t.Fatalf("unexpected list: %+v", list)
	}
	if list.Info.UsedBytes != int64(len(payload)) || list.Info.Files != 1 || list.Info.Dirs != 2 {
		t.Fatalf("unexpected info: %+v", list.Info)
	}

	// Folders sort before files.
	if _, err := LocalNASUpload(cfg, "/docs/alpha.txt", strings.NewReader("a")); err != nil {
		t.Fatalf("upload alpha: %v", err)
	}
	list, err = LocalNASList(cfg, "/docs")
	if err != nil {
		t.Fatalf("LocalNASList /docs: %v", err)
	}
	if len(list.Entries) != 2 || !list.Entries[0].Dir || list.Entries[0].Name != "notes" {
		t.Fatalf("expected folders first, got %+v", list.Entries)
	}

	dest := filepath.Join(t.TempDir(), "out", "hello.txt")
	n, err := LocalNASDownload(cfg, "/docs/notes/hello.txt", dest)
	if err != nil {
		t.Fatalf("LocalNASDownload: %v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("downloaded %d bytes, want %d", n, len(payload))
	}
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, payload) {
		t.Fatalf("downloaded content = %q", got)
	}

	// Non-recursive delete refuses a non-empty folder.
	if err := LocalNASDelete(cfg, "/docs", false); !errors.Is(err, ErrNASNotEmpty) {
		t.Fatalf("non-recursive delete err = %v, want ErrNASNotEmpty", err)
	}
	if err := LocalNASDelete(cfg, "/docs", true); err != nil {
		t.Fatalf("recursive delete: %v", err)
	}
	if _, err := LocalNASList(cfg, "/docs"); !errors.Is(err, ErrNASNotFound) {
		t.Fatalf("list after delete err = %v, want ErrNASNotFound", err)
	}
	if err := LocalNASDelete(cfg, "/", true); !errors.Is(err, ErrNASInvalidPath) {
		t.Fatalf("deleting root err = %v, want ErrNASInvalidPath", err)
	}
}

func TestNASLocalQuota(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: 2 << 20} // 2 MiB
	big := make([]byte, 1<<20)
	if _, err := LocalNASUpload(cfg, "/one.bin", bytes.NewReader(big)); err != nil {
		t.Fatalf("first upload: %v", err)
	}
	if _, err := LocalNASUpload(cfg, "/two.bin", bytes.NewReader(big)); err != nil {
		t.Fatalf("second upload: %v", err)
	}
	if _, err := LocalNASUpload(cfg, "/three.bin", bytes.NewReader(big)); !errors.Is(err, ErrNASQuota) {
		t.Fatalf("over-quota upload err = %v, want ErrNASQuota", err)
	}
	// A rejected upload must not leave a partial file behind.
	list, err := LocalNASList(cfg, "/")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Entries) != 2 {
		t.Fatalf("expected 2 files after rejected upload, got %d", len(list.Entries))
	}
	for _, e := range list.Entries {
		if strings.HasPrefix(e.Name, nasTempPrefix) {
			t.Fatalf("temporary upload file leaked: %s", e.Name)
		}
	}
	// Replacing a file only needs space for the growth, so shrinking works.
	if _, err := LocalNASUpload(cfg, "/one.bin", strings.NewReader("tiny")); err != nil {
		t.Fatalf("shrink upload: %v", err)
	}
	if _, err := LocalNASUpload(cfg, "/one.bin", bytes.NewReader(big)); err != nil {
		t.Fatalf("re-grow upload: %v", err)
	}
}

func TestNASLocalRejectsTraversalAndDisabled(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: config.MinNASQuotaBytes}
	bad := []string{"/../escape", "..", "/a/../../b", "/a/./../../b", "C:/Windows", "/a:b", "/trailing.", "/nul\x00byte", "/.tash-upload-evil", "/dir/.tash-upload-old-1", strings.Repeat("x", 5000)}
	for _, p := range bad {
		if _, err := LocalNASUpload(cfg, p, strings.NewReader("x")); err == nil {
			t.Errorf("LocalNASUpload accepted bad path %q", p)
		}
		if _, err := LocalNASMkdir(cfg, p); err == nil {
			t.Errorf("LocalNASMkdir accepted bad path %q", p)
		}
	}
	// Backslashes are normalised, traversal still refused.
	if _, _, err := nasCleanPath(`\..\escape`); !errors.Is(err, ErrNASInvalidPath) {
		t.Errorf("backslash traversal err = %v, want ErrNASInvalidPath", err)
	}
	if _, err := LocalNASUpload(cfg, "/ok.txt", strings.NewReader("ok")); err != nil {
		t.Fatalf("valid upload: %v", err)
	}
	// A missing intermediate directory is not created implicitly on upload.
	if _, err := LocalNASUpload(cfg, "/missing/ok.txt", strings.NewReader("ok")); !errors.Is(err, ErrNASNotFound) {
		t.Errorf("upload into missing folder err = %v, want ErrNASNotFound", err)
	}
	if f, _, err := LocalNASOpen(cfg, "/ok.txt"); err != nil {
		t.Errorf("open err = %v", err)
	} else {
		f.Close()
	}

	cfg.NAS.Enabled = false
	if _, err := LocalNASList(cfg, "/"); !errors.Is(err, ErrNASDisabled) {
		t.Errorf("disabled list err = %v, want ErrNASDisabled", err)
	}
	if _, err := LocalNASMkdir(cfg, "/x"); !errors.Is(err, ErrNASDisabled) {
		t.Errorf("disabled mkdir err = %v, want ErrNASDisabled", err)
	}
	// Info stays readable while disabled so the UI can show usage.
	if info, err := LocalNASInfo(cfg); err != nil || info.Enabled {
		t.Errorf("disabled info = %+v, %v", info, err)
	}
}

func TestNASLocalRefusesSymlinks(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: config.MinNASQuotaBytes}
	if err := os.MkdirAll(cfg.NASDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(cfg.NASDir(), "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlinks on this host: %v", err)
	}
	if _, err := LocalNASList(cfg, "/link"); !errors.Is(err, ErrNASSymlink) {
		t.Errorf("list through symlink err = %v, want ErrNASSymlink", err)
	}
	if _, err := LocalNASUpload(cfg, "/link/evil.txt", strings.NewReader("x")); !errors.Is(err, ErrNASSymlink) {
		t.Errorf("upload through symlink err = %v, want ErrNASSymlink", err)
	}
	if _, _, err := LocalNASOpen(cfg, "/link/secret.txt"); !errors.Is(err, ErrNASSymlink) {
		t.Errorf("open through symlink err = %v, want ErrNASSymlink", err)
	}
	// Symlinks are hidden from listings and excluded from usage.
	list, err := LocalNASList(cfg, "/")
	if err != nil {
		t.Fatalf("list root: %v", err)
	}
	if len(list.Entries) != 0 || list.Info.UsedBytes != 0 {
		t.Errorf("symlink leaked into listing/info: %+v %+v", list.Entries, list.Info)
	}
}

func TestNASAgentEndpoints(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: 8 << 20}
	otherKey, _ := NewKey()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = ctrl.Stop(sctx)
	}()
	port := cfg.Tashnet.Port

	info, err := NASInfoFetch(ctx, "127.0.0.1", port, cfg.Tashnet.Key, 3*time.Second)
	if err != nil {
		t.Fatalf("NASInfoFetch: %v", err)
	}
	if !info.Enabled || info.QuotaBytes != 8<<20 {
		t.Fatalf("unexpected info: %+v", info)
	}

	if _, err := NASMkdir(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/projects", 3*time.Second); err != nil {
		t.Fatalf("NASMkdir: %v", err)
	}

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "report.txt")
	want := []byte("tashnet nas payload")
	if err := os.WriteFile(src, want, 0o600); err != nil {
		t.Fatal(err)
	}
	entry, err := NASUpload(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/projects/report.txt", src, time.Second)
	if err != nil {
		t.Fatalf("NASUpload: %v", err)
	}
	if entry.Size != int64(len(want)) || entry.Path != "/projects/report.txt" {
		t.Fatalf("unexpected upload entry: %+v", entry)
	}

	list, err := NASListFetch(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/projects", 3*time.Second)
	if err != nil {
		t.Fatalf("NASListFetch: %v", err)
	}
	if len(list.Entries) != 1 || list.Entries[0].Name != "report.txt" || list.Info.UsedBytes != int64(len(want)) {
		t.Fatalf("unexpected list: %+v", list)
	}

	dest := filepath.Join(t.TempDir(), "report.txt")
	n, err := NASDownload(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/projects/report.txt", dest, time.Second)
	if err != nil {
		t.Fatalf("NASDownload: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if n != int64(len(want)) || !bytes.Equal(got, want) {
		t.Fatalf("download = %q (%d bytes)", got, n)
	}

	// Wrong key is rejected with 401.
	if _, err := NASInfoFetch(ctx, "127.0.0.1", port, otherKey, 3*time.Second); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("wrong key info err = %v, want 401", err)
	}
	if _, err := NASListFetch(ctx, "127.0.0.1", port, otherKey, "/", 3*time.Second); err == nil {
		t.Errorf("wrong key list should fail")
	}
	if _, err := NASMkdir(ctx, "127.0.0.1", port, otherKey, "/x", 3*time.Second); err == nil {
		t.Errorf("wrong key mkdir should fail")
	}

	// Traversal on the wire is rejected with 400.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, agentURL("127.0.0.1", port, "/v1/nas/list?path=..%2F..%2Fetc"), nil)
	req.Header.Set("Authorization", "Bearer "+AuthToken(cfg.Tashnet.Key))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("raw list request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("traversal status = %d (%s), want 400", resp.StatusCode, body)
	}

	// No auth header at all.
	resp, err = http.Get(agentURL("127.0.0.1", port, "/v1/nas/info"))
	if err != nil {
		t.Fatalf("unauth info: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("unauthenticated info status = %d, want 401", resp.StatusCode)
	}

	if err := NASDelete(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/projects", false, 3*time.Second); err == nil {
		t.Errorf("non-recursive delete of non-empty folder should fail")
	}
	if err := NASDelete(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/projects", true, 3*time.Second); err != nil {
		t.Fatalf("NASDelete: %v", err)
	}
	list, err = NASListFetch(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/", 3*time.Second)
	if err != nil {
		t.Fatalf("list root: %v", err)
	}
	if len(list.Entries) != 0 || list.Info.UsedBytes != 0 {
		t.Errorf("expected empty NAS after delete, got %+v", list)
	}
}

func TestNASAgentDisabled(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: false, QuotaBytes: config.DefaultNASQuotaBytes}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer ctrl.Stop(context.Background())
	port := cfg.Tashnet.Port

	info, err := NASInfoFetch(ctx, "127.0.0.1", port, cfg.Tashnet.Key, 3*time.Second)
	if err != nil {
		t.Fatalf("info while disabled: %v", err)
	}
	if info.Enabled {
		t.Errorf("info.Enabled = true, want false")
	}
	if _, err := NASListFetch(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/", 3*time.Second); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("disabled list err = %v, want disabled", err)
	}
	if _, err := NASMkdir(ctx, "127.0.0.1", port, cfg.Tashnet.Key, "/x", 3*time.Second); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("disabled mkdir err = %v, want disabled", err)
	}
}
