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
// self-install) finishes.
type updateCheckMsg struct {
	info   update.Info
	result update.Result
	err    error
}

// updateTargetMsg is delivered when an explicit version or ref (including an
// older release for a downgrade) has been resolved and installed.
type updateTargetMsg struct {
	input   string
	ref     string
	version string
	path    string
	compare int
	result  update.Result
	err     error
}

// Test seams for update checks and self-installs.
var (
	updateCheckFunc = func(ctx context.Context, beta bool) (update.Info, error) {
		return update.Check(ctx, nil, beta)
	}
	updateInstallFunc = func(ctx context.Context, ref, ver string) (update.Result, error) {
		return update.Install(ctx, nil, update.InstallOptions{Ref: ref, Version: ver})
	}
	updateResolveFunc = func(ctx context.Context, target string) (string, string, error) {
		return update.ResolveVersion(ctx, nil, target)
	}
)

// checkForUpdate fetches the latest version for the active release channel.
// When a newer version is available Tash downloads, verifies and installs the
// matching binary over the running executable as part of the same operation.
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
			res, ierr := updateInstallFunc(ctx, info.Branch, info.Latest)
			if ierr != nil {
				msg.err = fmt.Errorf("install failed: %w", ierr)
				return msg
			}
			msg.result = res
		}
		return msg
	}
	return tea.Batch(toast, run)
}

// downloadVersion resolves an explicit version (or git ref), downloads and
// verifies the matching Tash binary, and installs it over the running
// executable. Older versions are allowed for downgrades; config.json keeps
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
		res, ierr := updateInstallFunc(ctx, ref, ver)
		if ierr != nil {
			msg.err = fmt.Errorf("install failed: %w", ierr)
			return msg
		}
		msg.result = res
		msg.path = res.Executable
		return msg
	}
	return tea.Batch(toast, run)
}

func installedRestartNote(res update.Result) string {
	if res.RestartRequired {
		return " — restart Tash to use it"
	}
	return ""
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
	path := msg.result.Executable
	a.updateNotice = fmt.Sprintf("v%s installed to %s%s — config and data preserved", info.Latest, path, installedRestartNote(msg.result))
	return a.setToast(fmt.Sprintf("Tash v%s installed%s", info.Latest, installedRestartNote(msg.result)))
}

func (a *App) handleUpdateTarget(msg updateTargetMsg) tea.Cmd {
	a.updateBusy = false
	if msg.err != nil {
		a.updateNotice = msg.err.Error()
		return a.setToast("Could not install Tash " + msg.input + ": " + msg.err.Error())
	}
	verb := "Reinstall"
	switch {
	case msg.compare < 0:
		verb = "Downgrade"
	case msg.compare > 0:
		verb = "Upgrade"
	}
	note := installedRestartNote(msg.result)
	a.updateNotice = fmt.Sprintf("%s v%s (%s) installed to %s%s — config and data are preserved", strings.ToLower(verb), msg.version, msg.ref, msg.path, note)
	toast := fmt.Sprintf("%s v%s installed%s — config.json keeps newer fields, so re-upgrading works", verb, msg.version, note)
	return a.setToast(toast)
}
