package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tashnet"
)

type webItem struct {
	Name  string `json:"name"`
	Info  string `json:"info,omitempty"`
	State string `json:"state,omitempty"`
}

// webDashboard picks what the website shows. No IP addresses or keys.
func webDashboard(ctx context.Context, cfg config.Config, files bool) map[string][]webItem {
	snap := (&snapshot.Collector{Cfg: cfg}).Collect(ctx)
	sys := snap.Sys
	out := map[string][]webItem{
		"System": {
			{Name: sys.Hostname, Info: sys.Platform + " " + sys.PlatformVersion},
			{Name: "CPU", Info: fmt.Sprintf("%.0f%%", sys.CPUPercent)},
			{Name: "Memory", Info: fmt.Sprintf("%.0f%%", sys.MemPercent)},
		},
	}
	for _, d := range sys.Disks {
		out["System"] = append(out["System"], webItem{Name: "Disk " + d.Mount, Info: fmt.Sprintf("%.0f%%", d.Percent)})
	}
	for _, d := range snap.Tailscale.Devices {
		state := "offline"
		if d.Online {
			state = "online"
		}
		out["Devices"] = append(out["Devices"], webItem{Name: d.Host, Info: d.OS, State: state})
	}
	for _, c := range snap.Docker.Containers {
		out["Docker"] = append(out["Docker"], webItem{Name: c.Name, State: c.State})
	}
	if !files {
		return out
	}
	list, err := tashnet.LocalNASList(cfg, "")
	if err != nil {
		return out
	}
	for _, e := range list.Entries {
		if len(out["NAS"]) >= 200 {
			break
		}
		info := fmtBytes(uint64(e.Size))
		if e.Dir {
			info = "folder"
		}
		out["NAS"] = append(out["NAS"], webItem{Name: e.Name, Info: info})
	}
	return out
}

func sendDashboard(site, code string, dash map[string][]webItem) error {
	body, err := json.Marshal(map[string]any{"action": "push", "code": code, "dash": dash})
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	res, err := client.Post(site+"/api/sync", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("website said %s: %s", res.Status, msg)
	}
	return nil
}

// autoSettings is saved next to config.json when auto sync is on.
type autoSettings struct {
	Site    string `json:"site"`
	NoFiles bool   `json:"no_files"`
}

func autoFile(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "websync.json")
}

// autoSync uploads every minute while Tash is running, if the user turned it
// on. It stays quiet so it never draws over the dashboard.
func autoSync(ctx context.Context, cfgPath string) {
	for {
		cfg, path, err := loadConfig(cfgPath, false)
		if err == nil && cfg.Tashnet.Key != "" {
			var set autoSettings
			raw, readErr := os.ReadFile(autoFile(path))
			if readErr == nil && json.Unmarshal(raw, &set) == nil && strings.HasPrefix(set.Site, "https://") {
				_ = sendDashboard(set.Site, webCode(cfg.Tashnet.Key), webDashboard(ctx, cfg, !set.NoFiles))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func netWebsync(args []string) int {
	fs := flag.NewFlagSet("tash net websync", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash net websync [--on | --off] [--dry-run] [--no-files] [--every 5m] [--site URL] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nUploads this device's dashboard to your website account, view-only.")
		fmt.Fprintln(os.Stderr, "Log in on the website first. --on keeps it synced whenever Tash is running.")
	}
	dry := fs.Bool("dry-run", false, "print the data without sending it")
	on := fs.Bool("on", false, "sync automatically while Tash is running")
	off := fs.Bool("off", false, "stop syncing automatically")
	noFiles := fs.Bool("no-files", false, "leave out NAS file names")
	every := fs.Duration("every", 0, "keep running and upload this often (at least 1m)")
	site := fs.String("site", "https://tashsite.pages.dev", "website address")
	cfgPath := fs.String("config", "", "config file to read")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	key, _, err := requireKey(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	cfg, path, err := loadConfig(*cfgPath, false)
	if err != nil {
		return netFail("%v", err)
	}
	if *off {
		if err := os.Remove(autoFile(path)); err != nil && !os.IsNotExist(err) {
			return netFail("%v", err)
		}
		fmt.Println("Auto sync is off.")
		return 0
	}
	if !*dry && !strings.HasPrefix(*site, "https://") {
		return netFail("--site must start with https://")
	}
	if *every > 0 && *every < time.Minute {
		*every = time.Minute
	}
	if *on && !*dry {
		raw, _ := json.Marshal(autoSettings{Site: *site, NoFiles: *noFiles})
		if err := os.WriteFile(autoFile(path), raw, 0o600); err != nil {
			return netFail("%v", err)
		}
		fmt.Println("Auto sync is on. It runs while the dashboard or 'tash net agent' is open.")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	for {
		dash := webDashboard(ctx, cfg, !*noFiles)
		if *dry {
			out, _ := json.MarshalIndent(dash, "", "  ")
			fmt.Println(string(out))
			return 0
		}
		err := sendDashboard(*site, webCode(key), dash)
		if err != nil && *every == 0 {
			return netFail("%v", err)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "tash net websync:", err)
		} else {
			fmt.Println("Dashboard uploaded", time.Now().Format("15:04:05"))
		}
		if *every == 0 {
			return 0
		}
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(*every):
		}
	}
}
