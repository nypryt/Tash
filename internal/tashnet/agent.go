package tashnet

import (
	"context"
	crand "crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/sysinfo"
	"tash.dev/tash/internal/version"
)

const (
	maxMessageRunes = 4000
	maxMessages     = 100
	maxUploadBytes  = 4 << 30
)

// agentBodyIdleTimeout is the read deadline refreshed on every body read. It
// bounds stalled uploads while allowing large transfers to run as long as
// bytes keep arriving. It is a variable so tests can shorten it.
var agentBodyIdleTimeout = 30 * time.Second

var inboxOpenFile = os.OpenFile

// touchReadDeadline arms the connection read deadline and returns a cleanup
// that clears it so a keep-alive connection can serve the next request.
func touchReadDeadline(w http.ResponseWriter, idle time.Duration) func() {
	rc := http.NewResponseController(w)
	if idle > 0 {
		_ = rc.SetReadDeadline(time.Now().Add(idle))
	}
	return func() { _ = rc.SetReadDeadline(time.Time{}) }
}

// deadlineBody refreshes the request read deadline before each read so slow
// but progressing uploads are not cut off by a fixed total timeout. It also
// aborts a blocked read as soon as the request context is canceled so server
// shutdown never hangs on a stalled upload.
type deadlineBody struct {
	rc   io.ReadCloser
	w    http.ResponseWriter
	idle time.Duration
	ctx  context.Context
	stop func() bool
}

func (d *deadlineBody) Read(p []byte) (int, error) {
	if d.idle > 0 {
		rc := http.NewResponseController(d.w)
		if d.ctx != nil {
			select {
			case <-d.ctx.Done():
				_ = rc.SetReadDeadline(time.Now())
				return 0, d.ctx.Err()
			default:
			}
		}
		_ = rc.SetReadDeadline(time.Now().Add(d.idle))
	}
	return d.rc.Read(p)
}

func (d *deadlineBody) Close() error {
	if d.stop != nil {
		d.stop()
	}
	return d.rc.Close()
}

// withDeadlineBody wraps a request body with idle read deadlines and optional
// context cancellation. The returned body must be closed.
func withDeadlineBody(w http.ResponseWriter, r *http.Request, idle time.Duration) *deadlineBody {
	d := &deadlineBody{rc: r.Body, w: w, idle: idle, ctx: r.Context()}
	rc := http.NewResponseController(w)
	if r.Context() != nil {
		d.stop = context.AfterFunc(r.Context(), func() {
			_ = rc.SetReadDeadline(time.Now())
		})
	}
	return d
}

// Controller runs the embedded Tashnet agent inside the TUI or a CLI server.
type Controller struct {
	runMu     sync.Mutex
	msgMu     sync.Mutex
	server    *http.Server
	listener  net.Listener
	serveDone chan struct{}
	running   bool
	addr      string
	started   time.Time
	messages  []Message

	statsMu    sync.RWMutex
	stats      *Stats
	statsReady chan struct{}
	statsSeq   uint64
}

func NewController() *Controller { return &Controller{} }

// Start binds the agent and serves until Stop is called or ctx is canceled.
// It returns as soon as the listener is ready. Bind to the Tailscale IP so
// Tashnet is only reachable through the encrypted tailnet.
func (c *Controller) Start(ctx context.Context, cfg config.Config, bindIP string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateKey(cfg.Tashnet.Key); err != nil {
		return err
	}
	port := cfg.Tashnet.Port
	if port <= 0 {
		port = DefaultPort
	}
	if strings.TrimSpace(bindIP) == "" {
		bindIP = "127.0.0.1"
	}

	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.running {
		return errors.New("tashnet agent is already running")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(bindIP, strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("listen on %s:%d: %w", bindIP, port, err)
	}
	srv := &http.Server{
		Handler:           c.routes(cfg),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	done := make(chan struct{})
	c.server = srv
	c.listener = ln
	c.serveDone = done
	c.addr = ln.Addr().String()
	c.started = time.Now()
	c.running = true

	// Prime and periodically refresh the peer-facing stats snapshot in the
	// background so /v1/stats answers immediately even when a full system
	// collection is slow on a busy host.
	c.statsMu.Lock()
	c.statsSeq++
	statsSeq := c.statsSeq
	c.stats = nil
	c.statsReady = make(chan struct{})
	c.statsMu.Unlock()

	go func() {
		serveErr := srv.Serve(ln)
		close(done)
		c.runMu.Lock()
		if c.server == srv {
			c.running = false
			c.server = nil
			c.listener = nil
			c.addr = ""
			c.serveDone = nil
		}
		c.runMu.Unlock()
		_ = serveErr
	}()
	go c.refreshStatsLoop(ctx, cfg, done, statsSeq)
	// Canceling the context passed to Start performs a graceful shutdown.
	go func() {
		select {
		case <-ctx.Done():
			sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := srv.Shutdown(sctx); err != nil {
				_ = srv.Close()
			}
			<-done
		case <-done:
		}
	}()
	return nil
}

// Stop gracefully shuts the agent down and waits until the serve loop exits.
func (c *Controller) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c.runMu.Lock()
	srv := c.server
	done := c.serveDone
	if srv == nil || done == nil {
		c.running = false
		c.server = nil
		c.listener = nil
		c.serveDone = nil
		c.addr = ""
		c.runMu.Unlock()
		return nil
	}
	c.runMu.Unlock()

	sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := srv.Shutdown(sctx)
	if err != nil {
		_ = srv.Close()
	}
	<-done

	c.runMu.Lock()
	if c.server == srv {
		c.running = false
		c.server = nil
		c.listener = nil
		c.serveDone = nil
		c.addr = ""
	}
	c.runMu.Unlock()
	return err
}

func (c *Controller) Running() bool {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	return c.running
}

func (c *Controller) Addr() string {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	return c.addr
}

// Started returns when the agent was last started.
func (c *Controller) Started() time.Time {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	return c.started
}

func (c *Controller) Messages() []Message {
	c.msgMu.Lock()
	defer c.msgMu.Unlock()
	out := make([]Message, len(c.messages))
	copy(out, c.messages)
	return out
}

// AddMessage appends a message to the local feed (used for outgoing notes).
func (c *Controller) AddMessage(m Message) {
	c.msgMu.Lock()
	defer c.msgMu.Unlock()
	c.appendLocked(m)
}

func (c *Controller) appendLocked(m Message) {
	if m.ID == "" {
		m.ID = NewMessageID()
	}
	if m.At.IsZero() {
		m.At = time.Now().UTC()
	}
	c.messages = append(c.messages, m)
	if len(c.messages) > maxMessages {
		c.messages = append([]Message(nil), c.messages[len(c.messages)-maxMessages:]...)
	}
}

// buildPeerStats assembles the peer-facing stats snapshot. quick skips the
// slower disk/swap/load/network probes for use as a last-resort fallback.
func buildPeerStats(ctx context.Context, cfg config.Config, quick bool) Stats {
	var info sysinfo.Info
	if quick {
		info = sysinfo.CollectQuick(ctx)
	} else {
		info = sysinfo.CollectPeer(ctx)
	}
	stats := Stats{
		Uptime:        info.Uptime,
		CPUPercent:    info.CPUPercent,
		CPUCores:      info.CPUCores,
		CPUModel:      info.CPUModel,
		Procs:         info.Procs,
		MemPercent:    info.MemPercent,
		MemUsed:       info.MemUsed,
		MemTotal:      info.MemTotal,
		SwapUsed:      info.SwapUsed,
		SwapTotal:     info.SwapTotal,
		Load1:         info.Load1,
		Load5:         info.Load5,
		Load15:        info.Load15,
		LoadSupported: info.LoadSupported,
		NetRx:         info.NetRx,
		NetTx:         info.NetTx,
	}
	for _, d := range info.Disks {
		stats.Disks = append(stats.Disks, DiskUsage{Mount: d.Mount, Used: d.Used, Total: d.Total, Percent: d.Percent})
	}
	if cfg.Modules.NAS {
		if cfg.NAS.Enabled {
			if nas, err := LocalNASInfo(cfg); err == nil {
				stats.NAS = &nas
			}
		} else {
			// Disabled NAS needs no directory walk or folder creation; peers
			// still see that the module exists and is switched off.
			quota := cfg.NAS.QuotaBytes
			if quota <= 0 {
				quota = config.DefaultNASQuotaBytes
			}
			stats.NAS = &NASInfo{Enabled: false, QuotaBytes: quota, FreeBytes: quota}
		}
	}
	return stats
}

func (c *Controller) refreshStats(ctx context.Context, cfg config.Config, seq uint64) {
	st := buildPeerStats(ctx, cfg, false)
	if ctx.Err() != nil {
		return
	}
	c.statsMu.Lock()
	if c.statsSeq == seq {
		c.stats = &st
		if c.statsReady != nil {
			select {
			case <-c.statsReady:
			default:
				close(c.statsReady)
			}
		}
	}
	c.statsMu.Unlock()
}

func (c *Controller) refreshStatsLoop(ctx context.Context, cfg config.Config, done <-chan struct{}, seq uint64) {
	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-done:
			cancel()
		case <-loopCtx.Done():
		}
	}()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	c.refreshStats(loopCtx, cfg, seq)
	for {
		select {
		case <-loopCtx.Done():
			return
		case <-ticker.C:
			c.refreshStats(loopCtx, cfg, seq)
		}
	}
}

// statsFor serves the cached snapshot when available, briefly waits for the
// first background collection, and falls back to a fast best-effort snapshot
// so stats requests stay bounded even on a loaded host.
func (c *Controller) statsFor(ctx context.Context, hello Hello, cfg config.Config) Stats {
	c.statsMu.RLock()
	st := c.stats
	ready := c.statsReady
	c.statsMu.RUnlock()
	use := func(s *Stats) Stats {
		out := *s
		out.Hello = hello
		return out
	}
	if st != nil {
		return use(st)
	}
	if ready != nil {
		timer := time.NewTimer(700 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ready:
		case <-timer.C:
		case <-ctx.Done():
		}
		c.statsMu.RLock()
		st = c.stats
		c.statsMu.RUnlock()
		if st != nil {
			return use(st)
		}
	}
	out := buildPeerStats(ctx, cfg, true)
	out.Hello = hello
	return out
}

func (c *Controller) routes(cfg config.Config) http.Handler {
	mux := http.NewServeMux()
	token := AuthToken(cfg.Tashnet.Key)
	hostname := platform.Hostname()

	hello := func() Hello {
		h := Hello{
			Protocol:  Protocol,
			App:       AppID,
			Version:   version.Version,
			AgentID:   cfg.Tashnet.AgentID,
			NetworkID: NetworkID(cfg.Tashnet.Key),
			Name:      cfg.Tashnet.Name,
			Hostname:  hostname,
			OS:        runtime.GOOS,
			Arch:      platform.ArchLabel(),
			Port:      cfg.Tashnet.Port,
			SSH:       cfg.Tashnet.AllowSSH,
			Time:      time.Now().UTC(),
		}
		if !cfg.Tashnet.HideLocation {
			if loc, ok := cfg.FindLocation(hostname, cfg.Tashnet.Name); ok {
				l := loc
				h.Location = &l
			}
		}
		return h
	}

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})

	mux.HandleFunc("/v1/hello", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		writeJSON(w, http.StatusOK, hello())
	})

	mux.HandleFunc("/v1/stats", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		if !authorized(r, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		writeJSON(w, http.StatusOK, c.statsFor(r.Context(), hello(), cfg))
	})

	mux.HandleFunc("/v1/ping", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		if !authorized(r, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		writeJSON(w, http.StatusOK, PingResponse{Time: time.Now().UTC()})
	})

	mux.HandleFunc("/v1/ssh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		if !authorized(r, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if !cfg.Tashnet.AllowSSH {
			writeError(w, http.StatusForbidden, "SSH access is disabled on this device")
			return
		}
		clearDeadline := touchReadDeadline(w, agentBodyIdleTimeout)
		defer clearDeadline()
		body := withDeadlineBody(w, r, agentBodyIdleTimeout)
		defer body.Close()
		var req SSHRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, body, 64<<10)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		command := strings.TrimSpace(req.Command)
		if command == "" {
			writeError(w, http.StatusBadRequest, "command is empty")
			return
		}
		if len(command) > 8192 {
			writeError(w, http.StatusBadRequest, "command is too long")
			return
		}
		timeout := req.Timeout
		if timeout <= 0 {
			timeout = 30
		}
		if timeout > 120 {
			timeout = 120
		}
		start := time.Now()
		out, errOut, code := runRemoteCommand(r.Context(), command, time.Duration(timeout)*time.Second)
		writeJSON(w, http.StatusOK, SSHResponse{
			Stdout:   out,
			Stderr:   errOut,
			ExitCode: code,
			Duration: time.Since(start).Milliseconds(),
		})
	})

	mux.HandleFunc("/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		if !authorized(r, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		writeJSON(w, http.StatusOK, c.Messages())
	})

	mux.HandleFunc("/v1/msg", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		if !authorized(r, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		clearDeadline := touchReadDeadline(w, agentBodyIdleTimeout)
		defer clearDeadline()
		body := withDeadlineBody(w, r, agentBodyIdleTimeout)
		defer body.Close()
		var req SendMessageRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, body, 64<<10)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		text := cleanText(req.Text, maxMessageRunes)
		if text == "" {
			writeError(w, http.StatusBadRequest, "message text is empty")
			return
		}
		from := cleanText(req.From, 64)
		if from == "" {
			from = cfg.Tashnet.Name
		}
		msg := Message{
			ID:     NewMessageID(),
			From:   from,
			FromID: cleanText(req.FromID, 64),
			Text:   text,
			At:     time.Now().UTC(),
		}
		c.msgMu.Lock()
		c.appendLocked(msg)
		c.msgMu.Unlock()
		writeJSON(w, http.StatusCreated, msg)
	})

	mux.HandleFunc("/v1/files/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			methodNotAllowed(w, http.MethodPut)
			return
		}
		if !authorized(r, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/v1/files/")
		if unescaped, err := url.PathUnescape(name); err == nil {
			name = unescaped
		}
		if strings.TrimSpace(name) == "" {
			writeError(w, http.StatusBadRequest, "missing file name")
			return
		}
		inbox := cfg.InboxDir()
		if err := os.MkdirAll(inbox, 0o700); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot create inbox")
			return
		}
		clearDeadline := touchReadDeadline(w, agentBodyIdleTimeout)
		defer clearDeadline()
		rawBody := withDeadlineBody(w, r, agentBodyIdleTimeout)
		defer rawBody.Close()
		body := http.MaxBytesReader(w, rawBody, maxUploadBytes)
		final, path, f, err := createInboxFile(inbox, platform.SafeName(name))
		if err != nil {
			// Drain nothing; return a clean error without creating a file.
			writeError(w, http.StatusInternalServerError, "cannot create inbox file")
			return
		}
		n, copyErr := io.Copy(f, body)
		closeErr := f.Close()
		if copyErr != nil || closeErr != nil {
			_ = nasRemove(path)
			var maxErr *http.MaxBytesError
			if errors.As(copyErr, &maxErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "file is too large")
				return
			}
			writeError(w, http.StatusInternalServerError, "upload failed")
			return
		}
		writeJSON(w, http.StatusCreated, FileResponse{Name: final, Bytes: n})
	})

	mux.HandleFunc("/v1/nas/", c.handleNAS(cfg, token))

	return mux
}

// maxSSHOutput caps each captured stream from a remote command. Output beyond
// the cap is discarded so a chatty command cannot exhaust memory.
const maxSSHOutput = 64 << 10

type cappedBuffer struct {
	buf []byte
	max int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.max - len(c.buf); room > 0 {
		if len(p) > room {
			c.buf = append(c.buf, p[:room]...)
			if len(c.buf) >= c.max {
				c.buf = append(c.buf, []byte("\n… output truncated")...)
			}
		} else {
			c.buf = append(c.buf, p...)
		}
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string { return string(c.buf) }

// runRemoteCommand executes a shell command for an authenticated, opted-in
// Tashnet peer. It never inherits stdin and always returns within timeout.
func runRemoteCommand(parent context.Context, command string, timeout time.Duration) (string, string, int) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd.exe"
		}
		cmd = exec.CommandContext(ctx, shell, "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", command)
	}
	stdout := &cappedBuffer{max: maxSSHOutput}
	stderr := &cappedBuffer{max: maxSSHOutput}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = nil
	configureCommand(cmd)
	if err := cmd.Start(); err != nil {
		return "", err.Error(), 127
	}
	err := cmd.Wait()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = 1
			if stderr.String() == "" {
				stderr = &cappedBuffer{buf: []byte(err.Error()), max: maxSSHOutput}
			}
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		code = 124
		if stderr.String() == "" {
			stderr = &cappedBuffer{buf: []byte("command timed out"), max: maxSSHOutput}
		}
	}
	return stdout.String(), stderr.String(), code
}

func configureCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = 2 * time.Second
}

// createInboxFile atomically allocates a unique inbox file and returns the
// already-open O_EXCL handle. Collisions with concurrent uploads are retried
// instead of failing after a check-then-open race.
func createInboxFile(inbox, safe string) (string, string, *os.File, error) {
	base := time.Now().UTC().Format("20060102-150405")
	for i := 0; i < 16; i++ {
		final := base + "-" + randomSuffix() + "-" + safe
		path := filepath.Join(inbox, final)
		f, err := inboxOpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			return final, path, f, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return "", "", nil, err
	}
	return "", "", nil, errors.New("cannot allocate inbox file name")
}

func randomSuffix() string {
	b := make([]byte, 2)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}

func authorized(r *http.Request, token string) bool {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(h[len(prefix):]), []byte(token)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

// cleanText removes control characters (except newline and tab) and limits
// the number of runes.
func cleanText(s string, maxRunes int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r':
			// normalize CRLF to LF
			b.WriteRune('\n')
		case r < 0x20 || r == 0x7f:
			// drop
		default:
			b.WriteRune(r)
		}
	}
	out := []rune(strings.TrimSpace(b.String()))
	if maxRunes > 0 && len(out) > maxRunes {
		out = out[:maxRunes]
	}
	return string(out)
}
