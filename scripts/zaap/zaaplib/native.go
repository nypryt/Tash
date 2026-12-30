package zaap

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// HdiutilAvailable reports whether the host can use the native macOS path.
func HdiutilAvailable() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	_, err := exec.LookPath("hdiutil")
	return err == nil
}

// Create writes a DMG for opts to outPath. On macOS with hdiutil (and without
// ForcePure) it stages a Tash.app bundle and creates a UDZO image; otherwise
// it writes the deterministic pure-Go uncompressed UDIF + ISO9660 image.
// It returns the format identifier stored in the image metadata.
func Create(outPath string, opts Options) (string, error) {
	o, err := opts.normalize()
	if err != nil {
		return "", err
	}
	if outPath == "" {
		return "", errors.New("zaap: output path is required")
	}
	useNative := !o.ForcePure && HdiutilAvailable()
	if !useNative {
		data, err := BuildUDIF(o)
		if err != nil {
			return "", err
		}
		if err := writeFileAtomic(outPath, data, 0o644); err != nil {
			return "", err
		}
		return FormatPure, nil
	}
	if err := createNative(outPath, o); err != nil {
		// Fall back to the deterministic pure-Go image if hdiutil fails.
		data, pureErr := BuildUDIF(o)
		if pureErr != nil {
			return "", fmt.Errorf("hdiutil create failed (%v), and pure fallback failed: %w", err, pureErr)
		}
		if werr := writeFileAtomic(outPath, data, 0o644); werr != nil {
			return "", werr
		}
		return FormatPure, nil
	}
	return FormatNative, nil
}

// CreateNative stages the app bundle and invokes hdiutil create. It is only
// called on macOS; exported for tests/tools that explicitly want this path.
func CreateNative(outPath string, opts Options) (string, error) {
	o, err := opts.normalize()
	if err != nil {
		return "", err
	}
	if outPath == "" {
		return "", errors.New("zaap: output path is required")
	}
	if err := createNative(outPath, o); err != nil {
		return "", err
	}
	return FormatNative, nil
}

func createNative(outPath string, o Options) error {
	stage, err := os.MkdirTemp("", "tash-zaap-stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if _, err := StageBundle(stage, o); err != nil {
		return fmt.Errorf("stage bundle: %w", err)
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return err
	}
	cmd := exec.Command("hdiutil", "create",
		"-volname", o.VolumeName,
		"-srcfolder", stage,
		"-ov",
		"-format", "UDZO",
		absOut,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return fmt.Errorf("hdiutil create failed: %w: %s", err, msg)
	}
	data, err := os.ReadFile(absOut)
	if err != nil {
		return err
	}
	meta := metadataFor(o, FormatNative)
	if err := injectMetadata(absOut, data, meta); err != nil {
		return fmt.Errorf("annotate hdiutil DMG: %w", err)
	}
	return nil
}

// injectMetadata rewrites a hdiutil-created DMG's XML resource plist to add
// the tash-zaap dictionary and updates the koly trailer length/offset. The
// data fork and its checksums are left untouched.
func injectMetadata(path string, data []byte, meta Metadata) error {
	if len(data) < 512 {
		return errors.New("DMG is too small")
	}
	kolyStart := len(data) - 512
	koly, err := parseKoly(data[kolyStart:])
	if err != nil {
		return err
	}
	if koly.XMLOffset > uint64(kolyStart) || koly.XMLLength == 0 || koly.XMLLength > uint64(kolyStart)-koly.XMLOffset {
		return errors.New("DMG XML plist lies outside the file")
	}
	xmlStart := koly.XMLOffset
	xmlData := data[xmlStart : xmlStart+koly.XMLLength]
	xmlText := string(xmlData)
	if strings.Contains(xmlText, "<key>tash-zaap</key>") {
		return errors.New("DMG already contains tash-zaap metadata")
	}
	idx := strings.LastIndex(xmlText, "</dict>")
	if idx < 0 {
		return errors.New("DMG resource plist has no closing dict")
	}
	prefix := xmlText[:idx]
	if !strings.HasSuffix(prefix, "\n") {
		prefix += "\n"
	}
	snippet := "\t<key>tash-zaap</key>\n" + metadataPlistDict(meta, "\t")
	newXML := prefix + snippet + xmlText[idx:]
	if _, err := parsePlist([]byte(newXML)); err != nil {
		return fmt.Errorf("annotated plist is invalid: %w", err)
	}
	dataPart := append([]byte(nil), data[:xmlStart]...)
	newKoly := koly
	newKoly.XMLOffset = uint64(len(dataPart))
	newKoly.XMLLength = uint64(len(newXML))
	out := make([]byte, 0, len(dataPart)+len(newXML)+512)
	out = append(out, dataPart...)
	out = append(out, newXML...)
	out = append(out, encodeKoly(newKoly)...)
	return writeFileAtomic(path, out, 0o644)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".zaap-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode.Perm()); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
