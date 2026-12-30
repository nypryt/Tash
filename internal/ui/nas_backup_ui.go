package ui

import (
	"fmt"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/snapshot"
	"tash.dev/tash/internal/tashnet"
	"tash.dev/tash/internal/website"
)

type nasBackupDoneMsg struct {
	res tashnet.NASBackupResult
	err error
}

type nasVerifyDoneMsg struct {
	report tashnet.NASVerifyReport
	err    error
}

type nasWebsiteDoneMsg struct {
	err error
}

func nasBackupDest() string {
	base := filepath.Join(platform.HomeDir(), "Downloads", "TashNAS")
	if base == "Downloads/TashNAS" || base == "" {
		base = "TashNAS"
	}
	return filepath.Join(base, "nas-backup-"+time.Now().Format("20060102-150405")+".zip")
}

// nasBackupCommand archives the local NAS or the selected peer.
func (a *App) nasBackupCommand() tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — NAS backup is simulated")
	}
	dest := nasBackupDest()
	cfg, ctx := a.cfg, a.ctx
	toast := a.setToast("Backing up NAS to " + dest + "…")
	if peer, isPeer := a.nasTargetPeer(); isPeer {
		port := nasPeerPort(peer, cfg.Tashnet.Port)
		label := a.nasTargetLabel()
		run := func() tea.Msg {
			res, err := tashnet.NASBackupPeer(ctx, peer.IP, port, cfg.Tashnet.Key, dest, 1500*time.Millisecond)
			if res.Source == "" {
				res.Source = label
			}
			return nasBackupDoneMsg{res: res, err: err}
		}
		return tea.Batch(toast, run)
	}
	run := func() tea.Msg {
		res, err := tashnet.LocalNASBackup(cfg, dest)
		return nasBackupDoneMsg{res: res, err: err}
	}
	return tea.Batch(toast, run)
}

func (a *App) nasVerifyCommand() tea.Cmd {
	if a.demo {
		a.openDetail("NAS integrity", []string{a.styleGood("NAS integrity: OK — no corruption detected."), "", a.styleMuted("Demo mode — simulated result.")})
		return nil
	}
	cfg := a.cfg
	toast := a.setToast("Checking NAS integrity…")
	run := func() tea.Msg {
		report, err := tashnet.LocalNASVerify(cfg, false)
		return nasVerifyDoneMsg{report: report, err: err}
	}
	return tea.Batch(toast, run)
}

func (a *App) nasWebsiteCommand() tea.Cmd {
	if a.demo {
		return a.setToast("Demo mode — website sync is simulated")
	}
	if a.cfg.Tashnet.Key == "" {
		return a.setToast("Set a Tashnet network key first — it powers your website login code")
	}
	cfg := a.cfg
	ctx := a.ctx
	run := func() tea.Msg {
		info := website.NASInfo{}
		if ni, err := tashnet.LocalNASInfo(cfg); err == nil {
			info.UsedBytes, info.QuotaBytes, info.Files, info.Dirs = ni.UsedBytes, ni.QuotaBytes, ni.Files, ni.Dirs
		}
		if report, err := tashnet.LocalNASVerify(cfg, false); err == nil {
			ok := report.OK
			info.IntegrityOK = &ok
			info.Issues = len(report.Issues)
		}
		return nasWebsiteDoneMsg{err: website.SyncNAS(ctx, cfg, "", info)}
	}
	return tea.Batch(a.setToast("Syncing NAS details to your website account…"), run)
}

func (a *App) handleNASBackupDone(msg nasBackupDoneMsg) tea.Cmd {
	if msg.err != nil {
		return a.setToast("NAS backup failed: " + msg.err.Error())
	}
	res := msg.res
	return a.setToast(fmt.Sprintf("NAS backup saved: %s (%d files, %s)", res.Archive, res.Files, tashnet.FormatNASBytes(res.Bytes)))
}

func (a *App) handleNASVerifyDone(msg nasVerifyDoneMsg) tea.Cmd {
	if msg.err != nil {
		return a.setToast("NAS integrity check failed: " + msg.err.Error())
	}
	r := msg.report
	if r.OK {
		a.clearAlert("nas-corruption")
		a.openDetail("NAS integrity", []string{
			a.styleGood(fmt.Sprintf("OK — %d files and %d folders checked (%s), no corruption detected.", r.Files, r.Dirs, tashnet.FormatNASBytes(r.Bytes))),
			"",
			a.styleMuted("Tash checks for interrupted uploads, symlinks and SHA-256 changes since the saved baseline."),
		})
		return nil
	}
	a.addAlert(snapshot.Alert{
		ID:       "nas-corruption",
		Severity: "err",
		Title:    fmt.Sprintf("NAS corruption detected (%d issue(s))", len(r.Issues)),
		Detail:   fmt.Sprintf("integrity check; first issue: %s %s — %s", r.Issues[0].Kind, r.Issues[0].Path, r.Issues[0].Detail),
		At:       time.Now(),
		Source:   "nas",
	})
	lines := []string{
		a.styleBad(fmt.Sprintf("Found %d integrity issue(s) in %d files (%s):", len(r.Issues), r.Files, tashnet.FormatNASBytes(r.Bytes))),
		"",
	}
	for i, is := range r.Issues {
		if i >= 20 {
			lines = append(lines, a.styleMuted(fmt.Sprintf("+ %d more issues", len(r.Issues)-20)))
			break
		}
		lines = append(lines, fmt.Sprintf("%s %s — %s", a.sym("✗", "x"), boldFG(a.palette().Text).Render(is.Path), is.Kind))
		lines = append(lines, "  "+a.styleMuted(is.Detail))
	}
	lines = append(lines, "", a.styleMuted("Restore a known-good backup with `tash nas restore <archive.zip>` or run `tash nas verify --update` to accept the current state as the new baseline."))
	a.openDetail("NAS integrity", lines)
	return a.setToast(fmt.Sprintf("NAS integrity: %d issue(s) — press %s for alerts", len(r.Issues), "!"))
}

func (a *App) handleNASWebsiteDone(msg nasWebsiteDoneMsg) tea.Cmd {
	if msg.err != nil {
		return a.setToast("Website sync failed: " + msg.err.Error())
	}
	return a.setToast("NAS details synced to your website account — code " + website.Code(a.cfg.Tashnet.Key))
}
