// Package platform centralizes the small pile of OS differences Tash needs:
// config locations, shell selection, executable discovery, elevation checks
// and opening files or URLs in the desktop environment.
package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// BaseDir returns Tash's configuration root without creating it.
// TASH_HOME overrides the default, which makes portable installs easy.
func BaseDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("TASH_HOME")); v != "" {
		abs, err := filepath.Abs(expandHome(v))
		if err != nil {
			return "", err
		}
		return abs, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "Tash"), nil
}

// ConfigDir returns Tash's configuration root, creating it if needed.
func ConfigDir() (string, error) {
	dir, err := BaseDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func subdir(name string) (string, error) {
	base, err := ConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func DataDir() (string, error)    { return subdir("data") }
func StacksDir() (string, error)  { return subdir("stacks") }
func PluginsDir() (string, error) { return subdir("plugins") }
func InboxDir() (string, error)   { return subdir("inbox") }
func NASDir() (string, error)     { return subdir("nas") }
func LogsDir() (string, error)    { return subdir("logs") }
func CacheDir() (string, error)   { return subdir("cache") }

func HomeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

func Hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "unknown"
	}
	return h
}

func IsWindows() bool { return runtime.GOOS == "windows" }
func IsDarwin() bool  { return runtime.GOOS == "darwin" }
func IsLinux() bool   { return runtime.GOOS == "linux" }

// Current returns the GOOS value (windows, darwin, linux, freebsd, ...).
func Current() string { return runtime.GOOS }

func IsWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return true
	}
	if !IsLinux() {
		return false
	}
	b, err := os.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// ArchLabel returns a friendly CPU architecture name.
func ArchLabel() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "386":
		return "x86"
	case "arm64":
		return "arm64"
	case "arm":
		return "arm"
	default:
		return runtime.GOARCH
	}
}

// Which resolves the first existing executable from a list of names or paths.
// Absolute paths and ~/ paths are checked directly; bare names use PATH.
func Which(candidates ...string) string {
	for _, c := range candidates {
		if c == "" {
			continue
		}
		c = expandHome(c)
		if filepath.IsAbs(c) {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c
			}
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h := HomeDir(); h != "" {
			if p == "~" {
				return h
			}
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

// ShellCommand returns the platform shell invocation for a command line.
// Windows uses PowerShell (commands in the catalog are written for it);
// Unix uses /bin/sh for POSIX predictability.
func ShellCommand(line string) (string, []string) {
	if IsWindows() {
		ps := os.Getenv("TASH_PWSH")
		if ps == "" {
			ps = Which("pwsh", "powershell.exe", "powershell")
		}
		if ps == "" {
			comspec := os.Getenv("ComSpec")
			if comspec == "" {
				comspec = "cmd.exe"
			}
			return comspec, []string{"/c", line}
		}
		return ps, []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", line}
	}
	sh := "/bin/sh"
	if st, err := os.Stat(sh); err != nil || st.IsDir() {
		sh = "sh"
	}
	return sh, []string{"-c", line}
}

// OpenCommand returns the command that opens a file, folder or URL with the
// user's default handler.
func OpenCommand(target string) (string, []string) {
	if IsWindows() {
		if isURL(target) {
			return "rundll32", []string{"url.dll,FileProtocolHandler", target}
		}
		return "explorer", []string{target}
	}
	if IsDarwin() {
		return "open", []string{target}
	}
	return "xdg-open", []string{target}
}

func BrowserCommand(url string) (string, []string) { return OpenCommand(url) }

// GUIOpenCommand returns the command that opens target with the user's
// default GUI application, or ok=false when no desktop opener is available
// (for example a headless Linux session without xdg-open). Callers that
// preview media should silently do nothing when ok is false.
func GUIOpenCommand(target string) (string, []string, bool) {
	if strings.TrimSpace(target) == "" {
		return "", nil, false
	}
	if IsWindows() {
		if isURL(target) {
			if p := Which("rundll32", "rundll32.exe"); p != "" {
				return p, []string{"url.dll,FileProtocolHandler", target}, true
			}
			return "", nil, false
		}
		if p := Which("explorer.exe", "explorer"); p != "" {
			return p, []string{target}, true
		}
		return "", nil, false
	}
	if IsDarwin() {
		if p := Which("open"); p != "" {
			return p, []string{target}, true
		}
		return "", nil, false
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("WSL_DISTRO_NAME") == "" {
		return "", nil, false
	}
	if p := Which("xdg-open"); p != "" {
		return p, []string{target}, true
	}
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		if p := Which("wslview", "explorer.exe"); p != "" {
			return p, []string{target}, true
		}
	}
	return "", nil, false
}

func isURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// ShellName is a friendly name for the shell hosting Tash.
func ShellName() string {
	if IsWindows() {
		if os.Getenv("PSModulePath") != "" {
			return "PowerShell"
		}
		if os.Getenv("ComSpec") != "" {
			return filepath.Base(os.Getenv("ComSpec"))
		}
		return "cmd"
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		return "sh"
	}
	return filepath.Base(sh)
}

func TerminalName() string {
	switch {
	case os.Getenv("WT_SESSION") != "":
		return "Windows Terminal"
	case os.Getenv("WEZTERM_EXECUTABLE") != "":
		return "WezTerm"
	case os.Getenv("TERM_PROGRAM") != "":
		return os.Getenv("TERM_PROGRAM")
	case os.Getenv("ALACRITTY_SOCKET") != "":
		return "Alacritty"
	case os.Getenv("KITTY_WINDOW_ID") != "":
		return "kitty"
	case os.Getenv("TERM") != "":
		return os.Getenv("TERM")
	default:
		return "unknown"
	}
}

// SafeName reduces arbitrary text to a conservative file name.
func SafeName(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('_')
		default:
			if r > 127 {
				b.WriteRune('_')
			}
		}
	}
	out := strings.Trim(b.String(), "._-")
	if len(out) > 100 {
		out = out[:100]
	}
	if out == "" {
		out = "file"
	}
	return out
}

func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
