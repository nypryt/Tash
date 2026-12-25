package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestBaseDirAndConfigDirs(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "tash-home")
	t.Setenv("TASH_HOME", home)

	got, err := BaseDir()
	if err != nil || got != home {
		t.Fatalf("BaseDir() = (%q, %v), want %q", got, err, home)
	}
	funcs := []struct {
		name string
		fn   func() (string, error)
	}{
		{"ConfigDir", ConfigDir},
		{"DataDir", DataDir},
		{"StacksDir", StacksDir},
		{"PluginsDir", PluginsDir},
		{"InboxDir", InboxDir},
		{"NASDir", NASDir},
		{"LogsDir", LogsDir},
		{"CacheDir", CacheDir},
	}
	for _, tc := range funcs {
		dir, err := tc.fn()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !strings.HasPrefix(dir, home) {
			t.Errorf("%s = %q, want under %q", tc.name, dir, home)
		}
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			t.Errorf("%s did not create directory %q: %v", tc.name, dir, err)
		}
		if runtime.GOOS != "windows" {
			if perm := st.Mode().Perm(); perm&0o077 != 0 {
				t.Errorf("%s permissions = %04o, want owner-only", tc.name, perm)
			}
		}
	}

	// Relative TASH_HOME is resolved against the working directory.
	t.Setenv("TASH_HOME", filepath.Join("relative", "tash"))
	rel, err := BaseDir()
	if err != nil || !filepath.IsAbs(rel) || !strings.HasSuffix(rel, filepath.Join("relative", "tash")) {
		t.Errorf("relative BaseDir() = (%q, %v)", rel, err)
	}

	// TASH_HOME may use ~ expansion.
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("TASH_HOME", "~/tash-data")
	expanded, err := BaseDir()
	if err != nil || expanded != filepath.Join(tmp, "tash-data") {
		t.Errorf("tilde BaseDir() = (%q, %v), want %q", expanded, err, filepath.Join(tmp, "tash-data"))
	}

	// Without TASH_HOME the config dir ends in Tash.
	t.Setenv("TASH_HOME", "")
	def, err := BaseDir()
	if err != nil || def == "" || filepath.Base(def) != "Tash" {
		t.Errorf("default BaseDir() = (%q, %v)", def, err)
	}

	// A TASH_HOME that is a regular file produces an error instead of being
	// silently replaced or ignored.
	blocker := filepath.Join(tmp, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TASH_HOME", blocker)
	if _, err := ConfigDir(); err == nil {
		t.Error("ConfigDir with a regular-file TASH_HOME should fail")
	}
	if _, err := DataDir(); err == nil {
		t.Error("DataDir with a regular-file TASH_HOME should fail")
	}
}

func TestConfigDirConcurrentCreation(t *testing.T) {
	t.Setenv("TASH_HOME", filepath.Join(t.TempDir(), "shared"))
	var wg sync.WaitGroup
	paths := make([]string, 8)
	errs := make([]error, 8)
	for i := range paths {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 3 {
			case 0:
				paths[i], errs[i] = ConfigDir()
			case 1:
				paths[i], errs[i] = PluginsDir()
			default:
				paths[i], errs[i] = InboxDir()
			}
		}(i)
	}
	wg.Wait()
	for i := range paths {
		if errs[i] != nil || paths[i] == "" {
			t.Errorf("concurrent dir[%d] = (%q, %v)", i, paths[i], errs[i])
		}
	}
}

func TestWhichLookupAndTilde(t *testing.T) {
	if got := Which(""); got != "" {
		t.Errorf("Which(\"\") = %q", got)
	}
	if got := Which("tash-definitely-missing-binary-xyz"); got != "" {
		t.Errorf("Which(missing) = %q", got)
	}
	if got := Which(t.TempDir()); got != "" {
		t.Errorf("Which(directory) = %q, want empty", got)
	}

	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "tashtesttool"
	fileName := name
	if runtime.GOOS == "windows" {
		fileName += ".exe"
	}
	tool := filepath.Join(binDir, fileName)
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tool, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := Which(tool); got != tool {
		t.Errorf("Which(absolute) = %q, want %q", got, tool)
	}
	if got := Which(binDir); got != "" {
		t.Errorf("Which(abs directory) = %q, want empty", got)
	}

	t.Setenv("PATH", binDir)
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".EXE;.CMD;.BAT")
	}
	if got := Which(name); got != tool {
		t.Errorf("Which(PATH lookup) = %q, want %q", got, tool)
	}

	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	if got := Which("~/bin/" + fileName); got != tool {
		t.Errorf("Which(~/bin) = %q, want %q", got, tool)
	}
	if got := expandHome("~"); got != tmp {
		t.Errorf("expandHome(~) = %q, want %q", got, tmp)
	}
	if got := expandHome("~someone/x"); got != "~someone/x" {
		t.Errorf("expandHome(~user) = %q", got)
	}
	if got := expandHome("~/x"); got != filepath.Join(tmp, "x") {
		t.Errorf("expandHome(~/x) = %q", got)
	}
}

func TestShellAndOpenCommands(t *testing.T) {
	line := "echo hello"
	name, args := ShellCommand(line)
	if name == "" || len(args) == 0 || args[len(args)-1] != line {
		t.Fatalf("ShellCommand = (%q, %v)", name, args)
	}
	switch runtime.GOOS {
	case "windows":
		t.Setenv("TASH_PWSH", "custom-pwsh.exe")
		name, args = ShellCommand(line)
		if name != "custom-pwsh.exe" || strings.Join(args, " ") != "-NoProfile -ExecutionPolicy Bypass -Command echo hello" {
			t.Errorf("Windows ShellCommand with TASH_PWSH = (%q, %v)", name, args)
		}
		t.Setenv("TASH_PWSH", "")
		t.Setenv("PATH", t.TempDir())
		t.Setenv("ComSpec", `C:\Windows\System32\cmd.exe`)
		name, args = ShellCommand(line)
		if name != `C:\Windows\System32\cmd.exe` || strings.Join(args, " ") != `/c echo hello` {
			t.Errorf("Windows ShellCommand fallback = (%q, %v)", name, args)
		}
	default:
		if len(args) != 2 || args[0] != "-c" || (name != "/bin/sh" && name != "sh") {
			t.Errorf("Unix ShellCommand = (%q, %v)", name, args)
		}
	}

	open, oargs := OpenCommand("https://example.com/a")
	switch runtime.GOOS {
	case "windows":
		if open != "rundll32" || len(oargs) != 2 || oargs[0] != "url.dll,FileProtocolHandler" || oargs[1] != "https://example.com/a" {
			t.Errorf("Windows OpenCommand(url) = (%q, %v)", open, oargs)
		}
		if open, oargs = OpenCommand(`C:\tmp\file.txt`); open != "explorer" || len(oargs) != 1 {
			t.Errorf("Windows OpenCommand(file) = (%q, %v)", open, oargs)
		}
	case "darwin":
		if open != "open" || len(oargs) != 1 {
			t.Errorf("darwin OpenCommand = (%q, %v)", open, oargs)
		}
	default:
		if open != "xdg-open" || len(oargs) != 1 {
			t.Errorf("Unix OpenCommand = (%q, %v)", open, oargs)
		}
	}
	bn, bargs := BrowserCommand("HTTP://example.com")
	if bn == "" || len(bargs) == 0 {
		t.Errorf("BrowserCommand = (%q, %v)", bn, bargs)
	}
}

func TestShellTerminalAndEnvironmentHelpers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("PSModulePath", "x")
		t.Setenv("ComSpec", `C:\Windows\System32\cmd.exe`)
		if got := ShellName(); got != "PowerShell" {
			t.Errorf("ShellName with PSModulePath = %q", got)
		}
		t.Setenv("PSModulePath", "")
		if got := ShellName(); got != "cmd.exe" {
			t.Errorf("ShellName with ComSpec = %q", got)
		}
		t.Setenv("ComSpec", "")
		if got := ShellName(); got != "cmd" {
			t.Errorf("ShellName with no env = %q", got)
		}
	} else {
		t.Setenv("SHELL", "/bin/zsh")
		if got := ShellName(); got != "zsh" {
			t.Errorf("ShellName = %q, want zsh", got)
		}
		t.Setenv("SHELL", "")
		if got := ShellName(); got != "sh" {
			t.Errorf("ShellName empty = %q, want sh", got)
		}
	}

	for _, k := range []string{"WT_SESSION", "WEZTERM_EXECUTABLE", "TERM_PROGRAM", "ALACRITTY_SOCKET", "KITTY_WINDOW_ID", "TERM"} {
		t.Setenv(k, "")
	}
	if got := TerminalName(); got != "unknown" {
		t.Errorf("TerminalName empty = %q", got)
	}
	t.Setenv("WT_SESSION", "1")
	if got := TerminalName(); got != "Windows Terminal" {
		t.Errorf("TerminalName WT = %q", got)
	}
	t.Setenv("WT_SESSION", "")
	t.Setenv("WEZTERM_EXECUTABLE", "wezterm")
	if got := TerminalName(); got != "WezTerm" {
		t.Errorf("TerminalName WezTerm = %q", got)
	}
	t.Setenv("WEZTERM_EXECUTABLE", "")
	t.Setenv("TERM_PROGRAM", "iTerm.app")
	if got := TerminalName(); got != "iTerm.app" {
		t.Errorf("TerminalName TERM_PROGRAM = %q", got)
	}
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("ALACRITTY_SOCKET", "sock")
	if got := TerminalName(); got != "Alacritty" {
		t.Errorf("TerminalName Alacritty = %q", got)
	}
	t.Setenv("ALACRITTY_SOCKET", "")
	t.Setenv("KITTY_WINDOW_ID", "1")
	if got := TerminalName(); got != "kitty" {
		t.Errorf("TerminalName kitty = %q", got)
	}
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("TERM", "xterm-256color")
	if got := TerminalName(); got != "xterm-256color" {
		t.Errorf("TerminalName TERM = %q", got)
	}

	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	if !IsWSL() {
		t.Error("IsWSL should be true with WSL_DISTRO_NAME set")
	}
	t.Setenv("WSL_DISTRO_NAME", "")
	t.Setenv("WSL_INTEROP", "/run/WSL/1_interop")
	if !IsWSL() {
		t.Error("IsWSL should be true with WSL_INTEROP set")
	}
}

func TestSafeNameArchAndHost(t *testing.T) {
	cases := map[string]string{
		"":                       "file",
		" report.pdf ":           "report.pdf",
		"my file.txt":            "my_file.txt",
		"a/b\\c:d*e?f":           "abcdef",
		"...---___":              "file",
		"café.txt":               "caf_.txt",
		strings.Repeat("a", 150): strings.Repeat("a", 100),
	}
	for in, want := range cases {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ArchLabel(); got == "" {
		t.Error("ArchLabel is empty")
	}
	if got := Current(); got != runtime.GOOS {
		t.Errorf("Current() = %q, want %q", got, runtime.GOOS)
	}
	if IsWindows() != (runtime.GOOS == "windows") || IsDarwin() != (runtime.GOOS == "darwin") || IsLinux() != (runtime.GOOS == "linux") {
		t.Error("OS predicates disagree with runtime.GOOS")
	}
	if Hostname() == "" {
		t.Error("Hostname is empty")
	}
	tmp := t.TempDir()
	f := filepath.Join(tmp, "file")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !Exists(f) || !Exists(tmp) || Exists(filepath.Join(tmp, "missing")) {
		t.Error("Exists returned unexpected results")
	}
}
