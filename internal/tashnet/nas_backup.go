package tashnet

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tash.dev/tash/internal/config"
)

// NASBackupManifest describes the contents of a NAS backup archive. It is
// stored inside the archive as tash-nas-manifest.json and carries a SHA-256
// digest for every file so restores can detect corruption before committing
// any data to the NAS.
type NASBackupManifest struct {
	Version   int             `json:"version"`
	CreatedAt time.Time       `json:"created_at"`
	Hostname  string          `json:"hostname,omitempty"`
	Source    string          `json:"source"`
	Files     []NASBackupFile `json:"files"`
	Dirs      []string        `json:"dirs,omitempty"`
}

type NASBackupFile struct {
	Path     string    `json:"path"` // canonical NAS path, e.g. /notes.md
	Size     int64     `json:"size"`
	SHA256   string    `json:"sha256"`
	Modified time.Time `json:"modified,omitempty"`
}

type NASBackupResult struct {
	Archive   string    `json:"archive"`
	Source    string    `json:"source"`
	Files     int       `json:"files"`
	Dirs      int       `json:"dirs"`
	Bytes     int64     `json:"bytes"`
	CreatedAt time.Time `json:"created_at"`
}

type NASRestoreResult struct {
	Archive  string `json:"archive"`
	Files    int    `json:"files"`
	Folders  int    `json:"folders"`
	Skipped  int    `json:"skipped"`
	Bytes    int64  `json:"bytes"`
	Verified bool   `json:"verified"`
}

type NASVerifyIssue struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"` // incomplete-upload, checksum, unreadable, symlink
	Detail string `json:"detail"`
}

type NASVerifyReport struct {
	CheckedAt time.Time        `json:"checked_at"`
	Files     int              `json:"files"`
	Dirs      int              `json:"dirs"`
	Bytes     int64            `json:"bytes"`
	Indexed   bool             `json:"indexed"`
	Issues    []NASVerifyIssue `json:"issues,omitempty"`
	OK        bool             `json:"ok"`
}

const nasBackupManifestName = "tash-nas-manifest.json"

// nasIndex is the persistent baseline of file digests stored in the Tash data
// directory (outside the NAS itself so it cannot be altered through shares).
type nasIndex struct {
	Version   int                      `json:"version"`
	UpdatedAt time.Time                `json:"updated_at"`
	Files     map[string]nasBackupFile `json:"files"`
}

func nasIndexPath(cfg config.Config) string {
	return filepath.Join(cfg.DataDir(), "nas-index.json")
}

func readNASIndex(cfg config.Config) (nasIndex, bool, error) {
	raw, err := os.ReadFile(nasIndexPath(cfg))
	if err != nil {
		if os.IsNotExist(err) {
			return nasIndex{Version: 1, Files: map[string]nasBackupFile{}}, false, nil
		}
		return nasIndex{}, false, err
	}
	var idx nasIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nasIndex{}, false, fmt.Errorf("parse NAS index: %w", err)
	}
	if idx.Files == nil {
		idx.Files = map[string]nasBackupFile{}
	}
	return idx, true, nil
}

func writeNASIndex(cfg config.Config, idx nasIndex) error {
	dir := cfg.DataDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	idx.Version = 1
	idx.UpdatedAt = time.Now().UTC()
	raw, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tash-nas-index-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := replaceFile(name, nasIndexPath(cfg)); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

type nasWalkedFile struct {
	Rel      string // slash-separated path relative to the NAS root
	Canon    string // /Rel
	Size     int64
	Modified time.Time
	SHA256   string
	Full     string
}

type nasWalked struct {
	Files  []nasWalkedFile
	Dirs   []string
	Issues []NASVerifyIssue
	Bytes  int64
}

// walkNASLocked visits every visible entry in the NAS. Incomplete uploads
// (leftover .tash-upload-* files) and symlinks are recorded as issues instead
// of being silently ignored so integrity checks can flag them.
func (s *nasStore) walkNASLocked(hash bool) (nasWalked, error) {
	var out nasWalked
	err := filepath.WalkDir(s.root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			rel, rerr := filepath.Rel(s.root, p)
			if rerr != nil {
				rel = p
			}
			out.Issues = append(out.Issues, NASVerifyIssue{Path: "/" + filepath.ToSlash(rel), Kind: "unreadable", Detail: werr.Error()})
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == s.root {
			return nil
		}
		rel, rerr := filepath.Rel(s.root, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		name := d.Name()
		if d.Type()&os.ModeSymlink != 0 {
			out.Issues = append(out.Issues, NASVerifyIssue{Path: "/" + rel, Kind: "symlink", Detail: "symbolic links are not allowed in the NAS"})
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, nasTempPrefix) {
			out.Issues = append(out.Issues, NASVerifyIssue{Path: "/" + rel, Kind: "incomplete-upload", Detail: "staged upload was never committed; the file may be incomplete"})
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			out.Dirs = append(out.Dirs, "/"+rel)
			return nil
		}
		fi, ierr := d.Info()
		if ierr != nil {
			out.Issues = append(out.Issues, NASVerifyIssue{Path: "/" + rel, Kind: "unreadable", Detail: ierr.Error()})
			return nil
		}
		if !fi.Mode().IsRegular() {
			out.Issues = append(out.Issues, NASVerifyIssue{Path: "/" + rel, Kind: "unreadable", Detail: "not a regular file"})
			return nil
		}
		wf := nasWalkedFile{Rel: rel, Canon: "/" + rel, Size: fi.Size(), Modified: fi.ModTime().UTC(), Full: p}
		if hash {
			sum, herr := hashFile(p)
			if herr != nil {
				out.Issues = append(out.Issues, NASVerifyIssue{Path: "/" + rel, Kind: "unreadable", Detail: herr.Error()})
				return nil
			}
			wf.SHA256 = sum
		}
		out.Files = append(out.Files, wf)
		out.Bytes += fi.Size()
		return nil
	})
	if err != nil {
		return out, fmt.Errorf("scan NAS folder: %w", err)
	}
	sort.Strings(out.Dirs)
	return out, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// LocalNASBackup writes a verified zip archive of the entire local NAS to
// destPath. The archive contains tash-nas-manifest.json plus the files under
// nas/. The write is atomic: a failed backup never replaces an existing
// archive.
func LocalNASBackup(cfg config.Config, destPath string) (NASBackupResult, error) {
	if strings.TrimSpace(destPath) == "" {
		return NASBackupResult{}, ErrNASInvalidPath
	}
	store, err := newNASStore(cfg)
	if err != nil {
		return NASBackupResult{}, err
	}
	store.state.mu.Lock()
	defer store.state.mu.Unlock()
	walked, err := store.walkNASLocked(true)
	if err != nil {
		return NASBackupResult{}, err
	}
	destPath = filepath.Clean(destPath)
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return NASBackupResult{}, err
	}
	now := time.Now().UTC()
	host, _ := os.Hostname()
	manifest := NASBackupManifest{Version: 1, CreatedAt: now, Hostname: host, Source: "local", Dirs: append([]string{}, walked.Dirs...)}
	for _, f := range walked.Files {
		manifest.Files = append(manifest.Files, NASBackupFile{Path: f.Canon, Size: f.Size, SHA256: f.SHA256, Modified: f.Modified})
	}
	tmp, err := os.CreateTemp(dir, ".tash-nas-backup-*.zip")
	if err != nil {
		return NASBackupResult{}, err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	zw := zip.NewWriter(tmp)
	// Manifest first.
	mw, err := zw.Create(nasBackupManifestName)
	if err != nil {
		cleanup()
		return NASBackupResult{}, err
	}
	enc := json.NewEncoder(mw)
	enc.SetIndent("", "  ")
	if err := enc.Encode(manifest); err != nil {
		cleanup()
		return NASBackupResult{}, err
	}
	for _, d := range walked.Dirs {
		hdr := &zip.FileHeader{Name: "nas/" + strings.TrimPrefix(d, "/") + "/", Method: zip.Store, Modified: now}
		if _, err := zw.CreateHeader(hdr); err != nil {
			cleanup()
			return NASBackupResult{}, err
		}
	}
	for _, f := range walked.Files {
		if err := addFileToZip(zw, "nas/"+f.Rel, f.Full, f.Modified); err != nil {
			cleanup()
			return NASBackupResult{}, err
		}
	}
	if err := zw.Close(); err != nil {
		cleanup()
		return NASBackupResult{}, err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return NASBackupResult{}, err
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return NASBackupResult{}, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return NASBackupResult{}, err
	}
	if err := replaceFile(tmpName, destPath); err != nil {
		_ = os.Remove(tmpName)
		return NASBackupResult{}, err
	}
	// Record the archived state as the integrity baseline so later checks can
	// detect files that change or rot on disk.
	idx := nasIndex{Version: 1, Files: map[string]NASBackupFile{}}
	for _, f := range walked.Files {
		idx.Files[f.Canon] = nasBackupFileFromWalk(f)
	}
	_ = writeNASIndex(cfg, idx)
	return NASBackupResult{Archive: destPath, Source: "local", Files: len(walked.Files), Dirs: len(walked.Dirs), Bytes: walked.Bytes, CreatedAt: now}, nil
}

func addFileToZip(zw *zip.Writer, name, source string, modified time.Time) error {
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

// LocalNASRestore restores a backup archive into the local NAS. Every file is
// checked against the archive manifest's SHA-256 before it is written; a
// corrupt archive aborts the restore without changing the NAS. Existing files
// are skipped unless overwrite is true.
func LocalNASRestore(cfg config.Config, archivePath string, overwrite bool) (NASRestoreResult, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return NASRestoreResult{}, err
	}
	if err := store.requireEnabled(); err != nil {
		return NASRestoreResult{}, err
	}
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return NASRestoreResult{}, fmt.Errorf("open archive: %w", err)
	}
	defer zr.Close()

	// Locate and parse the manifest.
	var manifest *NASBackupManifest
	files := map[string]*zip.File{}
	dirs := map[string]bool{}
	for _, f := range zr.File {
		name := f.Name
		if name == nasBackupManifestName {
			rc, err := f.Open()
			if err != nil {
				return NASRestoreResult{}, fmt.Errorf("read manifest: %w", err)
			}
			var m NASBackupManifest
			err = json.NewDecoder(io.LimitReader(rc, 16<<20)).Decode(&m)
			_ = rc.Close()
			if err != nil {
				return NASRestoreResult{}, fmt.Errorf("parse manifest: %w", err)
			}
			manifest = &m
			continue
		}
		if !strings.HasPrefix(name, "nas/") {
			return NASRestoreResult{}, fmt.Errorf("unexpected archive entry %q", name)
		}
		rel := strings.TrimPrefix(name, "nas/")
		if strings.HasSuffix(rel, "/") {
			rel = strings.TrimSuffix(rel, "/")
			if _, _, err := nasCleanPath(rel); err != nil {
				return NASRestoreResult{}, fmt.Errorf("invalid folder %q: %w", rel, err)
			}
			dirs[rel] = true
			continue
		}
		if _, _, err := nasCleanPath(rel); err != nil {
			return NASRestoreResult{}, fmt.Errorf("invalid file %q: %w", rel, err)
		}
		if _, dup := files[rel]; dup {
			return NASRestoreResult{}, fmt.Errorf("duplicate archive entry %q", rel)
		}
		files[rel] = f
	}
	if manifest == nil {
		return NASRestoreResult{}, errors.New("archive has no Tash NAS manifest")
	}
	expected := map[string]NASBackupFile{}
	for _, mf := range manifest.Files {
		rel := strings.TrimPrefix(mf.Path, "/")
		if _, _, err := nasCleanPath(rel); err != nil {
			return NASRestoreResult{}, fmt.Errorf("manifest has invalid path %q", mf.Path)
		}
		expected[rel] = mf
	}
	// Verify every expected file exists in the archive and matches its digest
	// before writing anything.
	for rel, mf := range expected {
		zf, ok := files[rel]
		if !ok {
			return NASRestoreResult{}, fmt.Errorf("archive is missing %s", mf.Path)
		}
		rc, err := zf.Open()
		if err != nil {
			return NASRestoreResult{}, fmt.Errorf("open %s: %w", mf.Path, err)
		}
		h := sha256.New()
		n, err := io.Copy(h, rc)
		_ = rc.Close()
		if err != nil {
			return NASRestoreResult{}, fmt.Errorf("verify %s: %w", mf.Path, err)
		}
		if mf.Size >= 0 && n != mf.Size {
			return NASRestoreResult{}, fmt.Errorf("archive is corrupt: %s has %d bytes, manifest says %d", mf.Path, n, mf.Size)
		}
		if mf.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), mf.SHA256) {
			return NASRestoreResult{}, fmt.Errorf("archive is corrupt: checksum mismatch for %s", mf.Path)
		}
	}
	res := NASRestoreResult{Archive: archivePath, Verified: true}
	// Create folders shallow-first.
	allDirs := map[string]bool{}
	for d := range dirs {
		allDirs[d] = true
	}
	for rel := range expected {
		for parent := pathDir(rel); parent != ""; parent = pathDir(parent) {
			allDirs[parent] = true
		}
	}
	var dirList []string
	for d := range allDirs {
		dirList = append(dirList, d)
	}
	sort.Slice(dirList, func(i, j int) bool {
		di, dj := strings.Count(dirList[i], "/"), strings.Count(dirList[j], "/")
		if di != dj {
			return di < dj
		}
		return dirList[i] < dirList[j]
	})
	for _, d := range dirList {
		rel, canon, err := nasCleanPath(d)
		if err != nil {
			return NASRestoreResult{}, err
		}
		if _, err := store.mkdir(rel, canon); err != nil {
			if errors.Is(err, ErrNASExists) {
				continue
			}
			return NASRestoreResult{}, err
		}
		res.Folders++
	}
	// Restore files in deterministic order.
	var relList []string
	for rel := range expected {
		relList = append(relList, rel)
	}
	sort.Strings(relList)
	for _, rel := range relList {
		canon := "/" + rel
		if !overwrite {
			if _, err := store.resolve(rel, false, false); err == nil {
				res.Skipped++
				continue
			}
		}
		zf := files[rel]
		rc, err := zf.Open()
		if err != nil {
			return res, fmt.Errorf("open %s: %w", canon, err)
		}
		// Store through the normal quota-checked atomic path.
		entry, serr := store.save(rel, canon, rc)
		_ = rc.Close()
		if serr != nil {
			return res, fmt.Errorf("restore %s: %w", canon, serr)
		}
		res.Files++
		res.Bytes += entry.Size
	}
	return res, nil
}

func pathDir(rel string) string {
	i := strings.LastIndex(rel, "/")
	if i <= 0 {
		if i == 0 {
			return ""
		}
		return ""
	}
	return rel[:i]
}

// LocalNASVerify checks the NAS for corruption signals: interrupted uploads,
// symlinks, unreadable entries and (when an index exists) SHA-256 mismatches
// against the last recorded state. With updateIndex true the current state is
// written as the new baseline after checking.
func LocalNASVerify(cfg config.Config, updateIndex bool) (NASVerifyReport, error) {
	store, err := newNASStore(cfg)
	if err != nil {
		return NASVerifyReport{}, err
	}
	store.state.mu.Lock()
	defer store.state.mu.Unlock()
	walked, err := store.walkNASLocked(true)
	if err != nil {
		return NASVerifyReport{}, err
	}
	idx, indexed, ierr := readNASIndex(cfg)
	if ierr != nil {
		return NASVerifyReport{}, ierr
	}
	report := NASVerifyReport{
		CheckedAt: time.Now().UTC(),
		Files:     len(walked.Files),
		Dirs:      len(walked.Dirs),
		Bytes:     walked.Bytes,
		Indexed:   indexed,
		Issues:    append([]NASVerifyIssue(nil), walked.Issues...),
	}
	newIdx := nasIndex{Version: 1, Files: map[string]nasBackupFile{}}
	for _, f := range walked.Files {
		entry := nasBackupFileFromWalk(f)
		newIdx.Files[f.Canon] = entry
		if !indexed {
			continue
		}
		old, ok := idx.Files[f.Canon]
		if !ok {
			continue
		}
		if old.SHA256 != "" && !strings.EqualFold(old.SHA256, f.SHA256) {
			report.Issues = append(report.Issues, NASVerifyIssue{
				Path:   f.Canon,
				Kind:   "checksum",
				Detail: fmt.Sprintf("content changed or corrupted: expected %s… got %s…", shortSum(old.SHA256), shortSum(f.SHA256)),
			})
		} else if old.Size >= 0 && old.Size != f.Size {
			report.Issues = append(report.Issues, NASVerifyIssue{
				Path: f.Canon, Kind: "checksum",
				Detail: fmt.Sprintf("size changed unexpectedly: expected %d bytes, found %d", old.Size, f.Size),
			})
		}
	}
	sort.SliceStable(report.Issues, func(i, j int) bool {
		if report.Issues[i].Kind != report.Issues[j].Kind {
			return report.Issues[i].Kind < report.Issues[j].Kind
		}
		return report.Issues[i].Path < report.Issues[j].Path
	})
	report.OK = len(report.Issues) == 0
	if updateIndex {
		if err := writeNASIndex(cfg, newIdx); err != nil {
			return report, err
		}
	}
	return report, nil
}

func nasBackupFileFromWalk(f nasWalkedFile) nasBackupFile {
	return nasBackupFile{Path: f.Canon, Size: f.Size, SHA256: f.SHA256, Modified: f.Modified}
}

type nasBackupFile = NASBackupFile

func shortSum(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// NASBackupPeer archives a peer's NAS over its HTTP API into destPath. It is
// used by "tash nas backup --peer IP"; the archive format matches
// LocalNASBackup so it can be restored locally.
func NASBackupPeer(ctx context.Context, ip string, port int, key, destPath string, timeout time.Duration) (NASBackupResult, error) {
	if strings.TrimSpace(destPath) == "" {
		return NASBackupResult{}, ErrNASInvalidPath
	}
	tmpDir, err := os.MkdirTemp("", "tash-nas-backup-*")
	if err != nil {
		return NASBackupResult{}, err
	}
	defer os.RemoveAll(tmpDir)
	var files []NASBackupFile
	var dirs []string
	var total int64
	var walk func(dir string) error
	walk = func(dir string) error {
		list, err := NASListFetch(ctx, ip, port, key, dir, timeout)
		if err != nil {
			return err
		}
		for _, e := range list.Entries {
			if e.Dir {
				dirs = append(dirs, e.Path)
				if err := walk(e.Path); err != nil {
					return err
				}
				continue
			}
			rel := strings.TrimPrefix(e.Path, "/")
			if _, _, cerr := nasCleanPath(rel); cerr != nil {
				return fmt.Errorf("peer returned invalid path %q", e.Path)
			}
			local := filepath.Join(tmpDir, filepath.FromSlash(rel))
			n, err := NASDownload(ctx, ip, port, key, e.Path, local, timeout)
			if err != nil {
				return fmt.Errorf("download %s: %w", e.Path, err)
			}
			sum, err := hashFile(local)
			if err != nil {
				return err
			}
			files = append(files, NASBackupFile{Path: e.Path, Size: n, SHA256: sum, Modified: e.Modified})
			total += n
		}
		return nil
	}
	if err := walk("/"); err != nil {
		return NASBackupResult{}, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	sort.Strings(dirs)
	now := time.Now().UTC()
	host, _ := os.Hostname()
	manifest := NASBackupManifest{Version: 1, CreatedAt: now, Hostname: host, Source: ip, Files: files, Dirs: dirs}
	destPath = filepath.Clean(destPath)
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return NASBackupResult{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".tash-nas-backup-*.zip")
	if err != nil {
		return NASBackupResult{}, err
	}
	tmpName := tmp.Name()
	zw := zip.NewWriter(tmp)
	fail := func(err error) (NASBackupResult, error) {
		_ = zw.Close()
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return NASBackupResult{}, err
	}
	mw, err := zw.Create(nasBackupManifestName)
	if err != nil {
		return fail(err)
	}
	if err := json.NewEncoder(mw).Encode(manifest); err != nil {
		return fail(err)
	}
	for _, d := range dirs {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: "nas/" + strings.TrimPrefix(d, "/") + "/", Method: zip.Store, Modified: now}); err != nil {
			return fail(err)
		}
	}
	for _, f := range files {
		rel := strings.TrimPrefix(f.Path, "/")
		local := filepath.Join(tmpDir, filepath.FromSlash(rel))
		if err := addFileToZip(zw, "nas/"+rel, local, f.Modified); err != nil {
			return fail(err)
		}
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return NASBackupResult{}, err
	}
	if err := replaceFile(tmpName, destPath); err != nil {
		_ = os.Remove(tmpName)
		return NASBackupResult{}, err
	}
	return NASBackupResult{Archive: destPath, Source: ip, Files: len(files), Dirs: len(dirs), Bytes: total, CreatedAt: now}, nil
}
