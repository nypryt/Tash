package version

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVersionMatchesRootFile keeps the Go default (used by plain `go build`
// and `go run`) in lockstep with the authoritative VERSION file consumed by
// the Makefile, build scripts, portable packer and release validator.
func TestVersionMatchesRootFile(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "VERSION"))
	if err != nil {
		t.Fatalf("read authoritative VERSION file: %v", err)
	}
	want := strings.TrimSpace(string(b))
	if want == "" {
		t.Fatal("VERSION file is empty")
	}
	if Version != want {
		t.Fatalf("internal/version.Version = %q, want %q from VERSION", Version, want)
	}
}

func TestMetadataHelpers(t *testing.T) {
	if AppName == "" || Codename == "" || License == "" || RepoURL == "" {
		t.Fatalf("missing product metadata: %+v", []string{AppName, Codename, License, RepoURL})
	}
	short := Short()
	if !strings.Contains(short, AppName) || !strings.Contains(short, Version) || !strings.Contains(short, Codename) {
		t.Errorf("Short() = %q", short)
	}
	full := Full()
	for _, want := range []string{AppName, Version, Commit, Date} {
		if !strings.Contains(full, want) {
			t.Errorf("Full() = %q, missing %q", full, want)
		}
	}
	if got := Creators(); len(got) != 2 || got[0] != CreatorOne || got[1] != CreatorTwo {
		t.Errorf("Creators() = %v", got)
	}
	if !strings.Contains(CreatorsLine(), CreatorOne) || !strings.Contains(CreatorsLine(), CreatorTwo) {
		t.Errorf("CreatorsLine() = %q", CreatorsLine())
	}
}
