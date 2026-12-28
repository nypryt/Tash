package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestBranchSelection(t *testing.T) {
	if Branch(false) != "main" || Branch(true) != "preview" {
		t.Fatalf("branches = %q/%q", Branch(false), Branch(true))
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.2", "1.2.2", 0},
		{"v1.2.2", "1.2.2", 0},
		{"1.2.3", "1.2.2", 1},
		{"1.10.0", "1.9.9", 1},
		{"1.2.2-beta", "1.2.2", 0},
		{"1.2", "1.2.1", -1},
		{"0.9.9", "1.0.0", -1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckAndDownloadSource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nypryt/Tash/main/VERSION":
			_, _ = w.Write([]byte("1.3.0\n"))
		case "/nypryt/Tash/preview/VERSION":
			_, _ = w.Write([]byte("1.4.0-beta\n"))
		case "/nypryt/Tash/archive/refs/heads/main.zip":
			_, _ = w.Write([]byte("PK-main-zip"))
		case "/nypryt/Tash/archive/refs/heads/preview.zip":
			_, _ = w.Write([]byte("PK-preview-zip"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	origRaw, origArchive := rawBase, archiveBase
	rawBase, archiveBase = srv.URL, srv.URL
	t.Cleanup(func() { rawBase, archiveBase = origRaw, origArchive })

	info, err := Check(context.Background(), srv.Client(), false)
	if err != nil {
		t.Fatal(err)
	}
	if info.Latest != "1.3.0" || !info.Available || info.Branch != "main" {
		t.Fatalf("unexpected stable info: %+v", info)
	}
	beta, err := Check(context.Background(), srv.Client(), true)
	if err != nil {
		t.Fatal(err)
	}
	if beta.Branch != "preview" || beta.Latest != "1.4.0-beta" {
		t.Fatalf("unexpected beta info: %+v", beta)
	}

	dest := t.TempDir()
	path, err := DownloadSource(context.Background(), srv.Client(), true, dest)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "PK-preview-zip" {
		t.Fatalf("downloaded %q", b)
	}
	if filepath.Base(path) != "Tash-preview-source.zip" {
		t.Fatalf("file name = %q", filepath.Base(path))
	}
}

func TestFetchLatestErrors(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	origRaw := rawBase
	rawBase = srv.URL
	t.Cleanup(func() { rawBase = origRaw })
	if _, err := FetchLatest(context.Background(), srv.Client(), false); err == nil {
		t.Fatal("expected an error for 404")
	}
}
