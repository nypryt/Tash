package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func makePortableArchive(t *testing.T, ver, goos, arch string, binary []byte) []byte {
	t.Helper()
	root := "tash-" + ver + "-portable/"
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	name := root + executableFileName(goos)
	var buf bytes.Buffer
	if ext == ".zip" {
		zw := zip.NewWriter(&buf)
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(binary); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func installTestSeams(t *testing.T) {
	t.Helper()
	origAPI, origDownload := apiBase, downloadBase
	origVerify, origBuild := verifyBinaryVersion, buildSourceFromRef
	t.Cleanup(func() {
		apiBase, downloadBase = origAPI, origDownload
		verifyBinaryVersion, buildSourceFromRef = origVerify, origBuild
	})
}

func targetFileName() string {
	if runtime.GOOS == "windows" {
		return "tash-test.exe"
	}
	return "tash-test"
}

func TestInstallReleaseBinaryReplacesExecutable(t *testing.T) {
	installTestSeams(t)
	arch, err := runtimeArchLabel()
	if err != nil {
		t.Skip(err)
	}
	asset := binaryAssetName(runtime.GOOS, arch)
	payload := []byte("new-tash-binary-payload")
	sum := sha256HexBytes(payload)
	// Use a version strictly newer than any released build so the test keeps
	// exercising the upgrade path after the repository version is bumped.
	const newVersion = "9.9.9"
	const newRef = "V." + newVersion
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nypryt/Tash/releases/download/" + newRef + "/SHA256SUMS":
			_, _ = w.Write([]byte(sum + "  " + asset + "\n"))
		case "/nypryt/Tash/releases/download/" + newRef + "/" + asset:
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiBase, downloadBase = srv.URL, srv.URL

	dir := t.TempDir()
	targetPath := filepath.Join(dir, targetFileName())
	if err := os.WriteFile(targetPath, []byte("old-tash-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	verifyBinaryVersion = func(ctx context.Context, path, want string) error {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(b) != string(payload) {
			return errors.New("unexpected payload")
		}
		return nil
	}

	res, err := Install(context.Background(), srv.Client(), InstallOptions{
		Ref: newRef, Version: newVersion, TargetPath: targetPath,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.Method != "release-binary" || res.Version != newVersion || res.Ref != newRef {
		t.Fatalf("result = %+v", res)
	}
	if res.SHA256 != sum || res.Artifact != asset || res.Executable != targetPath {
		t.Fatalf("result = %+v", res)
	}
	if res.Action != "upgrade" {
		t.Errorf("action = %q, want upgrade", res.Action)
	}
	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("installed payload = %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("unexpected leftover files after install: %v", entries)
	}
}

func TestInstallReleasePortableArchive(t *testing.T) {
	installTestSeams(t)
	arch, err := runtimeArchLabel()
	if err != nil {
		t.Skip(err)
	}
	payload := []byte("new-tash-portable-payload")
	archive := makePortableArchive(t, "1.2.4", runtime.GOOS, arch, payload)
	sum := sha256HexBytes(archive)
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	archiveName := "tash_1.2.4_" + runtime.GOOS + "_" + arch + "_portable" + ext
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nypryt/Tash/releases/download/V.1.2.4/SHA256SUMS":
			// Deliberately omit the raw binary so the portable archive is selected.
			_, _ = w.Write([]byte(sum + "  " + archiveName + "\n"))
		case "/nypryt/Tash/releases/download/V.1.2.4/" + archiveName:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiBase, downloadBase = srv.URL, srv.URL

	dir := t.TempDir()
	targetPath := filepath.Join(dir, targetFileName())
	if err := os.WriteFile(targetPath, []byte("old-tash-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	verifyBinaryVersion = func(ctx context.Context, path, want string) error {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(b) != string(payload) {
			return errors.New("unexpected payload")
		}
		return nil
	}

	res, err := Install(context.Background(), srv.Client(), InstallOptions{
		Ref: "V.1.2.4", Version: "1.2.4", TargetPath: targetPath,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.Method != "release-portable" || res.Artifact != archiveName || res.SHA256 != sum {
		t.Fatalf("result = %+v", res)
	}
	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("installed payload = %q", got)
	}
}

func TestInstallRejectsChecksumMismatchWithoutFallback(t *testing.T) {
	installTestSeams(t)
	arch, err := runtimeArchLabel()
	if err != nil {
		t.Skip(err)
	}
	asset := binaryAssetName(runtime.GOOS, arch)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nypryt/Tash/releases/download/V.1.2.4/SHA256SUMS":
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  " + asset + "\n"))
		case "/nypryt/Tash/releases/download/V.1.2.4/" + asset:
			_, _ = w.Write([]byte("tampered payload"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiBase, downloadBase = srv.URL, srv.URL

	dir := t.TempDir()
	targetPath := filepath.Join(dir, targetFileName())
	if err := os.WriteFile(targetPath, []byte("old-tash-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	buildCalls := 0
	buildSourceFromRef = func(ctx context.Context, client *http.Client, ref, ver, stageDir string) (string, error) {
		buildCalls++
		return "", errors.New("should not build")
	}
	verifyBinaryVersion = func(ctx context.Context, path, want string) error { return nil }

	_, err = Install(context.Background(), srv.Client(), InstallOptions{
		Ref: "V.1.2.4", Version: "1.2.4", TargetPath: targetPath,
	})
	if err == nil || !errors.Is(err, errChecksumMismatch) {
		t.Fatalf("Install error = %v, want checksum mismatch", err)
	}
	if buildCalls != 0 {
		t.Fatalf("source build called %d times after checksum mismatch", buildCalls)
	}
	got, _ := os.ReadFile(targetPath)
	if string(got) != "old-tash-binary" {
		t.Fatalf("target was modified: %q", got)
	}
}

func TestInstallFallsBackToSourceBuildForUnreleasedRef(t *testing.T) {
	installTestSeams(t)
	if _, err := runtimeArchLabel(); err != nil {
		t.Skip(err)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	apiBase, downloadBase = srv.URL, srv.URL
	origRaw, origArchive := rawBase, archiveBase
	rawBase, archiveBase = srv.URL, srv.URL
	t.Cleanup(func() { rawBase, archiveBase = origRaw, origArchive })

	builtPayload := []byte("locally-built-tash")
	buildSourceFromRef = func(ctx context.Context, client *http.Client, ref, ver, stageDir string) (string, error) {
		if ref != "main" || ver != "1.2.4" {
			t.Errorf("build ref=%q ver=%q", ref, ver)
		}
		p := filepath.Join(stageDir, targetFileName())
		if err := os.WriteFile(p, builtPayload, 0o755); err != nil {
			return "", err
		}
		return p, nil
	}
	verifyBinaryVersion = func(ctx context.Context, path, want string) error {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(b) != string(builtPayload) {
			return errors.New("unexpected built payload")
		}
		return nil
	}

	dir := t.TempDir()
	targetPath := filepath.Join(dir, targetFileName())
	if err := os.WriteFile(targetPath, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := Install(context.Background(), srv.Client(), InstallOptions{
		Ref: "main", Version: "1.2.4", TargetPath: targetPath,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.Method != "source-build" || res.URL == "" || res.SHA256 != sha256HexBytes(builtPayload) {
		t.Fatalf("result = %+v", res)
	}
	got, _ := os.ReadFile(targetPath)
	if string(got) != string(builtPayload) {
		t.Fatalf("installed payload = %q", got)
	}
}

func TestInstallRollsBackWhenInstalledBinaryFailsVerification(t *testing.T) {
	installTestSeams(t)
	arch, err := runtimeArchLabel()
	if err != nil {
		t.Skip(err)
	}
	asset := binaryAssetName(runtime.GOOS, arch)
	payload := []byte("new-tash-binary")
	sum := sha256HexBytes(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nypryt/Tash/releases/download/V.1.2.4/SHA256SUMS":
			_, _ = w.Write([]byte(sum + "  " + asset + "\n"))
		case "/nypryt/Tash/releases/download/V.1.2.4/" + asset:
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiBase, downloadBase = srv.URL, srv.URL

	dir := t.TempDir()
	targetPath := filepath.Join(dir, targetFileName())
	if err := os.WriteFile(targetPath, []byte("old-tash-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	verifyBinaryVersion = func(ctx context.Context, path, want string) error {
		if sameFilePath(path, targetPath) {
			return errors.New("installed binary failed validation")
		}
		return nil
	}
	_, err = Install(context.Background(), srv.Client(), InstallOptions{
		Ref: "V.1.2.4", Version: "1.2.4", TargetPath: targetPath,
	})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("Install error = %v", err)
	}
	got, _ := os.ReadFile(targetPath)
	if string(got) != "old-tash-binary" {
		t.Fatalf("target after rollback = %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("unexpected leftover files after rollback: %v", entries)
	}
}

func TestExtractPortableBinaryFromZip(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "portable.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("tash-1.2.4-portable/tash.exe")
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("portable-payload")
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "tash-out")
	if err := extractPortableBinary(archive, out, "1.2.4", "windows"); err != nil {
		t.Fatalf("extractPortableBinary: %v", err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("extracted = %q", got)
	}
}

func TestExtractSourceZipRejectsTraversalAndFindsModule(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "src.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	files := map[string]string{
		"Tash-main/go.mod":           "module tash.dev/tash\n\ngo 1.21\n",
		"Tash-main/cmd/tash/main.go": "package main\nfunc main(){}\n",
	}
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "extract")
	if err := extractSourceZip(zipPath, dest); err != nil {
		t.Fatalf("extractSourceZip: %v", err)
	}
	root, err := findModuleRoot(dest)
	if err != nil {
		t.Fatalf("findModuleRoot: %v", err)
	}
	if filepath.Base(root) != "Tash-main" {
		t.Fatalf("module root = %q", root)
	}

	badZip := filepath.Join(dir, "bad.zip")
	bf, err := os.Create(badZip)
	if err != nil {
		t.Fatal(err)
	}
	bw := zip.NewWriter(bf)
	w, err := bw.Create("../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("nope"))
	_ = bw.Close()
	_ = bf.Close()
	if err := extractSourceZip(badZip, filepath.Join(dir, "bad")); err == nil {
		t.Fatal("expected traversal entry to be rejected")
	}
}
