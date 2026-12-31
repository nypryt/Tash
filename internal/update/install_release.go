package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"tash.dev/tash/internal/version"
)

type ghRelease struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

type ghCommit struct {
	SHA string `json:"sha"`
}

func userAgent() string {
	return "Tash/" + version.Version
}

func apiGetJSON(ctx context.Context, client *http.Client, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(apiBase, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent())
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxAPIResponse+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > MaxAPIResponse {
		return fmt.Errorf("GitHub API response exceeds %d bytes", MaxAPIResponse)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub API %s: HTTP %d", path, resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("parse GitHub API response: %w", err)
	}
	return nil
}

func commitSHA(ctx context.Context, client *http.Client, ref string) (string, error) {
	var c ghCommit
	path := fmt.Sprintf("/repos/%s/commits/%s", Repo, escapeRef(ref))
	if err := apiGetJSON(ctx, client, path, &c); err != nil {
		return "", err
	}
	if strings.TrimSpace(c.SHA) == "" {
		return "", fmt.Errorf("GitHub API returned an empty commit for %s", ref)
	}
	return c.SHA, nil
}

func releaseArtifactForCommit(ctx context.Context, client *http.Client, ref, ver, goos, arch string) (Artifact, error) {
	var releases []ghRelease
	if err := apiGetJSON(ctx, client, "/repos/"+Repo+"/releases?per_page=100", &releases); err != nil {
		return Artifact{}, err
	}
	targetSHA, err := commitSHA(ctx, client, ref)
	if err != nil {
		return Artifact{}, err
	}
	commits := map[string]string{}
	for _, rel := range releases {
		tag := strings.TrimSpace(rel.TagName)
		if rel.Draft || tag == "" || !ValidRef(tag) {
			continue
		}
		sha, ok := commits[tag]
		if !ok {
			sha, err = commitSHA(ctx, client, tag)
			if err != nil {
				commits[tag] = ""
				continue
			}
			commits[tag] = sha
		}
		if !strings.EqualFold(sha, targetSHA) {
			continue
		}
		art, aerr := releaseAssetForTag(ctx, client, tag, ver, goos, arch)
		if aerr == nil {
			return art, nil
		}
	}
	return Artifact{}, fmt.Errorf("%w: no published release matches %s", errReleaseNotFound, ref)
}

func releaseAssetForTag(ctx context.Context, client *http.Client, tag, ver, goos, arch string) (Artifact, error) {
	if !ValidRef(tag) {
		return Artifact{}, fmt.Errorf("%w: invalid release tag %q", errReleaseNotFound, tag)
	}
	sumsURL := fmt.Sprintf("%s/%s/releases/download/%s/SHA256SUMS",
		strings.TrimRight(downloadBase, "/"), Repo, escapeRef(tag))
	data, err := fetchSmall(ctx, client, sumsURL, MaxChecksumFile)
	if err != nil {
		return Artifact{}, err
	}
	sums, err := parseChecksums(data)
	if err != nil {
		return Artifact{}, fmt.Errorf("parse %s SHA256SUMS: %w", tag, err)
	}
	type candidate struct{ name, kind string }
	candidates := []candidate{{binaryAssetName(goos, arch), "release-binary"}}
	if len(ver) <= 64 && versionStringPattern.MatchString(ver) {
		ext := ".tar.gz"
		if goos == "windows" {
			ext = ".zip"
		}
		portable := fmt.Sprintf("tash_%s_%s_%s_portable%s", ver, goos, arch, ext)
		candidates = append(candidates, candidate{portable, "release-portable"})
	}
	for _, c := range candidates {
		sum, ok := sums[c.name]
		if !ok {
			continue
		}
		assetURL := fmt.Sprintf("%s/%s/releases/download/%s/%s",
			strings.TrimRight(downloadBase, "/"), Repo, escapeRef(tag), url.PathEscape(c.name))
		return Artifact{
			Tag: tag, Version: ver, Name: c.name, URL: assetURL,
			SHA256: strings.ToLower(sum), Kind: c.kind,
		}, nil
	}
	return Artifact{}, fmt.Errorf("%w: release %s has no binary for %s/%s", errReleaseNotFound, tag, goos, arch)
}

func fetchSmall(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent())
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", errReleaseNotFound, rawURL)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", rawURL, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GET %s: response exceeds %d bytes", rawURL, limit)
	}
	return body, nil
}

func parseChecksums(data []byte) (map[string]string, error) {
	out := map[string]string{}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("line %d: expected '<sha256>  <file>'", i+1)
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != 64 {
			return nil, fmt.Errorf("line %d: invalid sha256 %q", i+1, fields[0])
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return nil, fmt.Errorf("line %d: invalid sha256 %q", i+1, fields[0])
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == "" {
			return nil, fmt.Errorf("line %d: empty file name", i+1)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("line %d: duplicate file %s", i+1, name)
		}
		out[name] = sum
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no checksums found")
	}
	return out, nil
}

func downloadReleaseArtifact(ctx context.Context, client *http.Client, art Artifact, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, art.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent())
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", art.Name, resp.StatusCode)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, MaxBinary+1))
	if copyErr == nil && n > MaxBinary {
		copyErr = fmt.Errorf("artifact %s exceeds %d bytes", art.Name, MaxBinary)
	}
	if copyErr == nil {
		copyErr = f.Sync()
	}
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dest)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dest)
		return closeErr
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, art.SHA256) {
		_ = os.Remove(dest)
		return fmt.Errorf("%w for %s: expected %s, got %s", errChecksumMismatch, art.Name, art.SHA256, got)
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		return fmt.Errorf("make downloaded binary executable: %w", err)
	}
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractPortableBinary(archivePath, dest, ver, goos string) error {
	bin := executableFileName(goos)
	want := "tash-" + ver + "-portable/" + bin
	var data []byte
	switch {
	case strings.HasSuffix(archivePath, ".zip"):
		zr, err := zip.OpenReader(archivePath)
		if err != nil {
			return fmt.Errorf("open portable archive: %w", err)
		}
		defer zr.Close()
		for _, f := range zr.File {
			if f.Name != want {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			b, rerr := io.ReadAll(io.LimitReader(rc, MaxBinary+1))
			_ = rc.Close()
			if rerr != nil {
				return rerr
			}
			if len(b) > MaxBinary {
				return fmt.Errorf("portable binary exceeds %d bytes", MaxBinary)
			}
			data = b
			break
		}
	case strings.HasSuffix(archivePath, ".tar.gz"):
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("open portable archive: %w", err)
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if hdr.Name != want {
				continue
			}
			if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
				return fmt.Errorf("portable entry %s is not a regular file", want)
			}
			b, rerr := io.ReadAll(io.LimitReader(tr, MaxBinary+1))
			if rerr != nil {
				return rerr
			}
			if len(b) > MaxBinary {
				return fmt.Errorf("portable binary exceeds %d bytes", MaxBinary)
			}
			data = b
			break
		}
	default:
		return fmt.Errorf("unknown portable archive format: %s", archivePath)
	}
	if len(data) == 0 {
		return fmt.Errorf("portable archive does not contain %s", want)
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		return err
	}
	return os.Chmod(dest, 0o755)
}
