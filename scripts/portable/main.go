// Command portable builds the portable release archive for one Tash target.
//
// It is invoked by scripts/build.ps1 and scripts/build.sh after each binary
// is compiled. The archive unpacks to tash-<version>-portable/ and keeps all
// configuration, plugins, stacks and NAS data inside a tash-home/ folder next
// to the binary via the bundled launcher.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type entry struct {
	name string // path inside the archive root
	src  string // file on disk
	mode int64
}

func main() {
	version := flag.String("version", "1.2.1", "release version")
	goos := flag.String("os", "", "target GOOS: windows, linux, darwin or freebsd")
	arch := flag.String("arch", "", "target architecture label, for example amd64 or armv7")
	binary := flag.String("binary", "", "path to the built tash binary")
	outDir := flag.String("out", "dist", "output directory")
	docsDir := flag.String("docs", ".", "directory containing README.md, LICENSE, NOTICE and TERMS.md")
	scriptsDir := flag.String("scripts", "scripts", "directory containing the installer scripts")
	flag.Parse()

	if *version == "" || *goos == "" || *arch == "" || *binary == "" {
		fatalf("portable: -version, -os, -arch and -binary are required")
	}
	if !isSupported(*goos, *arch) {
		fatalf("portable: unsupported target %s-%s", *goos, *arch)
	}
	if _, err := os.Stat(*binary); err != nil {
		fatalf("portable: binary %s: %v", *binary, err)
	}
	root := "tash-" + *version + "-portable"
	base := fmt.Sprintf("tash_%s_%s_%s_portable", *version, *goos, *arch)

	binName := "tash"
	if *goos == "windows" {
		binName = "tash.exe"
	}

	entries := []entry{{name: binName, src: *binary, mode: 0o755}}
	for _, doc := range []string{"README.md", "LICENSE", "NOTICE", "TERMS.md"} {
		p := filepath.Join(*docsDir, doc)
		if fileExists(p) {
			entries = append(entries, entry{name: doc, src: p, mode: 0o644})
		}
	}

	if *goos == "windows" {
		entries = append(entries,
			entry{name: "tash.cmd", src: filepath.Join(*scriptsDir, "portable.cmd"), mode: 0o755},
			entry{name: "install.ps1", src: filepath.Join(*scriptsDir, "install.ps1"), mode: 0o755},
			entry{name: "install.cmd", src: filepath.Join(*scriptsDir, "install.cmd"), mode: 0o755},
		)
	} else {
		entries = append(entries,
			entry{name: "tash.sh", src: filepath.Join(*scriptsDir, "portable.sh"), mode: 0o755},
			entry{name: "install.sh", src: filepath.Join(*scriptsDir, "install.sh"), mode: 0o755},
		)
	}

	for _, e := range entries {
		if !fileExists(e.src) {
			fatalf("portable: missing file %s", e.src)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].name < entries[j].name })

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatalf("portable: %v", err)
	}
	modTime := time.Now().UTC().Truncate(time.Second)

	if *goos == "windows" {
		out := filepath.Join(*outDir, base+".zip")
		if err := writeZip(out, root, entries, modTime); err != nil {
			fatalf("portable: %v", err)
		}
		fmt.Println(out)
		return
	}
	out := filepath.Join(*outDir, base+".tar.gz")
	if err := writeTarGz(out, root, entries, modTime); err != nil {
		fatalf("portable: %v", err)
	}
	fmt.Println(out)
}

func writeZip(out, root string, entries []entry, modTime time.Time) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, e := range entries {
		info, err := os.Stat(e.src)
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = root + "/" + e.name
		hdr.Method = zip.Deflate
		hdr.Modified = modTime
		hdr.SetMode(os.FileMode(e.mode))
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if err := copyFile(w, e.src); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return f.Close()
}

func writeTarGz(out, root string, entries []entry, modTime time.Time) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	gz.Header.ModTime = modTime
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		info, err := os.Stat(e.src)
		if err != nil {
			return err
		}
		hdr := &tar.Header{
			Name:     root + "/" + e.name,
			Mode:     e.mode,
			Size:     info.Size(),
			ModTime:  modTime,
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if err := copyFile(tw, e.src); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return f.Close()
}

func copyFile(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isSupported(goos, arch string) bool {
	switch goos + "/" + arch {
	case "windows/amd64", "windows/arm64", "windows/386",
		"linux/amd64", "linux/arm64", "linux/armv7",
		"darwin/amd64", "darwin/arm64", "freebsd/amd64":
		return true
	}
	return false
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, strings.TrimSpace(format)+"\n", args...)
	os.Exit(1)
}
