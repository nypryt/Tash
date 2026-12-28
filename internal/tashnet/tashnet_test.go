package tashnet

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/tailscale"
)

func testTailscaleStatus() tailscale.Status { return tailscale.Status{} }

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	home := t.TempDir()
	t.Setenv("TASH_HOME", home)
	cfg := config.Default()
	key, err := NewKey()
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	cfg.Tashnet.Key = key
	cfg.Tashnet.Port = freePort(t)
	cfg.Tashnet.Name = "test-node"
	cfg.Tashnet.Inbox = filepath.Join(home, "inbox")
	cfg.Network.ProbeTimeoutMS = 300
	cfg.Validate()
	return cfg
}

func TestKeyFormatAndDerivation(t *testing.T) {
	k1, err := NewKey()
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	k2, _ := NewKey()
	if k1 == k2 {
		t.Fatal("NewKey returned the same key twice")
	}
	if !strings.HasPrefix(k1, KeyPrefix) {
		t.Errorf("key %q lacks prefix %q", k1, KeyPrefix)
	}
	if len(k1) != len(KeyPrefix)+43 { // 32 bytes raw base64url = 43 chars
		t.Errorf("unexpected key length %d", len(k1))
	}
	if err := ValidateKey(k1); err != nil {
		t.Errorf("ValidateKey rejected a fresh key: %v", err)
	}
	if err := ValidateKey("  " + k1 + "\n"); err != nil {
		t.Errorf("ValidateKey should ignore surrounding whitespace: %v", err)
	}

	for _, bad := range []string{"", "   ", "tsk_", "tsk_short", "tsx_" + strings.Repeat("A", 43), "tsk_" + strings.Repeat("!", 43), k1 + "AAAA"} {
		if err := ValidateKey(bad); err == nil {
			t.Errorf("ValidateKey accepted malformed key %q", bad)
		}
	}

	id1, id2 := NetworkID(k1), NetworkID(k2)
	if id1 == id2 {
		t.Fatal("different keys produced the same network id")
	}
	if !strings.HasPrefix(id1, "tn-") || len(id1) != len("tn-")+12 {
		t.Errorf("unexpected network id %q", id1)
	}
	if strings.Contains(id1, strings.TrimPrefix(k1, KeyPrefix)) {
		t.Error("network id leaks key material")
	}
	if NetworkID(k1) != id1 {
		t.Error("NetworkID is not deterministic")
	}
	if NetworkID("") != "" {
		t.Error("empty key should have an empty network id")
	}

	tok := AuthToken(k1)
	if len(tok) != 64 {
		t.Errorf("auth token should be 32 bytes hex, got %d chars", len(tok))
	}
	if tok == AuthToken(k2) {
		t.Error("different keys produced the same auth token")
	}
	if tok == k1 || strings.Contains(tok, k1) {
		t.Error("auth token must not contain the raw key")
	}
	if AuthToken(k1) != tok {
		t.Error("AuthToken is not deterministic")
	}
	if AuthToken("") == tok {
		t.Error("empty key produced the same auth token as a real key")
	}
}

func TestAgentRoundTrip(t *testing.T) {
	cfg := testConfig(t)
	otherKey, _ := NewKey()
	port := cfg.Tashnet.Port

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !ctrl.Running() {
		t.Fatal("controller should report running")
	}
	if ctrl.Addr() != net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) {
		t.Errorf("unexpected agent addr %q", ctrl.Addr())
	}
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		if err := ctrl.Stop(sctx); err != nil {
			t.Errorf("Stop: %v", err)
		}
	}()

	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err == nil {
		t.Error("starting an already running agent should fail")
	}

	if !HealthCheck(ctx, "127.0.0.1", port, time.Second) {
		t.Fatal("HealthCheck failed against a running agent")
	}

	hello, latency, err := Probe(ctx, "127.0.0.1", port, time.Second)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if latency < 0 {
		t.Error("negative probe latency")
	}
	if hello.App != AppID || hello.Protocol != Protocol {
		t.Errorf("unexpected hello identity: %+v", hello)
	}
	if hello.NetworkID != NetworkID(cfg.Tashnet.Key) {
		t.Errorf("hello network id = %q, want %q", hello.NetworkID, NetworkID(cfg.Tashnet.Key))
	}
	if hello.Name != "test-node" || hello.Port != port {
		t.Errorf("unexpected hello fields: %+v", hello)
	}
	if strings.Contains(fmt.Sprintf("%+v", hello), strings.TrimPrefix(cfg.Tashnet.Key, KeyPrefix)) {
		t.Error("hello leaks key material")
	}

	// Authenticated stats with the matching key.
	stats, err := FetchStats(ctx, "127.0.0.1", port, cfg.Tashnet.Key, 3*time.Second)
	if err != nil {
		t.Fatalf("FetchStats: %v", err)
	}
	if stats.MemTotal == 0 {
		t.Error("expected non-zero total memory in stats")
	}
	if stats.NetworkID != NetworkID(cfg.Tashnet.Key) {
		t.Errorf("stats network id = %q", stats.NetworkID)
	}

	// A peer with a different key must be rejected and learn nothing.
	if _, err := FetchStats(ctx, "127.0.0.1", port, otherKey, 3*time.Second); err == nil {
		t.Error("FetchStats with a different key should fail")
	} else if strings.Contains(err.Error(), AuthToken(cfg.Tashnet.Key)) {
		t.Error("auth failure leaks the expected token")
	}
	if _, err := FetchStats(ctx, "127.0.0.1", port, "", 3*time.Second); err == nil {
		t.Error("FetchStats without a key should fail")
	}
	if _, err := SendMessage(ctx, "127.0.0.1", port, otherKey, SendMessageRequest{From: "x", Text: "hi"}, 3*time.Second); err == nil {
		t.Error("SendMessage with a different key should fail")
	}

	// Messages are delivered, stored and returned newest-last.
	m1, err := SendMessage(ctx, "127.0.0.1", port, cfg.Tashnet.Key, SendMessageRequest{
		From: "tester", FromID: "abc123", Text: "hello tashnet",
	}, 3*time.Second)
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if m1.ID == "" || m1.From != "tester" || m1.FromID != "abc123" || m1.Text != "hello tashnet" || m1.At.IsZero() {
		t.Errorf("unexpected stored message: %+v", m1)
	}
	if _, err := SendMessage(ctx, "127.0.0.1", port, cfg.Tashnet.Key, SendMessageRequest{From: "tester", Text: "second"}, 3*time.Second); err != nil {
		t.Fatalf("SendMessage 2: %v", err)
	}
	if _, err := SendMessage(ctx, "127.0.0.1", port, cfg.Tashnet.Key, SendMessageRequest{From: "tester", Text: "   "}, 3*time.Second); err == nil {
		t.Error("empty message should be rejected")
	}
	msgs, err := FetchMessages(ctx, "127.0.0.1", port, cfg.Tashnet.Key, 3*time.Second)
	if err != nil {
		t.Fatalf("FetchMessages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0].Text != "hello tashnet" || msgs[1].Text != "second" {
		t.Errorf("messages out of order: %+v", msgs)
	}
	if got := len(ctrl.Messages()); got != 2 {
		t.Errorf("controller kept %d messages, want 2", got)
	}

	// File transfer lands in the inbox with identical content and a safe name.
	src := filepath.Join(t.TempDir(), "report 2026.txt")
	payload := strings.Repeat("tashnet-file-payload\n", 512)
	if err := os.WriteFile(src, []byte(payload), 0o600); err != nil {
		t.Fatalf("write source file: %v", err)
	}
	fr, err := SendFile(ctx, "127.0.0.1", port, cfg.Tashnet.Key, src, time.Second)
	if err != nil {
		t.Fatalf("SendFile: %v", err)
	}
	if fr.Bytes != int64(len(payload)) {
		t.Errorf("SendFile bytes = %d, want %d", fr.Bytes, len(payload))
	}
	entries, err := os.ReadDir(cfg.Tashnet.Inbox)
	if err != nil {
		t.Fatalf("read inbox: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 inbox file, got %d", len(entries))
	}
	if strings.ContainsAny(entries[0].Name(), `/\`) || strings.Contains(entries[0].Name(), " ") {
		t.Errorf("inbox file name was not sanitized: %q", entries[0].Name())
	}
	got, err := os.ReadFile(filepath.Join(cfg.Tashnet.Inbox, entries[0].Name()))
	if err != nil {
		t.Fatalf("read inbox file: %v", err)
	}
	if string(got) != payload {
		t.Error("inbox file content does not match the source")
	}

	// Sending a file with the wrong key must not create inbox files.
	before, _ := os.ReadDir(cfg.Tashnet.Inbox)
	src2 := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(src2, []byte("nope"), 0o600)
	if _, err := SendFile(ctx, "127.0.0.1", port, otherKey, src2, time.Second); err == nil {
		t.Error("SendFile with a different key should fail")
	}
	after, _ := os.ReadDir(cfg.Tashnet.Inbox)
	if len(after) != len(before) {
		t.Error("unauthorized file upload created a file")
	}
}

func TestCollectReportsAgentAndKeyState(t *testing.T) {
	cfg := testConfig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// No key: status explains what is missing.
	noKey := cfg
	noKey.Tashnet.Key = ""
	noKey.Tashnet.AutoDiscover = false
	st := Collect(ctx, noKey, testTailscaleStatus(), nil)
	if st.KeySet || st.Err == "" || st.AgentRunning {
		t.Errorf("unexpected status without key: %+v", st)
	}

	// With key and our own controller, Collect reports the running agent and
	// recent messages without needing discovery.
	cfg.Tashnet.AutoDiscover = false
	ctrl := NewController()
	if err := ctrl.Start(ctx, cfg, "127.0.0.1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = ctrl.Stop(sctx)
	}()
	if _, err := SendMessage(ctx, "127.0.0.1", cfg.Tashnet.Port, cfg.Tashnet.Key, SendMessageRequest{From: "peer", Text: "ping"}, 3*time.Second); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	st = Collect(ctx, cfg, testTailscaleStatus(), ctrl)
	if !st.KeySet || !st.AgentRunning || st.Err != "" {
		t.Fatalf("unexpected collect status: %+v", st)
	}
	if st.NetworkID != NetworkID(cfg.Tashnet.Key) {
		t.Errorf("network id = %q", st.NetworkID)
	}
	if st.AgentAddr != ctrl.Addr() {
		t.Errorf("agent addr = %q, want %q", st.AgentAddr, ctrl.Addr())
	}
	if len(st.Messages) != 1 || st.Messages[0].Text != "ping" {
		t.Errorf("expected collected message, got %+v", st.Messages)
	}
	if st.Port != cfg.Tashnet.Port {
		t.Errorf("port = %d, want %d", st.Port, cfg.Tashnet.Port)
	}
	if len(st.Peers) != 0 {
		t.Errorf("discovery disabled but got peers: %+v", st.Peers)
	}
}

func TestControllerCancellationAbortsStalledUpload(t *testing.T) {
	cfg := testConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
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

	// Open an upload that sends headers and one byte, then stalls before the
	// declared Content-Length is satisfied.
	conn, err := net.Dial("tcp", ctrl.Addr())
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer conn.Close()
	header := "PUT /v1/files/stalled.bin HTTP/1.1\r\n" +
		"Host: " + ctrl.Addr() + "\r\n" +
		"Authorization: Bearer " + AuthToken(cfg.Tashnet.Key) + "\r\n" +
		"Content-Length: 1000000\r\n\r\npartial"
	if _, err := conn.Write([]byte(header)); err != nil {
		t.Fatalf("write stalled request: %v", err)
	}
	// Give the server a moment to enter the body read.
	time.Sleep(100 * time.Millisecond)

	started := time.Now()
	cancel()
	deadline := time.Now().Add(4 * time.Second)
	for ctrl.Running() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if ctrl.Running() {
		t.Fatal("controller still running after context cancellation")
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("cancellation took too long: %v", elapsed)
	}
	if err := ctrl.Stop(context.Background()); err != nil {
		t.Errorf("Stop after cancellation: %v", err)
	}
}

func TestControllerRefusesWithoutValidKey(t *testing.T) {
	cfg := config.Default()
	cfg.Tashnet.Key = ""
	cfg.Tashnet.Port = freePort(t)
	ctrl := NewController()
	if err := ctrl.Start(context.Background(), cfg, "127.0.0.1"); err == nil {
		_ = ctrl.Stop(context.Background())
		t.Fatal("Start should fail without a network key")
	}
	cfg.Tashnet.Key = "tsk_not-a-real-key"
	if err := ctrl.Start(context.Background(), cfg, "127.0.0.1"); err == nil {
		_ = ctrl.Stop(context.Background())
		t.Fatal("Start should fail with a malformed key")
	}
	if err := ctrl.Stop(context.Background()); err != nil {
		t.Errorf("Stop on a never-started controller should be a no-op: %v", err)
	}
}
