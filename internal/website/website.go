// Package website integrates Tash with the Tash website account
// (tashsite.pages.dev): it derives the login code from the Tashnet key and
// uploads dashboard data view-only.
package website

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/version"
)

// Item is one row shown in a website dashboard section.
type Item struct {
	Name  string `json:"name"`
	Info  string `json:"info,omitempty"`
	State string `json:"state,omitempty"`
}

// Code turns the Tashnet key into a website login code. It is one-way: the
// code cannot be turned back into the key.
func Code(key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("tash-web-login-v1"))
	return "TWEB-" + hex.EncodeToString(mac.Sum(nil))[:40]
}

// Dashboard picks what the website shows. No IP addresses or keys are sent.
func Dashboard(ctx context.Context, cfg config.Config, files bool) map[string][]Item {
	snap := (&snapshot.Collector{Cfg: cfg}).Collect(ctx)
	sys := snap.Sys
	out := map[string][]Item{
		"System": {
			{Name: sys.Hostname, Info: sys.Platform + " " + sys.PlatformVersion},
			{Name: "CPU", Info: fmt.Sprintf("%.0f%%", sys.CPUPercent)},
			{Name: "Memory", Info: fmt.Sprintf("%.0f%%", sys.MemPercent)},
		},
	}
	for _, d := range sys.Disks {
		out["System"] = append(out["System"], Item{Name: "Disk " + d.Mount, Info: fmt.Sprintf("%.0f%%", d.Percent)})
	}
	for _, d := range snap.Tailscale.Devices {
		state := "offline"
		if d.Online {
			state = "online"
		}
		out["Devices"] = append(out["Devices"], Item{Name: d.Host, Info: d.OS, State: state})
	}
	for _, c := range snap.Docker.Containers {
		out["Docker"] = append(out["Docker"], Item{Name: c.Name, State: c.State})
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
		out["NAS"] = append(out["NAS"], Item{Name: e.Name, Info: info})
	}
	return out
}

func fmtBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// Send posts a dashboard to the website account.
func Send(site, code string, dash map[string][]Item) error {
	body, err := json.Marshal(map[string]any{"action": "push", "code": code, "dash": dash})
	if err != nil {
		return err
	}
	if !strings.HasPrefix(site, "https://") {
		return fmt.Errorf("website address must start with https://")
	}
	client := &http.Client{Timeout: 20 * time.Second}
	res, err := client.Post(strings.TrimRight(site, "/")+"/api/sync", "application/json", bytes.NewReader(body))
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

// NASInfo is the extra summary uploaded together with the NAS listing.
type NASInfo struct {
	UsedBytes  int64
	QuotaBytes int64
	Files      int
	Dirs       int
	Archive    string
	BackupSize int64
	BackupFiles int
	IntegrityOK *bool
	Issues     int
}

// SyncNAS uploads the current dashboard (including NAS files) plus a
// "NAS account" section describing space, backups and integrity.
func SyncNAS(ctx context.Context, cfg config.Config, site string, info NASInfo) error {
	if err := tashnet.ValidateKey(cfg.Tashnet.Key); err != nil {
		return fmt.Errorf("a Tashnet network key is required for your website account")
	}
	if strings.TrimSpace(site) == "" {
		site = version.WebsiteURL
	}
	dash := Dashboard(ctx, cfg, true)
	items := []Item{
		{Name: "Shared space", Info: fmt.Sprintf("%s of %s", formatSize(info.UsedBytes), formatSize(info.QuotaBytes))},
		{Name: "Files", Info: fmt.Sprintf("%d files · %d folders", info.Files, info.Dirs)},
	}
	if info.Archive != "" {
		items = append(items, Item{Name: "Latest backup", Info: fmt.Sprintf("%s · %d files · %s", info.Archive, info.BackupFiles, formatSize(info.BackupSize))})
	}
	if info.IntegrityOK != nil {
		state, text := "ok", "healthy"
		if !*info.IntegrityOK {
			state, text = "warn", fmt.Sprintf("%d issue(s)", info.Issues)
		}
		items = append(items, Item{Name: "Integrity", Info: text, State: state})
	}
	dash["NAS account"] = items
	return Send(site, Code(cfg.Tashnet.Key), dash)
}

func formatSize(n int64) string {
	return tashnet.FormatNASBytes(n)
}
