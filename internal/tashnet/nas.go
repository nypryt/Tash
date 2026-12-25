package tashnet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
)

const (
	nasTempPrefix      = ".tash-upload-"
	nasMaxJSONBody     = 64 << 10
	nasMaxListBytes    = 8 << 20
	nasTransferTimeout = 30 * time.Minute
)

var (
	ErrNASDisabled    = errors.New("NAS is disabled on this device")
	ErrNASInvalidPath = errors.New("invalid NAS path")
	ErrNASNotFound    = errors.New("NAS path not found")
	ErrNASExists      = errors.New("NAS path already exists")
	ErrNASNotDir      = errors.New("NAS path is not a directory")
	ErrNASIsDir       = errors.New("NAS path is a directory")
	ErrNASQuota       = errors.New("NAS quota exceeded")
	ErrNASNotEmpty    = errors.New("NAS directory is not empty")
	ErrNASSymlink     = errors.New("symbolic links are not allowed in the NAS")
	ErrNASUnsupported = errors.New("unsupported NAS operation")
)

// NASInfo summarizes the shared storage space exposed over Tashnet.
type NASInfo struct {
	Enabled    bool  `json:"enabled"`
	QuotaBytes int64 `json:"quota_bytes"`
	UsedBytes  int64 `json:"used_bytes"`
	FreeBytes  int64 `json:"free_bytes"`
	Files      int   `json:"files"`
	Dirs       int   `json:"dirs"`
}

// NASEntry is a file or folder inside the Tashnet NAS.
type NASEntry struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// NASList is the response of the NAS list endpoint.
type NASList struct {
	Path    string     `json:"path"`
	Entries []NASEntry `json:"entries"`
	Info    NASInfo    `json:"info"`
}

// NASCmdRequest is the JSON body for operations such as mkdir.
type NASCmdRequest struct {
	Path string `json:"path"`
}

// nasStore is the single rooted, quota-enforced filesystem view used by the
// agent, the TUI's local browser and the local CLI commands.
type nasStore struct {
	root    string
	quota   int64
	enabled bool
	state   *nasRootState
}

// nasRootState is shared by every nasStore created for the same NAS root in
// this process. mu serializes path validation with filesystem operations and
// quota accounting; uploadMu serializes the read/stream/commit quota
// transaction across concurrent uploads (TUI, CLI and agent HTTP requests).
type nasRootState struct {
	mu       sync.Mutex
	uploadMu sync.Mutex
}

var nasRootStates sync.Map // canonical root path -> *nasRootState

// Hooks used by white-box failure-injection tests.
var (
	nasRename  = os.Rename
	nasRemove  = os.Remove
	nasWalkDir = filepath.WalkDir
)

func nasStateKey(root string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(root)
	}
	return root
}

func newNASStore(cfg config.Config) (*nasStore, error) {
	root := cfg.NASDir()
	if strings.TrimSpace(root) == "" {
		return nil, ErrNASInvalidPath
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	abs = filepath.Clean(abs)
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("create NAS folder: %w", err)
	}
	// Resolve the root once so later containment checks compare real paths.
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	quota := cfg.NAS.QuotaBytes
	if quota <= 0 {
		quota = config.DefaultNASQuotaBytes
	}
	raw, _ := nasRootStates.LoadOrStore(nasStateKey(abs), &nasRootState{})
	return &nasStore{root: abs, quota: quota, enabled: cfg.NAS.Enabled, state: raw.(*nasRootState)}, nil
}

// nasCleanPath validates a client supplied path and returns it relative to the
// NAS root plus a canonical display path that always starts with "/".
func nasCleanPath(p string) (rel, canon string, err error) {
	if strings.ContainsRune(p, 0) {
		return "", "", ErrNASInvalidPath
	}
	if len(p) > 4096 {
		return "", "", ErrNASInvalidPath
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimLeft(p, "/")
	parts := make([]string, 0, 8)
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return "", "", ErrNASInvalidPath
		}
		for _, r := range part {
			if r < 0x20 || r == 0x7f {
				return "", "", ErrNASInvalidPath
			}
		}
		// Keep drive-like and otherwise ambiguous names out of the tree on
		// every platform so a NAS made on one OS stays portable to another.
		if strings.Contains(part, ":") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "", "", ErrNASInvalidPath
		}
		// Reserved for in-progress upload staging/backup files, which usage
		// scans intentionally exclude. Clients must not be able to create or
		// address them or hide files from quota accounting.
		if strings.HasPrefix(part, nasTempPrefix) {
			return "", "", ErrNASInvalidPath
		}
		parts = append(parts, part)
	}
	rel = strings.Join(parts, "/")
	canon = "/" + rel
	return rel, canon, nil
}

// resolve maps a relative NAS path to a host path while refusing symlinks and
// any path that would escape the NAS root. When allowMissingLeaf is true the
// final component may not exist yet (used for uploads); when createParents is
// true missing intermediate folders are allowed (used for mkdir).
func (s *nasStore) resolve(rel string, allowMissingLeaf, createParents bool) (string, error) {
	if rel == "" {
		return s.root, nil
	}
	cur := s.root
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		last := i == len(parts)-1
		next := filepath.Join(cur, part)
		fi, err := os.Lstat(next)
		if err != nil {
			if !os.IsNotExist(err) {
				return "", err
			}
			if (last && allowMissingLeaf) || createParents {
				cur = next
				if createParents && !last {
					cur = filepath.Join(append([]string{cur}, parts[i+1:]...)...)
				}
				break
			}
			return "", ErrNASNotFound
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", ErrNASSymlink
		}
		if !last && !fi.IsDir() {
			return "", ErrNASNotDir
		}
		cur = next
	}
	check, err := filepath.Rel(s.root, cur)
	if err != nil || check == ".." || strings.HasPrefix(check, ".."+string(filepath.Separator)) || filepath.IsAbs(check) {
		return "", ErrNASInvalidPath
	}
	return cur, nil
}

// info returns the shared space summary. A failed or incomplete walk is
// reported as an error instead of looking like reliable usage accounting.
func (s *nasStore) info() (NASInfo, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	return s.infoLocked()
}

func (s *nasStore) infoLocked() (NASInfo, error) {
	info := NASInfo{Enabled: s.enabled, QuotaBytes: s.quota}
	err := nasWalkDir(s.root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if p == s.root {
			return nil
		}
		name := d.Name()
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(name, nasTempPrefix) {
				return fs.SkipDir
			}
			info.Dirs++
			return nil
		}
		if strings.HasPrefix(name, nasTempPrefix) {
			return nil
		}
		fi, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		if fi.Mode().IsRegular() {
			info.UsedBytes += fi.Size()
			info.Files++
		}
		return nil
	})
	if err != nil {
		return info, fmt.Errorf("scan NAS folder: %w", err)
	}
	info.FreeBytes = s.quota - info.UsedBytes
	if info.FreeBytes < 0 {
		info.FreeBytes = 0
	}
	return info, nil
}

func (s *nasStore) requireEnabled() error {
	if !s.enabled {
		return ErrNASDisabled
	}
	return nil
}

func joinNASPath(base, name string) string {
	if base == "/" {
		return "/" + name
	}
	return base + "/" + name
}

func entryFromInfo(name, canon string, fi os.FileInfo) NASEntry {
	return NASEntry{
		Name:     name,
		Path:     canon,
		Dir:      fi.IsDir(),
		Size:     fi.Size(),
		Modified: fi.ModTime().UTC(),
	}
}

func (s *nasStore) list(rel, canon string) (*NASList, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	full, err := s.resolve(rel, false, false)
	if err != nil {
		return nil, err
	}
	fi, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNASNotFound
		}
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, ErrNASSymlink
	}
	if !fi.IsDir() {
		return nil, ErrNASNotDir
	}
	des, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	entries := make([]NASEntry, 0, len(des))
	for _, de := range des {
		name := de.Name()
		if strings.HasPrefix(name, nasTempPrefix) {
			continue
		}
		if de.Type()&os.ModeSymlink != 0 {
			continue
		}
		fi, ierr := de.Info()
		if ierr != nil {
			return nil, fmt.Errorf("inspect %s: %w", name, ierr)
		}
		if !fi.IsDir() && !fi.Mode().IsRegular() {
			continue
		}
		entries = append(entries, entryFromInfo(name, joinNASPath(canon, name), fi))
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	info, err := s.infoLocked()
	if err != nil {
		return nil, err
	}
	return &NASList{Path: canon, Entries: entries, Info: info}, nil
}

func (s *nasStore) open(rel string) (*os.File, NASEntry, error) {
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	full, err := s.resolve(rel, false, false)
	if err != nil {
		return nil, NASEntry{}, err
	}
	if rel == "" {
		return nil, NASEntry{}, ErrNASIsDir
	}
	fi, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, NASEntry{}, ErrNASNotFound
		}
		return nil, NASEntry{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, NASEntry{}, ErrNASSymlink
	}
	if fi.IsDir() {
		return nil, NASEntry{}, ErrNASIsDir
	}
	if !fi.Mode().IsRegular() {
		return nil, NASEntry{}, ErrNASInvalidPath
	}
	f, err := os.Open(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, NASEntry{}, ErrNASNotFound
		}
		return nil, NASEntry{}, err
	}
	// Re-check the opened handle so a swap between Lstat and Open cannot
	// expose anything outside the root. The handle itself remains safe to read
	// even if the path is later replaced.
	if ofi, serr := f.Stat(); serr != nil || !ofi.Mode().IsRegular() || !os.SameFile(fi, ofi) {
		_ = f.Close()
		return nil, NASEntry{}, ErrNASInvalidPath
	}
	canon := "/" + rel
	return f, entryFromInfo(path.Base(rel), canon, fi), nil
}

func (s *nasStore) save(rel, canon string, r io.Reader) (NASEntry, error) {
	if rel == "" || canon == "/" {
		return NASEntry{}, ErrNASIsDir
	}
	// One quota transaction at a time per NAS root, even when separate HTTP
	// handlers or CLI calls created their own nasStore.
	s.state.uploadMu.Lock()
	defer s.state.uploadMu.Unlock()

	s.state.mu.Lock()
	full, existingSize, err := s.prepareSaveLocked(rel)
	if err != nil {
		s.state.mu.Unlock()
		return NASEntry{}, err
	}
	used, err := s.usedNowLocked()
	if err != nil {
		s.state.mu.Unlock()
		return NASEntry{}, err
	}
	available := s.quota - used + existingSize
	if available < 0 {
		available = 0
	}
	parent := filepath.Dir(full)
	s.state.mu.Unlock()

	tmp, err := os.CreateTemp(parent, nasTempPrefix+"*")
	if err != nil {
		return NASEntry{}, err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = nasRemove(tmpName)
	}
	_ = tmp.Chmod(0o600)
	n, copyErr := io.Copy(tmp, io.LimitReader(r, available+1))
	if copyErr != nil {
		cleanup()
		return NASEntry{}, copyErr
	}
	if n > available {
		cleanup()
		return NASEntry{}, ErrNASQuota
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return NASEntry{}, err
	}
	if err := tmp.Close(); err != nil {
		_ = nasRemove(tmpName)
		return NASEntry{}, err
	}

	// Commit under the root lock: re-resolve the destination so a folder
	// swapped for a symlink during the upload is rejected, then re-check the
	// quota against fresh usage before atomically replacing the file.
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	currentFull, err := s.resolve(rel, true, false)
	if err != nil {
		_ = nasRemove(tmpName)
		return NASEntry{}, err
	}
	if filepath.Clean(currentFull) != filepath.Clean(full) {
		_ = nasRemove(tmpName)
		return NASEntry{}, ErrNASInvalidPath
	}
	if pfi, perr := os.Lstat(parent); perr != nil {
		_ = nasRemove(tmpName)
		if os.IsNotExist(perr) {
			return NASEntry{}, ErrNASNotFound
		}
		return NASEntry{}, perr
	} else if pfi.Mode()&os.ModeSymlink != 0 {
		_ = nasRemove(tmpName)
		return NASEntry{}, ErrNASSymlink
	} else if !pfi.IsDir() {
		_ = nasRemove(tmpName)
		return NASEntry{}, ErrNASNotDir
	}
	existingSize, err = s.saveTargetLocked(full)
	if err != nil {
		_ = nasRemove(tmpName)
		return NASEntry{}, err
	}
	used, err = s.usedNowLocked()
	if err != nil {
		_ = nasRemove(tmpName)
		return NASEntry{}, err
	}
	allowed := s.quota - used + existingSize
	if allowed < 0 {
		allowed = 0
	}
	if n > allowed {
		_ = nasRemove(tmpName)
		return NASEntry{}, ErrNASQuota
	}
	if err := replaceFile(tmpName, full); err != nil {
		_ = nasRemove(tmpName)
		return NASEntry{}, err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return NASEntry{}, err
	}
	return entryFromInfo(path.Base(rel), canon, fi), nil
}

// prepareSaveLocked validates the destination and returns any existing file
// size that will be replaced (so only growth counts against the quota).
func (s *nasStore) prepareSaveLocked(rel string) (string, int64, error) {
	full, err := s.resolve(rel, true, false)
	if err != nil {
		return "", 0, err
	}
	parent := filepath.Dir(full)
	pfi, perr := os.Lstat(parent)
	if perr != nil {
		if os.IsNotExist(perr) {
			return "", 0, ErrNASNotFound
		}
		return "", 0, perr
	}
	if pfi.Mode()&os.ModeSymlink != 0 {
		return "", 0, ErrNASSymlink
	}
	if !pfi.IsDir() {
		return "", 0, ErrNASNotDir
	}
	size, err := s.saveTargetLocked(full)
	if err != nil {
		return "", 0, err
	}
	return full, size, nil
}

func (s *nasStore) saveTargetLocked(full string) (int64, error) {
	fi, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return 0, ErrNASSymlink
	}
	if fi.IsDir() {
		return 0, ErrNASIsDir
	}
	if !fi.Mode().IsRegular() {
		return 0, ErrNASInvalidPath
	}
	return fi.Size(), nil
}

func (s *nasStore) usedNowLocked() (int64, error) {
	var used int64
	err := nasWalkDir(s.root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if p == s.root {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, nasTempPrefix) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		fi, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		if fi.Mode().IsRegular() {
			used += fi.Size()
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("scan NAS usage: %w", err)
	}
	return used, nil
}

func (s *nasStore) mkdir(rel, canon string) (NASEntry, error) {
	if rel == "" {
		return NASEntry{}, ErrNASExists
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	parts := strings.Split(rel, "/")
	cur := s.root
	for i, part := range parts {
		last := i == len(parts)-1
		next := filepath.Join(cur, part)
		fi, err := os.Lstat(next)
		switch {
		case err == nil:
			if fi.Mode()&os.ModeSymlink != 0 {
				return NASEntry{}, ErrNASSymlink
			}
			if !fi.IsDir() {
				if last {
					return NASEntry{}, ErrNASExists
				}
				return NASEntry{}, ErrNASNotDir
			}
			if last {
				return NASEntry{}, ErrNASExists
			}
		case os.IsNotExist(err):
			if err := os.Mkdir(next, 0o700); err != nil {
				if os.IsExist(err) {
					// An external writer created it between Lstat and Mkdir.
					fi, lerr := os.Lstat(next)
					if lerr != nil {
						return NASEntry{}, lerr
					}
					if fi.Mode()&os.ModeSymlink != 0 {
						return NASEntry{}, ErrNASSymlink
					}
					if !fi.IsDir() {
						if last {
							return NASEntry{}, ErrNASExists
						}
						return NASEntry{}, ErrNASNotDir
					}
					if last {
						return NASEntry{}, ErrNASExists
					}
				} else {
					return NASEntry{}, err
				}
			}
		default:
			return NASEntry{}, err
		}
		cur = next
	}
	full, err := s.resolve(rel, false, false)
	if err != nil {
		return NASEntry{}, err
	}
	fi, err := os.Lstat(full)
	if err != nil {
		return NASEntry{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return NASEntry{}, ErrNASSymlink
	}
	if !fi.IsDir() {
		return NASEntry{}, ErrNASNotDir
	}
	return entryFromInfo(path.Base(rel), canon, fi), nil
}

func (s *nasStore) delete(rel, canon string, recursive bool) error {
	if rel == "" || canon == "/" {
		return ErrNASInvalidPath
	}
	s.state.mu.Lock()
	defer s.state.mu.Unlock()
	full, err := s.resolve(rel, false, false)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return ErrNASNotFound
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return ErrNASSymlink
	}
	if fi.IsDir() {
		if recursive {
			if err := os.RemoveAll(full); err != nil {
				if os.IsNotExist(err) {
					return ErrNASNotFound
				}
				return err
			}
			return nil
		}
		if err := os.Remove(full); err != nil {
			if os.IsNotExist(err) {
				return ErrNASNotFound
			}
			return ErrNASNotEmpty
		}
		return nil
	}
	if err := os.Remove(full); err != nil {
		if os.IsNotExist(err) {
			return ErrNASNotFound
		}
		return err
	}
	return nil
}

// replaceFile atomically installs tmpName at dest. Plain rename is preferred
// (and replaces existing files on POSIX and modern Windows). If the platform
// refuses to replace an existing destination, the original is renamed to a
// temporary backup first and restored if installing the new file fails; the
// old file is never deleted before the new one is committed.
func replaceFile(tmpName, dest string) error {
	firstErr := nasRename(tmpName, dest)
	if firstErr == nil {
		return nil
	}
	fi, lerr := os.Lstat(dest)
	if lerr != nil {
		return firstErr
	}
	if fi.IsDir() {
		return firstErr
	}
	placeholder, err := os.CreateTemp(filepath.Dir(dest), nasTempPrefix+"old-*")
	if err != nil {
		return fmt.Errorf("replace %s: %v (backup: %v)", filepath.Base(dest), firstErr, err)
	}
	backup := placeholder.Name()
	_ = placeholder.Close()
	_ = os.Remove(backup)
	if err := nasRename(dest, backup); err != nil {
		return fmt.Errorf("replace %s: %v (move original aside: %v)", filepath.Base(dest), firstErr, err)
	}
	if err := nasRename(tmpName, dest); err != nil {
		if rerr := nasRename(backup, dest); rerr != nil {
			return fmt.Errorf("replace %s: %v (restore failed: %v; original kept at %s)", filepath.Base(dest), err, rerr, backup)
		}
		return fmt.Errorf("replace %s: %w", filepath.Base(dest), err)
	}
	_ = nasRemove(backup)
	return nil
}

// LocalNASInfo reports usage and quota for the local NAS folder.
func LocalNASInfo(cfg config.Config) (NASInfo, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return NASInfo{}, err
	}
	return store.info()
}

// LocalNASList lists a folder in the local NAS.
func LocalNASList(cfg config.Config, dir string) (*NASList, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return nil, err
	}
	if err := store.requireEnabled(); err != nil {
		return nil, err
	}
	rel, canon, err := nasCleanPath(dir)
	if err != nil {
		return nil, err
	}
	return store.list(rel, canon)
}

// LocalNASOpen opens a local NAS file for reading.
func LocalNASOpen(cfg config.Config, filePath string) (*os.File, NASEntry, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return nil, NASEntry{}, err
	}
	if err := store.requireEnabled(); err != nil {
		return nil, NASEntry{}, err
	}
	rel, _, err := nasCleanPath(filePath)
	if err != nil {
		return nil, NASEntry{}, err
	}
	return store.open(rel)
}

// LocalNASPath resolves a NAS path to its host filesystem path. It is used by
// the TUI when revealing local NAS files in the file manager.
func LocalNASPath(cfg config.Config, p string) (string, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return "", err
	}
	if err := store.requireEnabled(); err != nil {
		return "", err
	}
	rel, _, err := nasCleanPath(p)
	if err != nil {
		return "", err
	}
	return store.resolve(rel, false, false)
}

// LocalNASUpload streams r into a file in the local NAS, enforcing the quota.
func LocalNASUpload(cfg config.Config, filePath string, r io.Reader) (NASEntry, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return NASEntry{}, err
	}
	if err := store.requireEnabled(); err != nil {
		return NASEntry{}, err
	}
	rel, canon, err := nasCleanPath(filePath)
	if err != nil {
		return NASEntry{}, err
	}
	return store.save(rel, canon, r)
}

// LocalNASUploadFile copies a local file into the local NAS.
func LocalNASUploadFile(cfg config.Config, localPath, filePath string) (NASEntry, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return NASEntry{}, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil {
		return NASEntry{}, err
	} else if !fi.Mode().IsRegular() {
		return NASEntry{}, errors.New("only regular files can be uploaded")
	}
	return LocalNASUpload(cfg, filePath, f)
}

// LocalNASDownload copies a local NAS file to destPath.
func LocalNASDownload(cfg config.Config, filePath, destPath string) (int64, error) {
	src, _, err := LocalNASOpen(cfg, filePath)
	if err != nil {
		return 0, err
	}
	defer src.Close()
	return copyToLocalFile(src, destPath)
}

func copyToLocalFile(r io.Reader, destPath string) (int64, error) {
	if strings.TrimSpace(destPath) == "" {
		return 0, ErrNASInvalidPath
	}
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, ".tash-download-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	n, err := io.Copy(tmp, r)
	if err != nil {
		_ = tmp.Close()
		_ = nasRemove(tmpName)
		return 0, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = nasRemove(tmpName)
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		_ = nasRemove(tmpName)
		return 0, err
	}
	if err := replaceFile(tmpName, destPath); err != nil {
		_ = nasRemove(tmpName)
		return 0, err
	}
	return n, nil
}

// LocalNASMkdir creates a folder in the local NAS.
func LocalNASMkdir(cfg config.Config, dir string) (NASEntry, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return NASEntry{}, err
	}
	if err := store.requireEnabled(); err != nil {
		return NASEntry{}, err
	}
	rel, canon, err := nasCleanPath(dir)
	if err != nil {
		return NASEntry{}, err
	}
	return store.mkdir(rel, canon)
}

// LocalNASDelete removes a file or folder from the local NAS.
func LocalNASDelete(cfg config.Config, p string, recursive bool) error {
	store, err := newNASStore(cfg)
	if err != nil {
		return err
	}
	if err := store.requireEnabled(); err != nil {
		return err
	}
	rel, canon, err := nasCleanPath(p)
	if err != nil {
		return err
	}
	return store.delete(rel, canon, recursive)
}

// Remote client operations ----------------------------------------------------

func nasURLPath(endpoint, rel string) string {
	base := "/v1/nas/" + endpoint
	if rel == "" {
		return base
	}
	return base + "?path=" + url.QueryEscape(rel)
}

// NASInfo fetch retrieves the shared space summary from a Tashnet agent.
func NASInfoFetch(ctx context.Context, ip string, port int, key string, timeout time.Duration) (*NASInfo, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	_, data, err := doJSONLimit(ctx, http.MethodGet, ip, port, key, "/v1/nas/info", nil, 800*time.Millisecond, timeout, 256<<10)
	if err != nil {
		return nil, err
	}
	var info NASInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// NASListFetch lists a folder on a peer's NAS.
func NASListFetch(ctx context.Context, ip string, port int, key, dir string, timeout time.Duration) (*NASList, error) {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	_, data, err := doJSONLimit(ctx, http.MethodGet, ip, port, key, nasURLPath("list", dir), nil, 800*time.Millisecond, timeout, nasMaxListBytes)
	if err != nil {
		return nil, err
	}
	var out NASList
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// NASDownload streams a file from a peer's NAS into destPath.
func NASDownload(ctx context.Context, ip string, port int, key, remotePath, destPath string, dialTimeout time.Duration) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, nasTransferTimeout)
	defer cancel()
	client, tr := newClient(dialTimeout)
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, agentURL(ip, port, nasURLPath("file", remotePath)), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+AuthToken(key))
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, statusError(resp)
	}
	return copyToLocalFile(io.LimitReader(resp.Body, maxUploadBytes+1), destPath)
}

// NASUpload streams a local file to a peer's NAS.
func NASUpload(ctx context.Context, ip string, port int, key, remotePath, localPath string, dialTimeout time.Duration) (NASEntry, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return NASEntry{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return NASEntry{}, err
	}
	if !fi.Mode().IsRegular() {
		return NASEntry{}, errors.New("only regular files can be uploaded")
	}
	return nasUploadReader(ctx, ip, port, key, remotePath, f, fi.Size(), dialTimeout)
}

func nasUploadReader(ctx context.Context, ip string, port int, key, remotePath string, r io.Reader, size int64, dialTimeout time.Duration) (NASEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, nasTransferTimeout)
	defer cancel()
	client, tr := newClient(dialTimeout)
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, agentURL(ip, port, nasURLPath("file", remotePath)), r)
	if err != nil {
		return NASEntry{}, err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	req.Header.Set("Authorization", "Bearer "+AuthToken(key))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return NASEntry{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return NASEntry{}, statusError(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return NASEntry{}, err
	}
	var entry NASEntry
	if err := json.Unmarshal(body, &entry); err != nil {
		return NASEntry{}, err
	}
	return entry, nil
}

// NASMkdir creates a folder on a peer's NAS.
func NASMkdir(ctx context.Context, ip string, port int, key, dir string, timeout time.Duration) (NASEntry, error) {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	_, data, err := doJSON(ctx, http.MethodPost, ip, port, key, "/v1/nas/mkdir", NASCmdRequest{Path: dir}, 800*time.Millisecond, timeout)
	if err != nil {
		return NASEntry{}, err
	}
	var entry NASEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return NASEntry{}, err
	}
	return entry, nil
}

// NASDelete removes a file or folder from a peer's NAS.
func NASDelete(ctx context.Context, ip string, port int, key, p string, recursive bool, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	u := nasURLPath("file", p)
	if recursive {
		u += "&recursive=1"
	}
	_, _, err := doJSON(ctx, http.MethodDelete, ip, port, key, u, nil, 800*time.Millisecond, timeout)
	return err
}

// Agent HTTP handler ----------------------------------------------------------

func (c *Controller) handleNAS(cfg config.Config, token string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		store, err := newNASStore(cfg)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot open NAS folder")
			return
		}
		sub := strings.TrimPrefix(r.URL.Path, "/v1/nas/")
		sub = strings.Trim(sub, "/")
		switch sub {
		case "info":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			info, err := store.info()
			if err != nil {
				writeNASError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, info)
		case "list":
			if r.Method != http.MethodGet {
				methodNotAllowed(w, http.MethodGet)
				return
			}
			if err := store.requireEnabled(); err != nil {
				writeNASError(w, err)
				return
			}
			rel, canon, err := nasCleanPath(r.URL.Query().Get("path"))
			if err != nil {
				writeNASError(w, err)
				return
			}
			list, err := store.list(rel, canon)
			if err != nil {
				writeNASError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, list)
		case "file":
			if err := store.requireEnabled(); err != nil {
				writeNASError(w, err)
				return
			}
			rel, canon, err := nasCleanPath(r.URL.Query().Get("path"))
			if err != nil {
				writeNASError(w, err)
				return
			}
			switch r.Method {
			case http.MethodGet:
				f, entry, err := store.open(rel)
				if err != nil {
					writeNASError(w, err)
					return
				}
				defer f.Close()
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Length", strconv.FormatInt(entry.Size, 10))
				w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(url.PathEscape(entry.Name)))
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)
				_, _ = io.Copy(w, f)
			case http.MethodPut:
				if canon == "/" {
					writeNASError(w, ErrNASIsDir)
					return
				}
				clearDeadline := touchReadDeadline(w, agentBodyIdleTimeout)
				defer clearDeadline()
				entry, err := store.save(rel, canon, &deadlineBody{rc: r.Body, w: w, idle: agentBodyIdleTimeout})
				if err != nil {
					writeNASError(w, err)
					return
				}
				writeJSON(w, http.StatusCreated, entry)
			case http.MethodDelete:
				recursive := r.URL.Query().Get("recursive") == "1" || strings.EqualFold(r.URL.Query().Get("recursive"), "true")
				if err := store.delete(rel, canon, recursive); err != nil {
					writeNASError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "path": canon})
			default:
				methodNotAllowed(w, http.MethodGet+", "+http.MethodPut+", "+http.MethodDelete)
			}
		case "mkdir":
			if r.Method != http.MethodPost {
				methodNotAllowed(w, http.MethodPost)
				return
			}
			if err := store.requireEnabled(); err != nil {
				writeNASError(w, err)
				return
			}
			clearDeadline := touchReadDeadline(w, agentBodyIdleTimeout)
			defer clearDeadline()
			r.Body = http.MaxBytesReader(w, &deadlineBody{rc: r.Body, w: w, idle: agentBodyIdleTimeout}, nasMaxJSONBody)
			var req NASCmdRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			rel, canon, err := nasCleanPath(req.Path)
			if err != nil {
				writeNASError(w, err)
				return
			}
			entry, err := store.mkdir(rel, canon)
			if err != nil {
				writeNASError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, entry)
		default:
			writeError(w, http.StatusNotFound, "unknown NAS endpoint")
		}
	}
}

func writeNASError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	msg := err.Error()
	switch {
	case errors.Is(err, ErrNASInvalidPath):
		status, msg = http.StatusBadRequest, "invalid path"
	case errors.Is(err, ErrNASSymlink):
		status, msg = http.StatusBadRequest, "symbolic links are not allowed"
	case errors.Is(err, ErrNASNotFound):
		status, msg = http.StatusNotFound, "path not found"
	case errors.Is(err, ErrNASExists):
		status, msg = http.StatusConflict, "path already exists"
	case errors.Is(err, ErrNASNotDir):
		status, msg = http.StatusBadRequest, "not a directory"
	case errors.Is(err, ErrNASIsDir):
		status, msg = http.StatusBadRequest, "path is a directory"
	case errors.Is(err, ErrNASNotEmpty):
		status, msg = http.StatusConflict, "directory is not empty"
	case errors.Is(err, ErrNASQuota):
		status, msg = http.StatusRequestEntityTooLarge, "NAS quota exceeded"
	case errors.Is(err, ErrNASDisabled):
		status, msg = http.StatusForbidden, "NAS is disabled on this device"
	case errors.Is(err, os.ErrNotExist):
		status, msg = http.StatusNotFound, "path not found"
	case errors.Is(err, os.ErrPermission):
		status, msg = http.StatusForbidden, "permission denied"
	}
	writeError(w, status, msg)
}

// ParseNASQuota parses values such as "10", "10GB", "512MiB" or "2TiB".
// Bare numbers are interpreted as GiB.
func ParseNASQuota(s string) (int64, error) {
	v := strings.ToUpper(strings.TrimSpace(s))
	if v == "" {
		return 0, fmt.Errorf("empty quota")
	}
	v = strings.ReplaceAll(v, " ", "")
	units := []struct {
		suffix string
		mult   int64
	}{
		{"TIB", 1 << 40}, {"TB", 1 << 40}, {"TI", 1 << 40}, {"T", 1 << 40},
		{"GIB", 1 << 30}, {"GB", 1 << 30}, {"GI", 1 << 30}, {"G", 1 << 30},
		{"MIB", 1 << 20}, {"MB", 1 << 20}, {"MI", 1 << 20}, {"M", 1 << 20},
		{"KIB", 1 << 10}, {"KB", 1 << 10}, {"KI", 1 << 10}, {"K", 1 << 10},
		{"B", 1},
	}
	mult := int64(1 << 30)
	num := v
	for _, u := range units {
		if strings.HasSuffix(v, u.suffix) {
			mult = u.mult
			num = strings.TrimSuffix(v, u.suffix)
			break
		}
	}
	if num == "" {
		return 0, fmt.Errorf("invalid quota %q", s)
	}
	f, err := strconv.ParseFloat(num, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, fmt.Errorf("invalid quota %q", s)
	}
	val := f * float64(mult)
	if val > float64(config.MaxNASQuotaBytes) {
		return 0, fmt.Errorf("quota is too large (max 10 TiB)")
	}
	bytes := int64(val)
	if bytes < config.MinNASQuotaBytes {
		bytes = config.MinNASQuotaBytes
	}
	return bytes, nil
}

// FormatNASBytes renders a byte count using binary units.
func FormatNASBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 5; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
