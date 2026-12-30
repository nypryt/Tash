// Command zaap packages a Tash macOS binary into a .dmg for darwin-amd64 or
// darwin-arm64.
//
// Usage:
//
//	go run ./scripts/zaap -binary dist/tash_darwin_arm64 -arch arm64 -out dist/Tash-1.2.3-darwin-arm64.dmg
//	go run ./scripts/zaap -verify dist/Tash-1.2.3-darwin-arm64.dmg
//
// On macOS with hdiutil, ZAAP stages Tash.app (plus an Applications symlink
// and documentation) and creates a compressed UDZO DMG. On other hosts, and
// with -force-pure, it creates a deterministic uncompressed UDIF DMG wrapping
// an ISO9660 + Rock Ridge payload using only the Go standard library.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tashversion "tash.dev/tash/internal/version"
	zaap "tash.dev/tash/scripts/zaap/zaaplib"
)

func main() {
	var (
		binary     = flag.String("binary", "", "path to the built macOS tash binary (also used with -verify to check payload equality)")
		arch       = flag.String("arch", "", "target architecture: amd64 or arm64 (darwin-amd64/darwin-arm64 also accepted)")
		out        = flag.String("out", "", "output .dmg path (default Tash-<version>-darwin-<arch>.dmg)")
		version    = flag.String("version", tashversion.Version, "release version stamped into the bundle and DMG metadata")
		volume     = flag.String("volume", zaap.DefaultVolumeName, "mounted volume name")
		docsDir    = flag.String("docs", ".", "directory containing README.md, LICENSE.md, NOTICE and TERMS.md (missing files are skipped)")
		verify     = flag.Bool("verify", false, "verify an existing ZAAP DMG instead of creating one")
		forcePure  = flag.Bool("force-pure", false, "build the pure-Go UDIF/ISO9660 DMG even when hdiutil is available")
		timestampS = flag.String("timestamp", "", "RFC3339 timestamp for ISO metadata (default 2026-01-01T00:00:00Z for reproducibility)")
	)
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: zaap [flags]\n\n")
		fmt.Fprintf(flag.CommandLine.Output(), "ZAAP builds Tash macOS .dmg images (darwin-amd64 and darwin-arm64).\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *verify {
		target := *out
		if target == "" && flag.NArg() > 0 {
			target = flag.Arg(0)
		}
		if target == "" {
			fatalf("-verify requires -out FILE or a positional .dmg path")
		}
		if err := verifyDmg(target, *binary); err != nil {
			fatalf("%v", err)
		}
		return
	}

	if *binary == "" {
		fatalf("-binary is required")
	}
	if *arch == "" {
		fatalf("-arch is required")
	}
	normalizedArch, err := zaap.NormalizeArch(*arch)
	if err != nil {
		fatalf("%v", err)
	}
	if *out == "" && flag.NArg() > 0 {
		*out = flag.Arg(0)
	}
	if *out == "" {
		*out = fmt.Sprintf("Tash-%s-darwin-%s.dmg", *version, normalizedArch)
	} else if info, err := os.Stat(*out); err == nil && info.IsDir() {
		*out = filepath.Join(*out, fmt.Sprintf("Tash-%s-darwin-%s.dmg", *version, normalizedArch))
	}
	binData, err := os.ReadFile(*binary)
	if err != nil {
		fatalf("read binary: %v", err)
	}
	docs := map[string][]byte{}
	if *docsDir != "" {
		for _, name := range zaap.DefaultDocs {
			p := filepath.Join(*docsDir, name)
			b, err := os.ReadFile(p)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				fatalf("read document %s: %v", p, err)
			}
			docs[name] = b
		}
	}
	opts := zaap.Options{
		Version:    *version,
		Arch:       normalizedArch,
		Binary:     binData,
		BinaryName: zaap.DefaultBinaryName,
		BundleName: zaap.DefaultBundleName,
		BundleID:   zaap.DefaultBundleID,
		VolumeName: *volume,
		Docs:       docs,
		ForcePure:  *forcePure,
	}
	if *timestampS != "" {
		ts, err := time.Parse(time.RFC3339, *timestampS)
		if err != nil {
			fatalf("invalid -timestamp %q: %v", *timestampS, err)
		}
		opts.Timestamp = ts
	}
	format, err := zaap.Create(*out, opts)
	if err != nil {
		fatalf("%v", err)
	}
	fmt.Printf("wrote %s (format=%s, arch=%s, version=%s)\n", *out, format, normalizedArch, *version)
}

func verifyDmg(path, binaryPath string) error {
	info, err := zaap.VerifyFile(path)
	if err != nil {
		return fmt.Errorf("verify %s: %w", path, err)
	}
	if binaryPath != "" {
		expected, err := os.ReadFile(binaryPath)
		if err != nil {
			return fmt.Errorf("read expected binary: %w", err)
		}
		if err := info.CheckBinary(expected); err != nil {
			return fmt.Errorf("verify %s: %w", path, err)
		}
	}
	fmt.Printf("verified %s: %s sha256=%s\n", path, info.Summary(), info.BinarySHA256)
	return nil
}

func fatalf(format string, args ...any) {
	msg := strings.TrimSpace(fmt.Sprintf(format, args...))
	fmt.Fprintf(os.Stderr, "zaap: %s\n", msg)
	os.Exit(1)
}
