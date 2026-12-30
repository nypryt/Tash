// Package zaap implements ZAAP, Tash's reproducible macOS .dmg packager.
//
// ZAAP is used by scripts/build.ps1 and scripts/build.sh to turn a built
// darwin/amd64 or darwin/arm64 binary into a macOS disk image. On a macOS host
// with hdiutil it stages a Tash.app bundle and creates a compressed UDZO DMG.
// Everywhere else (and with -force-pure) it builds the same bundle inside a
// pure-Go ISO9660 volume with Rock Ridge extensions, then wraps that payload in
// an uncompressed UDIF container (koly trailer + blkx resource plist). The
// pure-Go path needs no external tools and is byte-for-byte reproducible.
package zaap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// DefaultBinaryName is the executable inside Tash.app/Contents/MacOS.
	DefaultBinaryName = "tash"
	// DefaultBundleName is the application bundle folder name.
	DefaultBundleName = "Tash.app"
	// DefaultBundleID is the macOS bundle identifier.
	DefaultBundleID = "dev.tash.app"
	// DefaultVolumeName is the mounted volume name shown by Finder.
	DefaultVolumeName = "Tash"
)

var (
	// DefaultTimestamp is used when Options.Timestamp is zero so repeated
	// builds from the same inputs produce identical bytes.
	DefaultTimestamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// DefaultDocs are the repository documents included at the volume root.
	DefaultDocs = []string{"README.md", "LICENSE.md", "NOTICE", "TERMS.md"}
)

// Options describes one ZAAP build.
type Options struct {
	Version    string
	Arch       string // amd64, arm64, darwin-amd64 or darwin-arm64
	Binary     []byte // raw Mach-O binary for the target architecture
	BinaryName string // defaults to "tash" (no path separators)
	BundleName string // defaults to "Tash.app" (single path component)
	BundleID   string // defaults to "dev.tash.app"
	VolumeName string // defaults to "Tash"
	MinOS      string // defaults to "10.15" for amd64 and "11.0" for arm64
	Docs       map[string][]byte
	Timestamp  time.Time
	ForcePure  bool // never invoke hdiutil, even on macOS
}

// Metadata is stored both in the DMG resource plist (under tash-zaap) and in
// Tash.app/Contents/Resources/zaap.json. It lets validate-release verify an
// image without mounting it.
type Metadata struct {
	Version      string `json:"version"`
	Arch         string `json:"arch"`
	Bundle       string `json:"bundle"`
	BundleID     string `json:"bundleId"`
	Binary       string `json:"binary"`
	BinaryPath   string `json:"binaryPath"`
	BinarySHA256 string `json:"binarySha256"`
	BinarySize   int64  `json:"binarySize"`
	Format       string `json:"format"`
	VolumeName   string `json:"volumeName"`
	MinOS        string `json:"minOS"`
}

// BundleBinaryPath returns the path of the executable inside the .app bundle,
// relative to the bundle's Contents directory.
func (m Metadata) BundleBinaryPath() string {
	return "Contents/MacOS/" + m.Binary
}

// NormalizeArch accepts Go architecture labels and release target labels and
// returns the macOS architecture ("amd64" or "arm64").
func NormalizeArch(v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "amd64", "x86_64", "x86-64", "intel", "darwin-amd64":
		return "amd64", nil
	case "arm64", "aarch64", "apple-silicon", "darwin-arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("zaap: unsupported macOS architecture %q (want amd64 or arm64)", v)
	}
}

// normalize validates options, fills defaults and normalizes the arch label.
func (o Options) normalize() (Options, error) {
	arch, err := NormalizeArch(o.Arch)
	if err != nil {
		return Options{}, err
	}
	o.Arch = arch

	o.Version = strings.TrimSpace(o.Version)
	if o.Version == "" {
		return Options{}, errors.New("zaap: version is required")
	}
	if strings.ContainsAny(o.Version, " \t\r\n/\\") {
		return Options{}, fmt.Errorf("zaap: invalid version %q", o.Version)
	}
	if len(o.Binary) == 0 {
		return Options{}, errors.New("zaap: binary payload is empty")
	}
	if o.BinaryName == "" {
		o.BinaryName = DefaultBinaryName
	}
	if o.BundleName == "" {
		o.BundleName = DefaultBundleName
	}
	if o.BundleID == "" {
		o.BundleID = DefaultBundleID
	}
	if o.VolumeName == "" {
		o.VolumeName = DefaultVolumeName
	}
	if o.MinOS == "" {
		if arch == "arm64" {
			o.MinOS = "11.0"
		} else {
			o.MinOS = "10.15"
		}
	}
	if o.Timestamp.IsZero() {
		o.Timestamp = DefaultTimestamp
	}
	o.Timestamp = o.Timestamp.UTC().Truncate(time.Second)

	for _, f := range []struct {
		name  string
		value string
	}{
		{"binary name", o.BinaryName},
		{"bundle name", o.BundleName},
		{"bundle id", o.BundleID},
	} {
		clean, err := ValidateRelPath(f.value)
		if err != nil {
			return Options{}, fmt.Errorf("zaap: invalid %s: %w", f.name, err)
		}
		if strings.Contains(clean, "/") {
			return Options{}, fmt.Errorf("zaap: invalid %s %q: must be a single path component", f.name, f.value)
		}
	}
	if !strings.HasSuffix(o.BundleName, ".app") {
		return Options{}, fmt.Errorf("zaap: bundle name %q must end in .app", o.BundleName)
	}
	if strings.ContainsAny(o.BundleID, " \t\r\n<>\"'&") {
		return Options{}, fmt.Errorf("zaap: invalid bundle id %q", o.BundleID)
	}
	if strings.ContainsAny(o.VolumeName, "\x00\r\n") {
		return Options{}, fmt.Errorf("zaap: invalid volume name %q", o.VolumeName)
	}
	if len(o.MinOS) > 16 || strings.ContainsAny(o.MinOS, " \t\r\n<>&") {
		return Options{}, fmt.Errorf("zaap: invalid minimum macOS version %q", o.MinOS)
	}
	for name, data := range o.Docs {
		clean, err := ValidateRelPath(name)
		if err != nil {
			return Options{}, fmt.Errorf("zaap: invalid document name %q: %w", name, err)
		}
		if strings.Contains(clean, "/") {
			return Options{}, fmt.Errorf("zaap: invalid document name %q: must be a single path component", name)
		}
		if len(data) == 0 {
			return Options{}, fmt.Errorf("zaap: document %q is empty", name)
		}
	}
	return o, nil
}

func metadataFor(o Options, format string) Metadata {
	sum := sha256.Sum256(o.Binary)
	return Metadata{
		Version:      o.Version,
		Arch:         o.Arch,
		Bundle:       o.BundleName,
		BundleID:     o.BundleID,
		Binary:       o.BinaryName,
		BinaryPath:   o.BundleName + "/Contents/MacOS/" + o.BinaryName,
		BinarySHA256: hex.EncodeToString(sum[:]),
		BinarySize:   int64(len(o.Binary)),
		Format:       format,
		VolumeName:   o.VolumeName,
		MinOS:        o.MinOS,
	}
}

func manifestJSON(m Metadata) ([]byte, error) {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
