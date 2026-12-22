package main

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	profileBlockStart = "# >>> tash installer >>>"
	profileBlockEnd   = "# <<< tash installer <<<"
)

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// renderProfileBlock returns the idempotent POSIX shell block that exports
// TASH_HOME and puts the Tash bin folder (and optional Go bin folder) on PATH.
func renderProfileBlock(tashHome, binDir, extraPath string) string {
	pathParts := []string{shellQuote(binDir)}
	if strings.TrimSpace(extraPath) != "" {
		pathParts = append(pathParts, shellQuote(extraPath))
	}
	pathExpr := strings.Join(pathParts, ":") + `:"$PATH"`
	return strings.Join([]string{
		profileBlockStart,
		"export TASH_HOME=" + shellQuote(tashHome),
		"export PATH=" + pathExpr,
		profileBlockEnd,
	}, "\n")
}

// replaceProfileBlock removes any previous Tash block and appends the new
// block at the end of the file, leaving unrelated content intact. Replacing
// with the same block is stable: it does not accumulate blank lines.
func replaceProfileBlock(existing, block string) string {
	existing = strings.ReplaceAll(existing, "\r\n", "\n")
	existing = strings.ReplaceAll(existing, "\r", "\n")
	lines := strings.Split(existing, "\n")
	kept := make([]string, 0, len(lines)+4)
	inBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == profileBlockStart {
			inBlock = true
			continue
		}
		if inBlock {
			if trimmed == profileBlockEnd {
				inBlock = false
			}
			continue
		}
		kept = append(kept, line)
	}
	body := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if body == "" {
		return block + "\n"
	}
	return body + "\n\n" + block + "\n"
}

func upsertProfileFile(path, block string) error {
	info, err := os.Stat(path)
	existing := ""
	mode := os.FileMode(0o644)
	if err == nil {
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		existing = string(b)
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(replaceProfileBlock(existing, block)), mode)
}
