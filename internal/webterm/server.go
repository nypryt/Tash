package webterm

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsReadLimit  = 64 << 10
	wsPongWait   = 60 * time.Second
	wsPingPeriod = 25 * time.Second
	wsWriteWait  = 10 * time.Second
	maxResizeCol = 500
	maxResizeRow = 500
	authCookie   = "tash_webterm_token"
)

var errSessionWrite = errors.New("webterm: session write failed")

type wsOut struct {
	kind int
	data []byte
}

type wsIn struct {
	kind int
	data []byte
}

type sessionConn struct {
	conn *websocket.Conn
	sess Session
	done chan struct{}
	once sync.Once
}

func (c *sessionConn) shutdown() {
	c.once.Do(func() {
		close(c.done)
		if c.sess != nil {
			_ = c.sess.Close()
		}
		if c.conn != nil {
			_ = c.conn.Close()
		}
	})
}

// Server is a running WebTerm HTTP + WebSocket + PTY server.
type Server struct {
	opts     Options
	token    string
	ln       net.Listener
	httpSrv  *http.Server
	host     string
	port     int
	serveErr error
	done     chan struct{}

	mu          sync.Mutex
	sessions    map[*sessionConn]struct{}
	pending     int
	maxSessions int
	closed      bool
}

// Start resolves the listen address, binds the listener and begins serving in
// the background. Cancelling ctx stops the server. Call Close to stop it
// explicitly and cleanly.
func Start(ctx context.Context, opts Options) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	target, err := ResolveListenTarget(ctx, opts)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", target.Addr)
	if err != nil {
		return nil, fmt.Errorf("webterm: listen on %s: %w", target.Addr, err)
	}
	port := target.Port
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		port = tcp.Port
	}
	host := target.Host
	if isWildcardHost(host) {
		host = "127.0.0.1"
	}
	token := strings.TrimSpace(opts.Token)
	if token == "" {
		token, err = generateToken()
		if err != nil {
			_ = ln.Close()
			return nil, fmt.Errorf("webterm: generate token: %w", err)
		}
	}
	maxSessions := opts.MaxSessions
	if maxSessions <= 0 {
		maxSessions = DefaultMaxSessions
	}
	s := &Server{
		opts:        opts,
		token:       token,
		ln:          ln,
		host:        host,
		port:        port,
		done:        make(chan struct{}),
		sessions:    map[*sessionConn]struct{}{},
		maxSessions: maxSessions,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/ws", s.handleWS)
	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		err := s.httpSrv.Serve(ln)
		s.mu.Lock()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.serveErr = err
		}
		s.mu.Unlock()
		close(s.done)
	}()
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-s.done:
		}
	}()
	return s, nil
}

// DefaultMaxSessions is the concurrent terminal session cap.
const DefaultMaxSessions = 4

func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Token returns the per-start authentication token.
func (s *Server) Token() string { return s.token }

// Addr returns the listener's actual address (host:port).
func (s *Server) Addr() string { return s.ln.Addr().String() }

// Port returns the actual bound port.
func (s *Server) Port() int { return s.port }

// Host returns the host used in the printed URL.
func (s *Server) Host() string { return s.host }

// BaseURL returns the page URL without the token query.
func (s *Server) BaseURL() string {
	return "http://" + net.JoinHostPort(s.host, strconv.Itoa(s.port)) + "/"
}

// URL returns the tokenized URL to open in a browser on another device.
func (s *Server) URL() string {
	return s.BaseURL() + "?token=" + url.QueryEscape(s.token)
}

// Wait blocks until the server stops and returns any serve error.
func (s *Server) Wait() error {
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serveErr
}

// Close stops the HTTP listener, closes every active terminal session and
// waits briefly for the serving goroutine to exit.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		done := s.done
		s.mu.Unlock()
		<-done
		return nil
	}
	s.closed = true
	active := make([]*sessionConn, 0, len(s.sessions))
	for sc := range s.sessions {
		active = append(active, sc)
	}
	s.mu.Unlock()

	for _, sc := range active {
		sc.shutdown()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	err := s.httpSrv.Shutdown(ctx)
	cancel()
	if err != nil {
		_ = s.httpSrv.Close()
	}
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
	return err
}

func (s *Server) tokenOK(r *http.Request) bool {
	supplied := r.URL.Query().Get("token")
	if supplied == "" {
		if c, err := r.Cookie(authCookie); err == nil {
			supplied = c.Value
		}
	}
	if supplied == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(supplied), []byte(s.token)) == 1
}

func sameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true // non-browser client (CLI/test); browsers always send Origin
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Cache-Control", "no-store, max-age=0")
	h.Set("Pragma", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.tokenOK(r) {
		setSecurityHeaders(w)
		http.Error(w, "Forbidden: missing or invalid token", http.StatusForbidden)
		return
	}
	if r.URL.Query().Get("token") != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     authCookie,
			Value:    s.token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			Secure:   r.TLS != nil,
		})
	}
	setSecurityHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(pageHTML))
}

func (s *Server) acquireSlot() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	if len(s.sessions)+s.pending >= s.maxSessions {
		return false
	}
	s.pending++
	return true
}

func (s *Server) releasePending() {
	s.mu.Lock()
	if s.pending > 0 {
		s.pending--
	}
	s.mu.Unlock()
}

func (s *Server) registerSession(sc *sessionConn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending > 0 {
		s.pending--
	}
	if s.closed {
		return false
	}
	s.sessions[sc] = struct{}{}
	return true
}

func (s *Server) unregisterSession(sc *sessionConn) {
	s.mu.Lock()
	delete(s.sessions, sc)
	s.mu.Unlock()
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.tokenOK(r) {
		http.Error(w, "Forbidden: missing or invalid token", http.StatusForbidden)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "Forbidden: origin mismatch", http.StatusForbidden)
		return
	}
	if !s.acquireSlot() {
		http.Error(w, "Too many terminal sessions", http.StatusServiceUnavailable)
		return
	}
	slotHeld := true
	defer func() {
		if slotHeld {
			s.releasePending()
		}
	}()

	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     sameOrigin,
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	newSession := s.opts.NewSession
	if newSession == nil {
		newSession = defaultNewSession
	}
	sess, err := newSession(80, 24)
	if err != nil {
		_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
		_ = conn.WriteMessage(websocket.TextMessage, []byte("failed to start shell: "+err.Error()))
		_ = conn.Close()
		return
	}

	sc := &sessionConn{conn: conn, sess: sess, done: make(chan struct{})}
	if !s.registerSession(sc) {
		slotHeld = false // registerSession consumed the pending slot
		sc.shutdown()
		return
	}
	slotHeld = false
	defer func() {
		s.unregisterSession(sc)
		sc.shutdown()
	}()

	conn.SetReadLimit(wsReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})

	out := make(chan wsOut, 64)
	go writePump(conn, out, sc.done)

	ptyDone := make(chan struct{})
	go func() {
		defer close(ptyDone)
		buf := make([]byte, 32*1024)
		for {
			n, rerr := sess.Read(buf)
			if n > 0 {
				data := make([]byte, n)
				copy(data, buf[:n])
				select {
				case out <- wsOut{kind: websocket.BinaryMessage, data: data}:
				case <-sc.done:
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	clientMsgs := make(chan wsIn, 8)
	go func() {
		defer close(clientMsgs)
		for {
			mt, data, rerr := conn.ReadMessage()
			if rerr != nil {
				return
			}
			select {
			case clientMsgs <- wsIn{kind: mt, data: data}:
			case <-sc.done:
				return
			}
		}
	}()

	for {
		select {
		case <-ptyDone:
			return
		case <-sc.done:
			return
		case msg, ok := <-clientMsgs:
			if !ok {
				return
			}
			if err := handleClientMessage(sess, msg); err != nil {
				return
			}
		}
	}
}

func handleClientMessage(sess Session, msg wsIn) error {
	switch msg.kind {
	case websocket.BinaryMessage:
		if len(msg.data) == 0 {
			return nil
		}
		if len(msg.data) > wsReadLimit {
			return fmt.Errorf("webterm: input too large")
		}
		if _, err := sess.Write(msg.data); err != nil {
			return errSessionWrite
		}
		return nil
	case websocket.TextMessage:
		if len(msg.data) > wsReadLimit {
			return fmt.Errorf("webterm: control message too large")
		}
		var ctrl struct {
			Type string `json:"type"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
			Data string `json:"data"`
		}
		if err := json.Unmarshal(msg.data, &ctrl); err != nil {
			return nil
		}
		switch ctrl.Type {
		case "resize":
			if ctrl.Cols < 1 || ctrl.Rows < 1 {
				return nil
			}
			cols := ctrl.Cols
			if cols > maxResizeCol {
				cols = maxResizeCol
			}
			rows := ctrl.Rows
			if rows > maxResizeRow {
				rows = maxResizeRow
			}
			_ = sess.Resize(cols, rows)
		case "input":
			if ctrl.Data == "" || len(ctrl.Data) > wsReadLimit {
				return nil
			}
			if _, err := sess.Write([]byte(ctrl.Data)); err != nil {
				return errSessionWrite
			}
		}
		return nil
	}
	return nil
}

func writePump(conn *websocket.Conn, out <-chan wsOut, done <-chan struct{}) {
	ticker := time.NewTicker(wsPingPeriod)
	defer ticker.Stop()
	write := func(kind int, data []byte) bool {
		_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
		if err := conn.WriteMessage(kind, data); err != nil {
			_ = conn.Close()
			return false
		}
		return true
	}
	for {
		select {
		case <-done:
			return
		case m := <-out:
			if !write(m.kind, m.data) {
				return
			}
		case <-ticker.C:
			if !write(websocket.PingMessage, nil) {
				return
			}
		}
	}
}
