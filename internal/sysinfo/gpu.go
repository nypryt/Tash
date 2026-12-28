package sysinfo

import (
	"context"
	"errors"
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
	TempC     float64 `json:"temp_c,omitempty"`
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
	gpuLinuxDRM     = "/sys/class/drm"
	gpuGlob         = filepath.Glob
	gpuReadFile     = os.ReadFile
	gpuWindowsProbe = probeWindowsGPU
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
	if gpuGOOS == "windows" && gpuWindowsProbe != nil {
		if g, ok := gpuWindowsProbe(ctx); ok {
			return g
		}
	}
	return GPUInfo{}
}

// probeNvidiaGPU queries nvidia-smi when it is installed. Output is one CSV
// line per GPU: name, utilization.gpu, memory.used, memory.total (MiB) and
// optionally temperature.gpu (°C).
func probeNvidiaGPU(ctx context.Context) (GPUInfo, bool) {
	bin := gpuNvidiaPath()
	if bin == "" {
		return GPUInfo{}, false
	}
	res := gpuExec(ctx, 1500*time.Millisecond, bin,
		"--query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu",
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
		if len(fields) >= 5 {
			if temp, err := strconv.ParseFloat(strings.TrimSpace(fields[4]), 64); err == nil {
				g.TempC = clampTemp(temp)
			}
		}
		if g.Name == "" {
			g.Name = "NVIDIA GPU"
		}
		g.Vendor = gpuVendor(g.Name)
		return g, true
	}
	return GPUInfo{}, false
}

// clampTemp keeps a sensor reading in a plausible range, discarding sentinel
// or clearly bogus values from drivers.
func clampTemp(v float64) float64 {
	if v <= 0 || v > 150 {
		return 0
	}
	return v
}

// probeWindowsGPU uses the Windows GPU Engine performance counters to get a
// utilization reading for integrated and non-NVIDIA adapters (where
// nvidia-smi is unavailable). It prints "<name>|<utilization>" on success.
func probeWindowsGPU(ctx context.Context) (GPUInfo, bool) {
	script := `$ErrorActionPreference='SilentlyContinue';` +
		`$samples=(Get-Counter '\GPU Engine(*)\Utilization Percentage').CounterSamples;` +
		`$max=0;` +
		`$samples | Group-Object { if ($_.InstanceName -match 'engtype_([^_]+)') { $matches[1] } else { 'all' } } | ForEach-Object { $s=($_.Group | Measure-Object -Property CookedValue -Sum).Sum; if ($s -gt $max) { $max=$s } };` +
		`if ($max -le 0 -and $samples.Count -gt 0) { $max=($samples | Measure-Object -Property CookedValue -Sum).Sum };` +
		`if ($max -gt 100) { $max=100 };` +
		`$name=(Get-CimInstance Win32_VideoController | Sort-Object AdapterRAM -Descending | Select-Object -First 1 -ExpandProperty Name);` +
		`if ($name) { Write-Output ("{0}|{1}" -f $name, [math]::Round($max,1)) }`
	res := gpuExec(ctx, 2500*time.Millisecond, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	if !res.OK() {
		return GPUInfo{}, false
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		if len(parts) != 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		pct, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err != nil || name == "" {
			continue
		}
		g := GPUInfo{
			Available: true,
			Name:      name,
			Vendor:    gpuVendor(name),
			Percent:   clampPct(pct),
		}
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
		var pct float64
		busyRaw, err := gpuReadFile(filepath.Join(dev, "gpu_busy_percent"))
		if err == nil {
			v, perr := strconv.ParseFloat(strings.TrimSpace(string(busyRaw)), 64)
			if perr != nil {
				continue
			}
			pct = v
		} else if errors.Is(err, os.ErrNotExist) {
			// Intel integrated GPUs (i915/xe) do not expose gpu_busy_percent
			// on older kernels; derive utilization from the GPU frequency.
			freqPct, ok := probeLinuxGPUFreq(card)
			if !ok {
				continue
			}
			pct = freqPct
		} else {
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
		g.TempC = probeLinuxGPUTemp(dev)
		return g, true
	}
	return GPUInfo{}, false
}

// probeLinuxGPUFreq estimates iGPU utilization from the current and maximum
// GPU frequency exposed by the i915/xe drivers.
func probeLinuxGPUFreq(card string) (float64, bool) {
	pairs := [][2]string{
		{"gt_act_freq_mhz", "gt_max_freq_mhz"},
		{"gt_cur_freq_mhz", "gt_max_freq_mhz"},
		{"gt/gt0/rps_act_freq_mhz", "gt/gt0/rps_max_freq_mhz"},
		{"gt/gt0/rps_cur_freq_mhz", "gt/gt0/rps_max_freq_mhz"},
	}
	for _, pair := range pairs {
		act, err1 := strconv.ParseFloat(readTrimmed(filepath.Join(card, filepath.FromSlash(pair[0]))), 64)
		max, err2 := strconv.ParseFloat(readTrimmed(filepath.Join(card, filepath.FromSlash(pair[1]))), 64)
		if err1 != nil || err2 != nil || max <= 0 {
			continue
		}
		return clampPct(act / max * 100), true
	}
	return 0, false
}

// probeLinuxGPUTemp reads the hwmon temperature sensor (millidegrees Celsius)
// when the driver exposes one. Missing sensors leave 0 (unknown).
func probeLinuxGPUTemp(dev string) float64 {
	for i := 0; i < 8; i++ {
		raw := readTrimmed(filepath.Join(dev, "hwmon", "hwmon"+strconv.Itoa(i), "temp1_input"))
		if raw == "" {
			continue
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			continue
		}
		if v > 200 {
			v /= 1000
		}
		if t := clampTemp(v); t > 0 {
			return t
		}
	}
	return 0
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
