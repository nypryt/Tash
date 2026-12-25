package execx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess is not a real test: it lets tests execute this test binary
// as a controllable child process.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("EXECX_HELPER_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "echo":
		fmt.Print("hello stdout")
		fmt.Fprint(os.Stderr, "hello stderr")
	case "env":
		fmt.Printf("VALUE=%s\nSECRET=%s\n", os.Getenv("EXECX_TEST_VALUE"), os.Getenv("EXECX_HOST_SECRET"))
	case "stdin":
		data, _ := os.ReadFile(os.DevNull) // keep imports simple; real read below
		_ = data
		buf := make([]byte, 4096)
		n, _ := os.Stdin.Read(buf)
		fmt.Print(string(buf[:n]))
	case "sleep":
		time.Sleep(30 * time.Second)
	case "exit":
		fmt.Fprint(os.Stderr, "boom-from-helper\nsecond line\n")
		os.Exit(7)
	case "big":
		fmt.Print(strings.Repeat("x", defaultLimit+5000))
	case "cwd":
		if err := os.WriteFile("out.txt", []byte("written"), 0o600); err != nil {
			fmt.Fprint(os.Stderr, err)
			os.Exit(3)
		}
	case "parent":
		marker := os.Getenv("EXECX_CHILD_MARKER")
		ready := os.Getenv("EXECX_READY_FILE")
		child := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
		child.Env = append(os.Environ(),
			"EXECX_HELPER_MODE=write-after",
			"EXECX_CHILD_MARKER="+marker,
			"EXECX_CHILD_DELAY_MS=2500",
		)
		if err := child.Start(); err != nil {
			fmt.Fprint(os.Stderr, err)
			os.Exit(4)
		}
		_ = os.WriteFile(ready, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		time.Sleep(30 * time.Second)
	case "write-after":
		delay, _ := strconv.Atoi(os.Getenv("EXECX_CHILD_DELAY_MS"))
		if delay <= 0 {
			delay = 500
		}
		time.Sleep(time.Duration(delay) * time.Millisecond)
		_ = os.WriteFile(os.Getenv("EXECX_CHILD_MARKER"), []byte("child survived"), 0o600)
	}
	os.Exit(0)
}

func helperArgs() []string { return []string{"-test.run=^TestHelperProcess$"} }

func TestRunOptsCapturesOutputAndStatus(t *testing.T) {
	res := RunOpts(context.Background(), Options{Env: []string{"EXECX_HELPER_MODE=echo"}}, os.Args[0], helperArgs()...)
	if !res.OK() || res.ExitCode != 0 {
		t.Fatalf("echo result = %+v", res)
	}
	if res.Stdout != "hello stdout" || res.Stderr != "hello stderr" {
		t.Errorf("stdout=%q stderr=%q", res.Stdout, res.Stderr)
	}
	if res.Duration <= 0 {
		t.Error("duration should be positive")
	}
	if !strings.Contains(res.Output(), "hello stdout") || !strings.Contains(res.Output(), "hello stderr") {
		t.Errorf("Output() = %q", res.Output())
	}

	failed := RunOpts(context.Background(), Options{Env: []string{"EXECX_HELPER_MODE=exit"}}, os.Args[0], helperArgs()...)
	if failed.OK() || failed.ExitCode != 7 {
		t.Fatalf("exit helper result = %+v", failed)
	}
	if got := failed.Summary(); got != "boom-from-helper" {
		t.Errorf("Summary() = %q", got)
	}
	if !strings.Contains(failed.Tail(1), "second line") {
		t.Errorf("Tail(1) = %q", failed.Tail(1))
	}

	empty := RunOpts(context.Background(), Options{}, "")
	if empty.OK() || empty.ExitCode != -1 || empty.Err == nil {
		t.Errorf("empty command result = %+v", empty)
	}
}

func TestRunOptsStdinDirAndOutputLimit(t *testing.T) {
	res := RunOpts(context.Background(), Options{
		Env:   []string{"EXECX_HELPER_MODE=stdin"},
		Stdin: []byte("piped-input"),
	}, os.Args[0], helperArgs()...)
	if !res.OK() || res.Stdout != "piped-input" {
		t.Fatalf("stdin result = %+v", res)
	}

	dir := t.TempDir()
	res = RunOpts(context.Background(), Options{
		Dir: dir,
		Env: []string{"EXECX_HELPER_MODE=cwd"},
	}, os.Args[0], helperArgs()...)
	if !res.OK() {
		t.Fatalf("cwd helper failed: %+v", res)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "out.txt")); err != nil || string(b) != "written" {
		t.Errorf("helper did not run in Dir: %q, %v", b, err)
	}

	big := RunOpts(context.Background(), Options{Env: []string{"EXECX_HELPER_MODE=big"}}, os.Args[0], helperArgs()...)
	if !big.OK() {
		t.Fatalf("big helper failed: %+v", big)
	}
	if !strings.Contains(big.Stdout, "output truncated") {
		t.Error("large output was not marked truncated")
	}
	if len(big.Stdout) > defaultLimit+64 {
		t.Errorf("captured stdout grew to %d bytes (limit %d)", len(big.Stdout), defaultLimit)
	}
}

func TestRunOptsEnvironmentReplaceAndInherit(t *testing.T) {
	t.Setenv("EXECX_HOST_SECRET", "top-secret")

	inherited := RunOpts(context.Background(), Options{
		Env: []string{"EXECX_HELPER_MODE=env", "EXECX_TEST_VALUE=inherited"},
	}, os.Args[0], helperArgs()...)
	if !inherited.OK() || !strings.Contains(inherited.Stdout, "VALUE=inherited") || !strings.Contains(inherited.Stdout, "SECRET=top-secret") {
		t.Fatalf("inherit env result = %+v", inherited)
	}

	replaced := RunOpts(context.Background(), Options{
		ReplaceEnv: true,
		Env:        []string{"EXECX_HELPER_MODE=env", "EXECX_TEST_VALUE=only"},
	}, os.Args[0], helperArgs()...)
	if !replaced.OK() {
		t.Fatalf("replace env helper failed: %+v", replaced)
	}
	if !strings.Contains(replaced.Stdout, "VALUE=only") {
		t.Errorf("child env missing explicit var: %q", replaced.Stdout)
	}
	if strings.Contains(replaced.Stdout, "top-secret") {
		t.Errorf("ReplaceEnv leaked the host environment: %q", replaced.Stdout)
	}
}

func TestRunOptsTimeoutKillsProcess(t *testing.T) {
	start := time.Now()
	res := RunOpts(context.Background(), Options{
		Timeout: 350 * time.Millisecond,
		Env:     []string{"EXECX_HELPER_MODE=sleep"},
	}, os.Args[0], helperArgs()...)
	elapsed := time.Since(start)
	if res.OK() || !res.TimedOut {
		t.Fatalf("expected timeout, got %+v", res)
	}
	if elapsed > 6*time.Second {
		t.Errorf("timeout took too long: %s", elapsed)
	}
	if res.Summary() == "" || strings.Contains(res.Summary(), "timed out") == false {
		t.Errorf("timeout summary = %q", res.Summary())
	}
}

func TestRunOptsTimeoutKillsChildProcessTree(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "child-marker.txt")
	ready := filepath.Join(dir, "ready.txt")
	start := time.Now()
	res := RunOpts(context.Background(), Options{
		Timeout: 1200 * time.Millisecond,
		Env: []string{
			"EXECX_HELPER_MODE=parent",
			"EXECX_CHILD_MARKER=" + marker,
			"EXECX_READY_FILE=" + ready,
		},
	}, os.Args[0], helperArgs()...)
	if res.OK() || !res.TimedOut {
		t.Fatalf("expected timeout for parent process, got %+v", res)
	}
	if _, err := os.Stat(ready); err != nil {
		t.Fatalf("parent helper never started its child before timing out (%v); result: %+v", err, res)
	}
	// The grandchild would write the marker after 2.5s from launch. If the
	// tree was terminated on timeout it never gets there.
	time.Sleep(1800 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Errorf("child process survived the parent timeout (marker written after %.1fs)", time.Since(start).Seconds())
	}
}

func TestRunOptsCancelStopsProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	res := RunOpts(ctx, Options{Env: []string{"EXECX_HELPER_MODE=sleep"}}, os.Args[0], helperArgs()...)
	if res.OK() || res.TimedOut {
		t.Fatalf("manual cancellation should fail without TimedOut: %+v", res)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("cancellation was slow: %s", time.Since(start))
	}
}
