package sysinfo

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"tash.dev/tash/internal/execx"
	"tash.dev/tash/internal/platform"
)

// GPUInfo is a best-effort snapshot of the primary GPU. Missing hardware,
// drivers or tools simply leave Available false; collection never fails the
// rest of the system snapshot.
type GPUInfo struct {
	Available bool    `json:"available"`
	Name      string  `json:"name,omitempty"`
	Vendor    string  `json:"vendor,omitempty"`
	Percent   float64 `json:"percent"`
	MemUsed   uint64  `json:"mem_used,omitempty"`
	MemTotal  uint64  `json:"mem_total,omitempty"`
}

// Seams for tests so GPU probing can be exercised without real hardware.
var (
	gpuGOOS       = runtime.GOOS
	gpuNvidiaPath = func() string { return platform.Which("nvidia-smi") }
	gpuExec       = func(ctx context.Context, timeout time.Duration, name string, args ...string) execx.Result {
		return execx.Run(ctx, timeout, name, args...)
	}
	gpuLinuxDRM = "/sys/class/drm"
	gpuGlob     = filepath.Glob
	gpuReadFile = os.ReadFile
)

func collectGPU(ctx context.Context) GPUInfo {
	if ctx == nil {
		ctx = context.Background()
	}
	if g, ok := probeNvidiaGPU(ctx); ok {
		return g
	}
	if gpuGOOS == "linux" {
		if g, ok := probeLinuxGPU(gpuLinuxDRM); ok {
			return g
		}
	}
	return GPUInfo{}
}

// probeNvidiaGPU queries nvidia-smi when it is installed. Output is one CSV
// line per GPU: name, utilization.gpu, memory.used, memory.total (MiB).
func probeNvidiaGPU(ctx context.Context) (GPUInfo, bool) {
	bin := gpuNvidiaPath()
	if bin == "" {
		return GPUInfo{}, false
	}
	res := gpuExec(ctx, 1500*time.Millisecond, bin,
		"--query-gpu=name,utilization.gpu,memory.used,memory.total",
		"--format=csv,noheader,nounits")
	if !res.OK() {
		return GPUInfo{}, false
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) < 4 {
			continue
		}
		name := strings.TrimSpace(fields[0])
		pct, err := strconv.ParseFloat(strings.TrimSpace(fields[1]), 64)
		if err != nil {
			continue
		}
		g := GPUInfo{
			Available: true,
			Name:      name,
			Percent:   clampPct(pct),
		}
		if used, err := strconv.ParseFloat(strings.TrimSpace(fields[2]), 64); err == nil && used > 0 {
			g.MemUsed = uint64(used) * 1024 * 1024
		}
		if total, err := strconv.ParseFloat(strings.TrimSpace(fields[3]), 64); err == nil && total > 0 {
			g.MemTotal = uint64(total) * 1024 * 1024
		}
		if g.Name == "" {
			g.Name = "NVIDIA GPU"
		}
		g.Vendor = gpuVendor(g.Name)
		return g, true
	}
	return GPUInfo{}, false
}

func gpuVendor(name string) string {
	switch l := strings.ToLower(name); {
	case strings.Contains(l, "nvidia"), strings.Contains(l, "geforce"), strings.Contains(l, "quadro"), strings.Contains(l, "tesla"):
		return "NVIDIA"
	case strings.Contains(l, "amd"), strings.Contains(l, "radeon"):
		return "AMD"
	case strings.Contains(l, "intel"):
		return "Intel"
	case strings.Contains(l, "apple"):
		return "Apple"
	}
	return ""
}

// probeLinuxGPU reads the DRM sysfs utilization and VRAM counters exposed by
// the amdgpu, i915/xe and nouveau drivers. It is completely optional.
func probeLinuxGPU(root string) (GPUInfo, bool) {
	if root == "" {
		return GPUInfo{}, false
	}
	cards, err := gpuGlob(filepath.Join(root, "card[0-9]*"))
	if err != nil || len(cards) == 0 {
		return GPUInfo{}, false
	}
	sort.Strings(cards)
	for _, card := range cards {
		dev := filepath.Join(card, "device")
		busyRaw, err := gpuReadFile(filepath.Join(dev, "gpu_busy_percent"))
		if err != nil {
			continue
		}
		pct, err := strconv.ParseFloat(strings.TrimSpace(string(busyRaw)), 64)
		if err != nil {
			continue
		}
		vendor := readTrimmed(filepath.Join(dev, "vendor"))
		name := "GPU"
		switch strings.ToLower(vendor) {
		case "0x1002":
			name = "AMD Radeon GPU"
		case "0x10de":
			name = "NVIDIA GPU"
		case "0x8086":
			name = "Intel GPU"
		case "0x1af4":
			name = "Virtio GPU"
		}
		if driver := readTrimmed(filepath.Join(dev, "uevent")); driver != "" {
			for _, line := range strings.Split(driver, "\n") {
				if strings.HasPrefix(line, "DRIVER=") {
					if d := strings.TrimSpace(strings.TrimPrefix(line, "DRIVER=")); d != "" {
						name += " (" + d + ")"
					}
					break
				}
			}
		}
		g := GPUInfo{Available: true, Name: name, Vendor: gpuVendor(name), Percent: clampPct(pct)}
		if v := readTrimmedUint(filepath.Join(dev, "mem_info_vram_used")); v > 0 {
			g.MemUsed = v
		}
		if v := readTrimmedUint(filepath.Join(dev, "mem_info_vram_total")); v > 0 {
			g.MemTotal = v
		}
		return g, true
	}
	return GPUInfo{}, false
}

func readTrimmed(path string) string {
	b, err := gpuReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readTrimmedUint(path string) uint64 {
	s := readTrimmed(path)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}
