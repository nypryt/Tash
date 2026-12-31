package ui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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

func TestDownloadVersionAllowsDowngradeAndPreservesConfig(t *testing.T) {
	cfg := demoCfg()
	cfg.TermsAccepted = true
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)

	origResolve, origDownload, origDest := updateResolveFunc, updateDownloadRefFunc, updateDestDir
	var gotRef, gotDest string
	updateResolveFunc = func(ctx context.Context, target string) (string, string, error) {
		if target != "1.2.2" {
			t.Errorf("resolved target = %q", target)
		}
		return "V.1.2.2", "1.2.2", nil
	}
	updateDownloadRefFunc = func(ctx context.Context, ref, dest string) (string, error) {
		gotRef, gotDest = ref, dest
		return dest + "/Tash-V.1.2.2-source.zip", nil
	}
	updateDestDir = func() string { return "updates" }
	t.Cleanup(func() {
		updateResolveFunc, updateDownloadRefFunc, updateDestDir = origResolve, origDownload, origDest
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
		t.Fatalf("download err: %v", msg.err)
	}
	if gotRef != "V.1.2.2" || gotDest != "updates" || msg.version != "1.2.2" || msg.compare != -1 {
		t.Fatalf("target msg = %+v ref=%q dest=%q", msg, gotRef, gotDest)
	}
	a.handleUpdateTarget(msg)
	if a.updateBusy {
		t.Error("updateBusy should clear after download")
	}
	if !strings.Contains(a.updateNotice, "downgrade") || !strings.Contains(a.updateNotice, "1.2.2") {
		t.Errorf("updateNotice = %q", a.updateNotice)
	}
	if !strings.Contains(a.toast, "Downgrade") || !strings.Contains(a.toast, "Tash-V.1.2.2-source.zip") {
		t.Errorf("toast = %q", a.toast)
	}
}

func TestDownloadVersionRejectsInvalidRef(t *testing.T) {
	cfg := demoCfg()
	a := NewApp(cfg, "", true)
	t.Cleanup(a.cancel)
	cmd := a.downloadVersion("../evil")
	if cmd == nil || a.updateBusy {
		t.Fatal("invalid ref should be rejected before starting a download")
	}
	if !strings.Contains(a.toast, "Invalid") {
		t.Errorf("toast = %q", a.toast)
	}
}
