// Package sysinfo gathers a compact cross-platform system snapshot.
package sysinfo

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"

	"tash.dev/tash/internal/platform"
)

type DiskInfo struct {
	Mount   string  `json:"mount"`
	Device  string  `json:"device,omitempty"`
	FS      string  `json:"fs,omitempty"`
	Used    uint64  `json:"used"`
	Total   uint64  `json:"total"`
	Percent float64 `json:"percent"`
}

type Info struct {
	Hostname        string     `json:"hostname"`
	OS              string     `json:"os"`
	Platform        string     `json:"platform"`
	PlatformFamily  string     `json:"platform_family,omitempty"`
	PlatformVersion string     `json:"platform_version,omitempty"`
	Kernel          string     `json:"kernel,omitempty"`
	KernelArch      string     `json:"kernel_arch,omitempty"`
	Arch            string     `json:"arch"`
	WSL             bool       `json:"wsl,omitempty"`
	Uptime          uint64     `json:"uptime"`
	Procs           uint64     `json:"procs"`
	CPUPercent      float64    `json:"cpu_percent"`
	CPUModel        string     `json:"cpu_model,omitempty"`
	CPUCores        int        `json:"cpu_cores"`
	MemUsed         uint64     `json:"mem_used"`
	MemTotal        uint64     `json:"mem_total"`
	MemPercent      float64    `json:"mem_percent"`
	SwapUsed        uint64     `json:"swap_used"`
	SwapTotal       uint64     `json:"swap_total"`
	SwapPercent     float64    `json:"swap_percent"`
	Load1           float64    `json:"load1"`
	Load5           float64    `json:"load5"`
	Load15          float64    `json:"load15"`
	LoadSupported   bool       `json:"load_supported"`
	Disks           []DiskInfo `json:"disks,omitempty"`
	GPU             GPUInfo    `json:"gpu"`
	NetRx           uint64     `json:"net_rx"`
	NetTx           uint64     `json:"net_tx"`
	LocalIPs        []string   `json:"local_ips,omitempty"`
	Listening       []PortInfo `json:"listening,omitempty"`
	Warnings        []string   `json:"-"`
}

var (
	cpuMu    sync.Mutex
	cpuFirst = true
)

// Collect returns a best-effort snapshot. Individual failures are recorded in
// Warnings and do not abort the rest of the collection.
func Collect(ctx context.Context) Info {
	return collect(ctx, true, true)
}

// CollectQuick returns the lightweight subset used by Tashnet hello probes
// (uptime, CPU, memory). It skips disks, GPU and network probes so remote
// stats requests stay fast and responsive even on slow systems.
func CollectQuick(ctx context.Context) Info {
	return collect(ctx, false, false)
}

// CollectPeer returns the metrics shared with same-network Tashnet peers:
// uptime, CPU, memory, swap, load, process count, network totals and disks.
// GPU and listening-socket probes are skipped because they are slow and not
// needed for remote monitoring.
func CollectPeer(ctx context.Context) Info {
	return collect(ctx, true, false)
}

func collect(ctx context.Context, full, extras bool) Info {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	info := Info{
		Hostname: platform.Hostname(),
		OS:       runtime.GOOS,
		Arch:     platform.ArchLabel(),
		WSL:      platform.IsWSL(),
		CPUCores: runtime.NumCPU(),
	}

	if hi, err := host.InfoWithContext(ctx); err == nil {
		info.Hostname = hi.Hostname
		info.Platform = hi.Platform
		info.PlatformFamily = hi.PlatformFamily
		info.PlatformVersion = hi.PlatformVersion
		info.Kernel = hi.KernelVersion
		info.KernelArch = hi.KernelArch
		info.Uptime = hi.Uptime
		info.Procs = hi.Procs
	} else {
		info.Warnings = append(info.Warnings, "host info: "+err.Error())
	}
	info.OS = osLabel(info)

	cpuMu.Lock()
	interval := 0 * time.Millisecond
	if cpuFirst {
		interval = 150 * time.Millisecond
		cpuFirst = false
	}
	cpuMu.Unlock()
	if pct, err := cpu.PercentWithContext(ctx, interval, false); err == nil && len(pct) > 0 {
		info.CPUPercent = clampPct(pct[0])
	}
	if models, err := cpu.InfoWithContext(ctx); err == nil && len(models) > 0 {
		info.CPUModel = strings.TrimSpace(models[0].ModelName)
		if info.CPUModel == "" {
			info.CPUModel = models[0].VendorID
		}
	}
	if counts, err := cpu.CountsWithContext(ctx, true); err == nil && counts > 0 {
		info.CPUCores = counts
	}

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		info.MemUsed, info.MemTotal = vm.Used, vm.Total
		info.MemPercent = clampPct(vm.UsedPercent)
	} else {
		info.Warnings = append(info.Warnings, "memory: "+err.Error())
	}
	if !full {
		return info
	}
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil {
		info.SwapUsed, info.SwapTotal = sw.Used, sw.Total
		info.SwapPercent = clampPct(sw.UsedPercent)
	}

	if avg, err := load.AvgWithContext(ctx); err == nil {
		info.Load1, info.Load5, info.Load15 = avg.Load1, avg.Load5, avg.Load15
		info.LoadSupported = true
	}

	if counters, err := gnet.IOCountersWithContext(ctx, false); err == nil && len(counters) > 0 {
		for _, c := range counters {
			info.NetRx += c.BytesRecv
			info.NetTx += c.BytesSent
		}
	}

	info.Disks = collectDisks(ctx)
	if extras {
		info.GPU = collectGPU(ctx)
		info.LocalIPs, info.Listening = collectNetworkInfo(ctx)
	}
	return info
}

func osLabel(info Info) string {
	switch runtime.GOOS {
	case "windows":
		if info.Platform != "" {
			return strings.TrimSpace(info.Platform)
		}
		return "Windows"
	case "darwin":
		v := strings.TrimSpace(info.PlatformVersion)
		if v == "" {
			v = strings.TrimSpace(info.Kernel)
		}
		if v != "" {
			return "macOS " + v
		}
		return "macOS"
	case "linux":
		name := strings.TrimSpace(info.Platform)
		if name == "" {
			name = "Linux"
		}
		if len(name) > 0 {
			name = strings.ToUpper(name[:1]) + name[1:]
		}
		v := strings.TrimSpace(info.PlatformVersion)
		label := strings.TrimSpace(name + " " + v)
		if info.WSL {
			label += " · WSL"
		}
		return label
	default:
		if info.Platform != "" {
			return info.Platform
		}
		return runtime.GOOS
	}
}

func collectDisks(ctx context.Context) []DiskInfo {
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []DiskInfo
	for _, p := range parts {
		if skipFS(p.Fstype) || skipMount(p.Mountpoint) {
			continue
		}
		key := strings.ToLower(p.Device)
		if key == "" {
			key = strings.ToLower(p.Mountpoint)
		}
		if seen[key] {
			continue
		}
		uctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		usage, uerr := disk.UsageWithContext(uctx, p.Mountpoint)
		cancel()
		if uerr != nil || usage == nil || usage.Total == 0 {
			continue
		}
		seen[key] = true
		out = append(out, DiskInfo{
			Mount:   p.Mountpoint,
			Device:  p.Device,
			FS:      p.Fstype,
			Used:    usage.Used,
			Total:   usage.Total,
			Percent: clampPct(usage.UsedPercent),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Mount == "/" || out[i].Mount == "C:" {
			return true
		}
		if out[j].Mount == "/" || out[j].Mount == "C:" {
			return false
		}
		return out[i].Total > out[j].Total
	})
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func skipFS(fs string) bool {
	switch strings.ToLower(fs) {
	case "autofs", "proc", "procfs", "sysfs", "tmpfs", "devtmpfs", "devfs",
		"overlay", "squashfs", "nsfs", "cgroup", "cgroup2", "ramfs", "fusectl",
		"debugfs", "tracefs", "securityfs", "pstore", "bpf", "mqueue", "hugetlbfs",
		"configfs", "binfmt_misc", "fuse.lxcfs", "fuse.gvfsd-fuse", "fuse.portal",
		"rpc_pipefs", "nfsd", "none":
		return true
	}
	return false
}

func skipMount(m string) bool {
	prefixes := []string{
		"/sys", "/proc", "/dev", "/run", "/boot", "/snap", "/var/lib/docker",
		"/var/lib/containers", "/System/Volumes/VM", "/System/Volumes/Preboot",
		"/System/Volumes/Update", "/System/Volumes/xarts", "/System/Volumes/iSCPreboot",
		"/System/Volumes/Hardware", "/private/var/vm",
	}
	for _, p := range prefixes {
		if m == p || strings.HasPrefix(m, p+"/") {
			return true
		}
	}
	return false
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func (i Info) Summary() string {
	return fmt.Sprintf("%s · %s · up %s", i.Hostname, i.OS, HumanUptime(i.Uptime))
}

// HumanUptime formats seconds as a compact duration.
func HumanUptime(sec uint64) string {
	if sec == 0 {
		return "just now"
	}
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	default:
		return fmt.Sprintf("%dm", m)
	}
}
