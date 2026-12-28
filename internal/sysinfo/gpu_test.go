package sysinfo

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tash.dev/tash/internal/execx"
)

type gpuTestCtxKey struct{}

// stubGPU snapshots every GPU seam and restores it when the test (or subtest)
// finishes. Tests must not run in parallel while using these seams.
func stubGPU(t *testing.T) {
	t.Helper()
	origGOOS := gpuGOOS
	origNvidiaPath := gpuNvidiaPath
	origExec := gpuExec
	origDRM := gpuLinuxDRM
	origGlob := gpuGlob
	origReadFile := gpuReadFile
	origWinProbe := gpuWindowsProbe
	t.Cleanup(func() {
		gpuGOOS = origGOOS
		gpuNvidiaPath = origNvidiaPath
		gpuExec = origExec
		gpuLinuxDRM = origDRM
		gpuGlob = origGlob
		gpuReadFile = origReadFile
		gpuWindowsProbe = origWinProbe
	})
}

func checkGPU(t *testing.T, got, want GPUInfo) {
	t.Helper()
	if got != want {
		t.Errorf("GPUInfo = %+v, want %+v", got, want)
	}
}

func writeDRMFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// addDRMCard creates <root>/<card>/device with the given files.
func addDRMCard(t *testing.T, root, card string, files map[string]string) string {
	t.Helper()
	dev := filepath.Join(root, card, "device")
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dev, err)
	}
	for name, content := range files {
		writeDRMFile(t, filepath.Join(dev, name), content)
	}
	return dev
}

func TestProbeNvidiaGPUSuccess(t *testing.T) {
	stubGPU(t)

	var gotCtx context.Context
	var gotTimeout time.Duration
	var gotName string
	var gotArgs []string
	calls := 0
	gpuNvidiaPath = func() string { return "nvidia-smi" }
	gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		calls++
		gotCtx = ctx
		gotTimeout = timeout
		gotName = name
		gotArgs = append([]string(nil), args...)
		return execx.Result{
			Stdout: "NVIDIA GeForce RTX 4090, 37.5, 2048, 24564, 62\n",
		}
	}

	ctx := context.WithValue(context.Background(), gpuTestCtxKey{}, "ctx-value")
	got, ok := probeNvidiaGPU(ctx)
	if !ok {
		t.Fatalf("probeNvidiaGPU() = (%+v, false), want ok", got)
	}
	want := GPUInfo{
		Available: true,
		Name:      "NVIDIA GeForce RTX 4090",
		Vendor:    "NVIDIA",
		Percent:   37.5,
		TempC:     62,
		MemUsed:   uint64(2048) * 1024 * 1024,
		MemTotal:  uint64(24564) * 1024 * 1024,
	}
	checkGPU(t, got, want)

	if calls != 1 {
		t.Errorf("exec calls = %d, want 1", calls)
	}
	if gotCtx == nil || gotCtx.Value(gpuTestCtxKey{}) != "ctx-value" {
		t.Errorf("exec context = %v, want caller context", gotCtx)
	}
	if gotTimeout != 1500*time.Millisecond {
		t.Errorf("exec timeout = %v, want 1500ms", gotTimeout)
	}
	if gotName != "nvidia-smi" {
		t.Errorf("exec name = %q, want %q", gotName, "nvidia-smi")
	}
	wantArgs := []string{
		"--query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu",
		"--format=csv,noheader,nounits",
	}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("exec args = %q, want %q", gotArgs, wantArgs)
	}
}

func TestProbeNvidiaGPUCases(t *testing.T) {
	mib := uint64(1024) * 1024
	cases := []struct {
		name     string
		bin      string
		res      execx.Result
		wantOK   bool
		want     GPUInfo
		wantExec int
	}{
		{
			name: "multiple valid GPUs uses first",
			bin:  "nvidia-smi",
			res: execx.Result{Stdout: "NVIDIA GeForce RTX 4080, 10, 1000, 16000\n" +
				"NVIDIA GeForce RTX 4090, 50, 2000, 24000\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA GeForce RTX 4080",
				Vendor:    "NVIDIA",
				Percent:   10,
				MemUsed:   1000 * mib,
				MemTotal:  16000 * mib,
			},
			wantExec: 1,
		},
		{
			name: "skips malformed and blank lines and uses first valid",
			bin:  "nvidia-smi",
			res: execx.Result{Stdout: "\n" +
				"garbage\n" +
				"not,enough\n" +
				"NVIDIA A, not-a-number, 1, 2\n" +
				"  NVIDIA GeForce RTX 3070 , 42 , 512 , 8192  \n" +
				"NVIDIA GeForce RTX 4090, 99, 1, 2\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA GeForce RTX 3070",
				Vendor:    "NVIDIA",
				Percent:   42,
				MemUsed:   512 * mib,
				MemTotal:  8192 * mib,
			},
			wantExec: 1,
		},
		{
			name:   "clamps high percent",
			bin:    "nvidia-smi",
			res:    execx.Result{Stdout: "NVIDIA H100, 150.5, 100, 200\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA H100",
				Vendor:    "NVIDIA",
				Percent:   100,
				MemUsed:   100 * mib,
				MemTotal:  200 * mib,
			},
			wantExec: 1,
		},
		{
			name:   "clamps low percent",
			bin:    "nvidia-smi",
			res:    execx.Result{Stdout: "NVIDIA H100, -12.5, 100, 200\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA H100",
				Vendor:    "NVIDIA",
				Percent:   0,
				MemUsed:   100 * mib,
				MemTotal:  200 * mib,
			},
			wantExec: 1,
		},
		{
			name:   "unknown memory metrics are zero",
			bin:    "nvidia-smi",
			res:    execx.Result{Stdout: "NVIDIA GeForce GTX 1080, 12.5, [N/A], [N/A]\r\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA GeForce GTX 1080",
				Vendor:    "NVIDIA",
				Percent:   12.5,
			},
			wantExec: 1,
		},
		{
			name:   "non-positive memory values are zero",
			bin:    "nvidia-smi",
			res:    execx.Result{Stdout: "NVIDIA GeForce GTX 1080, 5, 0, -1\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA GeForce GTX 1080",
				Vendor:    "NVIDIA",
				Percent:   5,
			},
			wantExec: 1,
		},
		{
			name:   "empty name falls back to NVIDIA GPU",
			bin:    "nvidia-smi",
			res:    execx.Result{Stdout: ", 5, 1, 2\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA GPU",
				Vendor:    "NVIDIA",
				Percent:   5,
				MemUsed:   1 * mib,
				MemTotal:  2 * mib,
			},
			wantExec: 1,
		},
		{
			name:   "unknown vendor name",
			bin:    "nvidia-smi",
			res:    execx.Result{Stdout: "Generic Compute Device, 20, 10, 20\n"},
			wantOK: true,
			want: GPUInfo{
				Available: true,
				Name:      "Generic Compute Device",
				Vendor:    "",
				Percent:   20,
				MemUsed:   10 * mib,
				MemTotal:  20 * mib,
			},
			wantExec: 1,
		},
		{
			name:     "unknown metrics only",
			bin:      "nvidia-smi",
			res:      execx.Result{Stdout: "NVIDIA GeForce RTX 4090, [N/A], [N/A], [N/A]\n"},
			wantOK:   false,
			wantExec: 1,
		},
		{
			name:     "malformed output only",
			bin:      "nvidia-smi",
			res:      execx.Result{Stdout: "garbage\nfoo, bar\none,two,three\n"},
			wantOK:   false,
			wantExec: 1,
		},
		{
			name:     "empty output",
			bin:      "nvidia-smi",
			res:      execx.Result{},
			wantOK:   false,
			wantExec: 1,
		},
		{
			name:     "whitespace output",
			bin:      "nvidia-smi",
			res:      execx.Result{Stdout: " \r\n\t\n"},
			wantOK:   false,
			wantExec: 1,
		},
		{
			name:     "empty binary path",
			bin:      "",
			res:      execx.Result{Stdout: "NVIDIA GeForce RTX 4090, 10, 1, 2\n"},
			wantOK:   false,
			wantExec: 0,
		},
		{
			name:     "failed command",
			bin:      "nvidia-smi",
			res:      execx.Result{Stderr: "NVIDIA-SMI has failed", Err: errors.New("exit status 9"), ExitCode: 9},
			wantOK:   false,
			wantExec: 1,
		},
		{
			name:     "timed out ignores partial stdout",
			bin:      "nvidia-smi",
			res:      execx.Result{Stdout: "NVIDIA GeForce RTX 4090, 99, 1, 2\n", Err: context.DeadlineExceeded, TimedOut: true, Duration: 1500 * time.Millisecond},
			wantOK:   false,
			wantExec: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubGPU(t)
			execCalls := 0
			gpuNvidiaPath = func() string { return tc.bin }
			gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
				execCalls++
				return tc.res
			}

			got, ok := probeNvidiaGPU(context.Background())
			if ok != tc.wantOK {
				t.Fatalf("probeNvidiaGPU() ok = %v, want %v (got %+v)", ok, tc.wantOK, got)
			}
			if execCalls != tc.wantExec {
				t.Errorf("exec calls = %d, want %d", execCalls, tc.wantExec)
			}
			checkGPU(t, got, tc.want)
		})
	}
}

func TestGPUVendor(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"NVIDIA GeForce RTX 4090", "NVIDIA"},
		{"NVIDIA H100 80GB HBM3", "NVIDIA"},
		{"GeForce GTX 1080", "NVIDIA"},
		{"Quadro RTX 6000", "NVIDIA"},
		{"Tesla T4", "NVIDIA"},
		{"nvidia a100", "NVIDIA"},
		{"AMD Radeon RX 7900 XTX", "AMD"},
		{"Radeon Pro W6800", "AMD"},
		{"amd instinct mi300", "AMD"},
		{"Intel(R) UHD Graphics 620", "Intel"},
		{"intel arc a770", "Intel"},
		{"Apple M2 Max", "Apple"},
		{"Virtio GPU", ""},
		{"Matrox G200", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := gpuVendor(tc.name); got != tc.want {
			t.Errorf("gpuVendor(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCollectGPUPrefersNvidia(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			stubGPU(t)
			drmRoot := t.TempDir()
			addDRMCard(t, drmRoot, "card0", map[string]string{
				"gpu_busy_percent": "11\n",
				"vendor":           "0x1002\n",
			})
			gpuGOOS = goos
			gpuLinuxDRM = drmRoot
			drmGlobCalls := 0
			gpuGlob = func(pattern string) ([]string, error) {
				drmGlobCalls++
				return filepath.Glob(pattern)
			}
			gpuNvidiaPath = func() string { return "nvidia-smi" }
			var gotCtx context.Context
			gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
				gotCtx = ctx
				return execx.Result{Stdout: "NVIDIA GeForce RTX 4090, 37.5, 2048, 24564\n"}
			}

			ctx := context.WithValue(context.Background(), gpuTestCtxKey{}, "ctx-value")
			got := collectGPU(ctx)
			want := GPUInfo{
				Available: true,
				Name:      "NVIDIA GeForce RTX 4090",
				Vendor:    "NVIDIA",
				Percent:   37.5,
				MemUsed:   uint64(2048) * 1024 * 1024,
				MemTotal:  uint64(24564) * 1024 * 1024,
			}
			checkGPU(t, got, want)
			if gotCtx == nil || gotCtx.Value(gpuTestCtxKey{}) != "ctx-value" {
				t.Errorf("exec context = %v, want caller context", gotCtx)
			}
			if drmGlobCalls != 0 {
				t.Errorf("DRM glob called %d times despite nvidia-smi success on %s", drmGlobCalls, goos)
			}
		})
	}
}

func TestCollectGPULinuxFallsBackToDRM(t *testing.T) {
	drmRoot := t.TempDir()
	addDRMCard(t, drmRoot, "card0", map[string]string{
		"gpu_busy_percent":    "42.25\n",
		"vendor":              "0x1002\n",
		"uevent":              "DRIVER=amdgpu\n",
		"mem_info_vram_used":  "1073741824\n",
		"mem_info_vram_total": "17179869184\n",
	})
	wantDRM := GPUInfo{
		Available: true,
		Name:      "AMD Radeon GPU (amdgpu)",
		Vendor:    "AMD",
		Percent:   42.25,
		MemUsed:   1073741824,
		MemTotal:  17179869184,
	}
	cases := []struct {
		name     string
		bin      string
		res      execx.Result
		wantExec int
	}{
		{"nvidia command fails", "nvidia-smi", execx.Result{Err: errors.New("exit status 1")}, 1},
		{"nvidia times out", "nvidia-smi", execx.Result{Err: context.DeadlineExceeded, TimedOut: true}, 1},
		{"nvidia not installed", "", execx.Result{}, 0},
		{"nvidia returns unusable output", "nvidia-smi", execx.Result{Stdout: "NVIDIA RTX, [N/A], [N/A], [N/A]\n"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubGPU(t)
			gpuGOOS = "linux"
			gpuLinuxDRM = drmRoot
			gpuNvidiaPath = func() string { return tc.bin }
			calls := 0
			gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
				calls++
				return tc.res
			}

			got := collectGPU(context.Background())
			checkGPU(t, got, wantDRM)
			if calls != tc.wantExec {
				t.Errorf("exec calls = %d, want %d", calls, tc.wantExec)
			}
		})
	}
}

func TestCollectGPUNoDRMOnNonLinux(t *testing.T) {
	drmRoot := t.TempDir()
	addDRMCard(t, drmRoot, "card0", map[string]string{
		"gpu_busy_percent": "42\n",
		"vendor":           "0x1002\n",
	})
	for _, goos := range []string{"windows", "darwin", "freebsd"} {
		t.Run(goos, func(t *testing.T) {
			stubGPU(t)
			gpuGOOS = goos
			gpuLinuxDRM = drmRoot
			drmGlobCalls := 0
			gpuGlob = func(pattern string) ([]string, error) {
				drmGlobCalls++
				return filepath.Glob(pattern)
			}
			gpuNvidiaPath = func() string { return "nvidia-smi" }
			gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
				return execx.Result{Err: errors.New("not found")}
			}

			got := collectGPU(context.Background())
			checkGPU(t, got, GPUInfo{})
			if drmGlobCalls != 0 {
				t.Errorf("DRM glob called %d times on %s, want 0", drmGlobCalls, goos)
			}
		})
	}
}

func TestCollectGPUNothingAvailable(t *testing.T) {
	t.Run("no nvidia and empty DRM directory", func(t *testing.T) {
		stubGPU(t)
		gpuGOOS = "linux"
		gpuLinuxDRM = t.TempDir()
		gpuNvidiaPath = func() string { return "" }
		gpuGlob = filepath.Glob
		gpuReadFile = os.ReadFile

		got := collectGPU(context.Background())
		checkGPU(t, got, GPUInfo{})
	})

	t.Run("exec error and glob error", func(t *testing.T) {
		stubGPU(t)
		gpuGOOS = "linux"
		gpuNvidiaPath = func() string { return "nvidia-smi" }
		gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
			return execx.Result{Err: errors.New("exec boom")}
		}
		gpuGlob = func(string) ([]string, error) {
			return nil, errors.New("glob boom")
		}

		got := collectGPU(context.Background())
		checkGPU(t, got, GPUInfo{})
	})

	t.Run("exec error and read errors", func(t *testing.T) {
		stubGPU(t)
		gpuGOOS = "linux"
		root := t.TempDir()
		gpuLinuxDRM = root
		gpuNvidiaPath = func() string { return "nvidia-smi" }
		gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
			return execx.Result{Err: errors.New("exec boom")}
		}
		gpuGlob = func(string) ([]string, error) {
			return []string{filepath.Join(root, "card0")}, nil
		}
		gpuReadFile = func(string) ([]byte, error) {
			return nil, errors.New("read boom")
		}

		got := collectGPU(context.Background())
		checkGPU(t, got, GPUInfo{})
	})
}

func TestCollectGPUNilContext(t *testing.T) {
	stubGPU(t)
	gpuGOOS = "windows"
	gpuNvidiaPath = func() string { return "nvidia-smi" }
	var gotCtx context.Context
	gpuExec = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		gotCtx = ctx
		return execx.Result{Err: errors.New("not found")}
	}

	got := collectGPU(nil)
	checkGPU(t, got, GPUInfo{})
	if gotCtx == nil {
		t.Error("exec received nil context, want non-nil background context")
	}
}

func TestProbeLinuxGPUTempDir(t *testing.T) {
	stubGPU(t)
	root := t.TempDir()

	// card0 lacks gpu_busy_percent and must be skipped.
	addDRMCard(t, root, "card0", map[string]string{
		"vendor": "0x8086\n",
		"uevent": "DRIVER=i915\n",
	})
	// card1 has an unparseable busy value and must be skipped.
	addDRMCard(t, root, "card1", map[string]string{
		"gpu_busy_percent": "not-a-number\n",
		"vendor":           "0x1002\n",
	})
	// card2 is the first valid card.
	addDRMCard(t, root, "card2", map[string]string{
		"gpu_busy_percent":    " 73.25 \n",
		"vendor":              "0x10de\n",
		"uevent":              "DRIVER=nouveau\nPCI_CLASS=0x030000\n",
		"mem_info_vram_used":  "536870912\n",
		"mem_info_vram_total": "8589934592\n",
	})
	// card3 is valid too but must not override card2.
	addDRMCard(t, root, "card3", map[string]string{
		"gpu_busy_percent": "5\n",
		"vendor":           "0x8086\n",
	})

	got, ok := probeLinuxGPU(root)
	if !ok {
		t.Fatalf("probeLinuxGPU() = (%+v, false), want ok", got)
	}
	want := GPUInfo{
		Available: true,
		Name:      "NVIDIA GPU (nouveau)",
		Vendor:    "NVIDIA",
		Percent:   73.25,
		MemUsed:   536870912,
		MemTotal:  8589934592,
	}
	checkGPU(t, got, want)
}

func TestProbeLinuxGPUNoCards(t *testing.T) {
	t.Run("empty directory", func(t *testing.T) {
		stubGPU(t)
		got, ok := probeLinuxGPU(t.TempDir())
		if ok {
			t.Fatalf("probeLinuxGPU() = (%+v, true), want false", got)
		}
		checkGPU(t, got, GPUInfo{})
	})

	t.Run("empty root skips glob", func(t *testing.T) {
		stubGPU(t)
		called := 0
		gpuGlob = func(string) ([]string, error) {
			called++
			return nil, nil
		}
		got, ok := probeLinuxGPU("")
		if ok {
			t.Fatalf("probeLinuxGPU() = (%+v, true), want false", got)
		}
		checkGPU(t, got, GPUInfo{})
		if called != 0 {
			t.Errorf("glob calls = %d, want 0", called)
		}
	})

	t.Run("only invalid cards", func(t *testing.T) {
		stubGPU(t)
		root := t.TempDir()
		addDRMCard(t, root, "card0", map[string]string{"gpu_busy_percent": ""})
		addDRMCard(t, root, "card1", map[string]string{"gpu_busy_percent": "abc\n"})
		addDRMCard(t, root, "card2", map[string]string{"vendor": "0x10de\n"})

		got, ok := probeLinuxGPU(root)
		if ok {
			t.Fatalf("probeLinuxGPU() = (%+v, true), want false", got)
		}
		checkGPU(t, got, GPUInfo{})
	})
}

func TestProbeLinuxGPUVendorMappingAndVram(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string // relative to <card>/device
		want  GPUInfo
	}{
		{
			name: "amd",
			files: map[string]string{
				"gpu_busy_percent":    "12\n",
				"vendor":              "0x1002\n",
				"uevent":              "DRIVER=amdgpu\n",
				"mem_info_vram_used":  "1073741824\n",
				"mem_info_vram_total": "17179869184\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "AMD Radeon GPU (amdgpu)",
				Vendor:    "AMD",
				Percent:   12,
				MemUsed:   1073741824,
				MemTotal:  17179869184,
			},
		},
		{
			name: "nvidia uppercase vendor id",
			files: map[string]string{
				"gpu_busy_percent": "33.25\n",
				"vendor":           "0X10DE\n",
				"uevent":           "DRIVER=nvidia\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "NVIDIA GPU (nvidia)",
				Vendor:    "NVIDIA",
				Percent:   33.25,
			},
		},
		{
			name: "intel first driver wins and invalid vram ignored",
			files: map[string]string{
				"gpu_busy_percent":    "7\n",
				"vendor":              "0x8086\n",
				"uevent":              "DRIVER=i915\nDRIVER=xe\n",
				"mem_info_vram_used":  "not-a-number\n",
				"mem_info_vram_total": "-5\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "Intel GPU (i915)",
				Vendor:    "Intel",
				Percent:   7,
			},
		},
		{
			name: "virtio",
			files: map[string]string{
				"gpu_busy_percent": "0\n",
				"vendor":           "0x1af4\n",
				"uevent":           "DRIVER=virtio_gpu\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "Virtio GPU (virtio_gpu)",
				Vendor:    "",
				Percent:   0,
			},
		},
		{
			name: "unknown vendor",
			files: map[string]string{
				"gpu_busy_percent": "50\n",
				"vendor":           "0x1234\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "GPU",
				Vendor:    "",
				Percent:   50,
			},
		},
		{
			name: "missing vendor file and empty driver",
			files: map[string]string{
				"gpu_busy_percent": "5\n",
				"uevent":           "DRIVER=\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "GPU",
				Vendor:    "",
				Percent:   5,
			},
		},
		{
			name: "clamps high busy",
			files: map[string]string{
				"gpu_busy_percent": "150\n",
				"vendor":           "0x1002\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "AMD Radeon GPU",
				Vendor:    "AMD",
				Percent:   100,
			},
		},
		{
			name: "clamps low busy",
			files: map[string]string{
				"gpu_busy_percent": "-5\n",
				"vendor":           "0x1002\n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "AMD Radeon GPU",
				Vendor:    "AMD",
				Percent:   0,
			},
		},
		{
			name: "vram trims whitespace and ignores zero",
			files: map[string]string{
				"gpu_busy_percent":    "10\n",
				"vendor":              "0x8086\n",
				"mem_info_vram_used":  " 0 \n",
				"mem_info_vram_total": " 2048 \n",
			},
			want: GPUInfo{
				Available: true,
				Name:      "Intel GPU",
				Vendor:    "Intel",
				Percent:   10,
				MemTotal:  2048,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubGPU(t)
			root := filepath.Join(t.TempDir(), "drm")
			card := filepath.Join(root, "card0")
			dev := filepath.Join(card, "device")
			var globPattern string
			gpuGlob = func(pattern string) ([]string, error) {
				globPattern = pattern
				return []string{card}, nil
			}
			gpuReadFile = func(path string) ([]byte, error) {
				rel, err := filepath.Rel(dev, path)
				if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					return nil, os.ErrNotExist
				}
				if content, ok := tc.files[filepath.ToSlash(rel)]; ok {
					return []byte(content), nil
				}
				return nil, os.ErrNotExist
			}

			got, ok := probeLinuxGPU(root)
			if !ok {
				t.Fatalf("probeLinuxGPU() = (%+v, false), want ok", got)
			}
			checkGPU(t, got, tc.want)
			if wantPattern := filepath.Join(root, "card[0-9]*"); globPattern != wantPattern {
				t.Errorf("glob pattern = %q, want %q", globPattern, wantPattern)
			}
		})
	}
}

func TestProbeLinuxGPUSeamsSelectAndSkip(t *testing.T) {
	stubGPU(t)
	root := filepath.Join(t.TempDir(), "drm")
	card0 := filepath.Join(root, "card0")
	card1 := filepath.Join(root, "card1")
	card2 := filepath.Join(root, "card2")

	// Return cards out of order with an invalid card0 to prove sorting happens
	// before picking the first valid card.
	gpuGlob = func(pattern string) ([]string, error) {
		return []string{card2, card0, card1}, nil
	}
	files := map[string]string{
		filepath.Join(card0, "device", "gpu_busy_percent"): "bogus\n",
		filepath.Join(card1, "device", "gpu_busy_percent"): "21.5\n",
		filepath.Join(card1, "device", "vendor"):           "0x8086\n",
		filepath.Join(card2, "device", "gpu_busy_percent"): "88\n",
		filepath.Join(card2, "device", "vendor"):           "0x1002\n",
	}
	gpuReadFile = func(path string) ([]byte, error) {
		if s, ok := files[path]; ok {
			return []byte(s), nil
		}
		return nil, os.ErrNotExist
	}

	got, ok := probeLinuxGPU(root)
	if !ok {
		t.Fatalf("probeLinuxGPU() = (%+v, false), want ok", got)
	}
	want := GPUInfo{
		Available: true,
		Name:      "Intel GPU",
		Vendor:    "Intel",
		Percent:   21.5,
	}
	checkGPU(t, got, want)
}

func TestProbeLinuxGPUSeamErrors(t *testing.T) {
	root := filepath.Join(t.TempDir(), "drm")

	t.Run("glob error", func(t *testing.T) {
		stubGPU(t)
		readCalled := false
		gpuGlob = func(string) ([]string, error) {
			return nil, errors.New("glob failed")
		}
		gpuReadFile = func(string) ([]byte, error) {
			readCalled = true
			return nil, errors.New("unexpected read")
		}

		got, ok := probeLinuxGPU(root)
		if ok {
			t.Fatalf("probeLinuxGPU() = (%+v, true), want false", got)
		}
		checkGPU(t, got, GPUInfo{})
		if readCalled {
			t.Error("gpuReadFile called after glob error")
		}
	})

	t.Run("glob returns nil", func(t *testing.T) {
		stubGPU(t)
		gpuGlob = func(string) ([]string, error) {
			return nil, nil
		}

		got, ok := probeLinuxGPU(root)
		if ok {
			t.Fatalf("probeLinuxGPU() = (%+v, true), want false", got)
		}
		checkGPU(t, got, GPUInfo{})
	})

	t.Run("all reads fail", func(t *testing.T) {
		stubGPU(t)
		card0 := filepath.Join(root, "card0")
		card1 := filepath.Join(root, "card1")
		gpuGlob = func(string) ([]string, error) {
			return []string{card0, card1}, nil
		}
		reads := 0
		gpuReadFile = func(string) ([]byte, error) {
			reads++
			return nil, errors.New("permission denied")
		}

		got, ok := probeLinuxGPU(root)
		if ok {
			t.Fatalf("probeLinuxGPU() = (%+v, true), want false", got)
		}
		checkGPU(t, got, GPUInfo{})
		if reads != 2 {
			t.Errorf("read calls = %d, want 2", reads)
		}
	})
}

func TestInfoGPUJSON(t *testing.T) {
	field, ok := reflect.TypeOf(Info{}).FieldByName("GPU")
	if !ok {
		t.Fatal("Info has no GPU field")
	}
	if got := field.Tag.Get("json"); got != "gpu" {
		t.Errorf("Info.GPU json tag = %q, want %q", got, "gpu")
	}

	want := GPUInfo{
		Available: true,
		Name:      "NVIDIA GeForce RTX 4090",
		Vendor:    "NVIDIA",
		Percent:   37.5,
		MemUsed:   uint64(2048) * 1024 * 1024,
		MemTotal:  uint64(24564) * 1024 * 1024,
	}
	b, err := json.Marshal(Info{Hostname: "host", GPU: want})
	if err != nil {
		t.Fatalf("json.Marshal(Info): %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("json.Unmarshal(Info): %v", err)
	}
	gpuRaw, ok := raw["gpu"]
	if !ok {
		t.Fatalf("marshaled Info missing \"gpu\" key: %s", b)
	}
	var got GPUInfo
	if err := json.Unmarshal(gpuRaw, &got); err != nil {
		t.Fatalf("json.Unmarshal(gpu): %v", err)
	}
	checkGPU(t, got, want)
}
