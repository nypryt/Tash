//go:build !windows

package platform

import "syscall"

// HideWindow is a no-op outside Windows.
func HideWindow() *syscall.SysProcAttr { return nil }
