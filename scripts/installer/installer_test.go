package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRenderProfileBlockQuotesAndPath(t *testing.T) {
	block := renderProfileBlock(`/home/o'neil/.config/Tash`, "/home/o'neil/.local/bin", "/opt/go/bin")
	if !strings.Contains(block, profileBlockStart) || !strings.Contains(block, profileBlockEnd) {
		t.Fatalf("block markers missing:\n%s", block)
	}
	if !strings.Contains(block, `export TASH_HOME='/home/o'\''neil/.config/Tash'`) {
		t.Errorf("TASH_HOME not safely single-quoted:\n%s", block)
	}
	if !strings.Contains(block, `export PATH='/home/o'\''neil/.local/bin':'/opt/go/bin':"$PATH"`) {
		t.Errorf("PATH not safely quoted:\n%s", block)
	}
}

func TestReplaceProfileBlockIdempotentAndPreservesContent(t *testing.T) {
	block := renderProfileBlock("/home/u/.config/Tash", "/home/u/.local/bin", "")
	original := "alias ll='ls -l'\n\nexport EDITOR=vim\n"
	first := replaceProfileBlock(original, block)
	if !strings.HasPrefix(first, original) {
		t.Fatalf("existing content was not preserved:\n%s", first)
	}
	second := replaceProfileBlock(first, block)
	if second != first {
		t.Fatalf("replaceProfileBlock is not idempotent:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
	if strings.Count(second, profileBlockStart) != 1 {
		t.Fatalf("expected exactly one installer block, got:\n%s", second)
	}

	// Upgrading the block replaces the old one in place of appending a second.
	newBlock := renderProfileBlock("/home/u/.config/Tash", "/home/u/opt/bin", "/home/u/.local/go/bin")
	third := replaceProfileBlock(first, newBlock)
	if strings.Count(third, profileBlockStart) != 1 || strings.Contains(third, "/home/u/.local/bin") {
		t.Fatalf("old block was not replaced:\n%s", third)
	}
	if !strings.HasPrefix(third, original) {
		t.Fatalf("existing content changed during replacement:\n%s", third)
	}
	if replaceProfileBlock(third, newBlock) != third {
		t.Fatal("upgraded block is not stable on rerun")
	}
}

func TestReplaceProfileBlockHandlesMissingEndMarker(t *testing.T) {
	block := renderProfileBlock("/h/.config/Tash", "/h/.local/bin", "")
	input := "before\n# >>> tash installer >>>\nold stuff\n"
	got := replaceProfileBlock(input, block)
	if strings.Contains(got, "old stuff") || !strings.HasPrefix(got, "before\n") || strings.Count(got, profileBlockStart) != 1 {
		t.Fatalf("broken block not repaired:\n%s", got)
	}
}

func TestVerifyTermsAccepted(t *testing.T) {
	good := []byte(`{"version":"1.0","accepted":true,"terms_version":"1.0"}`)
	if err := verifyTermsAccepted(good); err != nil {
		t.Fatalf("accepted config rejected: %v", err)
	}
	bad := []byte(`{"version":"1.0","accepted":false}`)
	if err := verifyTermsAccepted(bad); err == nil {
		t.Fatal("accepted=false should fail")
	}
	if err := verifyTermsAccepted([]byte("not json")); err == nil {
		t.Fatal("invalid JSON should fail")
	}
}

func TestAcceptTermsInputs(t *testing.T) {
	for _, input := range []string{
		"y\n", "Y", "yes\n", "YES\r\n", " Yes \r\n", "yep\n", "yea\n", "yeah\n",
		"sure\n", "Accept\n", "ACCEPTED\n", "ok\n", "I agree\n", "affirmative\n",
	} {
		var out strings.Builder
		if err := acceptTerms(false, strings.NewReader(input), &out); err != nil {
			t.Errorf("acceptTerms(%q): %v", input, err)
		}
		if !strings.Contains(out.String(), "[y/N]") {
			t.Errorf("acceptTerms(%q) prompt = %q, want [y/N]", input, out.String())
		}
	}
	for _, input := range []string{"", "\n", "\r\n", "no\n", "n\n", "nope\n", "YES NO\n", "yess\n", "maybe\n", "0\n"} {
		var out strings.Builder
		if err := acceptTerms(false, strings.NewReader(input), &out); err == nil {
			t.Errorf("acceptTerms(%q) should have been declined", input)
		}
	}
	var out strings.Builder
	if err := acceptTerms(true, strings.NewReader(""), &out); err != nil {
		t.Errorf("--accept-terms should not read stdin: %v", err)
	}
}

func TestParseOptions(t *testing.T) {
	o, err := parseOptions([]string{"--accept-terms", "--no-tools", "--dir", "/tmp/x", "--home=/tmp/h"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if !o.acceptTerms || !o.noTools || o.dir != "/tmp/x" || o.home != "/tmp/h" {
		t.Fatalf("unexpected options: %+v", o)
	}
	if _, err := parseOptions([]string{"--bogus"}); err == nil {
		t.Fatal("unknown flag should fail")
	}
	if _, err := parseOptions([]string{"extra"}); err == nil {
		t.Fatal("positional argument should fail")
	}
}

func TestMakeInstallPlanOverrides(t *testing.T) {
	home := t.TempDir()
	prefix := filepath.Join(home, "prefix")
	tashHome := filepath.Join(home, "thome")
	plan, err := makeInstallPlan(options{dir: prefix, home: tashHome})
	if err != nil {
		t.Fatalf("makeInstallPlan: %v", err)
	}
	if plan.tashHome != tashHome {
		t.Errorf("tashHome = %q, want %q", plan.tashHome, tashHome)
	}
	if runtime.GOOS == "windows" {
		if plan.binPath != filepath.Join(prefix, "tash.exe") {
			t.Errorf("binPath = %q", plan.binPath)
		}
		if plan.docsDir != prefix {
			t.Errorf("docsDir = %q", plan.docsDir)
		}
	} else {
		if plan.binPath != filepath.Join(prefix, "bin", "tash") {
			t.Errorf("binPath = %q", plan.binPath)
		}
		if plan.docsDir != filepath.Join(prefix, "share", "tash") {
			t.Errorf("docsDir = %q", plan.docsDir)
		}
	}
}

func TestMakeInstallPlanPrefixAlias(t *testing.T) {
	home := t.TempDir()
	prefix := filepath.Join(home, "aliased")
	plan, err := makeInstallPlan(options{prefix: prefix, home: filepath.Join(home, "h")})
	if err != nil {
		t.Fatalf("makeInstallPlan: %v", err)
	}
	if runtime.GOOS == "windows" {
		if plan.binDir != prefix {
			t.Errorf("binDir = %q, want %q", plan.binDir, prefix)
		}
	} else if plan.binDir != filepath.Join(prefix, "bin") {
		t.Errorf("binDir = %q", plan.binDir)
	}
}

func TestSafeArchivePathRejectsEscape(t *testing.T) {
	dest := t.TempDir()
	if _, err := safeArchivePath(dest, "../evil.txt"); err == nil {
		t.Fatal("parent path should be rejected")
	}
	if _, err := safeArchivePath(dest, "go/bin/go"); err != nil {
		t.Fatalf("regular archive path rejected: %v", err)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "file.txt")
	if err := writeFileAtomic(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "hello" {
		t.Fatalf("read back = %q, %v", b, err)
	}
	if err := writeFileAtomic(path, []byte("replaced"), 0o644); err != nil {
		t.Fatalf("replace: %v", err)
	}
	b, _ = os.ReadFile(path)
	if string(b) != "replaced" {
		t.Fatalf("replacement = %q", b)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tash-install-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestUpsertProfileFile(t *testing.T) {
	rc := filepath.Join(t.TempDir(), ".profile")
	block := renderProfileBlock("/h/th", "/h/bin", "")
	if err := upsertProfileFile(rc, block); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	first, _ := os.ReadFile(rc)
	if err := upsertProfileFile(rc, block); err != nil {
		t.Fatalf("upsert twice: %v", err)
	}
	second, _ := os.ReadFile(rc)
	if string(first) != string(second) {
		t.Fatalf("profile changed on rerun:\n%s\n---\n%s", first, second)
	}
}

func TestToolPromptsShareReaderAndRespectAnswers(t *testing.T) {
	oldLook, oldTS, oldGo := toolLookPath, installTailscaleFn, installGoFn
	defer func() { toolLookPath, installTailscaleFn, installGoFn = oldLook, oldTS, oldGo }()
	toolLookPath = func(string, ...string) string { return "" }
	calls := []string{}
	installTailscaleFn = func(installPlan, io.Writer, io.Writer) { calls = append(calls, "tailscale") }
	installGoFn = func(installPlan, io.Writer, io.Writer) string {
		calls = append(calls, "go")
		return "/tmp/go-bin"
	}
	plan := installPlan{goos: "linux", arch: "amd64", userHome: t.TempDir()}
	var out strings.Builder
	// Terms accept, then decline Tailscale, then accept Go: all read from one
	// buffered stream passed through several prompts.
	r := bufio.NewReader(strings.NewReader("y\nn\nyes\n"))
	if err := acceptTermsWithReader(false, r, &out); err != nil {
		t.Fatalf("terms: %v", err)
	}
	extra := installToolsWithReader(plan, options{}, r, &out, io.Discard)
	if len(calls) != 1 || calls[0] != "go" {
		t.Fatalf("calls = %v, want only go", calls)
	}
	if extra != "/tmp/go-bin" {
		t.Fatalf("extra path = %q", extra)
	}
	if !strings.Contains(out.String(), "Install Tailscale now? [Y/n]") || !strings.Contains(out.String(), "Install the Go toolchain now? [Y/n]") {
		t.Fatalf("prompts missing:\n%s", out.String())
	}
	// Skip flags suppress prompts and installs entirely.
	calls = nil
	out.Reset()
	r = bufio.NewReader(strings.NewReader(""))
	installToolsWithReader(plan, options{skipTailscale: true, skipGo: true}, r, &out, io.Discard)
	if len(calls) != 0 || !strings.Contains(out.String(), "Skipped Tailscale (--skip-tailscale)") || !strings.Contains(out.String(), "Skipped Go (--skip-go)") {
		t.Fatalf("skip flags not honored: calls=%v out=%s", calls, out.String())
	}
	// Already-installed tools are reported without prompting.
	toolLookPath = func(string, ...string) string { return "/usr/bin/tool" }
	out.Reset()
	r = bufio.NewReader(strings.NewReader(""))
	installToolsWithReader(plan, options{}, r, &out, io.Discard)
	if strings.Contains(out.String(), "Install") || !strings.Contains(out.String(), "already installed") {
		t.Fatalf("installed tools should not prompt:\n%s", out.String())
	}
}

func TestPromptYesDefaultsAndReprompts(t *testing.T) {
	cases := []struct {
		in   string
		def  bool
		want bool
	}{
		{"", true, true},
		{"", false, false},
		{"\n", true, true},
		{"\n", false, false},
		{"no\n", true, false},
		{"maybe\nn\n", true, false},
		{"maybe\ny\n", false, true},
	}
	for _, tc := range cases {
		var out strings.Builder
		got := promptYes(bufio.NewReader(strings.NewReader(tc.in)), &out, "Install?", tc.def)
		if got != tc.want {
			t.Errorf("promptYes(%q, %v) = %v, want %v", tc.in, tc.def, got, tc.want)
		}
	}
}
