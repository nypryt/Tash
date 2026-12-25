package tashnet

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func hostPort(t *testing.T, rawURL string) (string, int) {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("split test server address: %v", err)
	}
	port, err := net.LookupPort("tcp", portStr)
	if err != nil {
		t.Fatalf("parse test server port: %v", err)
	}
	return host, port
}

func TestProbeRejectsMalformedResponses(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"invalid json", http.StatusOK, "not-json", "not a Tash agent"},
		{"wrong app", http.StatusOK, `{"app":"other","protocol":1}`, "not a Tash agent"},
		{"wrong protocol", http.StatusOK, `{"app":"tash","protocol":99}`, "unsupported Tashnet protocol"},
		{"http error", http.StatusUnauthorized, `{"error":"unauthorized"}`, "unauthorized"},
		{"bad json error body", http.StatusInternalServerError, "plain oops", "plain oops"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/hello" {
					t.Errorf("Probe requested %s", r.URL.Path)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			host, port := hostPort(t, srv.URL)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _, err := Probe(ctx, host, port, 500*time.Millisecond)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Probe error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestProbeTimeoutBounded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	host, port := hostPort(t, srv.URL)
	start := time.Now()
	_, _, err := Probe(context.Background(), host, port, 150*time.Millisecond)
	if err == nil {
		t.Fatal("Probe against a stalled server should time out")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Probe timeout took %s, want bounded near 150ms", elapsed)
	}
}

func TestDoJSONLimitHandlesErrorsAndLimits(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/stats":
			if r.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":"missing token"}`)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"app":"tash"}`)
		case "/v1/messages":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, strings.Repeat("x", 2048))
		case "/v1/msg":
			w.Header().Set("Location", "/redirected")
			w.WriteHeader(http.StatusFound)
		case "/redirected":
			atomic.AddInt32(&calls, 1)
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{}`)
		case "/v1/slow":
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
		}
	}))
	defer srv.Close()
	host, port := hostPort(t, srv.URL)
	ctx := context.Background()

	// Status errors include the JSON message and status, not the token.
	_, err := FetchStats(ctx, host, port, "", time.Second)
	if err == nil || !strings.Contains(err.Error(), "missing token") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("unauthorized FetchStats error = %v", err)
	}
	if strings.Contains(err.Error(), AuthToken("secret")) {
		t.Fatal("error leaked an auth token")
	}

	// Oversized JSON responses are rejected before decoding.
	_, _, err = doJSONLimit(ctx, http.MethodGet, host, port, "key", "/v1/messages", nil, 500*time.Millisecond, time.Second, 512)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversize response error = %v, want too large", err)
	}

	// Redirects are returned as-is and never followed.
	_, err = SendMessage(ctx, host, port, "key", SendMessageRequest{Text: "hi"}, time.Second)
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("redirect error = %v, want 302 status error", err)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatal("client followed a redirect")
	}
	if tr := newTransport(time.Second); tr.Proxy != nil {
		t.Fatal("Tashnet transport must not use environment proxies")
	}
}

func TestFetchStatsMalformedAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		default:
			_, _ = io.WriteString(w, "{bad json")
		case "slow":
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
		}
	}))
	defer srv.Close()
	host, port := hostPort(t, srv.URL)
	if _, err := FetchStats(context.Background(), host, port, "key", time.Second); err == nil {
		t.Fatal("malformed stats JSON should fail")
	}
	// doJSON builds a fixed path; point at a dedicated stalled server instead.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	sh, sp := hostPort(t, slow.URL)
	start := time.Now()
	if _, err := FetchStats(context.Background(), sh, sp, "key", 150*time.Millisecond); err == nil {
		t.Fatal("stalled stats call should time out")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("client timeout took %s", elapsed)
	}
}

func TestHealthCheckAndSendFileValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			_, _ = io.WriteString(w, "ok")
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"no"}`)
		}
	}))
	defer srv.Close()
	host, port := hostPort(t, srv.URL)
	if !HealthCheck(context.Background(), host, port, time.Second) {
		t.Fatal("HealthCheck should accept a 200 ok response")
	}
	// Unreachable port fails fast rather than hanging.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if HealthCheck(context.Background(), "127.0.0.1", deadPort, 100*time.Millisecond) {
		t.Fatal("HealthCheck succeeded on a closed port")
	}
	dir := t.TempDir()
	if _, err := SendFile(context.Background(), host, port, "key", dir, time.Second); err == nil || !strings.Contains(err.Error(), "regular") {
		t.Fatalf("SendFile(directory) error = %v, want regular-file error", err)
	}
	if _, err := SendFile(context.Background(), host, port, "key", dir+"/missing", time.Second); err == nil {
		t.Fatal("SendFile(missing) should fail")
	}
}
