package tashnet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tash.dev/tash/internal/config"
)

func TestNASConcurrentUploadsRespectQuota(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: 1 << 20} // 1 MiB
	const size = 300 << 10
	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount int32
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := LocalNASUpload(cfg, fmt.Sprintf("/f%d.bin", i), bytes.NewReader(make([]byte, size)))
			if err == nil {
				atomic.AddInt32(&okCount, 1)
				return
			}
			if !errors.Is(err, ErrNASQuota) {
				errs <- err
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("unexpected concurrent upload error: %v", err)
	}
	if okCount != 3 {
		t.Fatalf("successful concurrent uploads = %d, want 3 (quota 1 MiB / 300 KiB)", okCount)
	}
	info, err := LocalNASInfo(cfg)
	if err != nil {
		t.Fatalf("LocalNASInfo: %v", err)
	}
	if info.UsedBytes != 3*size || info.Files != 3 {
		t.Fatalf("usage after concurrent uploads = %+v, want %d bytes in 3 files", info, 3*size)
	}
	if info.UsedBytes > info.QuotaBytes {
		t.Fatalf("quota exceeded: %+v", info)
	}
}

func TestNASConcurrentOverwritesAccountExistingFile(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: 1 << 20}
	const size = 700 << 10
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := LocalNASUpload(cfg, "/same.bin", bytes.NewReader(make([]byte, size))); err != nil {
				errs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent overwrite failed: %v", err)
	}
	info, err := LocalNASInfo(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if info.UsedBytes != size || info.Files != 1 {
		t.Fatalf("usage after overwrites = %+v, want %d bytes in 1 file", info, size)
	}
}

func TestNASReplacementFailurePreservesOriginal(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: config.MinNASQuotaBytes}
	if _, err := LocalNASUpload(cfg, "/keep.txt", strings.NewReader("original")); err != nil {
		t.Fatal(err)
	}
	realRename := nasRename
	t.Cleanup(func() { nasRename = realRename })

	// Fail the direct replacement and the second installation attempt; the
	// fallback must move the original aside and restore it intact.
	var calls int
	nasRename = func(oldPath, newPath string) error {
		calls++
		if calls == 1 || calls == 3 {
			return errors.New("injected rename failure")
		}
		return realRename(oldPath, newPath)
	}
	if _, err := LocalNASUpload(cfg, "/keep.txt", strings.NewReader("replacement")); err == nil {
		t.Fatal("overwrite should report the injected replacement failure")
	}
	if calls != 4 {
		t.Fatalf("rename calls = %d, want 4 (direct + backup + install + restore)", calls)
	}
	got, err := os.ReadFile(filepath.Join(cfg.NASDir(), "keep.txt"))
	if err != nil || string(got) != "original" {
		t.Fatalf("original after failed replacement = %q, %v; want original intact", got, err)
	}
	entries, err := os.ReadDir(cfg.NASDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), nasTempPrefix) {
			t.Errorf("temporary file left behind after failed replacement: %s", e.Name())
		}
	}

	// If the direct rename fails but the backup install succeeds, the new
	// contents replace the original and no backup remains.
	calls = 0
	nasRename = func(oldPath, newPath string) error {
		calls++
		if calls == 1 {
			return errors.New("injected rename failure")
		}
		return realRename(oldPath, newPath)
	}
	if _, err := LocalNASUpload(cfg, "/keep.txt", strings.NewReader("replacement-2")); err != nil {
		t.Fatalf("fallback replacement failed: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(cfg.NASDir(), "keep.txt"))
	if err != nil || string(got) != "replacement-2" {
		t.Fatalf("content after fallback replacement = %q, %v", got, err)
	}
	entries, _ = os.ReadDir(cfg.NASDir())
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), nasTempPrefix) {
			t.Errorf("backup left behind after successful replacement: %s", e.Name())
		}
	}
}

func TestNASReplacementFailureKeepsBackupWhenRestoreFails(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: config.MinNASQuotaBytes}
	if _, err := LocalNASUpload(cfg, "/keep.txt", strings.NewReader("original")); err != nil {
		t.Fatal(err)
	}
	realRename := nasRename
	t.Cleanup(func() { nasRename = realRename })
	var calls int
	nasRename = func(oldPath, newPath string) error {
		calls++
		if calls == 1 || calls == 3 || calls == 4 {
			return errors.New("injected rename failure")
		}
		return realRename(oldPath, newPath)
	}
	if _, err := LocalNASUpload(cfg, "/keep.txt", strings.NewReader("never-landed")); err == nil {
		t.Fatal("expected replacement failure")
	} else if !strings.Contains(err.Error(), "original kept at") {
		t.Errorf("restore-failure error should point at the preserved original: %v", err)
	}
	foundOriginal := false
	entries, _ := os.ReadDir(cfg.NASDir())
	for _, e := range entries {
		if b, err := os.ReadFile(filepath.Join(cfg.NASDir(), e.Name())); err == nil && string(b) == "original" {
			foundOriginal = true
		}
	}
	if !foundOriginal {
		t.Fatalf("original was lost when restore failed; dir entries: %v", entries)
	}
}

func TestCopyToLocalFileFailurePreservesDestination(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "download.txt")
	if err := os.WriteFile(dest, []byte("existing-download"), 0o600); err != nil {
		t.Fatal(err)
	}
	realRename := nasRename
	t.Cleanup(func() { nasRename = realRename })
	var calls int
	nasRename = func(oldPath, newPath string) error {
		calls++
		if calls == 1 || calls == 3 {
			return errors.New("injected rename failure")
		}
		return realRename(oldPath, newPath)
	}
	if _, err := copyToLocalFile(strings.NewReader("new-download"), dest); err == nil {
		t.Fatal("expected copy replacement failure")
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "existing-download" {
		t.Fatalf("destination after failed copy = %q, %v; want existing content", got, err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, ".tash-download-*"))
	if len(leftovers) > 0 || len(mustGlob(filepath.Join(dir, nasTempPrefix+"*"))) > 0 {
		t.Fatalf("temporary files left after failed copy: %v %v", leftovers, mustGlob(filepath.Join(dir, nasTempPrefix+"*")))
	}
}

func mustGlob(pattern string) []string {
	out, _ := filepath.Glob(pattern)
	return out
}

func TestNASScanErrorsPropagate(t *testing.T) {
	cfg := testConfig(t)
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: config.MinNASQuotaBytes}
	if _, err := LocalNASUpload(cfg, "/exists.txt", strings.NewReader("ok")); err != nil {
		t.Fatal(err)
	}
	realWalk := nasWalkDir
	t.Cleanup(func() { nasWalkDir = realWalk })
	nasWalkDir = func(root string, fn fs.WalkDirFunc) error { return os.ErrPermission }

	if _, err := LocalNASInfo(cfg); !errors.Is(err, os.ErrPermission) {
		t.Errorf("LocalNASInfo scan error = %v, want permission error", err)
	}
	if _, err := LocalNASList(cfg, "/"); !errors.Is(err, os.ErrPermission) {
		t.Errorf("LocalNASList scan error = %v, want permission error", err)
	}
	if _, err := LocalNASUpload(cfg, "/new.txt", strings.NewReader("data")); !errors.Is(err, os.ErrPermission) {
		t.Errorf("LocalNASUpload scan error = %v, want permission error", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.NASDir(), "new.txt")); !os.IsNotExist(err) {
		t.Errorf("upload must not create a file when quota accounting scan fails: %v", err)
	}

	// A callback-level error (incomplete walk) must also propagate.
	nasWalkDir = func(root string, fn fs.WalkDirFunc) error {
		return fn(filepath.Join(root, "exists.txt"), nil, os.ErrPermission)
	}
	if _, err := LocalNASInfo(cfg); !errors.Is(err, os.ErrPermission) {
		t.Errorf("partial scan error = %v, want permission error", err)
	}
}

func TestNASInboxAllocationRetriesCollisions(t *testing.T) {
	inbox := t.TempDir()
	realOpen := inboxOpenFile
	t.Cleanup(func() { inboxOpenFile = realOpen })
	var calls int
	inboxOpenFile = func(path string, flag int, perm os.FileMode) (*os.File, error) {
		calls++
		if calls <= 3 {
			return nil, os.ErrExist
		}
		return realOpen(path, flag, perm)
	}
	name, path, f, err := createInboxFile(inbox, "report.txt")
	if err != nil {
		t.Fatalf("createInboxFile after collisions: %v", err)
	}
	if calls != 4 {
		t.Errorf("open attempts = %d, want 4", calls)
	}
	if !strings.HasSuffix(name, "-report.txt") || !strings.HasSuffix(path, name) {
		t.Errorf("unexpected allocated name/path: %q %q", name, path)
	}
	if _, err := io.WriteString(f, "payload"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "payload" {
		t.Fatalf("allocated inbox file = %q, %v", b, err)
	}

	calls = 0
	inboxOpenFile = func(string, int, os.FileMode) (*os.File, error) {
		calls++
		return nil, os.ErrExist
	}
	if _, _, _, err := createInboxFile(inbox, "report.txt"); err == nil {
		t.Fatal("createInboxFile should fail when every attempt collides")
	}
	if calls != 16 {
		t.Errorf("attempts on permanent collision = %d, want 16", calls)
	}
}

func TestInboxConcurrentUploadsAllSucceed(t *testing.T) {
	cfg := testConfig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctrl.Stop(context.Background()) }()
	src := filepath.Join(t.TempDir(), "same-name.txt")
	if err := os.WriteFile(src, []byte("concurrent inbox payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := SendFile(ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key, src, time.Second); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SendFile failed: %v", err)
	}
	entries, err := os.ReadDir(cfg.Tashnet.Inbox)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != workers {
		t.Fatalf("inbox files = %d, want %d", len(entries), workers)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if seen[e.Name()] {
			t.Errorf("duplicate inbox file name %q", e.Name())
		}
		seen[e.Name()] = true
	}
}

func TestAgentUploadIdleTimeoutCleansPartialFile(t *testing.T) {
	cfg := testConfig(t)
	oldTimeout := agentBodyIdleTimeout
	agentBodyIdleTimeout = 200 * time.Millisecond
	t.Cleanup(func() { agentBodyIdleTimeout = oldTimeout })

	ctrl := NewController()
	srv := httptest.NewServer(ctrl.routes(cfg))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "PUT /v1/files/stall.bin HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: application/octet-stream\r\nContent-Length: 100000\r\nConnection: close\r\n\r\npartial-data", u.Host, AuthToken(cfg.Tashnet.Key))
	start := time.Now()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _ = io.ReadAll(conn)
	elapsed := time.Since(start)
	if elapsed < 100*time.Millisecond {
		t.Fatalf("stalled upload closed too quickly (%s); deadline not exercised", elapsed)
	}
	if elapsed > 2500*time.Millisecond {
		t.Fatalf("stalled upload was not timed out promptly (%s)", elapsed)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		entries, _ := os.ReadDir(cfg.Tashnet.Inbox)
		if len(entries) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("partial inbox file was not removed: %v", entries)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAgentSlowUploadWithProgressSucceeds(t *testing.T) {
	cfg := testConfig(t)
	oldTimeout := agentBodyIdleTimeout
	agentBodyIdleTimeout = 350 * time.Millisecond
	t.Cleanup(func() { agentBodyIdleTimeout = oldTimeout })

	ctrl := NewController()
	srv := httptest.NewServer(ctrl.routes(cfg))
	defer srv.Close()

	const chunks = 5
	const chunkSize = 8 << 10
	pr, pw := io.Pipe()
	go func() {
		for i := 0; i < chunks; i++ {
			time.Sleep(120 * time.Millisecond)
			if _, err := pw.Write(bytes.Repeat([]byte{byte('a' + i)}, chunkSize)); err != nil {
				return
			}
		}
		_ = pw.Close()
	}()
	req, err := http.NewRequest(http.MethodPut, srv.URL+"/v1/files/slow.txt", pr)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = chunks * chunkSize
	req.Header.Set("Authorization", "Bearer "+AuthToken(cfg.Tashnet.Key))
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("slow progressing upload failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("slow upload status = %d (%s), want 201", resp.StatusCode, body)
	}
	entries, err := os.ReadDir(cfg.Tashnet.Inbox)
	if err != nil || len(entries) != 1 {
		t.Fatalf("inbox after slow upload = %v, %v", entries, err)
	}
	fi, err := os.Stat(filepath.Join(cfg.Tashnet.Inbox, entries[0].Name()))
	if err != nil || fi.Size() != chunks*chunkSize {
		t.Fatalf("slow upload size = %v, %v; want %d", fi, err, chunks*chunkSize)
	}
}
