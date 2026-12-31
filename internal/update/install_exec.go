package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func verifyBinaryVersionImpl(ctx context.Context, path, want string) error {
	vctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(vctx, path, "version", "--json")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		if msg != "" {
			return fmt.Errorf("%s version --json: %w: %s", filepath.Base(path), err, msg)
		}
		return fmt.Errorf("%s version --json: %w", filepath.Base(path), err)
	}
	var got struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		return fmt.Errorf("parse %s version --json output: %w", filepath.Base(path), err)
	}
	if normalizeVersion(got.Version) != normalizeVersion(want) {
		return fmt.Errorf("%s reports version %q, expected %q", filepath.Base(path), got.Version, want)
	}
	return nil
}

func cleanupStaleBackups(target string) {
	dir := filepath.Dir(target)
	prefix := filepath.Base(target) + ".old-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// replaceExecutable stages staged beside target, moves the current executable
// aside, installs the new one, runs verify(target), and rolls back the old
// executable if anything fails. On Windows the running old executable cannot
// be deleted, so its backup is left behind for cleanup on the next update.
func replaceExecutable(ctx context.Context, staged, target string, verify func(string) error) (string, error) {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create install folder %s: %w", dir, err)
	}
	cleanupStaleBackups(target)

	in, err := os.Open(staged)
	if err != nil {
		return "", fmt.Errorf("open staged update: %w", err)
	}
	defer in.Close()

	tmp, err := os.CreateTemp(dir, ".tash-update-*.tmp")
	if err != nil {
		return "", fmt.Errorf("prepare update in %s: %w (check folder permissions)", dir, err)
	}
	tmpName := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write update: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("sync update: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close update: %w", err)
	}
	if err := os.Chmod(tmpName, 0o755); err != nil && runtime.GOOS != "windows" {
		return "", fmt.Errorf("make update executable: %w", err)
	}

	backup := ""
	hadTarget := false
	if _, err := os.Lstat(target); err == nil {
		hadTarget = true
		backup = fmt.Sprintf("%s.old-%d", target, os.Getpid())
		_ = os.Remove(backup)
		if err := os.Rename(target, backup); err != nil {
			return "", fmt.Errorf("replace %s: move current executable aside: %w (check permissions or close other Tash processes)", target, err)
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect %s: %w", target, err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		if hadTarget {
			_ = os.Rename(backup, target)
		}
		return "", fmt.Errorf("install new executable at %s: %w", target, err)
	}
	cleanupTmp = false

	if verify != nil {
		if err := verify(target); err != nil {
			rollbackErr := rollbackExecutable(target, backup, hadTarget)
			if rollbackErr != nil {
				return "", fmt.Errorf("installed Tash at %s did not verify (%v) and rollback failed: %w", target, err, rollbackErr)
			}
			return "", fmt.Errorf("installed Tash at %s did not verify and was rolled back: %w", target, err)
		}
	}
	if hadTarget {
		if err := os.Remove(backup); err == nil {
			backup = ""
		}
	}
	return backup, nil
}

func rollbackExecutable(target, backup string, hadTarget bool) error {
	var removeErr error
	if err := os.Remove(target); err != nil {
		failed := fmt.Sprintf("%s.failed-%d", target, os.Getpid())
		if rerr := os.Rename(target, failed); rerr != nil {
			removeErr = fmt.Errorf("remove new executable: %v; move aside: %v", err, rerr)
		} else {
			_ = os.Remove(failed)
		}
	}
	if !hadTarget {
		return removeErr
	}
	if backup == "" {
		return fmt.Errorf("previous executable backup is missing")
	}
	if err := os.Rename(backup, target); err != nil {
		return fmt.Errorf("restore previous executable: %w", err)
	}
	return removeErr
}
