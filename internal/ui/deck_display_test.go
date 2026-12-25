package ui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/demo"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/sysinfo"
)

const deckGiB = uint64(1) << 30

func deckDisplaySnapshot() snapshot.Snapshot {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	snap := demo.Snapshot(now)
	snap.Sys.Hostname = "deck-host"
	snap.Sys.OS = "TestOS"
	snap.Sys.Arch = "x86_64"
	snap.Sys.CPUCores = 8
	snap.Sys.Uptime = 2*86400 + 3*3600 + 4*60
	snap.Sys.Procs = 120
	snap.Sys.WSL = false
	snap.Sys.LoadSupported = false
	snap.Sys.CPUPercent = 50
	snap.Sys.MemUsed = 8 * deckGiB
	snap.Sys.MemTotal = 16 * deckGiB
	snap.Sys.MemPercent = 50
	snap.Sys.NetRx = 5 * deckGiB
	snap.Sys.NetTx = 2 * deckGiB
	snap.Sys.GPU = sysinfo.GPUInfo{
		Available: true,
		Name:      "NVIDIA GeForce RTX 4080 SUPER",
		Vendor:    "NVIDIA",
		Percent:   34.5,
		MemUsed:   5 * deckGiB,
		MemTotal:  16 * deckGiB,
	}
	snap.Sys.Disks = []sysinfo.DiskInfo{
		{Mount: `C:\`, Device: "nvme0", FS: "NTFS", Used: 100 * deckGiB, Total: 400 * deckGiB, Percent: 25},
		{Mount: "D:", Device: "nvme1", FS: "NTFS", Used: 300 * deckGiB, Total: 600 * deckGiB, Percent: 50},
	}
	return snap
}

func deckDisplayApp(t *testing.T, cfg config.Config, snap snapshot.Snapshot) *App {
	t.Helper()
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)
	a.snap = snap
	a.now = snap.At
	a.width, a.height = 160, 48
	a.hist = snapshot.History{
		MaxPoints: 60,
		CPU:       []float64{12, 24, 36, 48, 60, 40, 20, 30},
		Mem:       []float64{50, 52, 54, 56, 58, 60, 62, 64},
		NetRx:     []float64{1024 * 1024},
		NetTx:     []float64{512 * 1024},
	}
	return a
}

func deckDisplayBodyParts(t *testing.T, a *App, w int) (raw, plain []string) {
	t.Helper()
	raw = a.systemCardBody(w)
	plain = make([]string, len(raw))
	for i, line := range raw {
		plain[i] = ansi.Strip(line)
		if sw := ansi.StringWidth(line); sw > w {
			t.Errorf("systemCardBody(%d) line %d width %d exceeds %d: %q", w, i, sw, w, plain[i])
		}
		if strings.Contains(plain[i], "NaN") || strings.Contains(plain[i], "%!") || strings.Contains(plain[i], "<nil>") {
			t.Errorf("systemCardBody(%d) line %d has invalid formatting: %q", w, i, plain[i])
		}
	}
	return raw, plain
}

func deckFindLine(plain []string, substr string) int {
	for i, line := range plain {
		if strings.Contains(line, substr) {
			return i
		}
	}
	return -1
}

func TestDeckDisplayGPUAvailable(t *testing.T) {
	cfg := demoCfg()
	a := deckDisplayApp(t, cfg, deckDisplaySnapshot())
	raw, plain := deckDisplayBodyParts(t, a, 80)

	cpu := deckFindLine(plain, "CPU")
	if cpu < 0 || cpu+3 >= len(plain) {
		t.Fatalf("CPU/GPU rows missing near top of body:\n%s", strings.Join(plain, "\n"))
	}
	if strings.Contains(plain[cpu+1], "CPU") {
		t.Fatalf("CPU gauge line missing at index %d: %q", cpu+1, plain[cpu+1])
	}
	gpuIdx := cpu + 2
	if !strings.HasPrefix(strings.TrimSpace(plain[gpuIdx]), "GPU") {
		t.Fatalf("GPU label is not directly under the CPU gauge (index %d):\n%s", gpuIdx, strings.Join(plain, "\n"))
	}
	label := plain[gpuIdx]
	for _, want := range []string{"NVIDIA GeForce RTX 4080 SUPER", "34.5%", "5.0 GiB / 16.0 GiB"} {
		if !strings.Contains(label, want) {
			t.Errorf("GPU label %q missing %q", label, want)
		}
	}
	gaugePlain := plain[gpuIdx+1]
	if got := strings.Count(gaugePlain, "█"); got != 28 {
		t.Errorf("GPU gauge at 34.5%% w=80 filled %d cells, want 28", got)
	}
	if got := strings.Count(gaugePlain, "░"); got != 52 {
		t.Errorf("GPU gauge at 34.5%% w=80 empty %d cells, want 52", got)
	}
	if got := ansi.StringWidth(gaugePlain); got != 80 {
		t.Errorf("GPU gauge width = %d, want 80", got)
	}
	wantBar := fg(a.gaugeColor(34.5)).Render(strings.Repeat("█", 28))
	if !strings.Contains(raw[gpuIdx+1], wantBar) {
		t.Errorf("GPU gauge did not use threshold color %s", a.gaugeColor(34.5))
	}
	mem := gpuIdx + 2
	if mem >= len(plain) || !strings.HasPrefix(strings.TrimSpace(plain[mem]), "MEM") {
		t.Errorf("MEM row should immediately follow the GPU gauge (index %d):\n%s", mem, strings.Join(plain, "\n"))
	}
}

func TestDeckDisplayGPUGracefulUnavailableAndHidden(t *testing.T) {
	cfg := demoCfg()
	snap := deckDisplaySnapshot()
	snap.Sys.GPU = sysinfo.GPUInfo{Available: false}
	a := deckDisplayApp(t, cfg, snap)
	_, plain := deckDisplayBodyParts(t, a, 60)

	notice := deckFindLine(plain, "no supported GPU detected")
	if notice < 0 {
		t.Fatalf("unavailable GPU notice missing:\n%s", strings.Join(plain, "\n"))
	}
	if strings.TrimSpace(plain[notice]) != "GPU  no supported GPU detected" {
		t.Errorf("unexpected unavailable GPU line %q", plain[notice])
	}
	cpu := deckFindLine(plain, "CPU")
	if notice != cpu+2 {
		t.Errorf("unavailable GPU notice at index %d, want directly after CPU gauge at %d:\n%s", notice, cpu+2, strings.Join(plain, "\n"))
	}
	if notice+1 >= len(plain) || !strings.HasPrefix(strings.TrimSpace(plain[notice+1]), "MEM") {
		t.Errorf("MEM should follow the unavailable GPU notice, got %q", plain[notice+1])
	}

	// ShowGPU=false hides the meter entirely, whether or not a GPU exists.
	cfg.Display.ShowGPU = false
	for _, tc := range []struct {
		name string
		gpu  sysinfo.GPUInfo
	}{
		{"unavailable", sysinfo.GPUInfo{Available: false}},
		{"available", sysinfo.GPUInfo{
			Available: true,
			Name:      "NVIDIA GeForce RTX 4080 SUPER",
			Percent:   34.5,
			MemUsed:   5 * deckGiB,
			MemTotal:  16 * deckGiB,
		}},
	} {
		t.Run("hidden-"+tc.name, func(t *testing.T) {
			s := deckDisplaySnapshot()
			s.Sys.GPU = tc.gpu
			app := deckDisplayApp(t, cfg, s)
			_, p := deckDisplayBodyParts(t, app, 60)
			joined := strings.Join(p, "\n")
			if strings.Contains(joined, "GPU") || strings.Contains(joined, "NVIDIA") {
				t.Errorf("ShowGPU=false should hide the GPU row:\n%s", joined)
			}
			cpuIdx := deckFindLine(p, "CPU")
			if cpuIdx < 0 || cpuIdx+2 >= len(p) || !strings.HasPrefix(strings.TrimSpace(p[cpuIdx+2]), "MEM") {
				t.Errorf("MEM row should follow CPU gauge when GPU is hidden:\n%s", joined)
			}
		})
	}
}

func TestDeckDisplayGPUPercentAndNameTolerance(t *testing.T) {
	cases := []struct {
		name       string
		percent    float64
		wantPct    string
		wantFilled int
	}{
		{"nan", math.NaN(), "0.0%", 0},
		{"negative", -25, "0.0%", 0},
		{"over", 140, "100.0%", 80},
		{"pos-inf", math.Inf(1), "100.0%", 80},
		{"neg-inf", math.Inf(-1), "0.0%", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := demoCfg()
			snap := deckDisplaySnapshot()
			snap.Sys.GPU = sysinfo.GPUInfo{Available: true, Name: "", Vendor: "", Percent: tc.percent}
			a := deckDisplayApp(t, cfg, snap)
			raw, plain := deckDisplayBodyParts(t, a, 80)
			gpu := deckFindLine(plain, "GPU")
			if gpu < 0 {
				t.Fatalf("GPU label missing:\n%s", strings.Join(plain, "\n"))
			}
			label := plain[gpu]
			if !strings.Contains(label, tc.wantPct) {
				t.Errorf("GPU label %q missing clamped percent %q", label, tc.wantPct)
			}
			if strings.Contains(label, "GiB") {
				t.Errorf("GPU label %q should omit VRAM when MemTotal is zero", label)
			}
			gauge := plain[gpu+1]
			if got := strings.Count(gauge, "█"); got != tc.wantFilled {
				t.Errorf("GPU gauge filled %d cells, want %d (%q)", got, tc.wantFilled, gauge)
			}
			if tc.wantFilled == 80 {
				wantBar := fg(a.gaugeColor(100)).Render(strings.Repeat("█", 80))
				if !strings.Contains(raw[gpu+1], wantBar) {
					t.Errorf("GPU gauge did not use high-usage color %s", a.gaugeColor(100))
				}
			}
		})
	}
}

func TestDeckDisplayGPULongNameTruncates(t *testing.T) {
	for _, unicode := range []bool{true, false} {
		name := "unicode"
		if !unicode {
			name = "ascii"
		}
		t.Run(name, func(t *testing.T) {
			cfg := demoCfg()
			cfg.UseUnicode = unicode
			snap := deckDisplaySnapshot()
			snap.Sys.GPU.Name = strings.Repeat("Extremely Long Graphics Processor Name ", 4)
			a := deckDisplayApp(t, cfg, snap)
			raw, plain := deckDisplayBodyParts(t, a, 44)
			gpu := deckFindLine(plain, "GPU")
			if gpu < 0 {
				t.Fatalf("GPU label missing:\n%s", strings.Join(plain, "\n"))
			}
			label := plain[gpu]
			ellipsis := "…"
			if !unicode {
				ellipsis = "..."
			}
			if !strings.Contains(label, ellipsis) {
				t.Errorf("long GPU name was not truncated with %q: %q", ellipsis, label)
			}
			for _, want := range []string{"34.5%", "5.0 GiB / 16.0 GiB"} {
				if !strings.Contains(label, want) {
					t.Errorf("truncated GPU label %q lost %q", label, want)
				}
			}
			if !unicode {
				for i, line := range raw {
					for _, r := range ansi.Strip(line) {
						if r > 0x7f {
							t.Errorf("ascii GPU body line %d has non-ASCII rune %q", i, r)
						}
					}
				}
			}
		})
	}
}

func TestDeckDisplayDiskModes(t *testing.T) {
	const w = 64
	tests := []struct {
		mode      string
		wants     []string
		unwanted  []string
		diskLines int
	}{
		{
			mode:      "c",
			wants:     []string{"Disk C:", "100.0 GiB / 400.0 GiB  25%"},
			unwanted:  []string{"Disk D:", "C:+D:"},
			diskLines: 1,
		},
		{
			mode:      "d",
			wants:     []string{"Disk D:", "300.0 GiB / 600.0 GiB  50%"},
			unwanted:  []string{"Disk C:", "C:+D:"},
			diskLines: 1,
		},
		{
			mode:      "combined",
			wants:     []string{"Disk C:+D:", "400.0 GiB / 1000.0 GiB  40%"},
			unwanted:  []string{"D:  drive not found"},
			diskLines: 1,
		},
		{
			mode:      "separate",
			wants:     []string{"Disk C:", "100.0 GiB / 400.0 GiB  25%", "Disk D:", "300.0 GiB / 600.0 GiB  50%"},
			unwanted:  []string{"C:+D:"},
			diskLines: 2,
		},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			cfg := demoCfg()
			cfg.Display.DiskMode = tc.mode
			cfg.Validate()
			if cfg.Display.DiskMode != tc.mode {
				t.Fatalf("config.Validate reset disk mode %q to %q", tc.mode, cfg.Display.DiskMode)
			}
			a := deckDisplayApp(t, cfg, deckDisplaySnapshot())
			_, plain := deckDisplayBodyParts(t, a, w)
			joined := strings.Join(plain, "\n")
			for _, want := range tc.wants {
				if !strings.Contains(joined, want) {
					t.Errorf("mode %s missing %q:\n%s", tc.mode, want, joined)
				}
			}
			for _, bad := range tc.unwanted {
				if strings.Contains(joined, bad) {
					t.Errorf("mode %s should not contain %q:\n%s", tc.mode, bad, joined)
				}
			}
			if got := strings.Count(joined, "Disk "); got != tc.diskLines {
				t.Errorf("mode %s rendered %d disk labels, want %d:\n%s", tc.mode, got, tc.diskLines, joined)
			}
			for i, line := range plain {
				if !strings.HasPrefix(strings.TrimSpace(line), "Disk ") {
					continue
				}
				if i+1 >= len(plain) {
					t.Errorf("mode %s: disk label %q has no gauge line", tc.mode, line)
					continue
				}
				if got := ansi.StringWidth(plain[i+1]); got != w {
					t.Errorf("mode %s: disk gauge width = %d, want %d", tc.mode, got, w)
				}
			}
		})
	}

	// Combined gauge uses summed used/total, 40% of 64 cells = 26 filled, and
	// the threshold color for a 40% load.
	cfg := demoCfg()
	cfg.Display.DiskMode = "combined"
	a := deckDisplayApp(t, cfg, deckDisplaySnapshot())
	raw, plain := deckDisplayBodyParts(t, a, w)
	idx := deckFindLine(plain, "Disk C:+D:")
	if idx < 0 {
		t.Fatalf("combined disk label missing:\n%s", strings.Join(plain, "\n"))
	}
	if got := strings.Count(plain[idx+1], "█"); got != 26 {
		t.Errorf("combined disk gauge filled %d cells, want 26", got)
	}
	wantBar := fg(a.gaugeColor(40)).Render(strings.Repeat("█", 26))
	if !strings.Contains(raw[idx+1], wantBar) {
		t.Errorf("combined disk gauge did not use threshold color %s", a.gaugeColor(40))
	}
}

func TestDeckDisplayDiskEdgeCases(t *testing.T) {
	cDisk := sysinfo.DiskInfo{Mount: `C:\`, Used: 100 * deckGiB, Total: 400 * deckGiB, Percent: 25}
	dDisk := sysinfo.DiskInfo{Mount: "D:", Used: 300 * deckGiB, Total: 600 * deckGiB, Percent: 50}

	// Case-insensitive matching and order: D precedes C in the snapshot.
	reordered := deckDisplaySnapshot()
	reordered.Sys.Disks = []sysinfo.DiskInfo{
		{Mount: `d:\`, Used: dDisk.Used, Total: dDisk.Total, Percent: dDisk.Percent},
		{Mount: "c:", Used: cDisk.Used, Total: cDisk.Total, Percent: cDisk.Percent},
	}
	cfg := demoCfg()
	cfg.Display.DiskMode = "c"
	cfg.Validate()
	a := deckDisplayApp(t, cfg, reordered)
	_, plain := deckDisplayBodyParts(t, a, 64)
	joined := strings.Join(plain, "\n")
	if !strings.Contains(joined, "Disk C:") || !strings.Contains(joined, "100.0 GiB / 400.0 GiB  25%") {
		t.Errorf("c mode should match C: case-insensitively regardless of disk order:\n%s", joined)
	}
	if strings.Contains(joined, "Disk D:") {
		t.Errorf("c mode should show only C: when present:\n%s", joined)
	}

	cfg.Display.DiskMode = "d"
	cfg.Validate()
	a = deckDisplayApp(t, cfg, reordered)
	_, plain = deckDisplayBodyParts(t, a, 64)
	joined = strings.Join(plain, "\n")
	if !strings.Contains(joined, "Disk D:") || !strings.Contains(joined, "300.0 GiB / 600.0 GiB  50%") {
		t.Errorf("d mode should match D: case-insensitively:\n%s", joined)
	}
	if strings.Contains(joined, "Disk C:") {
		t.Errorf("d mode should show only D: when present:\n%s", joined)
	}

	// d mode with no D: reports it instead of silently showing C:.
	noD := deckDisplaySnapshot()
	noD.Sys.Disks = []sysinfo.DiskInfo{cDisk}
	cfg = demoCfg()
	cfg.Display.DiskMode = "d"
	cfg.Validate()
	a = deckDisplayApp(t, cfg, noD)
	_, plain = deckDisplayBodyParts(t, a, 64)
	joined = strings.Join(plain, "\n")
	if !strings.Contains(joined, "D:  drive not found") {
		t.Errorf("d mode with missing D: should explain it:\n%s", joined)
	}
	if strings.Contains(joined, "Disk ") {
		t.Errorf("d mode with missing D: should not fall back to C::\n%s", joined)
	}

	// combined with only one drive shows that drive's own usage.
	for _, tc := range []struct {
		name      string
		disk      sysinfo.DiskInfo
		wantLabel string
		wantUsage string
	}{
		{"only-d", dDisk, "Disk D:", "300.0 GiB / 600.0 GiB  50%"},
		{"only-c", cDisk, "Disk C:", "100.0 GiB / 400.0 GiB  25%"},
	} {
		t.Run("combined-"+tc.name, func(t *testing.T) {
			s := deckDisplaySnapshot()
			s.Sys.Disks = []sysinfo.DiskInfo{tc.disk}
			c := demoCfg()
			c.Display.DiskMode = "combined"
			c.Validate()
			app := deckDisplayApp(t, c, s)
			_, p := deckDisplayBodyParts(t, app, 64)
			j := strings.Join(p, "\n")
			if !strings.Contains(j, tc.wantLabel) || !strings.Contains(j, tc.wantUsage) {
				t.Errorf("combined %s missing %q / %q:\n%s", tc.name, tc.wantLabel, tc.wantUsage, j)
			}
			if strings.Contains(j, "C:+D:") {
				t.Errorf("combined %s should not claim both drives:\n%s", tc.name, j)
			}
			if got := strings.Count(j, "Disk "); got != 1 {
				t.Errorf("combined %s rendered %d disk labels, want 1:\n%s", tc.name, got, j)
			}
		})
	}

	// separate with a single drive still shows that drive alone.
	for _, tc := range []struct {
		name      string
		disk      sysinfo.DiskInfo
		wantLabel string
		wantSize  string
		badLabel  string
	}{
		{"only-c", cDisk, "Disk C:", "100.0 GiB / 400.0 GiB  25%", "Disk D:"},
		{"only-d", dDisk, "Disk D:", "300.0 GiB / 600.0 GiB  50%", "Disk C:"},
	} {
		t.Run("separate-"+tc.name, func(t *testing.T) {
			s := deckDisplaySnapshot()
			s.Sys.Disks = []sysinfo.DiskInfo{tc.disk}
			c := demoCfg()
			c.Display.DiskMode = "separate"
			c.Validate()
			app := deckDisplayApp(t, c, s)
			_, p := deckDisplayBodyParts(t, app, 64)
			j := strings.Join(p, "\n")
			if !strings.Contains(j, tc.wantLabel) || !strings.Contains(j, tc.wantSize) {
				t.Errorf("separate %s missing %q / %q:\n%s", tc.name, tc.wantLabel, tc.wantSize, j)
			}
			if strings.Contains(j, tc.badLabel) {
				t.Errorf("separate %s should not show %q:\n%s", tc.name, tc.badLabel, j)
			}
		})
	}

	// combined/separate with no disks stay graceful.
	for _, mode := range []string{"combined", "separate"} {
		t.Run("empty-"+mode, func(t *testing.T) {
			s := deckDisplaySnapshot()
			s.Sys.Disks = nil
			c := demoCfg()
			c.Display.DiskMode = mode
			c.Validate()
			app := deckDisplayApp(t, c, s)
			_, p := deckDisplayBodyParts(t, app, 64)
			j := strings.Join(p, "\n")
			if !strings.Contains(j, "unavailable") {
				t.Errorf("%s with no disks should say unavailable:\n%s", mode, j)
			}
			if strings.Contains(j, "Disk C:") || strings.Contains(j, "Disk D:") {
				t.Errorf("%s with no disks should not invent drives:\n%s", mode, j)
			}
		})
	}

	// Unknown modes fall back to "c" behavior (mutate after NewApp so
	// config.Validate does not normalize it first).
	cfg = demoCfg()
	a = deckDisplayApp(t, cfg, deckDisplaySnapshot())
	a.cfg.Display.DiskMode = "bogus"
	_, plain = deckDisplayBodyParts(t, a, 64)
	joined = strings.Join(plain, "\n")
	if !strings.Contains(joined, "Disk C:") || !strings.Contains(joined, "100.0 GiB / 400.0 GiB  25%") {
		t.Errorf("unknown disk mode should fall back to C: display:\n%s", joined)
	}
	if strings.Contains(joined, "Disk D:") {
		t.Errorf("unknown disk mode should render only one disk like c mode:\n%s", joined)
	}
}

func TestDeckDisplayDefaultCDemoData(t *testing.T) {
	cfg := demoCfg()
	if cfg.Display.DiskMode != config.DefaultDiskMode {
		t.Fatalf("default DiskMode = %q, want %q", cfg.Display.DiskMode, config.DefaultDiskMode)
	}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)
	a.snap = demo.Snapshot(now)
	a.now = a.snap.At
	_, plain := deckDisplayBodyParts(t, a, 70)
	joined := strings.Join(plain, "\n")
	want := "Disk /"
	if platform.IsWindows() {
		want = "Disk C:"
	}
	if !strings.Contains(joined, want) {
		t.Errorf("default c mode on demo data missing %q:\n%s", want, joined)
	}
	if strings.Contains(joined, "C:+D:") || strings.Contains(joined, "Disk D:") {
		t.Errorf("default c mode should render a single disk:\n%s", joined)
	}

	out := RenderDemo(cfg, "deck", 200, 60)
	checkFrame(t, "deck-display-demo-200x60", out, 200, 60)
	frame := ansi.Strip(out)
	if !strings.Contains(frame, "GPU") || !strings.Contains(frame, "NVIDIA") {
		t.Errorf("demo deck should show the GPU meter at 200x60")
	}
	if !strings.Contains(frame, "Disk ") {
		t.Errorf("demo deck should show the disk meter at 200x60")
	}
}

func TestDeckDisplaySparklinesAndNetRates(t *testing.T) {
	cfg := demoCfg()
	a := deckDisplayApp(t, cfg, deckDisplaySnapshot())
	_, plain := deckDisplayBodyParts(t, a, 64)
	joined := strings.Join(plain, "\n")
	if !strings.ContainsAny(joined, "▁▂▃▄▅▆▇") {
		t.Errorf("ShowSparklines=true should render sparkline glyphs:\n%s", joined)
	}
	if !strings.Contains(joined, "↓") || !strings.Contains(joined, "↑") || !strings.Contains(joined, "/s") {
		t.Errorf("ShowNetRates=true should render RX/TX rates:\n%s", joined)
	}
	if strings.Contains(joined, "Net total") {
		t.Errorf("ShowNetRates=true with live rates should not render the totals fallback:\n%s", joined)
	}

	cfgNoSpark := cfg
	cfgNoSpark.Display.ShowSparklines = false
	aNoSpark := deckDisplayApp(t, cfgNoSpark, deckDisplaySnapshot())
	_, plainNoSpark := deckDisplayBodyParts(t, aNoSpark, 64)
	joinedNoSpark := strings.Join(plainNoSpark, "\n")
	if strings.ContainsAny(joinedNoSpark, "▁▂▃▄▅▆▇") {
		t.Errorf("ShowSparklines=false still rendered sparkline glyphs:\n%s", joinedNoSpark)
	}
	for _, want := range []string{"CPU", "50.0%", "GPU", "NVIDIA", "MEM", "Disk C:", "/s"} {
		if !strings.Contains(joinedNoSpark, want) {
			t.Errorf("ShowSparklines=false body missing %q:\n%s", want, joinedNoSpark)
		}
	}

	cfgNoRates := cfg
	cfgNoRates.Display.ShowNetRates = false
	aNoRates := deckDisplayApp(t, cfgNoRates, deckDisplaySnapshot())
	_, plainNoRates := deckDisplayBodyParts(t, aNoRates, 64)
	joinedNoRates := strings.Join(plainNoRates, "\n")
	if strings.Contains(joinedNoRates, "/s") || strings.Contains(joinedNoRates, "↓") || strings.Contains(joinedNoRates, "↑") {
		t.Errorf("ShowNetRates=false leaked live rate text:\n%s", joinedNoRates)
	}
	if !strings.Contains(joinedNoRates, "Net total 5.0 GiB in · 2.0 GiB out") {
		t.Errorf("ShowNetRates=false should show totals instead of rates:\n%s", joinedNoRates)
	}
}

func TestDeckDisplayFramesFitWidth(t *testing.T) {
	modes := []string{"c", "d", "combined", "separate"}
	variants := []struct {
		name string
		mod  func(*config.Config)
	}{
		{"default", func(c *config.Config) {}},
		{"no-sparklines", func(c *config.Config) { c.Display.ShowSparklines = false }},
		{"no-net-rates", func(c *config.Config) { c.Display.ShowNetRates = false }},
		{"no-gpu", func(c *config.Config) { c.Display.ShowGPU = false }},
		{"ascii", func(c *config.Config) { c.UseUnicode = false }},
		{"ascii-no-borders-compact", func(c *config.Config) {
			c.UseUnicode = false
			c.ShowBorders = false
			c.Compact = true
		}},
	}
	for _, mode := range modes {
		for _, v := range variants {
			label := mode + "/" + v.name
			cfg := demoCfg()
			cfg.Display.DiskMode = mode
			v.mod(&cfg)
			cfg.Validate()

			app := deckDisplayApp(t, cfg, deckDisplaySnapshot())
			for _, w := range []int{24, 32, 44, 60, 80} {
				raw, _ := deckDisplayBodyParts(t, app, w)
				if !cfg.UseUnicode {
					for i, line := range raw {
						for _, r := range ansi.Strip(line) {
							if r > 0x7f {
								t.Errorf("%s w=%d line %d has non-ASCII rune %q", label, w, i, r)
							}
						}
					}
				}
			}

			for _, sz := range [][2]int{{80, 24}, {120, 36}, {160, 48}, {200, 60}} {
				out := Render(cfg, deckDisplaySnapshot(), "deck", sz[0], sz[1])
				checkFrame(t, label+" "+itoa(sz[0])+"x"+itoa(sz[1]), out, sz[0], sz[1])
				plainFrame := ansi.Strip(out)
				if strings.Contains(plainFrame, "NaN") || strings.Contains(plainFrame, "%!") || strings.Contains(plainFrame, "<nil>") {
					t.Errorf("%s at %dx%d has invalid formatting", label, sz[0], sz[1])
				}
				if !cfg.UseUnicode {
					assertASCII(t, label+" "+itoa(sz[0])+"x"+itoa(sz[1]), out)
				}
			}
		}
	}
}
