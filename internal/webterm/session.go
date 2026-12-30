package webterm

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/aymanbagabas/go-pty"

	"tash.dev/tash/internal/platform"
)

// Session is the PTY side of a browser terminal connection.
type Session interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
}

type ptySession struct {
	pty  pty.Pty
	cmd  *pty.Cmd
	once sync.Once
}

func defaultNewSession(cols, rows int) (Session, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	p, err := pty.New()
	if err != nil {
		return nil, fmt.Errorf("open pty: %w", err)
	}
	_ = p.Resize(cols, rows)

	shell, args := shellCommand()
	cmd := p.Command(shell, args...)
	cmd.Dir = platform.HomeDir()
	cmd.Env = sessionEnv(os.Environ())
	if err := cmd.Start(); err != nil {
		_ = p.Close()
		return nil, fmt.Errorf("start shell %q: %w", shell, err)
	}
	s := &ptySession{pty: p, cmd: cmd}
	// Reap the child and release the PTY when the shell exits on its own.
	go func() {
		_ = cmd.Wait()
		_ = s.Close()
	}()
	return s, nil
}

// shellCommand returns the user's interactive shell. On Unix SHELL is honored;
// on Windows ComSpec (cmd.exe) is the portable default. Arguments are omitted
// so the shell runs interactively on the PTY.
func shellCommand() (string, []string) {
	if runtime.GOOS == "windows" {
		shell := strings.TrimSpace(os.Getenv("ComSpec"))
		if shell == "" {
			shell = "cmd.exe"
		}
		return shell, nil
	}
	shell := strings.TrimSpace(os.Getenv("SHELL"))
	if shell == "" {
		shell = "/bin/sh"
	}
	return shell, nil
}

func sessionEnv(env []string) []string {
	env = setEnv(env, "TERM", "xterm-256color")
	env = setEnv(env, "COLORTERM", "truecolor")
	if os.Getenv("LANG") == "" && os.Getenv("LC_ALL") == "" {
		env = append(env, "LANG=C.UTF-8")
	}
	return env
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := env[:0]
	for _, kv := range env {
		if len(kv) >= len(prefix) && strings.EqualFold(kv[:len(prefix)], prefix) {
			continue
		}
		out = append(out, kv)
	}
	return append(out, prefix+value)
}

func (s *ptySession) Read(b []byte) (int, error)  { return s.pty.Read(b) }
func (s *ptySession) Write(b []byte) (int, error) { return s.pty.Write(b) }

func (s *ptySession) Resize(cols, rows int) error {
	if cols < 1 || rows < 1 || cols > 1000 || rows > 1000 {
		return fmt.Errorf("invalid terminal size %dx%d", cols, rows)
	}
	return s.pty.Resize(cols, rows)
}

func (s *ptySession) Close() error {
	s.once.Do(func() {
		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		if s.pty != nil {
			_ = s.pty.Close()
		}
	})
	return nil
}
