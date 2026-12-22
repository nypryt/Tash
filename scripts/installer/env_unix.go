//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func applyUserEnvironment(plan installPlan, opts options, extraPath string, stdout io.Writer) (string, error) {
	if err := os.MkdirAll(plan.tashHome, 0o755); err != nil {
		return "", fmt.Errorf("create TASH_HOME: %w", err)
	}
	_ = os.Setenv("TASH_HOME", plan.tashHome)
	prependProcessPath(plan.binDir)
	if extraPath != "" {
		prependProcessPath(extraPath)
	}
	if opts.noPath {
		fmt.Fprintf(stdout, "==> TASH_HOME = %s (current session only; --no-path)\n", plan.tashHome)
		return "", nil
	}

	block := renderProfileBlock(plan.tashHome, plan.binDir, extraPath)
	rcFiles := []string{filepath.Join(plan.userHome, ".profile")}
	switch filepath.Base(os.Getenv("SHELL")) {
	case "bash":
		rcFiles = append(rcFiles, filepath.Join(plan.userHome, ".bashrc"))
	case "zsh":
		rcFiles = append(rcFiles, filepath.Join(plan.userHome, ".zshrc"))
	}
	written := make([]string, 0, len(rcFiles))
	for _, rc := range rcFiles {
		if err := upsertProfileFile(rc, block); err != nil {
			return "", fmt.Errorf("update shell profile %s: %w", rc, err)
		}
		written = append(written, rc)
	}
	fmt.Fprintf(stdout, "==> TASH_HOME = %s and PATH saved in %s\n", plan.tashHome, strings.Join(written, ", "))
	return "TASH_HOME and PATH added to " + strings.Join(written, ", "), nil
}

func runningAsRoot() bool { return os.Geteuid() == 0 }

func shouldPauseAtEnd() bool { return false }

func prependProcessPath(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	cur := os.Getenv("PATH")
	for _, p := range filepath.SplitList(cur) {
		if p == dir {
			return
		}
	}
	if cur == "" {
		_ = os.Setenv("PATH", dir)
	} else {
		_ = os.Setenv("PATH", dir+string(os.PathListSeparator)+cur)
	}
}
