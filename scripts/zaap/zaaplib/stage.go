package zaap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ValidateRelPath validates a slash-separated path that must stay relative to
// a staging root. It rejects absolute paths, drive letters, backslashes, NUL
// bytes, empty/dot/dot-dot components and trailing spaces or dots. The
// returned path is clean and uses forward slashes.
func ValidateRelPath(rel string) (string, error) {
	if rel == "" {
		return "", errors.New("empty path")
	}
	if strings.ContainsRune(rel, '\x00') {
		return "", errors.New("path contains NUL byte")
	}
	if strings.ContainsRune(rel, '\\') {
		return "", errors.New("path contains backslash")
	}
	if strings.HasPrefix(rel, "/") {
		return "", errors.New("absolute path is not allowed")
	}
	if strings.ContainsRune(rel, ':') {
		return "", errors.New("path contains colon or drive prefix")
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" {
			return "", errors.New("path contains an empty component")
		}
		if p == "." || p == ".." {
			return "", fmt.Errorf("path contains traversal component %q", p)
		}
		if strings.HasSuffix(p, " ") || strings.HasSuffix(p, ".") {
			return "", fmt.Errorf("path component %q ends with a space or dot", p)
		}
	}
	return strings.Join(parts, "/"), nil
}

// SafeJoin joins rel under root after validating that rel is a safe relative
// path and that the result stays inside root.
func SafeJoin(root, rel string) (string, error) {
	cleanRel, err := ValidateRelPath(rel)
	if err != nil {
		return "", fmt.Errorf("unsafe relative path %q: %w", rel, err)
	}
	if root == "" {
		return "", errors.New("staging root is empty")
	}
	cleanRoot := filepath.Clean(root)
	joined := filepath.Join(cleanRoot, filepath.FromSlash(cleanRel))
	back, err := filepath.Rel(cleanRoot, joined)
	if err != nil {
		return "", fmt.Errorf("resolve %q under %q: %w", rel, root, err)
	}
	if back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) || filepath.IsAbs(back) {
		return "", fmt.Errorf("path %q escapes staging root %q", rel, root)
	}
	return joined, nil
}

// ensureDirNoSymlink creates dir (relative to root) one component at a time,
// refusing to traverse or reuse symlinks or non-directory entries.
func ensureDirNoSymlink(root, rel string) error {
	cleanRel, err := ValidateRelPath(rel)
	if err != nil {
		return err
	}
	cur := filepath.Clean(root)
	for _, part := range strings.Split(cleanRel, "/") {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(cur, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("staging path %s is a symlink", cur)
		}
		if !info.IsDir() {
			return fmt.Errorf("staging path %s is not a directory", cur)
		}
	}
	return nil
}

// WriteStagedFile safely writes data to root/rel with mode, creating parent
// directories without following symlinks and refusing to overwrite a symlink.
func WriteStagedFile(root, rel string, data []byte, mode os.FileMode) error {
	cleanRel, err := ValidateRelPath(rel)
	if err != nil {
		return err
	}
	target, err := SafeJoin(root, cleanRel)
	if err != nil {
		return err
	}
	if idx := strings.LastIndex(cleanRel, "/"); idx > 0 {
		if err := ensureDirNoSymlink(root, cleanRel[:idx]); err != nil {
			return err
		}
	}
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to overwrite symlink %s", target)
		}
		if info.IsDir() {
			return fmt.Errorf("refusing to overwrite directory %s", target)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(target, mode.Perm())
}

// StageBundle writes a complete, uncompressed Tash.app staging tree under
// root (plus Applications -> /Applications where the host allows symlinks and
// the volume-root documentation). It uses only path-safe writes.
func StageBundle(root string, opts Options) (Options, error) {
	o, err := opts.normalize()
	if err != nil {
		return Options{}, err
	}
	infoPlist, err := InfoPlist(o)
	if err != nil {
		return Options{}, err
	}
	meta := metadataFor(o, "staged")
	manifest, err := manifestJSON(meta)
	if err != nil {
		return Options{}, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Options{}, err
	}
	files := []struct {
		rel  string
		data []byte
		mode os.FileMode
	}{
		{o.BundleName + "/Contents/Info.plist", infoPlist, 0o644},
		{o.BundleName + "/Contents/PkgInfo", []byte("APPL????"), 0o644},
		{o.BundleName + "/Contents/MacOS/" + o.BinaryName, o.Binary, 0o755},
		{o.BundleName + "/Contents/Resources/zaap.json", manifest, 0o644},
	}
	docNames := make([]string, 0, len(o.Docs))
	for name := range o.Docs {
		docNames = append(docNames, name)
	}
	sortStrings(docNames)
	for _, name := range docNames {
		files = append(files, struct {
			rel  string
			data []byte
			mode os.FileMode
		}{name, o.Docs[name], 0o644})
	}
	for _, f := range files {
		if err := WriteStagedFile(root, f.rel, f.data, f.mode); err != nil {
			return Options{}, err
		}
	}
	// Finder drag-install symlink. Windows test hosts often lack symlink
	// privileges; the native hdiutil path is only used on macOS anyway.
	if runtime.GOOS != "windows" {
		linkPath, err := SafeJoin(root, "Applications")
		if err != nil {
			return Options{}, err
		}
		if _, err := os.Lstat(linkPath); errors.Is(err, os.ErrNotExist) {
			if err := os.Symlink("/Applications", linkPath); err != nil {
				return Options{}, fmt.Errorf("create Applications symlink: %w", err)
			}
		} else if err != nil {
			return Options{}, err
		} else {
			return Options{}, fmt.Errorf("staging path %s already exists", linkPath)
		}
	}
	return o, nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
