package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogFetchAndInstall(t *testing.T) {
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/nypryt/Tash-Plugins/contents":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "good-plugin", "path": "good-plugin", "type": "dir"},
				{"name": "weather", "path": "weather", "type": "dir"},
				{"name": "not-a-plugin", "path": "not-a-plugin", "type": "dir"},
			})
		case "/nypryt/Tash-Plugins/main/good-plugin/plugin.json":
			_, _ = w.Write([]byte(`{"id":"good-plugin","name":"Good Plugin","version":"1.0.0","entry":"run.sh","interval":60,"timeout":10}`))
		case "/nypryt/Tash-Plugins/main/not-a-plugin/plugin.json":
			_, _ = w.Write([]byte(`{"id":"bad id","entry":"../x"}`))
		case "/repos/nypryt/Tash-Plugins/contents/good-plugin":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "plugin.json", "path": "good-plugin/plugin.json", "type": "file", "size": 10, "download_url": srvURL + "/download/good-plugin/plugin.json"},
				{"name": "run.sh", "path": "good-plugin/run.sh", "type": "file", "size": 10, "download_url": srvURL + "/download/good-plugin/run.sh"},
				{"name": "sub", "path": "good-plugin/sub", "type": "dir"},
			})
		case "/repos/nypryt/Tash-Plugins/contents/good-plugin/sub":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "data.txt", "path": "good-plugin/sub/data.txt", "type": "file", "size": 3, "download_url": srvURL + "/download/good-plugin/sub/data.txt"},
			})
		case "/download/good-plugin/plugin.json":
			_, _ = w.Write([]byte(`{"id":"good-plugin","name":"Good Plugin","version":"1.0.0","entry":"run.sh","interval":60,"timeout":10}`))
		case "/download/good-plugin/run.sh":
			_, _ = w.Write([]byte("#!/bin/sh\necho '{\"widgets\":[{\"title\":\"Good\",\"value\":\"ok\"}]}'\n"))
		case "/download/good-plugin/sub/data.txt":
			_, _ = w.Write([]byte("abc"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	cfg := testConfig(t)
	client := &CatalogClient{APIBase: srv.URL + "/", RawBase: srv.URL + "/", Repo: "nypryt/Tash-Plugins", Branch: "main", Client: srv.Client()}
	entries, err := client.FetchCatalog(context.Background(), cfg, nil)
	if err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}
	if len(entries) != 1 || entries[0].ID != "good-plugin" {
		t.Fatalf("expected only valid good-plugin, got %+v", entries)
	}
	if _, err := client.Install(context.Background(), cfg, "weather"); err == nil {
		t.Fatal("invalid/remote-missing plugin should not install")
	}
	mf, err := client.Install(context.Background(), cfg, "good-plugin")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if mf.ID != "good-plugin" {
		t.Fatalf("installed id = %q", mf.ID)
	}
	dir := filepath.Join(cfg.PluginDir(), "good-plugin")
	for _, rel := range []string{"plugin.json", "run.sh", filepath.Join("sub", "data.txt")} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("installed file %s missing: %v", rel, err)
		}
	}
	mgr := NewManager(cfg)
	st := mgr.Statuses()
	if len(st) != 1 || st[0].ID != "good-plugin" || st[0].Broken {
		t.Fatalf("installed plugin did not load: %+v", st)
	}
	// Catalog reflects installed state.
	entries, err = client.FetchCatalog(context.Background(), cfg, st)
	if err != nil {
		t.Fatalf("FetchCatalog after install: %v", err)
	}
	if len(entries) != 1 || !entries[0].Installed || entries[0].LocalState != "enabled" {
		t.Fatalf("expected installed state, got %+v", entries)
	}
	// Remove refuses escaping/symlink ids.
	if err := mgr.Remove("../outside"); err == nil {
		t.Fatal("invalid remove id accepted")
	}
	if err := mgr.Remove("good-plugin"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("plugin folder still exists: %v", err)
	}
}

func TestCatalogInstallRejectsTraversalPath(t *testing.T) {
	cfg := testConfig(t)
	// A file entry claiming a path escaping the plugin folder must not be
	// written outside the temporary install directory.
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/nypryt/Tash-Plugins/contents":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "evil", "path": "evil", "type": "dir"},
			})
		case "/repos/nypryt/Tash-Plugins/contents/evil":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"name": "plugin.json", "path": "evil/plugin.json", "type": "file", "size": 10, "download_url": srvURL + "/d/plugin.json"},
				{"name": "x", "path": "evil/../escape.txt", "type": "file", "size": 3, "download_url": srvURL + "/d/run.sh"},
			})
		case "/d/plugin.json":
			_, _ = w.Write([]byte(`{"id":"evil","name":"Evil","entry":"run.sh"}`))
		case "/d/run.sh":
			_, _ = w.Write([]byte("#!/bin/sh\necho hi\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	client := &CatalogClient{APIBase: srv.URL, RawBase: srv.URL, Repo: "nypryt/Tash-Plugins", Branch: "main", Client: srv.Client()}
	if _, err := client.Install(context.Background(), cfg, "evil"); err == nil {
		t.Fatal("install should fail because entry file is missing after skipping escaping path")
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginDir(), "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("escaping file was written: %v", err)
	}
	if !strings.Contains(cfg.PluginDir(), "tash") && cfg.PluginDir() == "" {
		t.Fatal("unexpected plugin dir")
	}
}
