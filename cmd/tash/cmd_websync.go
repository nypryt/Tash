package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/version"
	"tash.dev/tash/internal/website"
)

type webItem = website.Item

func webCode(key string) string { return website.Code(key) }

// webDashboard picks what the website shows. No IP addresses or keys.
func webDashboard(ctx context.Context, cfg config.Config, files bool) map[string][]webItem {
	return website.Dashboard(ctx, cfg, files)
}

func sendDashboard(site, code string, dash map[string][]webItem) error {
	return website.Send(site, code, dash)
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
	site := fs.String("site", version.WebsiteURL, "website address")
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
