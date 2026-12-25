// Package execx wraps os/exec with timeouts, output caps and the platform
// console-window behavior Tash wants.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"tash.dev/tash/internal/platform"
)

const defaultLimit = 256 * 1024

// Result is the outcome of a captured command.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Err      error
	TimedOut bool
	Duration time.Duration
}

// OK reports a clean exit.
func (r Result) OK() bool { return r.Err == nil }

// Output combines stdout and stderr for display.
func (r Result) Output() string {
	out := strings.TrimRight(r.Stdout, "\r\n")
	errs := strings.TrimRight(r.Stderr, "\r\n")
	switch {
	case out != "" && errs != "":
		return out + "\n" + errs
	case out != "":
		return out
	case errs != "":
		return errs
	default:
		return ""
	}
}

// Summary is a one-line description of a failure.
func (r Result) Summary() string {
	if r.Err == nil {
		return "ok"
	}
	if r.TimedOut {
		return fmt.Sprintf("timed out after %s", r.Duration.Round(time.Millisecond))
	}
	if s := strings.TrimSpace(r.Stderr); s != "" {
		return firstLine(s)
	}
	return r.Err.Error()
}

// Tail returns the last n lines of combined output.
func (r Result) Tail(n int) string {
	lines := strings.Split(strings.TrimRight(r.Output(), "\r\n"), "\n")
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	remaining := w.limit - w.buf.Len()
	if remaining <= 0 {
		w.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = w.buf.Write(p[:remaining])
		w.truncated = true
		return len(p), nil
	}
	_, _ = w.buf.Write(p)
	return len(p), nil
}

func (w *limitedBuffer) String() string {
	s := w.buf.String()
	if w.truncated {
		s += "\n… output truncated"
	}
	return s
}

// Options customizes a captured command.
type Options struct {
	Timeout    time.Duration
	Dir        string
	Env        []string // appended to the current environment unless ReplaceEnv is set
	ReplaceEnv bool     // use Env as the complete child environment
	Stdin      []byte
}

// RunOpts executes a command with full control over timeout, working
// directory, environment and stdin. Cancellation (including timeouts) kills
// the launched process and, where the platform supports it, its child process
// tree: a process group on Unix and a taskkill /T tree on Windows.
func RunOpts(ctx context.Context, opts Options, name string, args ...string) Result {
	start := time.Now()
	if name == "" {
		return Result{Err: errors.New("empty command"), ExitCode: -1}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	configureProcessTree(cmd)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if opts.ReplaceEnv {
		cmd.Env = append([]string(nil), opts.Env...)
	} else {
		cmd.Env = append(os.Environ(), opts.Env...)
	}
	if opts.Stdin != nil {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}
	cmd.WaitDelay = 2 * time.Second

	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = defaultLimit, defaultLimit
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Err:      err,
		Duration: time.Since(start),
	}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	} else {
		res.ExitCode = -1
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		res.TimedOut = true
	}
	if err != nil && res.ExitCode == 0 {
		res.ExitCode = -1
	}
	return res
}

// Run executes a command and captures its output.
func Run(ctx context.Context, timeout time.Duration, name string, args ...string) Result {
	return RunOpts(ctx, Options{Timeout: timeout}, name, args...)
}

// RunInput executes a command with extra environment variables and stdin.
func RunInput(ctx context.Context, timeout time.Duration, dir string, env []string, stdin []byte, name string, args ...string) Result {
	return RunOpts(ctx, Options{Timeout: timeout, Dir: dir, Env: env, Stdin: stdin}, name, args...)
}

// RunShell executes a command line through the platform shell.
func RunShell(ctx context.Context, timeout time.Duration, line string) Result {
	name, args := platform.ShellCommand(line)
	return Run(ctx, timeout, name, args...)
}

// RunInteractive attaches the current terminal so installers, sudo prompts
// and package managers behave normally.
func RunInteractive(ctx context.Context, name string, args ...string) error {
	if name == "" {
		return errors.New("empty command")
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	return cmd.Run()
}

// RunShellInteractive is RunShell with terminal passthrough.
func RunShellInteractive(ctx context.Context, line string) error {
	name, args := platform.ShellCommand(line)
	return RunInteractive(ctx, name, args...)
}

// LookPath resolves an executable using PATH and common install locations.
func LookPath(candidates ...string) string { return platform.Which(candidates...) }

// Version is a tiny helper that returns the first line of `name --version`.
func Version(ctx context.Context, name string, args ...string) string {
	res := Run(ctx, 3*time.Second, name, args...)
	if !res.OK() {
		return ""
	}
	return strings.TrimSpace(firstLine(res.Output()))
}
