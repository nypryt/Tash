package webterm

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestResolveListenTargetDefaultsToTailscale(t *testing.T) {
	ctx := context.Background()
	opts := Options{ResolveTailscaleIP: func(context.Context) string { return "100.64.1.5" }}
	got, err := ResolveListenTarget(ctx, opts)
	if err != nil {
		t.Fatalf("ResolveListenTarget: %v", err)
	}
	if got.Host != "100.64.1.5" || got.Port != 9090 || got.Addr != "100.64.1.5:9090" {
		t.Fatalf("unexpected target: %+v", got)
	}
	if !got.Tailscale || got.Loopback {
		t.Fatalf("expected tailscale non-loopback target: %+v", got)
	}
}

func TestResolveListenTargetFailsClosedWithoutTailscale(t *testing.T) {
	ctx := context.Background()
	opts := Options{ResolveTailscaleIP: func(context.Context) string { return "" }}
	if _, err := ResolveListenTarget(ctx, opts); err == nil {
		t.Fatal("expected error when Tailscale is unavailable")
	}
}

func TestResolveListenTargetAllowNonTailscaleFallsBackToLoopback(t *testing.T) {
	ctx := context.Background()
	opts := Options{
		AllowNonTailscale:  true,
		ResolveTailscaleIP: func(context.Context) string { return "" },
	}
	got, err := ResolveListenTarget(ctx, opts)
	if err != nil {
		t.Fatalf("ResolveListenTarget: %v", err)
	}
	if got.Host != "127.0.0.1" || !got.Loopback {
		t.Fatalf("fallback must be loopback, got %+v", got)
	}
}

func TestResolveListenTargetLoopbackOnly(t *testing.T) {
	ctx := context.Background()
	opts := Options{
		LoopbackOnly:       true,
		ResolveTailscaleIP: func(context.Context) string { return "100.64.1.5" },
	}
	got, err := ResolveListenTarget(ctx, opts)
	if err != nil {
		t.Fatalf("ResolveListenTarget: %v", err)
	}
	if got.Host != "127.0.0.1" || !got.Loopback || got.Addr != "127.0.0.1:9090" {
		t.Fatalf("unexpected loopback target: %+v", got)
	}
	if _, err := ResolveListenTarget(ctx, Options{LoopbackOnly: true, Addr: "192.168.1.20"}); err == nil {
		t.Fatal("expected loopback-only to reject explicit non-loopback host")
	}
}

func TestResolveListenTargetExplicitHostRules(t *testing.T) {
	ctx := context.Background()
	ts := func(context.Context) string { return "100.64.1.5" }

	got, err := ResolveListenTarget(ctx, Options{Addr: "127.0.0.1", Port: 9100, ResolveTailscaleIP: ts})
	if err != nil || got.Host != "127.0.0.1" || got.Port != 9100 || !got.Loopback {
		t.Fatalf("explicit loopback: %+v, %v", got, err)
	}
	got, err = ResolveListenTarget(ctx, Options{Addr: "100.64.1.5", ResolveTailscaleIP: ts})
	if err != nil || !got.Tailscale || got.Port != 9090 {
		t.Fatalf("explicit tailscale host: %+v, %v", got, err)
	}
	if _, err := ResolveListenTarget(ctx, Options{Addr: "192.168.1.50", ResolveTailscaleIP: ts}); err == nil {
		t.Fatal("expected non-Tailscale explicit host to be rejected")
	}
	got, err = ResolveListenTarget(ctx, Options{Addr: "192.168.1.50", AllowNonTailscale: true, ResolveTailscaleIP: ts})
	if err != nil || got.Host != "192.168.1.50" {
		t.Fatalf("allowed non-tailscale host: %+v, %v", got, err)
	}
	if _, err := ResolveListenTarget(ctx, Options{Addr: "0.0.0.0", ResolveTailscaleIP: ts}); err == nil {
		t.Fatal("expected wildcard bind without --allow-non-tailscale to be rejected")
	}
	got, err = ResolveListenTarget(ctx, Options{Addr: "0.0.0.0", AllowNonTailscale: true, ResolveTailscaleIP: ts})
	if err != nil || got.Host != "0.0.0.0" {
		t.Fatalf("allowed wildcard bind: %+v, %v", got, err)
	}
}

func TestResolveListenTargetAddrPortAndErrors(t *testing.T) {
	ctx := context.Background()
	ts := func(context.Context) string { return "100.64.1.5" }
	got, err := ResolveListenTarget(ctx, Options{Addr: "127.0.0.1:8123", Port: 9090, ResolveTailscaleIP: ts})
	if err != nil || got.Port != 8123 || got.Addr != "127.0.0.1:8123" {
		t.Fatalf("host:port override: %+v, %v", got, err)
	}
	if _, err := ResolveListenTarget(ctx, Options{Addr: "127.0.0.1:notaport", ResolveTailscaleIP: ts}); err == nil {
		t.Fatal("expected invalid port error")
	}
	if _, err := ResolveListenTarget(ctx, Options{Port: 70000, ResolveTailscaleIP: ts}); err == nil {
		t.Fatal("expected invalid options port error")
	}
}

func TestShellCommandNonEmpty(t *testing.T) {
	shell, _ := shellCommand()
	if strings.TrimSpace(shell) == "" {
		t.Fatal("shell command must not be empty")
	}
}

func TestHTMLContainsXtermAndTouchControls(t *testing.T) {
	for _, needle := range []string{
		"xterm@5.3.0", "xterm-addon-fit", "xterm.js",
		"btn-ctrl", "btn-alt", "Esc", "Tab", "Paste",
		`aria-label="Up"`, `aria-label="Down"`, `aria-label="Left"`, `aria-label="Right"`,
		"Terminal renderer unavailable", "type: 'resize'",
	} {
		if !strings.Contains(pageHTML, needle) {
			t.Errorf("pageHTML missing %q", needle)
		}
	}
}

// fakeSession is an in-memory PTY replacement for deterministic tests.
type fakeSession struct {
	in      chan []byte
	out     chan []byte
	closed  chan struct{}
	once    sync.Once
	mu      sync.Mutex
	cols    int
	rows    int
	resizes chan [2]int
}

func newFakeSession() *fakeSession {
	return &fakeSession{
		in:      make(chan []byte, 16),
		out:     make(chan []byte, 16),
		closed:  make(chan struct{}),
		resizes: make(chan [2]int, 8),
	}
}

func (f *fakeSession) Read(b []byte) (int, error) {
	select {
	case data := <-f.out:
		n := copy(b, data)
		return n, nil
	case <-f.closed:
		return 0, io.EOF
	}
}

func (f *fakeSession) Write(b []byte) (int, error) {
	cp := append([]byte(nil), b...)
	select {
	case f.in <- cp:
		return len(b), nil
	case <-f.closed:
		return 0, io.ErrClosedPipe
	}
}

func (f *fakeSession) Resize(cols, rows int) error {
	f.mu.Lock()
	f.cols, f.rows = cols, rows
	f.mu.Unlock()
	select {
	case f.resizes <- [2]int{cols, rows}:
	default:
	}
	return nil
}

func (f *fakeSession) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func (f *fakeSession) isClosed() bool {
	select {
	case <-f.closed:
		return true
	default:
		return false
	}
}

func startTestServer(t *testing.T, opts Options, fake *fakeSession) *Server {
	t.Helper()
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:0"
	}
	if opts.Token == "" {
		opts.Token = "test-token-123"
	}
	if fake != nil {
		opts.NewSession = func(cols, rows int) (Session, error) {
			return fake, nil
		}
	}
	srv, err := Start(context.Background(), opts)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func TestHTTPTokenAuthAndCookie(t *testing.T) {
	srv := startTestServer(t, Options{}, nil)
	base := "http://" + net.JoinHostPort(srv.Host(), itoa(srv.Port()))
	client := &http.Client{Timeout: 3 * time.Second}

	res, err := client.Get(base + "/")
	if err != nil {
		t.Fatalf("GET no token: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("GET no token status = %d, want 403", res.StatusCode)
	}

	res, err = client.Get(base + "/?token=wrong")
	if err != nil {
		t.Fatalf("GET wrong token: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("GET wrong token status = %d, want 403", res.StatusCode)
	}

	res, err = client.Get(srv.URL())
	if err != nil {
		t.Fatalf("GET token: %v", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET token status = %d, want 200", res.StatusCode)
	}
	if !strings.Contains(string(body), "xterm") || !strings.Contains(string(body), "Paste") {
		t.Fatal("authenticated page is missing terminal content")
	}
	cookies := res.Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected auth cookie to be set")
	}

	req, _ := http.NewRequest(http.MethodGet, base+"/", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err = client.Do(req)
	if err != nil {
		t.Fatalf("GET cookie: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET cookie status = %d, want 200", res.StatusCode)
	}
	if !strings.Contains(srv.URL(), "token="+srv.Token()) {
		t.Fatalf("URL %q should contain token", srv.URL())
	}
}

func TestWebSocketRejectsBadTokenAndOrigin(t *testing.T) {
	srv := startTestServer(t, Options{}, nil)
	hostPort := net.JoinHostPort(srv.Host(), itoa(srv.Port()))
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}

	if _, res, err := dialer.Dial("ws://"+hostPort+"/ws", nil); err == nil {
		t.Fatal("expected websocket without token to fail")
	} else if res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("missing token status = %v, want 403", res)
	}

	if _, res, err := dialer.Dial("ws://"+hostPort+"/ws?token=wrong", nil); err == nil {
		t.Fatal("expected websocket with wrong token to fail")
	} else if res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong token status = %v, want 403", res)
	}

	headers := http.Header{"Origin": []string{"http://evil.example"}}
	if _, res, err := dialer.Dial("ws://"+hostPort+"/ws?token="+url.QueryEscape(srv.Token()), headers); err == nil {
		t.Fatal("expected websocket with cross-origin Origin to fail")
	} else if res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status = %v, want 403", res)
	}
}

func TestWebSocketPTYStreamResizeAndCleanup(t *testing.T) {
	fake := newFakeSession()
	srv := startTestServer(t, Options{}, fake)
	hostPort := net.JoinHostPort(srv.Host(), itoa(srv.Port()))
	wsURL := "ws://" + hostPort + "/ws?token=" + url.QueryEscape(srv.Token())
	headers := http.Header{"Origin": []string{"http://" + hostPort}}

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("hello\n")); err != nil {
		t.Fatalf("write input: %v", err)
	}
	select {
	case got := <-fake.in:
		if string(got) != "hello\n" {
			t.Fatalf("session input = %q, want hello\\n", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for session input")
	}

	fake.out <- []byte("world\r\n")
	mt, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if mt != websocket.BinaryMessage || string(data) != "world\r\n" {
		t.Fatalf("output = type %d %q", mt, data)
	}

	ctrl, _ := json.Marshal(map[string]any{"type": "resize", "cols": 132, "rows": 43})
	if err := conn.WriteMessage(websocket.TextMessage, ctrl); err != nil {
		t.Fatalf("write resize: %v", err)
	}
	select {
	case got := <-fake.resizes:
		if got != [2]int{132, 43} {
			t.Fatalf("resize = %v, want 132x43", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for resize")
	}

	// Closing the websocket must close the PTY session.
	_ = conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for !fake.isClosed() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !fake.isClosed() {
		t.Fatal("session was not closed after websocket disconnect")
	}
}

func TestMaxSessionsRejectsExtra(t *testing.T) {
	fake := newFakeSession()
	srv := startTestServer(t, Options{MaxSessions: 1}, fake)
	hostPort := net.JoinHostPort(srv.Host(), itoa(srv.Port()))
	wsURL := "ws://" + hostPort + "/ws?token=" + url.QueryEscape(srv.Token())
	headers := http.Header{"Origin": []string{"http://" + hostPort}}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("first dial: %v", err)
	}
	defer conn.Close()
	// Wait until the first session is registered.
	deadline := time.Now().Add(2 * time.Second)
	for {
		srv.mu.Lock()
		n := len(srv.sessions)
		srv.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first session never registered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	second, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err == nil {
		second.Close()
		t.Fatal("expected second session to be rejected")
	}
}

func TestServerCloseClosesActiveSession(t *testing.T) {
	fake := newFakeSession()
	srv := startTestServer(t, Options{}, fake)
	hostPort := net.JoinHostPort(srv.Host(), itoa(srv.Port()))
	wsURL := "ws://" + hostPort + "/ws?token=" + url.QueryEscape(srv.Token())
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"http://" + hostPort}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		srv.mu.Lock()
		n := len(srv.sessions)
		srv.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("session never registered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !fake.isClosed() {
		t.Fatal("active session was not closed by server stop")
	}
}

func TestHandleIndexMethodAndNotFound(t *testing.T) {
	srv := startTestServer(t, Options{}, nil)
	req := httptest.NewRequest(http.MethodGet, "/nope", nil)
	rec := httptest.NewRecorder()
	srv.handleIndex(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path status = %d, want 404", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/?token="+srv.Token(), nil)
	rec = httptest.NewRecorder()
	srv.handleIndex(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
