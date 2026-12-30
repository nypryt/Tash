package tashnet

import (
	"context"
	"strings"
	"testing"
	"time"

	"tash.dev/tash/internal/geo"
)

func TestTashnetPingAndSSHOptIn(t *testing.T) {
	cfg := testConfig(t)
	cfg.Tashnet.AllowSSH = false
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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

	lat, err := PingAgent(ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key, 2*time.Second)
	if err != nil {
		t.Fatalf("PingAgent: %v", err)
	}
	if lat < 0 {
		t.Fatalf("negative latency %v", lat)
	}
	if _, err := SSH(ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key, SSHRequest{Command: "echo hi"}, 5*time.Second); err == nil {
		t.Fatal("SSH should be refused when AllowSSH is off")
	}

	hello, _, err := Probe(ctx, "127.0.0.1", cfg.Tashnet.Port, time.Second)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if hello.SSH {
		t.Error("hello should advertise SSH=false when disabled")
	}
}

func TestTashnetSSHEnabledRunsCommand(t *testing.T) {
	cfg := testConfig(t)
	cfg.Tashnet.AllowSSH = true
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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

	resp, err := SSH(ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key, SSHRequest{Command: "echo tash-ssh-ok"}, 10*time.Second)
	if err != nil {
		t.Fatalf("SSH: %v", err)
	}
	if resp.ExitCode != 0 || !strings.Contains(resp.Stdout, "tash-ssh-ok") {
		t.Fatalf("unexpected SSH response: %+v", resp)
	}
	hello, _, err := Probe(ctx, "127.0.0.1", cfg.Tashnet.Port, time.Second)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if !hello.SSH {
		t.Error("hello should advertise SSH=true when enabled")
	}
	badKey, _ := NewKey()
	if _, err := SSH(ctx, "127.0.0.1", cfg.Tashnet.Port, badKey, SSHRequest{Command: "echo nope"}, 5*time.Second); err == nil {
		t.Fatal("SSH accepted wrong key")
	}
}

func TestTashnetHideLocation(t *testing.T) {
	cfg := testConfig(t)
	cfg.Locations = map[string]geo.Location{
		"test-node": {Lat: 51.5, Lon: -0.12, City: "London"},
	}
	cfg.Tashnet.HideLocation = true
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
	hello, _, err := Probe(ctx, "127.0.0.1", cfg.Tashnet.Port, time.Second)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if hello.Location != nil {
		t.Fatalf("location should be hidden, got %+v", hello.Location)
	}
}
