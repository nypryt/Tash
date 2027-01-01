// Package demo builds a realistic fake snapshot for screenshots, `tash
// render --demo` and `tash --demo`. No collectors or network calls are made.
package demo

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"tash.dev/tash/internal/docker"
	"tash.dev/tash/internal/geo"
	"tash.dev/tash/internal/pihole"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/plugins"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/sysinfo"
	"tash.dev/tash/internal/tailscale"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/version"
)

const gb = 1024 * 1024 * 1024

func loc(lat, lon float64, city, country string) *geo.Location {
	return &geo.Location{Lat: lat, Lon: lon, City: city, Country: country}
}

// Snapshot returns a demo snapshot at time t. Values gently animate so the
// dashboard looks alive in demo mode.
func Snapshot(t time.Time) snapshot.Snapshot {
	now := t
	sec := float64(t.UnixNano()) / float64(time.Second)

	cpu := clamp(24+11*math.Sin(sec/7.0)+4*math.Sin(sec/1.3), 4, 95)
	memUsed := uint64((14.2 + 0.6*math.Sin(sec/11.0)) * gb)
	memTotal := uint64(32 * gb)
	memPct := float64(memUsed) / float64(memTotal) * 100
	netRx := uint64(184_000_000_000) + uint64(float64(t.Unix())*1_150_000) + uint64(900_000*math.Sin(sec/3))
	netTx := uint64(62_000_000_000) + uint64(float64(t.Unix())*310_000) + uint64(240_000*math.Cos(sec/4))

	sysName := "Windows 11 Pro"
	switch runtime.GOOS {
	case "darwin":
		sysName = "macOS 15.2"
	case "linux":
		sysName = "Ubuntu 24.04"
	}
	kernel := "10.0.26100"
	if runtime.GOOS == "darwin" {
		kernel = "Darwin 24.2.0"
	} else if runtime.GOOS == "linux" {
		kernel = "6.8.0-tash"
	}
	rootMount := "C:"
	if !platform.IsWindows() {
		rootMount = "/"
	}

	sys := sysinfo.Info{
		Hostname:        "aurora-node",
		OS:              sysName,
		Platform:        "Windows",
		PlatformVersion: "11",
		Kernel:          kernel,
		KernelArch:      runtime.GOARCH,
		Arch:            platform.ArchLabel(),
		Uptime:          3*86400 + 7*3600 + 22*60,
		Procs:           412,
		CPUPercent:      cpu,
		CPUModel:        "AMD Ryzen 9 7950X",
		CPUCores:        16,
		MemUsed:         memUsed,
		MemTotal:        memTotal,
		MemPercent:      clamp(memPct, 0, 100),
		SwapUsed:        uint64(6 * gb / 5),
		SwapTotal:       uint64(8 * gb),
		SwapPercent:     15,
		Load1:           1.24,
		Load5:           0.98,
		Load15:          0.87,
		LoadSupported:   true,
		NetRx:           netRx,
		NetTx:           netTx,
		LocalIPs:        []string{"192.168.1.42", "10.10.0.5"},
		Listening: []sysinfo.PortInfo{
			{Port: 22, Proto: "TCP", Process: "sshd", PID: 812},
			{Port: 8096, Proto: "TCP", Process: "docker-proxy", PID: 2410},
			{Port: 3001, Proto: "TCP", Process: "docker-proxy", PID: 2612},
			{Port: 47821, Proto: "TCP", Process: "tash", PID: 4420},
		},
		GPU: sysinfo.GPUInfo{
			Available: true,
			Name:      "NVIDIA GeForce RTX 4080 SUPER",
			Vendor:    "NVIDIA",
			Percent:   clamp(34+17*math.Sin(sec/5.5)+3*math.Sin(sec/1.7), 0, 100),
			TempC:     clamp(62+5*math.Sin(sec/13), 0, 110),
			MemUsed:   uint64((5.1 + 0.5*math.Sin(sec/9.0)) * gb),
			MemTotal:  uint64(16 * gb),
		},
		Disks: []sysinfo.DiskInfo{
			{Mount: rootMount, Device: "nvme0n1p3", FS: "NTFS", Used: uint64(412 * gb), Total: uint64(1024 * gb), Percent: 40.2},
			{Mount: "D:", Device: "nvme1n1", FS: "NTFS", Used: uint64(1610 * gb), Total: uint64(4096 * gb), Percent: 39.3},
		},
	}
	if !platform.IsWindows() {
		sys.Disks = []sysinfo.DiskInfo{
			{Mount: "/", Device: "nvme0n1p3", FS: "ext4", Used: uint64(412 * gb), Total: uint64(1024 * gb), Percent: 40.2},
			{Mount: "/data", Device: "nvme1n1", FS: "ext4", Used: uint64(1610 * gb), Total: uint64(4096 * gb), Percent: 39.3},
		}
	}

	containers := []docker.Container{
		demoContainer("jellyfin", "jellyfin/jellyfin:latest", "running", "Up 3 days", "0.0.0.0:8096->8096/tcp", "jellyfin", "tash-jellyfin", "2026-12-10 09:12:44 +0000 UTC"),
		demoContainer("tash-pi-hole", "pihole/pihole:latest", "running", "Up 3 days (healthy)", "0.0.0.0:8089->80/tcp, 0.0.0.0:8053->53/tcp+udp", "pi-hole", "tash-pi-hole", "2026-12-10 09:15:02 +0000 UTC"),
		demoContainer("tash-uptime-kuma", "louislam/uptime-kuma:1", "running", "Up 2 days", "0.0.0.0:3001->3001/tcp", "uptime-kuma", "tash-uptime-kuma", "2026-12-11 18:04:10 +0000 UTC"),
		demoContainer("tash-grafana", "grafana/grafana:latest", "running", "Up 12 hours", "0.0.0.0:3002->3000/tcp", "grafana", "tash-grafana", "2026-12-16 21:40:00 +0000 UTC"),
		demoContainer("tash-portainer", "portainer/portainer-ce:latest", "running", "Up 5 days", "0.0.0.0:9443->9443/tcp, 0.0.0.0:8000->8000/tcp", "portainer", "tash-portainer", "2026-12-08 11:20:31 +0000 UTC"),
		demoContainer("tash-syncthing", "syncthing/syncthing:latest", "running", "Up 6 hours", "0.0.0.0:8384->8384/tcp, 0.0.0.0:22000->22000/tcp+udp", "syncthing", "tash-syncthing", "2026-12-17 03:31:12 +0000 UTC"),
		demoContainer("tash-immich-server", "ghcr.io/immich-app/immich-server:release", "running", "Up 40 minutes", "0.0.0.0:2283->2283/tcp", "immich", "tash-immich", "2026-12-17 09:02:45 +0000 UTC"),
		demoContainer("tash-minecraft", "itzg/minecraft-server:latest", "exited", "Exited (0) 2 hours ago", "0.0.0.0:25565->25565/tcp", "minecraft", "tash-minecraft", "2026-12-14 20:11:09 +0000 UTC"),
	}
	dockerStatus := docker.Status{
		Installed: true, Binary: "docker", Daemon: true, Version: "27.5.1",
		Compose: true, ComposeVersion: "2.32.4", ComposeMode: "plugin", Context: "desktop-linux",
		Containers: containers,
		Images: []docker.Image{
			{ID: "a1f9c2e4b7d1", Repository: "jellyfin/jellyfin", Tag: "latest", Size: "1.24GB", Created: "3 days ago", Containers: "1"},
			{ID: "b2e8d3f5c8a2", Repository: "pihole/pihole", Tag: "latest", Size: "312MB", Created: "3 days ago", Containers: "1"},
			{ID: "c3d7e4a6b9f3", Repository: "louislam/uptime-kuma", Tag: "1", Size: "418MB", Created: "2 days ago", Containers: "1"},
			{ID: "d4c6f5b7a0c4", Repository: "grafana/grafana", Tag: "latest", Size: "487MB", Created: "12 hours ago", Containers: "1"},
			{ID: "e5b5a6c8d1b5", Repository: "portainer/portainer-ce", Tag: "latest", Size: "312MB", Created: "5 days ago", Containers: "1"},
			{ID: "f6a4b7d9e2c6", Repository: "syncthing/syncthing", Tag: "latest", Size: "98MB", Created: "6 hours ago", Containers: "1"},
			{ID: "a7c3d8e0f3d7", Repository: "ghcr.io/immich-app/immich-server", Tag: "release", Size: "2.18GB", Created: "40 minutes ago", Containers: "1"},
			{ID: "b8d2e9f1a4e8", Repository: "itzg/minecraft-server", Tag: "latest", Size: "864MB", Created: "2 days ago", Containers: "1"},
		},
		Stacks: []docker.Stack{
			{Name: "tash-grafana", Status: "running(1)", Config: `D:\Project\Tash\data\stacks\grafana\compose.yaml`, Running: 1, Total: 1, Managed: true},
			{Name: "tash-immich", Status: "running(2)", Config: `D:\Project\Tash\data\stacks\immich\compose.yaml`, Running: 2, Total: 2, Managed: true},
			{Name: "tash-jellyfin", Status: "running(1)", Config: `D:\Project\Tash\data\stacks\jellyfin\compose.yaml`, Running: 1, Total: 1, Managed: true},
			{Name: "tash-minecraft", Status: "exited(0)", Config: `D:\Project\Tash\data\stacks\minecraft\compose.yaml`, Running: 0, Total: 1, Managed: true},
			{Name: "tash-pi-hole", Status: "running(1)", Config: `D:\Project\Tash\data\stacks\pi-hole\compose.yaml`, Running: 1, Total: 1, Managed: true},
			{Name: "tash-portainer", Status: "running(1)", Config: `D:\Project\Tash\data\stacks\portainer\compose.yaml`, Running: 1, Total: 1, Managed: true},
			{Name: "tash-syncthing", Status: "running(1)", Config: `D:\Project\Tash\data\stacks\syncthing\compose.yaml`, Running: 1, Total: 1, Managed: true},
			{Name: "tash-uptime-kuma", Status: "running(1)", Config: `D:\Project\Tash\data\stacks\uptime-kuma\compose.yaml`, Running: 1, Total: 1, Managed: true},
		},
	}

	ts := demoTailscale(now)
	net := demoNetwork(now)
	queries := int64(128450 + int64(40*math.Sin(sec/11)))
	blocked := int64(float64(queries) * 0.192)
	ph := pihole.Status{
		Configured:     true,
		URL:            "http://pi.hole",
		Reachable:      true,
		Version:        "v6.0.5",
		APIVersion:     6,
		QueryTotal:     queries,
		Blocked:        blocked,
		BlockedPercent: 19.2,
		DomainsBlocked: 142318,
		UniqueClients:  17,
		Forwarded:      82310,
		Cached:         46140,
		Blocking:       math.Sin(sec/47) > -0.92,
		BlockingKnown:  true,
		LatencyMS:      12,
		Updated:        now,
		TopDomains: []pihole.TopItem{
			{Name: "api.github.com", Count: 4832},
			{Name: "www.youtube.com", Count: 3921},
			{Name: "graph.instagram.com", Count: 2804},
			{Name: "cdn.jsdelivr.net", Count: 1977},
			{Name: "metrics.example.net", Count: 1420},
		},
		TopClients: []pihole.TopItem{
			{Name: "atlas-workstation", Detail: "100.64.0.10", Count: 6820},
			{Name: "pixel-9", Detail: "100.64.0.24", Count: 4102},
			{Name: "living-room-tv", Detail: "100.64.0.31", Count: 3210},
			{Name: "raspberry-pi", Detail: "100.64.0.8", Count: 1480},
		},
		RecentQueries: []pihole.QueryRecord{
			{Domain: "api.github.com", Client: "100.64.0.10", Type: "A", Status: "FORWARDED", Time: now.Add(-2 * time.Second)},
			{Domain: "ads.doubleclick.net", Client: "100.64.0.24", Type: "A", Status: "BLOCKED", Time: now.Add(-4 * time.Second)},
			{Domain: "www.youtube.com", Client: "100.64.0.31", Type: "AAAA", Status: "CACHE", Time: now.Add(-6 * time.Second)},
			{Domain: "graph.instagram.com", Client: "100.64.0.24", Type: "A", Status: "FORWARDED", Time: now.Add(-9 * time.Second)},
			{Domain: "telemetry.microsoft.com", Client: "100.64.0.10", Type: "A", Status: "BLOCKED", Time: now.Add(-12 * time.Second)},
			{Domain: "cdn.jsdelivr.net", Client: "100.64.0.10", Type: "A", Status: "CACHE", Time: now.Add(-15 * time.Second)},
		},
	}

	snap := snapshot.Snapshot{
		At:             now,
		DurationMS:     184,
		Sys:            sys,
		Docker:         dockerStatus,
		Tailscale:      ts,
		Tashnet:        net,
		PiHole:         ph,
		Plugins:        demoWidgets(),
		PluginStatuses: demoPluginStatuses(now),
	}
	snap.Alerts = snapshot.CurrentAlerts(snap)
	return snap
}

func demoContainer(name, image, state, status, ports, app, project, created string) docker.Container {
	running := state == "running"
	return docker.Container{
		ID:      name + "-demo",
		Name:    name,
		Image:   image,
		State:   state,
		Status:  status,
		Ports:   ports,
		Created: created,
		Labels: map[string]string{
			"tash.managed":               "true",
			"tash.app":                   app,
			"com.docker.compose.project": project,
			"com.docker.compose.service": app,
		},
		Project: project,
		Service: app,
		App:     app,
		Managed: true,
		Running: running,
	}
}

func demoTailscale(now time.Time) tailscale.Status {
	relay := func(code, name string, lat, lon float64) tailscale.Relay {
		return tailscale.Relay{Code: code, Name: name, Location: geo.Location{Lat: lat, Lon: lon, City: name}}
	}
	self := &tailscale.Device{
		ID: "self-aurora", Host: "aurora-node", DNS: "aurora-node.foxgrove.ts.net",
		OS: "windows", IPs: []string{"100.101.102.103", "fd7a:115c:a1e0::1"},
		Online: true, Self: true, Relay: "sjc", RelayName: "San Jose",
		Location: loc(37.77, -122.42, "San Francisco", "United States"), LocationSource: "manual",
	}
	peer := func(id, host, osName, ip, relayCode, relayName string, lat, lon float64, city, country string, online bool, rx, tx int64) tailscale.Device {
		d := tailscale.Device{
			ID: id, Host: host, DNS: host + ".foxgrove.ts.net", OS: osName,
			IPs: []string{ip}, Online: online, Relay: relayCode, RelayName: relayName,
			RxBytes: rx, TxBytes: tx,
		}
		if loc := loc(lat, lon, city, country); loc != nil {
			d.Location = loc
		}
		d.LocationSource = "relay:" + relayCode
		if !online {
			d.LastSeen = now.Add(-6 * time.Hour)
		}
		return d
	}
	devices := []tailscale.Device{
		peer("atlas-01", "atlas", "macOS", "100.88.12.4", "lhr", "London", 51.51, -0.13, "London", "United Kingdom", true, 8_412_000_000, 2_140_000_000),
		peer("kite-01", "kite", "Linux", "100.77.44.9", "tok", "Tokyo", 35.68, 139.69, "Tokyo", "Japan", true, 12_900_000_000, 5_020_000_000),
		peer("ember-01", "ember", "Windows", "100.64.23.51", "fra", "Frankfurt", 50.11, 8.68, "Berlin", "Germany", true, 3_240_000_000, 1_480_000_000),
		peer("moss-01", "moss", "Linux", "100.99.10.22", "syd", "Sydney", -33.87, 151.21, "Sydney", "Australia", false, 1_900_000_000, 880_000_000),
		peer("rio-01", "rio", "Linux", "100.71.5.66", "sao", "São Paulo", -23.55, -46.63, "São Paulo", "Brazil", true, 2_360_000_000, 910_000_000),
		peer("dune-01", "dune", "FreeBSD", "100.120.8.2", "nyc", "New York", 40.71, -74.01, "New York", "United States", true, 6_740_000_000, 2_760_000_000),
		peer("fjord-01", "fjord", "Linux", "100.110.2.33", "sto", "Stockholm", 59.33, 18.07, "Stockholm", "Sweden", true, 1_590_000_000, 640_000_000),
		peer("cairn-01", "cairn", "macOS", "100.66.31.8", "lhr", "London", 51.51, -0.13, "London", "United Kingdom", false, 420_000_000, 190_000_000),
	}
	return tailscale.Status{
		Installed: true, Binary: "tailscale", Running: true, BackendState: "Running",
		Version: "1.86.2", Tailnet: "foxgrove.ts.net", MagicDNS: "foxgrove.ts.net",
		Self: self, Devices: devices,
		Relays: []tailscale.Relay{
			relay("fra", "Frankfurt", 50.11, 8.68),
			relay("lhr", "London", 51.51, -0.13),
			relay("nyc", "New York", 40.71, -74.01),
			relay("sao", "São Paulo", -23.55, -46.63),
			relay("sjc", "San Jose", 37.34, -121.89),
			relay("sto", "Stockholm", 59.33, 18.07),
			relay("syd", "Sydney", -33.87, 151.21),
			relay("tok", "Tokyo", 35.68, 139.69),
		},
	}
}

func demoNetwork(now time.Time) tashnet.Status {
	netID := "tn-7c3e9a1b4d2f"
	perf := func(uptime uint64, cpu, memPct float64, memUsed, memTotal uint64, procs uint64, load1, load5, load15 float64, cores int, model string, rx, tx, swapUsed, swapTotal uint64) *tashnet.Performance {
		return &tashnet.Performance{
			Uptime: uptime, CPUPercent: cpu, CPUCores: cores, CPUModel: model, Procs: procs,
			MemPercent: memPct, MemUsed: memUsed, MemTotal: memTotal,
			SwapUsed: swapUsed, SwapTotal: swapTotal,
			Load1: load1, Load5: load5, Load15: load15, LoadSupported: true,
			NetRx: rx, NetTx: tx,
		}
	}
	disks := func(mounts ...tashnet.DiskUsage) []tashnet.DiskUsage { return mounts }
	nas := func(enabled bool, used int64, files int) *tashnet.NASInfo {
		q := int64(10 << 30)
		return &tashnet.NASInfo{Enabled: enabled, QuotaBytes: q, UsedBytes: used, FreeBytes: q - used, Files: files, Dirs: 3}
	}
	peers := []tashnet.Peer{
		{Host: "atlas", DNS: "atlas.foxgrove.ts.net", IP: "100.88.12.4", Port: 47821, OS: "darwin", Version: version.Version, Name: "atlas", AgentID: "a1b2c3d4", NetworkID: netID, SameNetwork: true, LatencyMS: 142, Location: loc(51.51, -0.13, "London", "United Kingdom"),
			Performance: perf(4*86400+7200, 18.4, 61.2, 10_050_000_000, 16_000_000_000, 312, 1.82, 1.55, 1.40, 8, "Apple M3 Pro", 4_120_000_000, 1_840_000_000, 512_000_000, 2_000_000_000),
			Storage:     disks(tashnet.DiskUsage{Mount: "/", Used: 214_748_364_800, Total: 994_662_584_320, Percent: 21.6}),
			NAS:         nas(true, 2_147_483_648, 42)},
		{Host: "kite", DNS: "kite.foxgrove.ts.net", IP: "100.77.44.9", Port: 47821, OS: "linux", Version: version.Version, Name: "kite", AgentID: "b2c3d4e5", NetworkID: netID, SameNetwork: true, LatencyMS: 38, Location: loc(35.68, 139.69, "Tokyo", "Japan"),
			Performance: perf(11*86400+4000, 43.7, 54.8, 6_200_000_000, 32_000_000_000, 188, 0.94, 0.88, 0.81, 16, "AMD Ryzen 9 5950X", 9_860_000_000, 3_740_000_000, 0, 0),
			Storage:     disks(tashnet.DiskUsage{Mount: "/", Used: 412_316_860_416, Total: 2_000_398_934_016, Percent: 20.6}, tashnet.DiskUsage{Mount: "/mnt/media", Used: 5_368_709_120_000, Total: 8_001_000_000_000, Percent: 67.0}),
			NAS:         nas(true, 5_368_709_120, 118)},
		{Host: "dune", DNS: "dune.foxgrove.ts.net", IP: "100.120.8.2", Port: 47821, OS: "freebsd", Version: version.Version, Name: "dune", AgentID: "c3d4e5f6", NetworkID: netID, SameNetwork: true, LatencyMS: 62, Location: loc(40.71, -74.01, "New York", "United States"),
			Performance: perf(32*86400+1800, 7.2, 38.1, 2_400_000_000, 8_000_000_000, 96, 0.22, 0.30, 0.28, 4, "Intel Xeon E-2246G", 1_200_000_000, 890_000_000, 0, 4_000_000_000),
			Storage:     disks(tashnet.DiskUsage{Mount: "/zroot", Used: 1_288_490_188_800, Total: 3_998_007_000_000, Percent: 32.2}),
			NAS:         nas(true, 734_003_200, 17)},
		{Host: "ember", DNS: "ember.foxgrove.ts.net", IP: "100.64.23.51", Port: 47821, OS: "windows", Version: version.Version, Name: "ember", AgentID: "d4e5f6a7", NetworkID: netID, SameNetwork: true, LatencyMS: 151, Location: loc(52.52, 13.40, "Berlin", "Germany"),
			Performance: perf(2*86400+900, 26.9, 68.5, 21_920_000_000, 32_000_000_000, 241, 2.10, 1.90, 1.72, 12, "Intel Core i7-12700K", 6_400_000_000, 2_900_000_000, 1_000_000_000, 8_000_000_000),
			Storage:     disks(tashnet.DiskUsage{Mount: "C:", Used: 601_295_863_808, Total: 2_000_398_934_016, Percent: 30.1}, tashnet.DiskUsage{Mount: "D:", Used: 3_221_225_472_000, Total: 4_000_797_868_032, Percent: 80.5}),
			NAS:         nas(false, 0, 0)},
		{Host: "fjord", DNS: "fjord.foxgrove.ts.net", IP: "100.110.2.33", Port: 47821, OS: "linux", Version: version.Version, Name: "fjord", AgentID: "e5f6a7b8", NetworkID: netID, SameNetwork: true, LatencyMS: 168, Location: loc(59.33, 18.07, "Stockholm", "Sweden"),
			Performance: perf(19*86400+5400, 71.3, 82.4, 13_180_000_000, 16_000_000_000, 402, 5.42, 4.80, 4.61, 8, "AMD Ryzen 7 5800X", 8_930_000_000, 4_310_000_000, 2_100_000_000, 4_000_000_000),
			Storage:     disks(tashnet.DiskUsage{Mount: "/", Used: 3_865_470_003_200, Total: 4_000_797_868_032, Percent: 96.6}),
			NAS:         nas(true, 9_663_676_416, 224)},
	}
	return tashnet.Status{
		KeySet: true, NetworkID: netID, AgentRunning: true,
		AgentAddr: "100.101.102.103:47821", Port: 47821,
		Peers: peers,
		Messages: []tashnet.Message{
			{ID: "m1", From: "atlas", FromID: "a1b2c3d4", Text: "Deploy finished on atlas — Jellyfin is updated.", At: now.Add(-8 * time.Minute)},
			{ID: "m2", From: "kite", FromID: "b2c3d4e5", Text: "Backup of ~/photos is in your Tashnet inbox.", At: now.Add(-21 * time.Minute)},
			{ID: "m3", From: "ember", FromID: "d4e5f6a7", Text: "Grafana dashboard for the cluster is live on :3002.", At: now.Add(-44 * time.Minute)},
		},
	}
}

func demoWidgets() []plugins.Widget {
	return []plugins.Widget{
		{Title: "Weather", Value: "18°C", Detail: "Partly cloudy · San Francisco", Status: "ok", Spark: []float64{11, 12, 12, 14, 13, 15, 16, 17, 16, 18, 17, 18}},
		{Title: "CI Build", Value: "passing", Detail: "tash/main · 3m 12s", Status: "ok", Spark: []float64{240, 228, 215, 221, 205, 199, 210, 192}},
		{Title: "Battery", Value: "87%", Detail: "Charging · 1h 04m to full", Status: "ok", Spark: []float64{42, 51, 60, 67, 72, 78, 81, 84, 87}},
		{Title: "Disk Guardian", Value: "Healthy", Detail: "Last scrub 2 days ago", Status: "ok"},
	}
}

func demoPluginStatuses(now time.Time) []plugins.PluginStatus {
	widgets := demoWidgets()
	return []plugins.PluginStatus{
		{
			Manifest: plugins.Manifest{ID: "weather", Name: "Weather", Version: "1.2.0", Description: "Current conditions and a short trend for your city.", Author: "tash-labs", Entry: "weather.ps1", Interval: 300, Timeout: 10, Dir: "plugins/weather"},
			Enabled:  true,
			Last:     plugins.Result{Widgets: widgets[:1], At: now.Add(-2 * time.Minute), DurationMS: 420},
		},
		{
			Manifest: plugins.Manifest{ID: "ci-build", Name: "CI Build", Version: "0.4.1", Description: "Polls your build server and shows the status of main.", Author: "tash-labs", Entry: "build.sh", Interval: 60, Timeout: 15, Dir: "plugins/ci-build"},
			Enabled:  true,
			Last:     plugins.Result{Widgets: widgets[1:2], At: now.Add(-40 * time.Second), DurationMS: 812},
		},
		{
			Manifest: plugins.Manifest{ID: "battery", Name: "Battery", Version: "1.0.3", Description: "Battery percentage, charging state and recent trend.", Author: "community", Entry: "battery.py", Interval: 60, Timeout: 8, Dir: "plugins/battery"},
			Enabled:  true,
			Last:     plugins.Result{Widgets: widgets[2:3], At: now.Add(-25 * time.Second), DurationMS: 95},
		},
		{
			Manifest: plugins.Manifest{ID: "disk-guardian", Name: "Disk Guardian", Version: "2.1.0", Description: "Summarizes SMART health and the last scrub result.", Author: "community", Entry: "guardian.exe", Interval: 900, Timeout: 20, Dir: "plugins/disk-guardian"},
			Enabled:  true,
			Last:     plugins.Result{Widgets: widgets[3:4], At: now.Add(-12 * time.Minute), DurationMS: 1340},
		},
		{
			Manifest: plugins.Manifest{ID: "legacy-script", Name: "legacy-script", Dir: "plugins/legacy-script"},
			Broken:   true,
			Last:     plugins.Result{Error: "entry not found: legacy.ps1", At: now.Add(-1 * time.Hour)},
		},
	}
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Description is used by the CLI to explain demo mode.
func Description() string { return fmt.Sprintf("demo snapshot on %s/%s", runtime.GOOS, runtime.GOARCH) }
