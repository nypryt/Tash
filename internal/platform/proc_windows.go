//go:build windows

package platform

import "syscall"

const createNoWindow = 0x08000000

// HideWindow prevents a console flash when Tash shells out on Windows.
func HideWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
