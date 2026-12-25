//go:build windows

package execx

import (
	"errors"
	"os"
	"os/exec"
	"strconv"

	"tash.dev/tash/internal/platform"
)

// configureProcessTree keeps the hidden-console behavior and terminates the
// child's process tree with taskkill /T when the context is cancelled. If
// taskkill is unavailable or fails, it falls back to killing the direct child.
func configureProcessTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = platform.HideWindow()
	cmd.Cancel = func() error {
		p := cmd.Process
		if p == nil {
			return nil
		}
		kill := exec.Command("taskkill", "/PID", strconv.Itoa(p.Pid), "/T", "/F")
		kill.SysProcAttr = platform.HideWindow()
		if err := kill.Run(); err == nil {
			return nil
		}
		if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
		return nil
	}
}
