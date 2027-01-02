package tashnet

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/tailscale"
)

func waitForFullStats(t *testing.T, ctx context.Context, ip string, port int, key string) Stats {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last Stats
	var lastErr error
	for {
		st, err := FetchStats(ctx, ip, port, key, 3*time.Second)
		if err == nil && st != nil {
			last = *st
			lastErr = nil
			if len(st.Disks) > 0 {
				return *st
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			t.Fatalf("stats never included disk storage (lastErr=%v, last=%+v)", lastErr, last)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func TestStatsExposePerformanceStorageAndNAS(t *testing.T) {
	cfg := testConfig(t)
	cfg.Modules.NAS = true
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: 8 << 20}
	cfg.NAS.Directory = filepath.Join(t.TempDir(), "nas")
	cfg.Validate()

	src := filepath.Join(t.TempDir(), "hello.txt")
	payload := "tashnet stats nas payload\n"
	if err := os.WriteFile(src, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LocalNASUploadFile(cfg, src, "/hello.txt"); err != nil {
		t.Fatalf("seed NAS: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = ctrl.Stop(sctx)
	}()

	stats := waitForFullStats(t, ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key)
	if stats.MemTotal == 0 {
		t.Error("stats missing memory total")
	}
	if stats.CPUCores == 0 {
		t.Error("stats missing CPU core count")
	}
	for _, d := range stats.Disks {
		if d.Total == 0 || d.Mount == "" {
			t.Errorf("incomplete disk usage: %+v", d)
		}
	}
	if stats.NAS == nil {
		t.Fatal("stats missing NAS info")
	}
	if !stats.NAS.Enabled || stats.NAS.QuotaBytes != 8<<20 || stats.NAS.UsedBytes != int64(len(payload)) || stats.NAS.Files != 1 {
		t.Errorf("NAS info = %+v, want enabled quota 8MiB with one file", *stats.NAS)
	}
}

func nonLoopbackIPv4(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skipf("cannot enumerate interfaces: %v", err)
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipNet.IP.To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		return ip.String()
	}
	return ""
}

func TestDiscoveryAttachesPeerDetails(t *testing.T) {
	ip := nonLoopbackIPv4(t)
	if ip == "" {
		t.Skip("no non-loopback IPv4 interface available")
	}
	cfg := testConfig(t)
	cfg.Modules.NAS = true
	cfg.NAS = config.NAS{Enabled: true, QuotaBytes: 8 << 20}
	cfg.NAS.Directory = filepath.Join(t.TempDir(), "nas")
	cfg.Validate()
	src := filepath.Join(t.TempDir(), "hello.txt")
	payload := "discovery nas payload"
	if err := os.WriteFile(src, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LocalNASUploadFile(cfg, src, "/hello.txt"); err != nil {
		t.Fatalf("seed NAS: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, ip); err != nil {
		t.Skipf("cannot bind agent to %s: %v", ip, err)
	}
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = ctrl.Stop(sctx)
	}()

	// Wait until the agent's background snapshot has full storage details so
	// discovery can attach them to the cached probe result.
	stats := waitForFullStats(t, ctx, ip, cfg.Tashnet.Port, cfg.Tashnet.Key)
	if stats.NAS == nil || !stats.NAS.Enabled {
		t.Fatalf("stats NAS = %+v", stats.NAS)
	}

	ResetProbeCache()
	defer ResetProbeCache()
	ts := tailscale.Status{Devices: []tailscale.Device{{
		Host: "peer-node", DNS: "peer-node.ts.net", Online: true, IPs: []string{ip},
	}}}
	peers := Discover(ctx, cfg, ts)
	if len(peers) != 1 {
		t.Fatalf("Discover returned %d peers, want 1: %+v", len(peers), peers)
	}
	p := peers[0]
	if !p.SameNetwork {
		t.Errorf("peer SameNetwork = false, want true")
	}
	if p.Performance == nil {
		t.Fatal("discovered same-network peer missing performance summary")
	}
	if p.Performance.MemTotal == 0 || p.Performance.CPUCores == 0 {
		t.Errorf("peer performance incomplete: %+v", *p.Performance)
	}
	if len(p.Storage) == 0 {
		t.Error("discovered same-network peer missing storage usage")
	}
	if p.NAS == nil || !p.NAS.Enabled || p.NAS.UsedBytes != int64(len(payload)) || p.NAS.QuotaBytes != 8<<20 {
		t.Errorf("peer NAS summary = %+v", p.NAS)
	}
}

func TestPartialDiscoveryCacheExpiresQuickly(t *testing.T) {
	ResetProbeCache()
	defer ResetProbeCache()
	now := time.Now()
	cacheStore("partial-key", probeCacheEntry{at: now, partial: true})
	if e, ok := cacheGet("partial-key", 20*time.Second); !ok || !e.partial {
		t.Fatal("fresh partial cache entry should be returned")
	}
	cacheStore("partial-key", probeCacheEntry{at: now.Add(-3 * time.Second), partial: true})
	if _, ok := cacheGet("partial-key", 20*time.Second); ok {
		t.Error("stale partial cache entry should expire quickly")
	}
	cacheStore("full-key", probeCacheEntry{at: now.Add(-3 * time.Second), partial: false})
	if _, ok := cacheGet("full-key", 20*time.Second); !ok {
		t.Error("full cache entry should remain valid for the discovery TTL")
	}
}

func TestStatsDisabledNASDoesNotTouchFolder(t *testing.T) {
	cfg := testConfig(t)
	cfg.Modules.NAS = true
	cfg.NAS = config.NAS{Enabled: false, QuotaBytes: 5 << 20}
	cfg.NAS.Directory = filepath.Join(t.TempDir(), "disabled-nas")
	cfg.Validate()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = ctrl.Stop(sctx)
	}()

	stats, err := FetchStats(ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key, 3*time.Second)
	if err != nil {
		t.Fatalf("FetchStats: %v", err)
	}
	if stats.NAS == nil {
		t.Fatal("disabled NAS missing from stats")
	}
	if stats.NAS.Enabled || stats.NAS.QuotaBytes != 5<<20 || stats.NAS.UsedBytes != 0 || stats.NAS.FreeBytes != 5<<20 {
		t.Errorf("disabled NAS stats = %+v, want disabled with 5MiB free", *stats.NAS)
	}
	if _, err := os.Stat(cfg.NASDir()); !os.IsNotExist(err) {
		t.Errorf("disabled NAS folder was created or unreadable: %v", err)
	}

	// The authenticated NAS list endpoint still clearly reports disabled.
	if _, err := NASListFetch(ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key, "/", 3*time.Second); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("disabled NAS list err = %v, want disabled", err)
	}
}
