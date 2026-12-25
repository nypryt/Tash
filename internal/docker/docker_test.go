package docker

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tash.dev/tash/internal/execx"
)

func withDockerSeams(t *testing.T,
	find func() string,
	run func(context.Context, time.Duration, string, ...string) execx.Result,
	which func(...string) string,
) {
	t.Helper()
	oldFind, oldRun, oldWhich := findBinary, runCommand, whichBinary
	findBinary, runCommand, whichBinary = find, run, which
	t.Cleanup(func() { findBinary, runCommand, whichBinary = oldFind, oldRun, oldWhich })
}

func TestCollectMissingBinaryAndDaemonPermissionError(t *testing.T) {
	withDockerSeams(t, func() string { return "" }, func(context.Context, time.Duration, string, ...string) execx.Result {
		t.Error("docker command ran without a binary")
		return execx.Result{}
	}, func(...string) string { return "" })
	st := Collect(context.Background(), time.Second)
	if st.Installed || st.Daemon || !strings.Contains(st.Err, "not installed") {
		t.Fatalf("missing docker status = %+v", st)
	}
	if st.Hint() == "" || !strings.Contains(st.Hint(), "not installed") {
		t.Errorf("missing docker hint = %q", st.Hint())
	}

	withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
		return execx.Result{
			Stderr:   "permission denied while trying to connect to the Docker daemon socket",
			Err:      errors.New("exit status 1"),
			ExitCode: 1,
		}
	}, func(...string) string { return "" })
	st = Collect(context.Background(), time.Second)
	if !st.Installed || st.Daemon || !strings.Contains(st.Err, "permission denied") {
		t.Fatalf("daemon permission failure = %+v", st)
	}
	if st.Hint() == "" {
		t.Error("daemon-down hint should not be empty")
	}
}

func TestCollectDaemonTimeout(t *testing.T) {
	withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
		return execx.Result{Err: context.DeadlineExceeded, TimedOut: true, Duration: 3 * time.Second, ExitCode: -1}
	}, func(...string) string { return "" })
	start := time.Now()
	st := Collect(context.Background(), 50*time.Millisecond)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout Collect blocked for %s", elapsed)
	}
	if !st.Installed || st.Daemon || !strings.Contains(st.Err, "timed out") {
		t.Fatalf("timed out docker status = %+v", st)
	}
}

func TestCollectRunsConcurrentlyAndParsesMalformedOutput(t *testing.T) {
	var active, peak int32
	track := func() func() {
		cur := atomic.AddInt32(&active, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if cur <= old || atomic.CompareAndSwapInt32(&peak, old, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		return func() { atomic.AddInt32(&active, -1) }
	}
	withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
		if name != "docker" {
			return execx.Result{Err: errors.New("unexpected binary " + name), ExitCode: -1}
		}
		cmd := strings.Join(args, " ")
		done := track()
		defer done()
		switch cmd {
		case "version --format {{.Server.Version}}":
			return execx.Result{Stdout: "27.1.2\n"}
		case "ps -a --format {{json .}}":
			return execx.Result{Stdout: strings.Join([]string{
				`{"ID":"c1","Names":"/web","Image":"nginx:latest","State":"running","Status":"Up 2 hours","Ports":"8080->80","Labels":"com.docker.compose.project=shop,com.docker.compose.service=web,tash.managed=true,tash.app=shop"}`,
				`not json at all`,
				`{"ID":"c2","Names":"/worker","Image":"worker:1","State":"exited","Status":"Exited (0)","Labels":"com.docker.compose.project=shop,com.docker.compose.service=worker"}`,
			}, "\n") + "\n"}
		case "images --format {{json .}}":
			return execx.Result{Stdout: "{bad\n" + `{"ID":"i1","Repository":"nginx","Tag":"latest","Size":"187MB","CreatedSince":"2 days ago","Containers":"Up 2 hours"}` + "\n"}
		case "context show":
			return execx.Result{Stdout: "desktop-linux\n"}
		case "compose version --short":
			return execx.Result{Stdout: "2.29.0\n"}
		case "compose ls --format json":
			return execx.Result{Stdout: `[{"Name":"tash-shop","Status":"running(2)","ConfigFiles":"/stacks/shop/compose.yaml"},{"Name":"other","Status":"exited"}]`}
		default:
			return execx.Result{Err: errors.New("unexpected command " + cmd), ExitCode: -1}
		}
	}, func(...string) string { return "" })

	st := Collect(context.Background(), 3*time.Second)
	if !st.Installed || !st.Daemon || st.Version != "27.1.2" || !st.Compose || st.ComposeVersion != "2.29.0" || st.ComposeMode != "plugin" {
		t.Fatalf("collect status = %+v", st)
	}
	if st.Context != "desktop-linux" {
		t.Errorf("context = %q", st.Context)
	}
	if len(st.Containers) != 2 || st.Containers[0].Name != "web" || !st.Containers[0].Running || !st.Containers[0].Managed || st.Containers[0].Project != "shop" {
		t.Errorf("containers = %+v", st.Containers)
	}
	if st.RunningCount() != 1 {
		t.Errorf("RunningCount = %d, want 1", st.RunningCount())
	}
	if len(st.Images) != 1 || st.Images[0].Repository != "nginx" || st.Images[0].Created != "2 days ago" {
		t.Errorf("images = %+v", st.Images)
	}
	if len(st.Stacks) != 2 || st.Stacks[0].Name != "other" || st.Stacks[1].Name != "tash-shop" || !st.Stacks[1].Managed {
		t.Errorf("stacks = %+v", st.Stacks)
	}
	if atomic.LoadInt32(&peak) < 2 {
		t.Errorf("collectors did not run concurrently: peak active = %d", peak)
	}
	if st.Hint() != "" {
		t.Errorf("healthy docker hint = %q, want empty", st.Hint())
	}
}

func TestCollectComposeStandaloneAndFallbackErrors(t *testing.T) {
	t.Run("standalone fallback", func(t *testing.T) {
		withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
			if name == "docker" && len(args) > 0 && args[0] == "compose" {
				return execx.Result{Stderr: "unknown command: docker compose", Err: errors.New("exit status 1"), ExitCode: 1}
			}
			if name == "/opt/docker-compose" && strings.Join(args, " ") == "version --short" {
				return execx.Result{Stdout: "1.29.2\n"}
			}
			return execx.Result{Err: errors.New("unexpected"), ExitCode: -1}
		}, func(candidates ...string) string {
			for _, c := range candidates {
				if c == "docker-compose" {
					return "/opt/docker-compose"
				}
			}
			return ""
		})
		bin, prefix, ver, mode, ok := ComposeCommand(context.Background(), "docker")
		if !ok || bin != "/opt/docker-compose" || prefix != nil || ver != "1.29.2" || mode != "standalone" {
			t.Fatalf("standalone ComposeCommand = (%q, %v, %q, %q, %v)", bin, prefix, ver, mode, ok)
		}
	})

	t.Run("compose unavailable", func(t *testing.T) {
		withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
			return execx.Result{Err: errors.New("no compose"), ExitCode: 1}
		}, func(...string) string { return "" })
		bin, prefix, _, _, ok := ComposeCommand(context.Background(), "")
		if ok || bin != "docker" || prefix != nil {
			t.Fatalf("missing ComposeCommand = (%q, %v, %v)", bin, prefix, ok)
		}
	})

	t.Run("compose ls failure derives stacks", func(t *testing.T) {
		withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
			cmd := strings.Join(args, " ")
			switch cmd {
			case "version --format {{.Server.Version}}":
				return execx.Result{Stdout: "26.0.0"}
			case "ps -a --format {{json .}}":
				return execx.Result{Stdout: `{"ID":"a","Names":"/api","State":"running","Labels":"com.docker.compose.project=shop,com.docker.compose.service=api"}` + "\n" +
					`{"ID":"b","Names":"/db","State":"exited","Labels":"com.docker.compose.project=shop,com.docker.compose.service=db"}`}
			case "images --format {{json .}}":
				return execx.Result{Err: errors.New("permission denied"), ExitCode: 1}
			case "context show":
				return execx.Result{Err: errors.New("no context"), ExitCode: 1}
			case "compose version --short":
				return execx.Result{Stdout: "2.20.0"}
			case "compose ls --format json":
				return execx.Result{Stdout: "not json"}
			}
			return execx.Result{Err: errors.New("unexpected " + cmd), ExitCode: 1}
		}, func(...string) string { return "" })
		st := Collect(context.Background(), time.Second)
		if !st.Daemon || !st.Compose || st.ComposeMode != "plugin" || len(st.Images) != 0 {
			t.Fatalf("collect = %+v", st)
		}
		if len(st.Stacks) != 1 || st.Stacks[0].Name != "shop" || st.Stacks[0].Running != 1 || st.Stacks[0].Total != 2 {
			t.Fatalf("derived stacks = %+v", st.Stacks)
		}
	})
}

func TestParseHelpers(t *testing.T) {
	cs := parseContainers("bad\n" + `{"ID":"1","Names":"/b","State":"Running","Labels":"tash.managed=true,tash.app=x"}` + "\n" + `{"ID":"2","Names":"a","State":"paused"}`)
	if len(cs) != 2 || cs[0].Name != "b" || !cs[0].Running || !cs[0].Managed || cs[0].App != "x" || cs[1].Running {
		t.Fatalf("parseContainers = %+v", cs)
	}
	imgs := parseImages("bad\n" + `{"ID":"i","Repository":"repo","Tag":"v1","Size":"10MB","CreatedSince":"today"}`)
	if len(imgs) != 1 || imgs[0].Created != "today" {
		t.Fatalf("parseImages = %+v", imgs)
	}
	if got := parseStacks("{bad"); len(got) != 0 {
		t.Errorf("parseStacks(malformed) = %+v", got)
	}
	if got := parseStacks(`[{"Name":"z","Status":"up"},{"Name":"a","Status":"down","ConfigFiles":"x"}]`); len(got) != 2 || got[0].Name != "a" || got[1].Name != "z" {
		t.Errorf("parseStacks sorted = %+v", got)
	}
	derived := deriveStacks(cs)
	if len(derived) != 0 {
		t.Errorf("deriveStacks(no project labels) = %+v", derived)
	}
	derived = deriveStacks([]Container{
		{Project: "tash-shop", Running: true},
		{Project: "tash-shop", Running: false},
		{Project: "other", Running: false},
	})
	if len(derived) != 2 || derived[0].Name != "other" || derived[0].Status != "exited" || derived[1].Name != "tash-shop" || !derived[1].Managed || derived[1].Running != 1 || derived[1].Total != 2 {
		t.Errorf("deriveStacks = %+v", derived)
	}
}

func TestActionCommandsAndErrors(t *testing.T) {
	var got []string
	var timeouts []time.Duration
	fail := false
	withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
		got = append(got, name+" "+strings.Join(args, " "))
		timeouts = append(timeouts, d)
		if fail {
			return execx.Result{Stderr: "operation not permitted", Err: errors.New("exit status 1"), ExitCode: 1}
		}
		return execx.Result{Stdout: "ok"}
	}, func(...string) string { return "" })

	if res := Start(context.Background(), "c1"); !res.OK() {
		t.Fatal(res.Err)
	}
	_ = Stop(context.Background(), "c1")
	_ = Restart(context.Background(), "c1")
	_ = Remove(context.Background(), "c1")
	_ = RemoveImage(context.Background(), "i1")
	_ = Logs(context.Background(), "c1", 0)
	want := []string{
		"docker start c1",
		"docker stop c1",
		"docker restart c1",
		"docker rm -f c1",
		"docker rmi i1",
		"docker logs --tail 250 c1",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("commands = %v, want %v", got, want)
	}
	if len(timeouts) != len(want) || timeouts[0] != 60*time.Second || timeouts[3] != 45*time.Second || timeouts[5] != 12*time.Second {
		t.Fatalf("timeouts = %v", timeouts)
	}
	fail = true
	res := Start(context.Background(), "c1")
	if res.OK() || res.ExitCode != 1 || !strings.Contains(res.Summary(), "operation not permitted") {
		t.Fatalf("failed action result = %+v", res)
	}
}

func TestCollectConcurrentRefreshes(t *testing.T) {
	withDockerSeams(t, func() string { return "docker" }, func(ctx context.Context, d time.Duration, name string, args ...string) execx.Result {
		cmd := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(cmd, "version --format"):
			return execx.Result{Stdout: "27.0.0"}
		case strings.HasPrefix(cmd, "ps"):
			return execx.Result{Stdout: `{"ID":"1","Names":"/one","State":"running"}`}
		case strings.HasPrefix(cmd, "images"):
			return execx.Result{Stdout: ""}
		case strings.HasPrefix(cmd, "context"):
			return execx.Result{Stdout: "default"}
		case strings.HasPrefix(cmd, "compose"):
			return execx.Result{Err: errors.New("no compose"), ExitCode: 1}
		}
		return execx.Result{Err: errors.New("unexpected"), ExitCode: 1}
	}, func(...string) string { return "" })
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := Collect(context.Background(), time.Second)
			if !st.Daemon || len(st.Containers) != 1 || st.Containers[0].Name != "one" {
				t.Errorf("concurrent Collect = %+v", st)
			}
		}()
	}
	wg.Wait()
}
