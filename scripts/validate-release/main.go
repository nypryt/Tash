// Command validate-release checks a complete Tash release output directory.
//
// It verifies all nine target binaries and native installers (names, executable
// headers, build metadata, embedded version and payload), portable archives
// (entry names, modes, launcher names, embedded binary and documentation),
// macOS ZAAP disk images for the darwin targets (UDIF trailer, metadata,
// blkx checksums and embedded payload), SHA256SUMS, and the host's reported
// `--version` output.
//
// Usage:
//
//	go run ./scripts/validate-release -dist dist
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	zaap "tash.dev/tash/scripts/zaap/zaaplib"
)

type target struct {
	name        string // e.g. windows-amd64
	goos        string
	goarch      string // Go architecture: amd64, arm64, 386, arm
	arch        string // release label: amd64, arm64, 386, armv7
	exe         bool
	portableExt string

	binaryName    string
	installerName string
	portableName  string
	dmgName       string
}

var targets = []target{
	{name: "windows-amd64", goos: "windows", goarch: "amd64", arch: "amd64", exe: true, portableExt: ".zip"},
	{name: "windows-arm64", goos: "windows", goarch: "arm64", arch: "arm64", exe: true, portableExt: ".zip"},
	{name: "windows-386", goos: "windows", goarch: "386", arch: "386", exe: true, portableExt: ".zip"},
	{name: "linux-amd64", goos: "linux", goarch: "amd64", arch: "amd64", portableExt: ".tar.gz"},
	{name: "linux-arm64", goos: "linux", goarch: "arm64", arch: "arm64", portableExt: ".tar.gz"},
	{name: "linux-armv7", goos: "linux", goarch: "arm", arch: "armv7", portableExt: ".tar.gz"},
	{name: "darwin-amd64", goos: "darwin", goarch: "amd64", arch: "amd64", portableExt: ".tar.gz"},
	{name: "darwin-arm64", goos: "darwin", goarch: "arm64", arch: "arm64", portableExt: ".tar.gz"},
	{name: "freebsd-amd64", goos: "freebsd", goarch: "amd64", arch: "amd64", portableExt: ".tar.gz"},
}

var docs = []string{"README.md", "LICENSE.md", "NOTICE", "TERMS.md"}

type archiveEntry struct {
	name string
	mode os.FileMode
	data []byte
}

func main() {
	distDir := flag.String("dist", "dist", "release output directory")
	rootDir := flag.String("root", ".", "repository root containing VERSION and documentation")
	versionFile := flag.String("version-file", "", "authoritative version file (default <root>/VERSION)")
	runHost := flag.Bool("run-host", true, "execute host-native binaries/installers with --version")
	flag.Parse()

	versionPath := *versionFile
	if versionPath == "" {
		versionPath = filepath.Join(*rootDir, "VERSION")
	}
	version, err := readVersion(versionPath)
	if err != nil {
		fatalf("%v", err)
	}
	fmt.Printf("Validating Tash %s release in %s\n", version, *distDir)
	if err := validate(*rootDir, *distDir, version, *runHost); err != nil {
		fatalf("release validation failed:\n%v", err)
	}
	fmt.Printf("release %s is valid: %d targets, %d artifacts\n", version, len(targets), len(expectedNames(version)))
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "validate-release: "+format+"\n", args...)
	os.Exit(1)
}

func readVersion(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read version file: %w", err)
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", errors.New("version file is empty")
	}
	if strings.ContainsAny(v, " \t\r\n") {
		return "", fmt.Errorf("version %q contains whitespace", v)
	}
	return v, nil
}

func expectedNames(version string) []string {
	var out []string
	for i := range targets {
		initTarget(&targets[i], version)
		out = append(out, targets[i].binaryName, targets[i].installerName, targets[i].portableName)
		if targets[i].dmgName != "" {
			out = append(out, targets[i].dmgName)
		}
	}
	sort.Strings(out)
	return out
}

func initTarget(t *target, version string) {
	ext := ""
	if t.exe {
		ext = ".exe"
	}
	t.binaryName = fmt.Sprintf("tash_%s_%s%s", t.goos, t.arch, ext)
	if t.goos == "windows" {
		t.installerName = fmt.Sprintf("tash_%s_%s_%s_setup.exe", version, t.goos, t.arch)
	} else {
		t.installerName = fmt.Sprintf("tash_%s_%s_%s_installer", version, t.goos, t.arch)
	}
	t.portableName = fmt.Sprintf("tash_%s_%s_%s_portable%s", version, t.goos, t.arch, t.portableExt)
	t.dmgName = ""
	if t.goos == "darwin" {
		t.dmgName = fmt.Sprintf("Tash-%s-darwin-%s.dmg", version, t.arch)
	}
}

type validator struct {
	root, dist, version string
	runHost             bool
	errs                []string
}

func (v *validator) failf(format string, args ...any) {
	v.errs = append(v.errs, fmt.Sprintf(format, args...))
}

func validate(root, dist, version string, runHost bool) error {
	v := &validator{root: root, dist: dist, version: version, runHost: runHost}

	for _, obsolete := range []string{"install.ps1", "install.cmd", "install.sh"} {
		if _, err := os.Stat(filepath.Join(dist, obsolete)); err == nil {
			v.failf("obsolete script installer must not be shipped: %s", obsolete)
		}
	}

	sumsPath := filepath.Join(dist, "SHA256SUMS")
	sums, err := parseSums(sumsPath)
	if err != nil {
		v.failf("SHA256SUMS: %v", err)
	} else {
		expected := expectedNames(version)
		for _, name := range expected {
			if _, ok := sums[name]; !ok {
				v.failf("SHA256SUMS is missing %s", name)
			}
		}
		for name := range sums {
			found := false
			for _, want := range expected {
				if name == want {
					found = true
					break
				}
			}
			if !found {
				v.failf("SHA256SUMS lists unexpected file %s", name)
			}
		}
	}

	var docBytes map[string][]byte
	docBytes = map[string][]byte{}
	for _, doc := range docs {
		b, err := os.ReadFile(filepath.Join(root, doc))
		if err != nil {
			v.failf("read root documentation %s: %v", doc, err)
			continue
		}
		docBytes[doc] = b
	}

	for i := range targets {
		t := &targets[i]
		initTarget(t, version)
		binPath := filepath.Join(dist, t.binaryName)
		instPath := filepath.Join(dist, t.installerName)
		portPath := filepath.Join(dist, t.portableName)

		binData, ok := v.checkArtifact(t.binaryName, sums)
		if ok {
			v.checkExecutable(t, binPath, binData)
			v.checkEmbeddedVersion(t, "binary", binData, t.binaryName)
			if v.runHost {
				v.checkHostVersion(binPath, t, []byte(version))
			}
		}
		instData, ok := v.checkArtifact(t.installerName, sums)
		if ok {
			v.checkExecutable(t, instPath, instData)
			v.checkEmbeddedVersion(t, "installer", instData, t.installerName)
			if binData != nil && !bytes.Contains(instData, binData) {
				v.failf("%s does not embed the built %s payload", t.installerName, t.binaryName)
			}
			for _, doc := range docs {
				if b := docBytes[doc]; b != nil && !bytes.Contains(instData, b) {
					v.failf("%s does not embed %s", t.installerName, doc)
				}
			}
			if v.runHost {
				v.checkHostVersion(instPath, t, []byte(version))
			}
		}
		if _, ok := v.checkArtifact(t.portableName, sums); ok {
			v.checkPortable(t, portPath, binData, docBytes)
		}
		if t.dmgName != "" {
			dmgPath := filepath.Join(dist, t.dmgName)
			if dmgData, ok := v.checkArtifact(t.dmgName, sums); ok {
				v.checkDMG(t, dmgPath, dmgData, binData)
			}
		}
	}

	if len(v.errs) > 0 {
		var sb strings.Builder
		for _, e := range v.errs {
			sb.WriteString("  - ")
			sb.WriteString(e)
			sb.WriteByte('\n')
		}
		return errors.New(strings.TrimRight(sb.String(), "\n"))
	}
	return nil
}

func (v *validator) checkArtifact(name string, sums map[string]string) ([]byte, bool) {
	path := filepath.Join(v.dist, name)
	data, err := os.ReadFile(path)
	if err != nil {
		v.failf("missing artifact %s: %v", name, err)
		return nil, false
	}
	if len(data) == 0 {
		v.failf("artifact %s is empty", name)
		return data, false
	}
	if sums != nil {
		if want, ok := sums[name]; ok {
			got := sha256Hex(data)
			if got != want {
				v.failf("%s sha256 = %s, SHA256SUMS says %s", name, got, want)
			}
		} else {
			v.failf("SHA256SUMS does not list %s", name)
		}
	}
	return data, true
}

func (v *validator) checkExecutable(t *target, path string, data []byte) {
	if err := checkHeader(data, t.goos, t.goarch); err != nil {
		v.failf("%s: %v", filepath.Base(path), err)
	}
	bi, err := buildinfo.ReadFile(path)
	if err != nil {
		v.failf("%s: read Go build info: %v", filepath.Base(path), err)
	} else {
		settings := map[string]string{}
		for _, s := range bi.Settings {
			settings[s.Key] = s.Value
		}
		if settings["GOOS"] != t.goos || settings["GOARCH"] != t.goarch {
			v.failf("%s: buildinfo %s/%s, want %s/%s", filepath.Base(path), settings["GOOS"], settings["GOARCH"], t.goos, t.goarch)
		}
		if settings["CGO_ENABLED"] != "0" {
			v.failf("%s: CGO_ENABLED=%q, want 0", filepath.Base(path), settings["CGO_ENABLED"])
		}
		if t.goarch == "arm" && settings["GOARM"] != "7" {
			v.failf("%s: GOARM=%q, want 7", filepath.Base(path), settings["GOARM"])
		}
	}
}

func (v *validator) checkEmbeddedVersion(t *target, kind string, data []byte, name string) {
	if !bytes.Contains(data, []byte(v.version)) {
		v.failf("%s does not contain release version %s", name, v.version)
	}
}

func (v *validator) checkHostVersion(path string, t *target, wantVersion []byte) {
	if runtime.GOOS != t.goos || runtime.GOARCH != t.goarch {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		v.failf("%s --version failed: %v (%s)", filepath.Base(path), err, strings.TrimSpace(string(out)))
		return
	}
	if !bytes.Contains(out, wantVersion) {
		v.failf("%s --version output %q does not report %s", filepath.Base(path), strings.TrimSpace(string(out)), wantVersion)
	}
}

func (v *validator) checkDMG(t *target, path string, data, binData []byte) {
	name := filepath.Base(path)
	info, err := zaap.Verify(data)
	if err != nil {
		v.failf("%s: %v", name, err)
		return
	}
	if info.Version != v.version {
		v.failf("%s: metadata version %q, want %q", name, info.Version, v.version)
	}
	if info.Arch != t.arch {
		v.failf("%s: metadata arch %q, want %q", name, info.Arch, t.arch)
	}
	if info.Bundle != zaap.DefaultBundleName {
		v.failf("%s: metadata bundle %q, want %q", name, info.Bundle, zaap.DefaultBundleName)
	}
	if info.BundleID != zaap.DefaultBundleID {
		v.failf("%s: metadata bundle id %q, want %q", name, info.BundleID, zaap.DefaultBundleID)
	}
	if info.BinaryName != zaap.DefaultBinaryName {
		v.failf("%s: metadata binary %q, want %q", name, info.BinaryName, zaap.DefaultBinaryName)
	}
	wantBinaryPath := zaap.DefaultBundleName + "/Contents/MacOS/" + zaap.DefaultBinaryName
	if info.BinaryPath != wantBinaryPath {
		v.failf("%s: metadata binary path %q, want %q", name, info.BinaryPath, wantBinaryPath)
	}
	if binData != nil {
		if err := info.CheckBinary(binData); err != nil {
			v.failf("%s: %v", name, err)
		}
	}
	if info.Format == zaap.FormatPure {
		for _, doc := range docs {
			found := false
			for _, f := range info.Files {
				if f == doc {
					found = true
					break
				}
			}
			if !found {
				v.failf("%s: ISO payload is missing %s", name, doc)
			}
		}
	}
}

func (v *validator) checkPortable(t *target, path string, binData []byte, docBytes map[string][]byte) {
	root := fmt.Sprintf("tash-%s-portable/", v.version)
	binName := "tash"
	launcher := "tash.sh"
	if t.goos == "windows" {
		binName = "tash.exe"
		launcher = "tash.cmd"
	}
	expected := map[string]os.FileMode{
		root + binName:  0o755,
		root + launcher: 0o755,
	}
	for _, doc := range docs {
		expected[root+doc] = 0o644
	}

	var entries []archiveEntry
	var err error
	if strings.HasSuffix(path, ".zip") {
		entries, err = readZipEntries(path)
	} else {
		entries, err = readTarEntries(path)
	}
	if err != nil {
		v.failf("%s: %v", filepath.Base(path), err)
		return
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if seen[e.name] {
			v.failf("%s: duplicate entry %s", filepath.Base(path), e.name)
			continue
		}
		seen[e.name] = true
		wantMode, ok := expected[e.name]
		if !ok {
			v.failf("%s: unexpected archive entry %s", filepath.Base(path), e.name)
			continue
		}
		if e.mode.Perm() != wantMode {
			v.failf("%s: %s mode %04o, want %04o", filepath.Base(path), e.name, e.mode.Perm(), wantMode)
		}
		base := strings.TrimPrefix(e.name, root)
		switch base {
		case binName:
			if binData != nil {
				if sha256Hex(e.data) != sha256Hex(binData) {
					v.failf("%s: %s does not match built %s", filepath.Base(path), e.name, t.binaryName)
				}
			}
		case launcher:
			if len(e.data) == 0 || !bytes.Contains(e.data, []byte("TASH_HOME")) || !bytes.Contains(e.data, []byte("tash-home")) {
				v.failf("%s: launcher %s does not set TASH_HOME to tash-home", filepath.Base(path), e.name)
			}
		default:
			if want := docBytes[base]; want != nil && !bytes.Equal(e.data, want) {
				v.failf("%s: %s does not match repository documentation", filepath.Base(path), e.name)
			}
		}
	}
	for name := range expected {
		if !seen[name] {
			v.failf("%s: missing archive entry %s", filepath.Base(path), name)
		}
	}
}

func readZipEntries(path string) ([]archiveEntry, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var out []archiveEntry
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			return nil, fmt.Errorf("unexpected directory entry %s", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", f.Name, err)
		}
		b, rerr := io.ReadAll(rc)
		_ = rc.Close()
		if rerr != nil {
			return nil, fmt.Errorf("read %s: %w", f.Name, rerr)
		}
		out = append(out, archiveEntry{name: f.Name, mode: f.Mode(), data: b})
	}
	return out, nil
}

func readTarEntries(path string) ([]archiveEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var out []archiveEntry
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("unexpected archive entry type %q for %s", hdr.Typeflag, hdr.Name)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", hdr.Name, err)
		}
		out = append(out, archiveEntry{name: hdr.Name, mode: os.FileMode(hdr.Mode), data: b})
	}
	return out, nil
}

func parseSums(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("line %d: expected '<sha256>  <file>'", i+1)
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != 64 {
			return nil, fmt.Errorf("line %d: invalid sha256 %q", i+1, fields[0])
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return nil, fmt.Errorf("line %d: invalid sha256 %q", i+1, fields[0])
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == "" {
			return nil, fmt.Errorf("line %d: empty file name", i+1)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("line %d: duplicate file %s", i+1, name)
		}
		out[name] = sum
	}
	if len(out) == 0 {
		return nil, errors.New("no checksums found")
	}
	return out, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func checkHeader(data []byte, goos, goarch string) error {
	switch goos {
	case "windows":
		if len(data) < 0x40 || data[0] != 'M' || data[1] != 'Z' {
			return errors.New("not a Windows PE executable (missing MZ header)")
		}
		off := int(binary.LittleEndian.Uint32(data[0x3c:0x40]))
		if off < 0 || off+6 > len(data) || string(data[off:off+4]) != "PE\x00\x00" {
			return errors.New("missing PE signature")
		}
		machine := binary.LittleEndian.Uint16(data[off+4 : off+6])
		want := uint16(0x14c)
		switch goarch {
		case "amd64":
			want = 0x8664
		case "arm64":
			want = 0xaa64
		}
		if machine != want {
			return fmt.Errorf("PE machine 0x%x, want 0x%x", machine, want)
		}
	case "linux", "freebsd":
		if len(data) < 20 || !bytes.Equal(data[:4], []byte{0x7f, 'E', 'L', 'F'}) {
			return errors.New("not an ELF executable")
		}
		if data[5] != 1 {
			return errors.New("ELF is not little-endian")
		}
		wantClass := byte(2)
		if goarch == "386" || goarch == "arm" {
			wantClass = 1
		}
		if data[4] != wantClass {
			return fmt.Errorf("ELF class %d, want %d", data[4], wantClass)
		}
		machine := binary.LittleEndian.Uint16(data[18:20])
		want := uint16(62) // x86-64
		switch goarch {
		case "arm64":
			want = 183
		case "arm":
			want = 40
		case "386":
			want = 3
		}
		if machine != want {
			return fmt.Errorf("ELF machine %d, want %d", machine, want)
		}
	case "darwin":
		if len(data) < 8 || !bytes.Equal(data[:4], []byte{0xcf, 0xfa, 0xed, 0xfe}) {
			return errors.New("not a 64-bit little-endian Mach-O executable")
		}
		cpu := binary.LittleEndian.Uint32(data[4:8])
		want := uint32(0x01000007) // x86_64
		if goarch == "arm64" {
			want = 0x0100000c
		}
		if cpu != want {
			return fmt.Errorf("Mach-O cputype 0x%x, want 0x%x", cpu, want)
		}
	default:
		return fmt.Errorf("unsupported target OS %s", goos)
	}
	return nil
}
