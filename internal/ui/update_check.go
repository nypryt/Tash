package ui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/update"
)

// updateCheckMsg is delivered when a background update check (and optional
// source download) finishes.
type updateCheckMsg struct {
	info update.Info
	path string
	err  error
}

// Test seams for update checks and downloads.
var (
	updateCheckFunc = func(ctx context.Context, beta bool) (update.Info, error) {
		return update.Check(ctx, nil, beta)
	}
	updateDownloadFunc = func(ctx context.Context, beta bool, dest string) (string, error) {
		return update.DownloadSource(ctx, nil, beta, dest)
	}
	updateDestDir = update.DestDir
)

// checkForUpdate fetches the latest version for the active release channel.
// When a newer version is available the source archive is downloaded to the
// updates folder as part of the same background operation.
func (a *App) checkForUpdate() tea.Cmd {
	if a.updateBusy {
		return a.setToast("Already checking for updates")
	}
	a.updateBusy = true
	a.updateNotice = ""
	beta := a.cfg.BetaRelease
	ctx := a.ctx
	toast := a.setToast("Checking for updates on " + update.Branch(beta) + "…")
	run := func() tea.Msg {
		info, err := updateCheckFunc(ctx, beta)
		if err != nil {
			return updateCheckMsg{err: fmt.Errorf("check failed: %w", err)}
		}
		msg := updateCheckMsg{info: info}
		if info.Available {
			path, derr := updateDownloadFunc(ctx, beta, updateDestDir())
			if derr != nil {
				msg.err = fmt.Errorf("download failed: %w", derr)
				return msg
			}
			msg.path = path
		}
		return msg
	}
	return tea.Batch(toast, run)
}

func (a *App) handleUpdateCheck(msg updateCheckMsg) tea.Cmd {
	a.updateBusy = false
	if msg.err != nil {
		a.updateNotice = msg.err.Error()
		if msg.info.Latest != "" {
			return a.setToast(fmt.Sprintf("Tash %s is available on %s, but %s", msg.info.Latest, msg.info.Branch, msg.err))
		}
		return a.setToast("Update check failed: " + msg.err.Error())
	}
	info := msg.info
	if !info.Available {
		a.updateNotice = fmt.Sprintf("up to date (v%s, %s)", info.Latest, info.Branch)
		return a.setToast("Tash is up to date — v" + info.Latest + " is the latest on " + info.Branch)
	}
	a.updateNotice = fmt.Sprintf("v%s available on %s — downloaded source to %s", info.Latest, info.Branch, msg.path)
	return a.setToast(fmt.Sprintf("Update v%s downloaded to %s", info.Latest, msg.path))
}
