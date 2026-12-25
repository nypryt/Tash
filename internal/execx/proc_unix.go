//go:build !windows

package execx

import (
	"os/exec"
	"syscall"
)

// configureProcessTree puts the child in its own process group so a timeout
// or cancellation can terminate descendants that inherited the group.
func configureProcessTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		p := cmd.Process
		if p == nil {
			return nil
		}
		// Setpgid made the child's PID its process-group ID. Kill the whole
		// group even if the leader already exited but descendants hold pipes.
		if err := syscall.Kill(-p.Pid, syscall.SIGKILL); err == nil {
			return nil
		}
		return p.Kill()
	}
}
