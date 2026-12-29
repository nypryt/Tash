package tashnet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func newTransport(dialTimeout time.Duration) *http.Transport {
	if dialTimeout <= 0 {
		dialTimeout = 800 * time.Millisecond
	}
	return &http.Transport{
		// Never route Tashnet over an HTTP proxy; agents live on the tailnet.
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   dialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          8,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   3 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	}
}

func newClient(dialTimeout time.Duration) (*http.Client, *http.Transport) {
	tr := newTransport(dialTimeout)
	c := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return c, tr
}

func agentURL(ip string, port int, path string) string {
	if port <= 0 {
		port = DefaultPort
	}
	return "http://" + net.JoinHostPort(ip, strconv.Itoa(port)) + path
}

func statusError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	msg := strings.TrimSpace(string(body))
	var er ErrorResponse
	if json.Unmarshal(body, &er) == nil && er.Error != "" {
		msg = er.Error
	}
	if msg == "" {
		msg = resp.Status
	}
	return fmt.Errorf("agent: %s (%s)", msg, resp.Status)
}

// Probe performs the unauthenticated hello handshake with an agent.
func Probe(ctx context.Context, ip string, port int, timeout time.Duration) (*Hello, time.Duration, error) {
	if strings.TrimSpace(ip) == "" {
		return nil, 0, errors.New("empty address")
	}
	if timeout <= 0 {
		timeout = 800 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout+250*time.Millisecond)
	defer cancel()
	client, tr := newClient(timeout)
	defer tr.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, agentURL(ip, port, "/v1/hello"), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start)
	if err != nil {
		return nil, latency, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, latency, statusError(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, latency, err
	}
	var h Hello
	if err := json.Unmarshal(body, &h); err != nil {
		return nil, latency, fmt.Errorf("not a Tash agent: %w", err)
	}
	if h.App != AppID {
		return nil, latency, errors.New("not a Tash agent")
	}
	if h.Protocol != Protocol {
		return nil, latency, fmt.Errorf("unsupported Tashnet protocol %d", h.Protocol)
	}
	if h.Port <= 0 || h.Port > 65535 {
		h.Port = port
	}
	if h.Port == 0 {
		h.Port = DefaultPort
	}
	return &h, latency, nil
}

func doJSON(ctx context.Context, method, ip string, port int, key, path string, payload any, dialTimeout, overall time.Duration) (int, []byte, error) {
	return doJSONLimit(ctx, method, ip, port, key, path, payload, dialTimeout, overall, 1<<20)
}

func doJSONLimit(ctx context.Context, method, ip string, port int, key, path string, payload any, dialTimeout, overall time.Duration, maxBytes int64) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(b)
	}
	if overall <= 0 {
		overall = 6 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, overall)
	defer cancel()
	client, tr := newClient(dialTimeout)
	defer tr.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, method, agentURL(ip, port, path), body)
	if err != nil {
		return 0, nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+AuthToken(key))
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, nil, statusError(resp)
	}
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err == nil && int64(len(data)) > maxBytes {
		return resp.StatusCode, nil, errors.New("agent response is too large")
	}
	return resp.StatusCode, data, err
}

// FetchStats retrieves authenticated system stats from a peer agent.
func FetchStats(ctx context.Context, ip string, port int, key string, timeout time.Duration) (*Stats, error) {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	_, data, err := doJSON(ctx, http.MethodGet, ip, port, key, "/v1/stats", nil, 800*time.Millisecond, timeout)
	if err != nil {
		return nil, err
	}
	var st Stats
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// PingAgent sends an authenticated ping to a peer agent and returns the
// round-trip latency.
func PingAgent(ctx context.Context, ip string, port int, key string, timeout time.Duration) (time.Duration, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	start := time.Now()
	_, _, err := doJSON(ctx, http.MethodGet, ip, port, key, "/v1/ping", nil, 800*time.Millisecond, timeout)
	latency := time.Since(start)
	if err != nil {
		return latency, err
	}
	return latency, nil
}

// SSH runs a shell command on a peer agent that has opted in to SSH access.
func SSH(ctx context.Context, ip string, port int, key string, req SSHRequest, timeout time.Duration) (*SSHResponse, error) {
	if timeout <= 0 {
		timeout = 35 * time.Second
	}
	maxSecs := int(timeout / time.Second)
	if maxSecs < 1 {
		maxSecs = 1
	}
	if req.Timeout <= 0 || req.Timeout > maxSecs {
		req.Timeout = maxSecs
	}
	_, data, err := doJSONLimit(ctx, http.MethodPost, ip, port, key, "/v1/ssh", req, 800*time.Millisecond, timeout+5*time.Second, 256<<10)
	if err != nil {
		return nil, err
	}
	var resp SSHResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// FetchMessages returns a peer agent's recent message feed.
func FetchMessages(ctx context.Context, ip string, port int, key string, timeout time.Duration) ([]Message, error) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	_, data, err := doJSON(ctx, http.MethodGet, ip, port, key, "/v1/messages", nil, 800*time.Millisecond, timeout)
	if err != nil {
		return nil, err
	}
	var msgs []Message
	if err := json.Unmarshal(data, &msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}

// SendMessage delivers a short message to a peer agent.
func SendMessage(ctx context.Context, ip string, port int, key string, req SendMessageRequest, timeout time.Duration) (*Message, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	_, data, err := doJSON(ctx, http.MethodPost, ip, port, key, "/v1/msg", req, 800*time.Millisecond, timeout)
	if err != nil {
		return nil, err
	}
	var m Message
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// SendFile streams a local file into a peer's inbox over the tailnet.
func SendFile(ctx context.Context, ip string, port int, key, localPath string, dialTimeout time.Duration) (*FileResponse, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("only regular files can be sent")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	client, tr := newClient(dialTimeout)
	defer tr.CloseIdleConnections()

	path := "/v1/files/" + url.PathEscape(filepath.Base(localPath))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, agentURL(ip, port, path), f)
	if err != nil {
		return nil, err
	}
	req.ContentLength = info.Size()
	req.Header.Set("Authorization", "Bearer "+AuthToken(key))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, statusError(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var fr FileResponse
	if err := json.Unmarshal(body, &fr); err != nil {
		return nil, err
	}
	return &fr, nil
}

// HealthCheck reports whether a local agent answers /healthz.
func HealthCheck(ctx context.Context, host string, port int, timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = 350 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout+150*time.Millisecond)
	defer cancel()
	client, tr := newClient(timeout)
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, agentURL(host, port, "/healthz"), nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32))
	return err == nil && strings.TrimSpace(string(b)) == "ok"
}
