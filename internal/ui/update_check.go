package ui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/update"
	"tash.dev/tash/internal/version"
)

// updateCheckMsg is delivered when a background update check (and optional
// source download) finishes.
type updateCheckMsg struct {
	info update.Info
	path string
	err  error
}

// updateTargetMsg is delivered when an explicit version or ref (including an
// older release for a downgrade) has been resolved and downloaded.
type updateTargetMsg struct {
	input     string
	ref       string
	version   string
	path      string
	compare   int
	downloads bool
	err       error
}

// Test seams for update checks and downloads.
var (
	updateCheckFunc = func(ctx context.Context, beta bool) (update.Info, error) {
		return update.Check(ctx, nil, beta)
	}
	updateDownloadFunc = func(ctx context.Context, beta bool, dest string) (string, error) {
		return update.DownloadSource(ctx, nil, beta, dest)
	}
	updateResolveFunc = func(ctx context.Context, target string) (string, string, error) {
		return update.ResolveVersion(ctx, nil, target)
	}
	updateDownloadRefFunc = func(ctx context.Context, ref, dest string) (string, error) {
		return update.DownloadSourceRef(ctx, nil, ref, dest)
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

// downloadVersion resolves an explicit version (or git ref) and downloads its
// source archive. Older versions are allowed for downgrades; config.json keeps
// fields from newer Tash versions when saved, so re-upgrading loses nothing.
func (a *App) downloadVersion(target string) tea.Cmd {
	target = strings.TrimSpace(target)
	if target == "" {
		return a.checkForUpdate()
	}
	if a.updateBusy {
		return a.setToast("Already checking for updates")
	}
	if !update.ValidRef(target) {
		return a.setToast("Invalid version or ref: " + target)
	}
	a.updateBusy = true
	a.updateNotice = ""
	ctx := a.ctx
	toast := a.setToast("Resolving Tash " + target + "…")
	run := func() tea.Msg {
		ref, ver, err := updateResolveFunc(ctx, target)
		if err != nil {
			return updateTargetMsg{input: target, err: fmt.Errorf("resolve failed: %w", err)}
		}
		msg := updateTargetMsg{
			input: target, ref: ref, version: ver,
			compare: update.CompareVersions(ver, version.Version),
		}
		path, derr := updateDownloadRefFunc(ctx, ref, updateDestDir())
		if derr != nil {
			msg.err = fmt.Errorf("download failed: %w", derr)
			return msg
		}
		msg.path = path
		msg.downloads = true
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

func (a *App) handleUpdateTarget(msg updateTargetMsg) tea.Cmd {
	a.updateBusy = false
	if msg.err != nil {
		a.updateNotice = msg.err.Error()
		return a.setToast("Could not download Tash " + msg.input + ": " + msg.err.Error())
	}
	verb := "Reinstall"
	switch {
	case msg.compare < 0:
		verb = "Downgrade"
	case msg.compare > 0:
		verb = "Upgrade"
	}
	a.updateNotice = fmt.Sprintf("%s v%s (%s) source downloaded to %s — config and data are preserved", strings.ToLower(verb), msg.version, msg.ref, msg.path)
	toast := fmt.Sprintf("%s v%s source downloaded to %s — config.json keeps newer fields, so re-upgrading works", verb, msg.version, msg.path)
	return a.setToast(toast)
}
