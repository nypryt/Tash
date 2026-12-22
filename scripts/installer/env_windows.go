//go:build windows

package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser = 0x80000001
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	regSZ           = 1
	regExpandSZ     = 2
)

var (
	advapi32                  = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW         = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW      = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW        = advapi32.NewProc("RegSetValueExW")
	procRegCloseKey           = advapi32.NewProc("RegCloseKey")
	user32                    = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeoutW   = user32.NewProc("SendMessageTimeoutW")
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode        = kernel32.NewProc("GetConsoleMode")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
)

func openUserEnvKey(access uint32) (uintptr, error) {
	subkey, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return 0, err
	}
	var h uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		uintptr(hkeyCurrentUser),
		uintptr(unsafe.Pointer(subkey)),
		0,
		uintptr(access),
		uintptr(unsafe.Pointer(&h)),
	)
	if r != 0 {
		return 0, syscall.Errno(r)
	}
	return h, nil
}

func queryUserEnv(name string) (value string, valueType uint32, found bool, err error) {
	h, err := openUserEnvKey(keyQueryValue)
	if err != nil {
		return "", 0, false, err
	}
	defer procRegCloseKey.Call(h)
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", 0, false, err
	}
	var size uint32
	r, _, _ := procRegQueryValueExW.Call(
		h,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&valueType)),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	if r == uintptr(syscall.ERROR_FILE_NOT_FOUND) {
		return "", 0, false, nil
	}
	if r != 0 {
		return "", 0, false, syscall.Errno(r)
	}
	if size == 0 {
		return "", valueType, true, nil
	}
	buf := make([]uint16, int(size/2)+2)
	bufSize := uint32(len(buf) * 2)
	r, _, _ = procRegQueryValueExW.Call(
		h,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&valueType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufSize)),
	)
	if r != 0 {
		return "", 0, false, syscall.Errno(r)
	}
	return syscall.UTF16ToString(buf), valueType, true, nil
}

func setUserEnv(name, value string, valueType uint32) error {
	h, err := openUserEnvKey(keyQueryValue | keySetValue)
	if err != nil {
		return err
	}
	defer procRegCloseKey.Call(h)
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	utf16, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}
	r, _, _ := procRegSetValueExW.Call(
		h,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(valueType),
		uintptr(unsafe.Pointer(&utf16[0])),
		uintptr(len(utf16)*2),
	)
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func broadcastEnvChange() {
	msg, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	// HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG
	procSendMessageTimeoutW.Call(0xffff, 0x001A, 0, uintptr(unsafe.Pointer(msg)), 0x0002, 5000, 0)
}

func setProcessEnv(key, value string) {
	_ = os.Setenv(key, value)
}

// runningAsRoot is only meaningful on Unix; Windows tools use winget/MSI.
func runningAsRoot() bool { return false }

// shouldPauseAtEnd pauses only when the installer owns its console window
// (for example after a double-click in Explorer). When it is launched from an
// existing cmd/PowerShell window the console has more than one attached
// process, and when input/output is redirected there is no console at all.
func shouldPauseAtEnd() bool {
	var mode uint32
	ok, _, _ := procGetConsoleMode.Call(os.Stdin.Fd(), uintptr(unsafe.Pointer(&mode)))
	if ok == 0 {
		return false
	}
	var pids [8]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n <= 1
}

func pathContains(entries []string, dir string) bool {
	want := strings.TrimRight(strings.TrimSpace(dir), `\/`)
	for _, p := range entries {
		got := strings.TrimRight(strings.TrimSpace(p), `\/`)
		if got != "" && strings.EqualFold(got, want) {
			return true
		}
	}
	return false
}

// addUserPath appends dir to the user PATH in HKCU\Environment (preserving its
// REG_EXPAND_SZ type) and prepends it to the current process PATH.
func addUserPath(dir string) error {
	dir = strings.TrimRight(strings.TrimSpace(dir), `\/`)
	if dir == "" {
		return nil
	}
	cur, typ, found, err := queryUserEnv("Path")
	if err != nil {
		return fmt.Errorf("read user PATH: %w", err)
	}
	if !found {
		cur = ""
		typ = regExpandSZ
	}
	if typ != regSZ && typ != regExpandSZ {
		typ = regExpandSZ
	}
	parts := strings.Split(cur, ";")
	if !pathContains(parts, dir) {
		trimmed := strings.TrimRight(cur, ";")
		if trimmed == "" {
			cur = dir
		} else {
			cur = trimmed + ";" + dir
		}
		if err := setUserEnv("Path", cur, typ); err != nil {
			return fmt.Errorf("write user PATH: %w", err)
		}
	}
	procPath := os.Getenv("Path")
	procParts := strings.Split(procPath, ";")
	if !pathContains(procParts, dir) {
		if strings.TrimSpace(procPath) == "" {
			setProcessEnv("Path", dir)
		} else {
			setProcessEnv("Path", dir+";"+procPath)
		}
	}
	return nil
}

func applyUserEnvironment(plan installPlan, opts options, extraPath string, stdout io.Writer) (string, error) {
	if err := os.MkdirAll(plan.tashHome, 0o755); err != nil {
		return "", fmt.Errorf("create TASH_HOME: %w", err)
	}
	if err := setUserEnv("TASH_HOME", plan.tashHome, regSZ); err != nil {
		return "", fmt.Errorf("set user TASH_HOME: %w", err)
	}
	setProcessEnv("TASH_HOME", plan.tashHome)
	fmt.Fprintf(stdout, "==> TASH_HOME = %s (user environment)\n", plan.tashHome)

	var added []string
	if !opts.noPath {
		fmt.Fprintf(stdout, "==> Adding %s to the user PATH\n", plan.binDir)
		if err := addUserPath(plan.binDir); err != nil {
			return "", err
		}
		added = append(added, plan.binDir)
	}
	if extraPath != "" {
		// The extra tool folder (fallback Go install) is added to the process
		// PATH even with --no-path, and to the user PATH unless --no-path.
		if !pathContains(strings.Split(os.Getenv("Path"), ";"), extraPath) {
			if strings.TrimSpace(os.Getenv("Path")) == "" {
				setProcessEnv("Path", extraPath)
			} else {
				setProcessEnv("Path", extraPath+";"+os.Getenv("Path"))
			}
		}
		if !opts.noPath {
			if err := addUserPath(extraPath); err != nil {
				return "", err
			}
			added = append(added, extraPath)
		}
	}
	broadcastEnvChange()
	if len(added) > 0 {
		return "TASH_HOME and PATH saved for your user; added " + strings.Join(added, ", "), nil
	}
	if opts.noPath {
		return "TASH_HOME saved for your user; PATH left unchanged (--no-path)", nil
	}
	return "TASH_HOME saved for your user", nil
}
