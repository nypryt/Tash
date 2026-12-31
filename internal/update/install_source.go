package update

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const maxSourceExtract = 1 << 30

func downloadSourceArchive(ctx context.Context, client *http.Client, ref, destDir string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, SourceURLForRef(ref), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent())
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download source for %s: HTTP %d", ref, resp.StatusCode)
	}
	f, err := os.CreateTemp(destDir, ".tash-source-*.zip")
	if err != nil {
		return "", err
	}
	name := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(name)
		}
	}()
	_ = f.Chmod(0o600)
	n, err := io.Copy(f, io.LimitReader(resp.Body, MaxArchive+1))
	if err == nil && n > MaxArchive {
		err = fmt.Errorf("source archive exceeds %d bytes", MaxArchive)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	cleanup = false
	return name, nil
}

func buildSourceFromRefImpl(ctx context.Context, client *http.Client, ref, ver, stageDir string) (string, error) {
	if client == nil {
		client = defaultHTTP
	}
	zipPath, err := downloadSourceArchive(ctx, client, ref, stageDir)
	if err != nil {
		return "", err
	}
	defer os.Remove(zipPath)
	sourceDir := filepath.Join(stageDir, "source")
	if err := extractSourceZip(zipPath, sourceDir); err != nil {
		return "", fmt.Errorf("extract source: %w", err)
	}
	root, err := findModuleRoot(sourceDir)
	if err != nil {
		return "", err
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return "", errors.New("Go toolchain not found in PATH; install Go or choose a version with a published release binary")
	}
	outName := "tash-built"
	if runtime.GOOS == "windows" {
		outName += ".exe"
	}
	out := filepath.Join(stageDir, outName)
	commit := ref
	if len(commit) > 40 {
		commit = commit[:40]
	}
	ldflags := fmt.Sprintf("-s -w -X tash.dev/tash/internal/version.Version=%s -X tash.dev/tash/internal/version.Commit=%s -X tash.dev/tash/internal/version.Date=%s",
		ver, commit, time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	cmd := exec.CommandContext(ctx, goBin, "build", "-trimpath", "-ldflags", ldflags, "-o", out, "./cmd/tash")
	cmd.Dir = root
	env := replaceEnv(os.Environ(), "CGO_ENABLED", "0")
	env = replaceEnv(env, "GOWORK", "off")
	env = replaceEnv(env, "GO111MODULE", "on")
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(buf.String())
		if len(msg) > 2000 {
			msg = msg[len(msg)-2000:]
		}
		if msg != "" {
			return "", fmt.Errorf("go build failed: %w: %s", err, msg)
		}
		return "", fmt.Errorf("go build failed: %w", err)
	}
	st, err := os.Stat(out)
	if err != nil {
		return "", fmt.Errorf("go build did not produce %s: %w", out, err)
	}
	if st.Size() == 0 {
		return "", errors.New("go build produced an empty binary")
	}
	_ = os.Chmod(out, 0o755)
	return out, nil
}

func replaceEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if len(e) >= len(prefix) && strings.EqualFold(e[:len(prefix)], prefix) {
			continue
		}
		out = append(out, e)
	}
	return append(out, prefix+value)
}

func extractSourceZip(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	var total int64
	for _, f := range zr.File {
		name := f.Name
		if strings.ContainsRune(name, 0) {
			return fmt.Errorf("invalid archive entry name %q", name)
		}
		clean := filepath.Clean(filepath.FromSlash(name))
		if clean == "." {
			continue
		}
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("archive entry escapes destination: %q", name)
		}
		target := filepath.Join(dest, clean)
		rel, err := filepath.Rel(dest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("archive entry escapes destination: %q", name)
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("archive entry is a symlink: %q", name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if !mode.IsRegular() && mode != 0 {
			return fmt.Errorf("archive entry is not a regular file: %q", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if mode.Perm()&0o111 != 0 {
			perm = 0o755
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("open %s: %w", name, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("create %s: %w", name, err)
		}
		limited := io.LimitReader(rc, maxSourceExtract-total+1)
		n, copyErr := io.Copy(out, limited)
		closeErr := out.Close()
		_ = rc.Close()
		total += n
		if copyErr != nil {
			return fmt.Errorf("extract %s: %w", name, copyErr)
		}
		if total > maxSourceExtract {
			return fmt.Errorf("source archive exceeds %d bytes uncompressed", maxSourceExtract)
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func findModuleRoot(dir string) (string, error) {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return dir, nil
	}
	var found string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if found != "" {
			return filepath.SkipAll
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" {
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), "cmd", "tash", "main.go")); err == nil {
				found = filepath.Dir(path)
				return filepath.SkipAll
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, filepath.SkipAll) {
		return "", err
	}
	if found == "" {
		return "", errors.New("extracted source does not contain a Tash Go module (go.mod + cmd/tash)")
	}
	return found, nil
}
