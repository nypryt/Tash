//go:build windows

package platform

import (
	"bytes"
	"os/exec"
)

// Admin reports whether the current process can perform machine-wide changes.
func Admin() bool {
	cmd := exec.Command("whoami", "/groups")
	cmd.SysProcAttr = HideWindow()
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return bytes.Contains(out, []byte("S-1-16-12288")) ||
		bytes.Contains(out, []byte("S-1-16-16384"))
}
