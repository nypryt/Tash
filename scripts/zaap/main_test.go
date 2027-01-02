package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	zaap "tash.dev/tash/scripts/zaap/zaaplib"
)

func dummyMachO(arch string, size int) []byte {
	cpu := uint32(0x01000007)
	if arch == "arm64" {
		cpu = 0x0100000c
	}
	b := make([]byte, size)
	copy(b[0:4], []byte{0xcf, 0xfa, 0xed, 0xfe})
	binary.LittleEndian.PutUint32(b[4:8], cpu)
	for i := 8; i < len(b); i++ {
		b[i] = byte((i*31 + 7) & 0xff)
	}
	copy(b[len(b)-40:], []byte("ZAAP-"+arch+"-BINARY-PAYLOAD-MARKER"))
	return b
}

func testOptions(arch string) zaap.Options {
	return zaap.Options{
		Version: "1.2.3",
		Arch:    arch,
		Binary:  dummyMachO(arch, 5000),
		Docs: map[string][]byte{
			"README.md": []byte("# Tash\n"),
			"NOTICE":    []byte("Notice\n"),
		},
	}
}

func TestBuildUDIFBothArches(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			opts := testOptions(arch)
			data, err := zaap.BuildUDIF(opts)
			if err != nil {
				t.Fatalf("BuildUDIF: %v", err)
			}
			if len(data) < 1024 {
				t.Fatalf("DMG is unexpectedly small: %d bytes", len(data))
			}
			// Koly trailer.
			koly := data[len(data)-512:]
			if string(koly[:4]) != "koly" {
				t.Fatalf("DMG trailer magic = %q, want koly", koly[:4])
			}
			if v := binary.BigEndian.Uint32(koly[4:8]); v != 4 {
				t.Fatalf("koly version = %d, want 4", v)
			}
			if hs := binary.BigEndian.Uint32(koly[8:12]); hs != 512 {
				t.Fatalf("koly header size = %d, want 512", hs)
			}
			xmlOff := binary.BigEndian.Uint64(koly[216:224])
			xmlLen := binary.BigEndian.Uint64(koly[224:232])
			if xmlOff+xmlLen != uint64(len(data)-512) {
				t.Fatalf("XML plist span %d+%d does not end at koly trailer %d", xmlOff, xmlLen, len(data)-512)
			}

			info, err := zaap.Verify(data)
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if info.Format != zaap.FormatPure {
				t.Fatalf("format = %q, want %q", info.Format, zaap.FormatPure)
			}
			if info.Version != "1.2.3" || info.Arch != arch {
				t.Fatalf("metadata version/arch = %q/%q, want 1.2.3/%s", info.Version, info.Arch, arch)
			}
			if info.Bundle != "Tash.app" || info.BinaryName != "tash" {
				t.Fatalf("bundle/binary = %q/%q, want Tash.app/tash", info.Bundle, info.BinaryName)
			}
			if info.BinaryPath != "Tash.app/Contents/MacOS/tash" {
				t.Fatalf("binary path = %q", info.BinaryPath)
			}
			if !bytes.Equal(info.Binary, opts.Binary) {
				t.Fatalf("extracted binary does not match input")
			}
			if err := info.CheckBinary(opts.Binary); err != nil {
				t.Fatalf("CheckBinary: %v", err)
			}
			if err := info.CheckBinary(append([]byte(nil), opts.Binary...)); err != nil {
				t.Fatalf("CheckBinary(copy): %v", err)
			}
			if info.Links["Applications"] != "/Applications" {
				t.Fatalf("Applications link = %q, want /Applications", info.Links["Applications"])
			}

			// UDIF resource plist metadata (arch/binary names).
			plist := string(info.ResourceXML)
			for _, want := range []string{
				"<key>resource-fork</key>", "<key>blkx</key>", "<key>tash-zaap</key>",
				"<key>arch</key>", "<string>" + arch + "</string>",
				"<key>binary</key>", "<string>tash</string>",
				"<key>version</key>", "<string>1.2.3</string>",
				"<key>bundle</key>", "<string>Tash.app</string>",
			} {
				if !strings.Contains(plist, want) {
					t.Errorf("resource plist missing %q", want)
				}
			}

			// App bundle Info.plist metadata.
			infoPlist := string(info.InfoPlist)
			for _, want := range []string{
				"<key>CFBundleExecutable</key>", "<string>tash</string>",
				"<key>TASHArchitecture</key>", "<string>" + arch + "</string>",
				"<key>CFBundleShortVersionString</key>", "<string>1.2.3</string>",
				"<key>TASHBinaryPath</key>", "<string>Contents/MacOS/tash</string>",
			} {
				if !strings.Contains(infoPlist, want) {
					t.Errorf("Info.plist missing %q", want)
				}
			}

			// UDIF trailer must describe a partitioned device image, not a
			// bare single-run blkx (macOS rejects that with "no volume").
			if v := binary.BigEndian.Uint32(koly[488:492]); v != 1 {
				t.Fatalf("koly imageVariant = %d, want 1", v)
			}
			if info.BLKXCount != 8 {
				t.Fatalf("blkx count = %d, want 8 GPT regions", info.BLKXCount)
			}
			for _, want := range []string{
				"Protective Master Boot Record (MBR : 0)",
				"GPT Header (Primary GPT Header : 1)",
				"GPT Partition Data (Primary GPT Table : 2)",
				"Tash (Apple_HFS : 4)",
				"GPT Partition Data (Backup GPT Table : 6)",
				"GPT Header (Backup GPT Header : 7)",
				"<key>plst</key>",
			} {
				if !strings.Contains(plist, want) {
					t.Errorf("resource plist missing %q", want)
				}
			}

			// GPT disk payload sanity.
			if len(info.RawPayload) < 512*80 {
				t.Fatalf("payload too small: %d bytes", len(info.RawPayload))
			}
			disk := info.RawPayload
			if disk[510] != 0x55 || disk[511] != 0xAA || disk[446+4] != 0xEE {
				t.Fatalf("disk does not start with a protective MBR")
			}
			if string(disk[512:520]) != "EFI PART" {
				t.Fatalf("sector 1 is not a primary GPT header")
			}
			if string(disk[40*512+1024:40*512+1026]) != "H+" {
				t.Fatalf("Apple_HFS partition at sector 40 has no HFS+ volume header")
			}
			if info.VolumeID != "Tash" {
				t.Fatalf("HFS+ volume name = %q, want Tash", info.VolumeID)
			}
			found := false
			for _, f := range info.Files {
				if f == "Tash.app/Contents/MacOS/tash" {
					found = true
				}
			}
			if !found {
				t.Fatalf("HFS+ file list missing Tash.app/Contents/MacOS/tash: %v", info.Files)
			}
			for _, f := range []string{"README.md", "NOTICE", "Tash.app/Contents/Info.plist", "Tash.app/Contents/PkgInfo", "Tash.app/Contents/Resources/zaap.json"} {
				if !strings.Contains(strings.Join(info.Files, "\n"), f) {
					t.Errorf("HFS+ file list missing %s", f)
				}
			}
			// Executable bit on the app binary.
			if mode := info.Modes["Tash.app/Contents/MacOS/tash"]; mode&0o111 == 0 {
				t.Errorf("Tash binary mode %06o is not executable", mode)
			}

			// Reproducibility: identical inputs give identical images.
			again, err := zaap.BuildUDIF(opts)
			if err != nil {
				t.Fatalf("BuildUDIF second run: %v", err)
			}
			if !bytes.Equal(data, again) {
				t.Fatalf("BuildUDIF is not deterministic")
			}
		})
	}
}

func TestVerifyDetectsCorruptionAndTampering(t *testing.T) {
	data, err := zaap.BuildUDIF(testOptions("arm64"))
	if err != nil {
		t.Fatalf("BuildUDIF: %v", err)
	}

	corrupt := append([]byte(nil), data...)
	corrupt[4096] ^= 0x55
	if _, err := zaap.Verify(corrupt); err == nil {
		t.Fatalf("Verify accepted a payload byte flip")
	}

	truncated := data[:len(data)-10]
	if _, err := zaap.Verify(truncated); err == nil {
		t.Fatalf("Verify accepted a truncated DMG")
	}

	// Tamper with the XML metadata arch while keeping lengths identical.
	tampered := bytes.ReplaceAll(append([]byte(nil), data...), []byte("<string>arm64</string>"), []byte("<string>amd64</string>"))
	if bytes.Equal(tampered, data) {
		t.Fatal("test setup: arch string not found in DMG")
	}
	if _, err := zaap.Verify(tampered); err == nil {
		t.Fatalf("Verify accepted metadata/binary architecture mismatch")
	}
}

func TestVerifyRejectsNonZaarDMG(t *testing.T) {
	if _, err := zaap.Verify(make([]byte, 512)); err == nil {
		t.Fatal("Verify accepted a zero-filled file")
	}
	if _, err := zaap.Verify(nil); err == nil {
		t.Fatal("Verify accepted an empty file")
	}
}

func TestPathTraversalSafety(t *testing.T) {
	good := []string{
		"Tash.app/Contents/MacOS/tash",
		"README.md",
		"a/b/c.txt",
		"NOTICE",
	}
	for _, rel := range good {
		if _, err := zaap.ValidateRelPath(rel); err != nil {
			t.Errorf("ValidateRelPath(%q) rejected valid path: %v", rel, err)
		}
	}
	bad := []string{
		"",
		"../escape",
		"a/../../escape",
		"/etc/passwd",
		`a\b`,
		"C:/Windows/evil",
		"a//b",
		"./a",
		"a/.",
		"a/..",
		"a/b\x00c",
		"trailing /name",
		"dot./name",
	}
	for _, rel := range bad {
		if _, err := zaap.ValidateRelPath(rel); err == nil {
			t.Errorf("ValidateRelPath(%q) accepted unsafe path", rel)
		}
	}

	root := t.TempDir()
	if _, err := zaap.SafeJoin(root, "Tash.app/Contents/Info.plist"); err != nil {
		t.Fatalf("SafeJoin valid path: %v", err)
	}
	if _, err := zaap.SafeJoin(root, "../outside"); err == nil {
		t.Fatal("SafeJoin accepted traversal path")
	}
	if err := zaap.WriteStagedFile(root, "../escape.txt", []byte("x"), 0o644); err == nil {
		t.Fatal("WriteStagedFile accepted traversal path")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.txt")); err == nil {
		t.Fatal("WriteStagedFile wrote outside staging root")
	}

	// A pre-existing symlink inside the staging root must not be traversed.
	if runtime.GOOS != "windows" {
		outside := t.TempDir()
		link := filepath.Join(root, "link")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if err := zaap.WriteStagedFile(root, "link/escaped.txt", []byte("x"), 0o644); err == nil {
			t.Fatal("WriteStagedFile followed a symlink parent")
		}
		if _, err := os.Stat(filepath.Join(outside, "escaped.txt")); err == nil {
			t.Fatal("WriteStagedFile wrote through symlink outside staging root")
		}
		target := filepath.Join(root, "target.txt")
		if err := os.Symlink(filepath.Join(outside, "target.txt"), target); err != nil {
			t.Fatalf("symlink target: %v", err)
		}
		if err := zaap.WriteStagedFile(root, "target.txt", []byte("x"), 0o644); err == nil {
			t.Fatal("WriteStagedFile overwrote a symlink")
		}
	}

	// Malicious option names must be rejected before staging.
	for _, mutate := range []func(*zaap.Options){
		func(o *zaap.Options) { o.BundleName = "../Evil.app" },
		func(o *zaap.Options) { o.BinaryName = "../tash" },
		func(o *zaap.Options) { o.BinaryName = "sub/tash" },
		func(o *zaap.Options) { o.Docs = map[string][]byte{"../README.md": []byte("x")} },
	} {
		opts := testOptions("amd64")
		mutate(&opts)
		if _, err := zaap.StageBundle(t.TempDir(), opts); err == nil {
			t.Errorf("StageBundle accepted malicious options: %+v", opts)
		}
	}
}

func TestStageBundle(t *testing.T) {
	root := t.TempDir()
	opts := testOptions("amd64")
	staged, err := zaap.StageBundle(root, opts)
	if err != nil {
		t.Fatalf("StageBundle: %v", err)
	}
	if staged.Arch != "amd64" {
		t.Fatalf("staged arch = %q", staged.Arch)
	}
	checks := map[string][]byte{
		"Tash.app/Contents/MacOS/tash":          opts.Binary,
		"Tash.app/Contents/Info.plist":          nil,
		"Tash.app/Contents/PkgInfo":             []byte("APPL????"),
		"Tash.app/Contents/Resources/zaap.json": nil,
		"README.md":                             []byte("# Tash\n"),
		"NOTICE":                                []byte("Notice\n"),
	}
	for rel, want := range checks {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("staged file %s: %v", rel, err)
		}
		if len(b) == 0 {
			t.Errorf("staged file %s is empty", rel)
		}
		if want != nil && !bytes.Equal(b, want) {
			t.Errorf("staged file %s content mismatch", rel)
		}
	}
	if runtime.GOOS != "windows" {
		target, err := os.Readlink(filepath.Join(root, "Applications"))
		if err != nil {
			t.Fatalf("Applications symlink: %v", err)
		}
		if target != "/Applications" {
			t.Fatalf("Applications symlink target = %q", target)
		}
	}
}
