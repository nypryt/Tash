package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"tash.dev/tash/internal/version"
)

const (
	// MaxBinary bounds a release binary or portable archive downloaded while
	// installing an update.
	MaxBinary = 256 << 20
	// MaxChecksumFile bounds a release SHA256SUMS file.
	MaxChecksumFile = 1 << 20
	// MaxAPIResponse bounds a GitHub API response.
	MaxAPIResponse = 4 << 20
)

var (
	// Test seams: tests replace these with an httptest server URL.
	apiBase      = "https://api.github.com"
	downloadBase = "https://github.com"

	// verifyBinaryVersion is a seam so tests can install dummy payloads
	// without executing them. The real implementation runs
	// "<binary> version --json" and checks the reported version.
	verifyBinaryVersion = verifyBinaryVersionImpl

	// buildSourceFromRef is a seam for the source-build fallback used when a
	// ref or channel has no published release binary.
	buildSourceFromRef = buildSourceFromRefImpl
)

var (
	errReleaseNotFound  = errors.New("release artifact not found")
	errChecksumMismatch = errors.New("checksum mismatch")
)

var versionStringPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]*$`)

// InstallOptions selects the Tash version to install and where to put it.
type InstallOptions struct {
	// Ref is the resolved GitHub branch, tag or commit ref to install.
	Ref string
	// Version is the expected Tash version recorded at Ref.
	Version string
	// TargetPath is the executable to replace. When empty the running
	// executable is updated in place.
	TargetPath string
}

// Result describes a completed self-update.
type Result struct {
	Current         string `json:"current"`
	Version         string `json:"version"`
	Ref             string `json:"ref"`
	Action          string `json:"action"`
	Executable      string `json:"executable"`
	Method          string `json:"method"`
	Artifact        string `json:"artifact,omitempty"`
	URL             string `json:"url,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
	Backup          string `json:"backup,omitempty"`
	RestartRequired bool   `json:"restart_required"`
}

// Artifact describes a release asset selected for the current platform.
type Artifact struct {
	Tag     string `json:"tag"`
	Version string `json:"version"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Kind    string `json:"kind"`
}

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	return strings.TrimSpace(v)
}

func actionFor(compare int) string {
	switch {
	case compare < 0:
		return "downgrade"
	case compare > 0:
		return "upgrade"
	default:
		return "reinstall"
	}
}

func executableFileName(goos string) string {
	if goos == "windows" {
		return "tash.exe"
	}
	return "tash"
}

func binaryAssetName(goos, arch string) string {
	name := "tash_" + goos + "_" + arch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func runtimeArchLabel() (string, error) {
	switch runtime.GOOS {
	case "windows":
		switch runtime.GOARCH {
		case "amd64", "arm64", "386":
			return runtime.GOARCH, nil
		}
	case "linux":
		switch runtime.GOARCH {
		case "amd64", "arm64":
			return runtime.GOARCH, nil
		case "arm":
			return "armv7", nil
		}
	case "darwin":
		switch runtime.GOARCH {
		case "amd64", "arm64":
			return runtime.GOARCH, nil
		}
	case "freebsd":
		if runtime.GOARCH == "amd64" {
			return "amd64", nil
		}
	}
	return "", fmt.Errorf("self-update is not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
}

// ResolveTargetPath returns the executable path to install for destDir.
// An empty destDir means the running Tash executable.
func ResolveTargetPath(destDir string) (string, error) {
	destDir = strings.TrimSpace(destDir)
	if destDir == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("locate running executable: %w", err)
		}
		abs, err := filepath.Abs(exe)
		if err != nil {
			return "", err
		}
		return filepath.Clean(abs), nil
	}
	if destDir == "~" || strings.HasPrefix(destDir, "~/") || strings.HasPrefix(destDir, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", errors.New("cannot resolve home folder for --dest")
		}
		if destDir == "~" {
			destDir = home
		} else {
			destDir = filepath.Join(home, destDir[2:])
		}
	}
	abs, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		return "", fmt.Errorf("destination %s is not a folder", abs)
	}
	return filepath.Join(abs, executableFileName(runtime.GOOS)), nil
}

func sameFilePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA == nil {
		a = filepath.Clean(aa)
	}
	if errB == nil {
		b = filepath.Clean(bb)
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	if a == b {
		return true
	}
	sa, errA := os.Stat(a)
	sb, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(sa, sb)
	}
	return false
}

// Install checks out the requested Tash version and installs it. Published
// releases are downloaded as verified platform binaries (or portable archives)
// and atomically replace the target executable with rollback on failure.
// Refs without a published binary are built from source with the installed Go
// toolchain and installed the same way. Existing config and data are never
// touched.
func Install(ctx context.Context, client *http.Client, opts InstallOptions) (Result, error) {
	if client == nil {
		client = defaultHTTP
	}
	ref := strings.TrimSpace(opts.Ref)
	ver := normalizeVersion(opts.Version)
	if ref == "" {
		return Result{}, errors.New("update ref is required")
	}
	if !ValidRef(ref) {
		return Result{}, fmt.Errorf("invalid git ref %q", ref)
	}
	if ver == "" {
		return Result{}, errors.New("update version is required")
	}
	if len(ver) > 64 || !versionStringPattern.MatchString(ver) {
		return Result{}, fmt.Errorf("invalid version %q", opts.Version)
	}
	arch, err := runtimeArchLabel()
	if err != nil {
		return Result{}, err
	}
	goos := runtime.GOOS

	target := strings.TrimSpace(opts.TargetPath)
	if target == "" {
		target, err = ResolveTargetPath("")
		if err != nil {
			return Result{}, err
		}
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return Result{}, err
	}
	target = filepath.Clean(target)
	currentExe, _ := os.Executable()
	restart := sameFilePath(target, currentExe)

	cleanupStaleBackups(target)

	stageDir, err := os.MkdirTemp("", "tash-update-*")
	if err != nil {
		return Result{}, fmt.Errorf("create update staging folder: %w", err)
	}
	defer os.RemoveAll(stageDir)

	res := Result{
		Current:         version.Version,
		Version:         ver,
		Ref:             ref,
		Action:          actionFor(CompareVersions(ver, version.Version)),
		Executable:      target,
		RestartRequired: restart,
	}
	verify := func(path string) error {
		return verifyBinaryVersion(ctx, path, ver)
	}

	art, relErr := resolveReleaseArtifact(ctx, client, ref, ver, goos, arch)
	if relErr == nil {
		staged := filepath.Join(stageDir, art.Name)
		if err := downloadReleaseArtifact(ctx, client, art, staged); err != nil {
			if errors.Is(err, errChecksumMismatch) {
				return Result{}, err
			}
			relErr = err
		} else {
			payload := staged
			if art.Kind == "release-portable" {
				payload = filepath.Join(stageDir, "tash-portable-"+executableFileName(goos))
				if err := extractPortableBinary(staged, payload, art.Version, goos); err != nil {
					relErr = err
				} else {
					_ = os.Remove(staged)
				}
			}
			if relErr == nil {
				if err := verify(payload); err != nil {
					relErr = fmt.Errorf("release binary %s: %w", art.Name, err)
				} else {
					backup, ierr := replaceExecutable(ctx, payload, target, verify)
					if ierr != nil {
						return Result{}, ierr
					}
					res.Method = art.Kind
					res.Artifact = art.Name
					res.URL = art.URL
					res.SHA256 = art.SHA256
					res.Backup = backup
					return res, nil
				}
			}
		}
	}

	staged, buildErr := buildSourceFromRef(ctx, client, ref, ver, stageDir)
	if buildErr != nil {
		if relErr != nil {
			return Result{}, fmt.Errorf("no installable release for Tash %s at %s (%v); building from source failed: %w", ver, ref, relErr, buildErr)
		}
		return Result{}, fmt.Errorf("build Tash %s from %s: %w", ver, ref, buildErr)
	}
	if err := verify(staged); err != nil {
		return Result{}, fmt.Errorf("built binary did not report version %s: %w", ver, err)
	}
	sum, err := hashFile(staged)
	if err != nil {
		return Result{}, err
	}
	backup, err := replaceExecutable(ctx, staged, target, verify)
	if err != nil {
		return Result{}, err
	}
	res.Method = "source-build"
	res.Artifact = "source:" + ref
	res.URL = SourceURLForRef(ref)
	res.SHA256 = sum
	res.Backup = backup
	return res, nil
}

// ResolveArtifact looks up a published release asset for ref/version on the
// current platform without downloading or installing it.
func ResolveArtifact(ctx context.Context, client *http.Client, ref, ver string) (Artifact, error) {
	if client == nil {
		client = defaultHTTP
	}
	ref = strings.TrimSpace(ref)
	ver = normalizeVersion(ver)
	if !ValidRef(ref) {
		return Artifact{}, fmt.Errorf("invalid git ref %q", ref)
	}
	if len(ver) > 64 || !versionStringPattern.MatchString(ver) {
		return Artifact{}, fmt.Errorf("invalid version %q", ver)
	}
	arch, err := runtimeArchLabel()
	if err != nil {
		return Artifact{}, err
	}
	return resolveReleaseArtifact(ctx, client, ref, ver, runtime.GOOS, arch)
}

func candidateReleaseTags(ref, ver string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] || !ValidRef(t) {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	add(ref)
	for _, t := range VersionRefCandidates(ver) {
		add(t)
	}
	return out
}

func resolveReleaseArtifact(ctx context.Context, client *http.Client, ref, ver, goos, arch string) (Artifact, error) {
	var lastErr error
	for _, tag := range candidateReleaseTags(ref, ver) {
		art, err := releaseAssetForTag(ctx, client, tag, ver, goos, arch)
		if err == nil {
			return art, nil
		}
		lastErr = err
	}
	art, err := releaseArtifactForCommit(ctx, client, ref, ver, goos, arch)
	if err == nil {
		return art, nil
	}
	if lastErr == nil {
		lastErr = err
	}
	return Artifact{}, fmt.Errorf("%w for %s/%s at %s: %v", errReleaseNotFound, goos, arch, ref, lastErr)
}
