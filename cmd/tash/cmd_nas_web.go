package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/version"
	"tash.dev/tash/internal/website"
)

// websiteSite returns the website address in use for account sync. It honors
// the saved websync.json site when present and falls back to the official
// Tash website.
func websiteSite(configPath string) string {
	if configPath != "" {
		var set autoSettings
		if raw, err := os.ReadFile(autoFile(configPath)); err == nil {
			_ = json.Unmarshal(raw, &set)
			if strings.HasPrefix(set.Site, "https://") {
				return set.Site
			}
		}
	}
	return version.WebsiteURL
}

// nasAccountInfo builds the website summary for the local NAS.
func nasAccountInfo(cfg config.Config, res tashnet.NASBackupResult) website.NASInfo {
	info, _ := tashnet.LocalNASInfo(cfg)
	out := website.NASInfo{
		UsedBytes: info.UsedBytes, QuotaBytes: info.QuotaBytes,
		Files: info.Files, Dirs: info.Dirs,
		Archive: res.Archive, BackupSize: res.Bytes, BackupFiles: res.Files,
	}
	if report, err := tashnet.LocalNASVerify(cfg, false); err == nil {
		ok := report.OK
		out.IntegrityOK = &ok
		out.Issues = len(report.Issues)
	}
	return out
}

// uploadNASWebInfo pushes the current dashboard plus the latest NAS backup
// summary to the user's website account.
func uploadNASWebInfo(cfg config.Config, cfgPath string, res tashnet.NASBackupResult, siteOverride string) error {
	_, path, err := loadConfig(cfgPath, false)
	if err != nil {
		return err
	}
	site := strings.TrimSpace(siteOverride)
	if site == "" {
		site = websiteSite(path)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return website.SyncNAS(ctx, cfg, site, nasAccountInfo(cfg, res))
}

// nasWebsite is the CLI surface for linking NAS details with the website
// account: it uploads the current NAS listing and integrity summary.
func nasWebsite(args []string) int {
	fs := flag.NewFlagSet("tash nas website", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas website [--dry-run] [--site URL] [--config PATH]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Uploads this NAS's file listing, usage and integrity summary to your Tash")
		fmt.Fprintln(os.Stderr, "website account. The website login code comes from `tash net webcode`.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	site := fs.String("site", "", "website address (default: saved site or "+version.WebsiteURL+")")
	dry := fs.Bool("dry-run", false, "show what would be sent without uploading")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, path, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	if *dry {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		code := ""
		if cfg.Tashnet.Key != "" {
			code = webCode(cfg.Tashnet.Key)
		}
		out, _ := json.MarshalIndent(map[string]any{
			"site": websiteSite(path),
			"code": code,
			"dash": webDashboard(ctx, cfg, true),
		}, "", "  ")
		fmt.Println(string(out))
		return 0
	}
	if err := uploadNASWebInfo(cfg, *cfgPath, tashnet.NASBackupResult{}, *site); err != nil {
		return nasFail("%v", err)
	}
	fmt.Println("NAS details uploaded to your website account.")
	if cfg.Tashnet.Key != "" {
		fmt.Println("Website login code:", webCode(cfg.Tashnet.Key))
		fmt.Println("Enter it on the website to view your dashboard and NAS.")
	}
	return 0
}
