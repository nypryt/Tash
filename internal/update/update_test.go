package update

import (
	"context"
	"net/http"
	"net/http/httptest"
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

func TestCheckChannels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nypryt/Tash/main/VERSION":
			_, _ = w.Write([]byte("1.3.0\n"))
		case "/nypryt/Tash/preview/VERSION":
			_, _ = w.Write([]byte("1.4.0-beta\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	origRaw := rawBase
	rawBase = srv.URL
	t.Cleanup(func() { rawBase = origRaw })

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
}

func TestResolveVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nypryt/Tash/V.1.2.1/VERSION":
			_, _ = w.Write([]byte("1.2.1\n"))
		case "/nypryt/Tash/main/VERSION":
			_, _ = w.Write([]byte("1.2.3\n"))
		case "/nypryt/Tash/V.1.2.0/VERSION":
			http.NotFound(w, r)
		case "/nypryt/Tash/v1.2.0/VERSION":
			http.NotFound(w, r)
		case "/nypryt/Tash/1.2.0/VERSION":
			http.NotFound(w, r)
		case "/repos/nypryt/Tash/commits/V.1.2.0":
			_, _ = w.Write([]byte(`{"sha":"abc123"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	origRaw, origAPI := rawBase, apiBase
	rawBase, apiBase = srv.URL, srv.URL
	t.Cleanup(func() { rawBase, apiBase = origRaw, origAPI })

	ref, version, err := ResolveVersion(context.Background(), srv.Client(), "1.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if ref != "V.1.2.1" || version != "1.2.1" {
		t.Fatalf("resolved ref=%q version=%q", ref, version)
	}
	ref, version, err = ResolveVersion(context.Background(), srv.Client(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if ref != "main" || version != "1.2.3" {
		t.Fatalf("resolved branch ref=%q version=%q", ref, version)
	}
	// Tags that predate VERSION derive their version from the tag after the
	// GitHub API confirms the ref exists.
	ref, version, err = ResolveVersion(context.Background(), srv.Client(), "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if ref != "V.1.2.0" || version != "1.2.0" {
		t.Fatalf("fallback resolved ref=%q version=%q", ref, version)
	}
	if _, _, err := ResolveVersion(context.Background(), srv.Client(), "9.9.9"); err == nil {
		t.Fatal("expected an error for a missing version")
	}
	if _, _, err := ResolveVersion(context.Background(), srv.Client(), "../evil"); err == nil {
		t.Fatal("expected an error for an invalid ref")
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
