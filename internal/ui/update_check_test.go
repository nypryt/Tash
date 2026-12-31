package ui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"tash.dev/tash/internal/update"
)

func collectUpdateTarget(t *testing.T, cmd tea.Cmd) updateTargetMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	msg := cmd()
	var cmds []tea.Cmd
	switch m := msg.(type) {
	case tea.BatchMsg:
		cmds = append(cmds, m...)
	default:
		cmds = append(cmds, func() tea.Msg { return msg })
	}
	for _, c := range cmds {
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case updateTargetMsg:
			return m
		case tea.BatchMsg:
			return collectUpdateTarget(t, tea.Batch(m...))
		}
	}
	t.Fatal("no updateTargetMsg produced")
	return updateTargetMsg{}
}

func TestDownloadVersionAllowsDowngradeAndInstallsBinary(t *testing.T) {
	cfg := demoCfg()
	cfg.TermsAccepted = true
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)

	origResolve, origInstall := updateResolveFunc, updateInstallFunc
	var gotRef, gotVersion string
	updateResolveFunc = func(ctx context.Context, target string) (string, string, error) {
		if target != "1.2.2" {
			t.Errorf("resolved target = %q", target)
		}
		return "V.1.2.2", "1.2.2", nil
	}
	updateInstallFunc = func(ctx context.Context, ref, ver string) (update.Result, error) {
		gotRef, gotVersion = ref, ver
		return update.Result{
			Current: "1.2.3", Version: "1.2.2", Ref: ref, Action: "downgrade",
			Executable: "C:/Program Files/Tash/tash.exe", Method: "release-binary",
			Artifact: "tash_windows_amd64.exe", RestartRequired: true,
		}, nil
	}
	t.Cleanup(func() {
		updateResolveFunc, updateInstallFunc = origResolve, origInstall
	})

	// Settings exposes the explicit version/downgrade row and opens its prompt.
	found := false
	for _, row := range a.settingItems() {
		if row.id == "download_version" {
			found = true
			if !strings.Contains(strings.ToLower(row.desc), "downgrade") {
				t.Errorf("download_version description does not mention downgrade: %q", row.desc)
			}
			a.promptForSetting(row.id)
		}
	}
	if !found {
		t.Fatal("download_version setting row missing")
	}
	if a.overlay != overlayPrompt || a.promptAction != "download_version" {
		t.Fatalf("prompt not opened: overlay=%v action=%q", a.overlay, a.promptAction)
	}

	msg := collectUpdateTarget(t, a.commitPrompt("download_version", "1.2.2"))
	if msg.err != nil {
		t.Fatalf("install err: %v", msg.err)
	}
	if gotRef != "V.1.2.2" || gotVersion != "1.2.2" || msg.version != "1.2.2" || msg.compare != -1 {
		t.Fatalf("target msg = %+v ref=%q version=%q", msg, gotRef, gotVersion)
	}
	if msg.path != "C:/Program Files/Tash/tash.exe" || msg.result.Method != "release-binary" {
		t.Fatalf("install result = %+v", msg.result)
	}
	a.handleUpdateTarget(msg)
	if a.updateBusy {
		t.Error("updateBusy should clear after install")
	}
	if !strings.Contains(a.updateNotice, "downgrade") || !strings.Contains(a.updateNotice, "1.2.2") {
		t.Errorf("updateNotice = %q", a.updateNotice)
	}
	if !strings.Contains(a.updateNotice, "restart") || !strings.Contains(a.updateNotice, "tash.exe") {
		t.Errorf("updateNotice missing install/restart details: %q", a.updateNotice)
	}
	if !strings.Contains(a.toast, "Downgrade") || !strings.Contains(a.toast, "installed") || !strings.Contains(a.toast, "restart") {
		t.Errorf("toast = %q", a.toast)
	}
}

func TestCheckForUpdateInstallsAvailableVersion(t *testing.T) {
	cfg := demoCfg()
	cfg.TermsAccepted = true
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)

	origCheck, origInstall := updateCheckFunc, updateInstallFunc
	updateCheckFunc = func(ctx context.Context, beta bool) (update.Info, error) {
		return update.Info{Current: "1.2.2", Latest: "1.2.3", Branch: "main", Available: true}, nil
	}
	var gotRef, gotVer string
	updateInstallFunc = func(ctx context.Context, ref, ver string) (update.Result, error) {
		gotRef, gotVer = ref, ver
		return update.Result{
			Current: "1.2.2", Version: ver, Ref: ref, Action: "upgrade",
			Executable: "/home/user/.local/bin/tash", Method: "release-binary",
			RestartRequired: true,
		}, nil
	}
	t.Cleanup(func() { updateCheckFunc, updateInstallFunc = origCheck, origInstall })

	msg := collectUpdateMsg(t, a.checkForUpdate())
	if msg.err != nil {
		t.Fatalf("check/install err: %v", msg.err)
	}
	if gotRef != "main" || gotVer != "1.2.3" {
		t.Fatalf("installed ref=%q version=%q", gotRef, gotVer)
	}
	cmd := a.handleUpdateCheck(msg)
	_ = cmd
	if a.updateBusy {
		t.Error("updateBusy should clear")
	}
	if !strings.Contains(a.updateNotice, "installed") || !strings.Contains(a.updateNotice, "restart") {
		t.Errorf("updateNotice = %q", a.updateNotice)
	}
	if !strings.Contains(a.toast, "installed") || !strings.Contains(a.toast, "restart") {
		t.Errorf("toast = %q", a.toast)
	}
}

func collectUpdateMsg(t *testing.T, cmd tea.Cmd) updateCheckMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	msg := cmd()
	var cmds []tea.Cmd
	switch m := msg.(type) {
	case tea.BatchMsg:
		cmds = append(cmds, m...)
	default:
		cmds = append(cmds, func() tea.Msg { return msg })
	}
	for _, c := range cmds {
		if c == nil {
			continue
		}
		switch m := c().(type) {
		case updateCheckMsg:
			return m
		case tea.BatchMsg:
			return collectUpdateMsg(t, tea.Batch(m...))
		}
	}
	t.Fatal("no updateCheckMsg produced")
	return updateCheckMsg{}
}

func TestDownloadVersionRejectsInvalidRef(t *testing.T) {
	cfg := demoCfg()
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)
	cmd := a.downloadVersion("../evil")
	if cmd == nil || a.updateBusy {
		t.Fatal("invalid ref should be rejected before starting an install")
	}
	if !strings.Contains(a.toast, "Invalid") {
		t.Errorf("toast = %q", a.toast)
	}
}
