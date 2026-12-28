// Package update checks the Tash repository for newer versions and downloads
// the source archive for the selected release channel.
package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/version"
)

const (
	Repo       = "nypryt/Tash"
	StableRef  = "main"
	BetaRef    = "preview"
	MaxArchive = 256 << 20
)

// Test seams: tests replace these with an httptest server URL.
var (
	rawBase     = "https://raw.githubusercontent.com"
	archiveBase = "https://github.com"
	defaultHTTP = &http.Client{Timeout: 30 * time.Second}
)

// Info describes the result of an update check.
type Info struct {
	Current   string    `json:"current"`
	Latest    string    `json:"latest"`
	Branch    string    `json:"branch"`
	Beta      bool      `json:"beta"`
	Available bool      `json:"available"`
	SourceURL string    `json:"source_url"`
	CheckedAt time.Time `json:"checked_at"`
}

// Branch returns the git branch used for the given release channel.
func Branch(beta bool) string {
	if beta {
		return BetaRef
	}
	return StableRef
}

// CompareVersions compares two dotted version strings. It returns -1 when a
// is older than b, 0 when equal and 1 when a is newer. A leading "v" and
// trailing pre-release suffixes are tolerated.
func CompareVersions(a, b string) int {
	as := versionParts(a)
	bs := versionParts(b)
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		var av, bv int
		if i < len(as) {
			av = as[i]
		}
		if i < len(bs) {
			bv = bs[i]
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(v), "v"))
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, part := range strings.Split(v, ".") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

func SourceURL(beta bool) string {
	return fmt.Sprintf("%s/%s/archive/refs/heads/%s.zip", archiveBase, Repo, Branch(beta))
}

// FetchLatest reads the VERSION file from the selected branch.
func FetchLatest(ctx context.Context, client *http.Client, beta bool) (string, error) {
	if client == nil {
		client = defaultHTTP
	}
	branch := Branch(beta)
	// Beta builds try the preview branch first and fall back to main so a
	// missing VERSION file does not hide a newer main release.
	branches := []string{branch}
	if branch != StableRef {
		branches = append(branches, StableRef)
	}
	var lastErr error
	for _, br := range branches {
		url := fmt.Sprintf("%s/%s/%s/VERSION", strings.TrimRight(rawBase, "/"), Repo, br)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "Tash/"+version.Version)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if rerr != nil {
			lastErr = rerr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("fetch VERSION from %s: HTTP %d", br, resp.StatusCode)
			continue
		}
		v := strings.TrimSpace(string(body))
		if v == "" {
			lastErr = fmt.Errorf("fetch VERSION from %s: empty version", br)
			continue
		}
		return v, nil
	}
	if lastErr == nil {
		lastErr = errors.New("could not fetch latest version")
	}
	return "", lastErr
}

// Check fetches the latest version for the selected channel and compares it
// with version.Version.
func Check(ctx context.Context, client *http.Client, beta bool) (Info, error) {
	latest, err := FetchLatest(ctx, client, beta)
	if err != nil {
		return Info{}, err
	}
	return CheckAgainst(latest, beta), nil
}

// CheckAgainst builds an Info for a known latest version string.
func CheckAgainst(latest string, beta bool) Info {
	latest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(latest), "v"))
	info := Info{
		Current:   version.Version,
		Latest:    latest,
		Branch:    Branch(beta),
		Beta:      beta,
		SourceURL: SourceURL(beta),
		CheckedAt: time.Now(),
	}
	info.Available = CompareVersions(latest, version.Version) > 0
	return info
}

// DestDir returns the default folder where downloaded source archives are
// stored.
func DestDir() string {
	home := platform.HomeDir()
	if home == "" {
		if dir, err := platform.DataDir(); err == nil {
			return filepath.Join(dir, "updates")
		}
		return "."
	}
	return filepath.Join(home, "Downloads", "Tash")
}

// DownloadSource downloads the source zip for the selected channel into
// destDir (or DestDir when empty) and returns the archive path.
func DownloadSource(ctx context.Context, client *http.Client, beta bool, destDir string) (string, error) {
	if client == nil {
		client = defaultHTTP
	}
	if strings.TrimSpace(destDir) == "" {
		destDir = DestDir()
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return "", err
	}
	url := SourceURL(beta)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Tash/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download source: HTTP %d", resp.StatusCode)
	}
	name := fmt.Sprintf("Tash-%s-source.zip", Branch(beta))
	path := filepath.Join(destDir, name)
	tmp, err := os.CreateTemp(destDir, ".tash-source-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_ = tmp.Chmod(0o600)
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, MaxArchive+1))
	if err != nil {
		tmp.Close()
		return "", err
	}
	if n > MaxArchive {
		tmp.Close()
		return "", fmt.Errorf("source archive exceeds %d bytes", MaxArchive)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmpName, path); err2 != nil {
			return "", err
		}
	}
	return path, nil
}
