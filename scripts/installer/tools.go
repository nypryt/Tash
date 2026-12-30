package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Test seams for tool detection and installation.
var (
	toolLookPath       = findTool
	installTailscaleFn = installTailscaleIfMissing
	installGoFn        = installGoIfMissing
)

// promptYes asks a yes/no question with an optional default. Blank answers
// and EOF use the default; only an explicit no declines.
func promptYes(r *bufio.Reader, stdout io.Writer, question string, defaultYes bool) bool {
	marker := "[y/N]"
	if defaultYes {
		marker = "[Y/n]"
	}
	for {
		fmt.Fprintf(stdout, "%s %s: ", question, marker)
		line, err := r.ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		if answer == "" {
			if err != nil {
				return defaultYes
			}
			return defaultYes
		}
		switch answer {
		case "y", "yes", "ye", "yeah", "yep", "sure", "ok", "okay":
			return true
		case "n", "no", "nope", "skip":
			return false
		}
		if err != nil {
			return defaultYes
		}
		fmt.Fprintln(stdout, "Please answer yes or no.")
	}
}

func installTools(plan installPlan, opts options, stdin io.Reader, stdout, stderr io.Writer) string {
	return installToolsWithReader(plan, opts, bufio.NewReader(stdin), stdout, stderr)
}

func installToolsWithReader(plan installPlan, opts options, r *bufio.Reader, stdout, stderr io.Writer) string {
	if opts.noTools {
		fmt.Fprintln(stdout, "    Skipped Tailscale and Go checks (--no-tools).")
		return ""
	}
	if opts.skipTailscale {
		fmt.Fprintln(stdout, "    Skipped Tailscale (--skip-tailscale).")
	} else if toolLookPath("tailscale", tailscaleCandidates(plan)...) != "" {
		fmt.Fprintln(stdout, "    Tailscale is already installed.")
	} else {
		fmt.Fprintln(stdout, "==> Tailscale was not found on this computer.")
		if promptYes(r, stdout, "Install Tailscale now?", true) {
			installTailscaleFn(plan, stdout, stderr)
		} else {
			fmt.Fprintln(stdout, "    Skipped Tailscale.")
		}
	}
	if opts.skipGo {
		fmt.Fprintln(stdout, "    Skipped Go (--skip-go).")
		return ""
	}
	if toolLookPath("go", goCandidates(plan)...) != "" {
		fmt.Fprintln(stdout, "    Go is already installed.")
		return ""
	}
	fmt.Fprintln(stdout, "==> Go was not found on this computer.")
	if promptYes(r, stdout, "Install the Go toolchain now?", true) {
		return installGoFn(plan, stdout, stderr)
	}
	fmt.Fprintln(stdout, "    Skipped Go.")
	return ""
}

func findTool(name string, candidates ...string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func tailscaleCandidates(plan installPlan) []string {
	switch plan.goos {
	case "windows":
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		return []string{filepath.Join(pf, "Tailscale", "tailscale.exe")}
	case "darwin":
		return []string{
			"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
			"/usr/local/bin/tailscale",
			"/opt/homebrew/bin/tailscale",
		}
	default:
		return []string{"/usr/bin/tailscale", "/usr/local/bin/tailscale"}
	}
}

func goCandidates(plan installPlan) []string {
	switch plan.goos {
	case "windows":
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(plan.userHome, "AppData", "Local")
		}
		return []string{
			filepath.Join(pf, "Go", "bin", "go.exe"),
			filepath.Join(local, "Programs", "Go", "go", "bin", "go.exe"),
		}
	default:
		return []string{
			"/usr/local/go/bin/go",
			filepath.Join(plan.userHome, ".local", "go", "bin", "go"),
		}
	}
}

func runCommand(stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func msiSucceeded(err error) bool {
	if err == nil {
		return true
	}
	code := exitCode(err)
	return code == 0 || code == 3010
}

func wingetAvailable() bool {
	_, err := exec.LookPath("winget")
	return err == nil
}

func installTailscaleIfMissing(plan installPlan, stdout, stderr io.Writer) {
	if p := findTool("tailscale", tailscaleCandidates(plan)...); p != "" {
		fmt.Fprintln(stdout, "    Tailscale is already installed.")
		return
	}
	fmt.Fprintln(stdout, "==> Tailscale not found - installing Tailscale")
	var err error
	switch plan.goos {
	case "windows":
		err = installTailscaleWindows(plan, stdout, stderr)
	case "linux":
		err = installTailscaleLinux(stdout, stderr)
	case "darwin":
		err = installTailscaleDarwin(stdout, stderr)
	case "freebsd":
		err = installTailscaleFreeBSD(stdout, stderr)
	default:
		err = fmt.Errorf("unsupported operating system %s", plan.goos)
	}
	if err != nil {
		fmt.Fprintf(stderr, "warning: Tailscale was not installed automatically (%v). Get it from https://tailscale.com/download\n", err)
		return
	}
	fmt.Fprintln(stdout, "    Tailscale installed.")
}

func installTailscaleWindows(plan installPlan, stdout, stderr io.Writer) error {
	var wingetErr error
	if wingetAvailable() {
		err := runCommand(stdout, stderr, "winget", "install",
			"--id", "Tailscale.Tailscale", "-e",
			"--accept-source-agreements", "--accept-package-agreements")
		if err == nil {
			return nil
		}
		wingetErr = err
		fmt.Fprintf(stderr, "warning: winget could not install Tailscale (%v); trying the official MSI\n", err)
	}
	if plan.arch == "386" {
		if wingetErr != nil {
			return fmt.Errorf("winget failed (%v) and Tailscale has no 386 MSI", wingetErr)
		}
		return errors.New("no direct Tailscale MSI for windows-386")
	}
	name := "tailscale-setup-latest-amd64.msi"
	if plan.arch == "arm64" {
		name = "tailscale-setup-latest-arm64.msi"
	}
	tmpDir, err := os.MkdirTemp("", "tash-tailscale-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	msi := filepath.Join(tmpDir, name)
	if err := downloadFile("https://pkgs.tailscale.com/stable/"+name, msi); err != nil {
		return err
	}
	return installMSI(msi, stdout, stderr)
}

func installMSI(msi string, stdout, stderr io.Writer) error {
	// If the process is already elevated this succeeds without a prompt.
	err := runCommand(stdout, stderr, "msiexec.exe", "/i", msi, "/qn", "/norestart")
	if msiSucceeded(err) {
		return nil
	}
	// Otherwise ask Windows to elevate msiexec (UAC prompt) and wait for it.
	script := `$p = Start-Process -FilePath 'msiexec.exe' -ArgumentList @('/i', ('"' + $env:TASH_MSI + '"'), '/qn', '/norestart') -Wait -PassThru -Verb RunAs; exit $p.ExitCode`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), "TASH_MSI="+msi)
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	elevatedErr := cmd.Run()
	if msiSucceeded(elevatedErr) {
		return nil
	}
	if elevatedErr != nil {
		return elevatedErr
	}
	return err
}

func installTailscaleLinux(stdout, stderr io.Writer) error {
	var shellCmd string
	if _, err := exec.LookPath("curl"); err == nil {
		shellCmd = "curl -fsSL https://tailscale.com/install.sh | sh"
	} else if _, err := exec.LookPath("wget"); err == nil {
		shellCmd = "wget -qO- https://tailscale.com/install.sh | sh"
	} else {
		return errors.New("curl or wget is required to run Tailscale's official installer")
	}
	if runningAsRoot() {
		return runCommand(stdout, stderr, "/bin/sh", "-c", shellCmd)
	}
	if _, err := exec.LookPath("sudo"); err != nil {
		return errors.New("root or sudo is required to install Tailscale")
	}
	return runCommand(stdout, stderr, "sudo", "sh", "-c", shellCmd)
}

func installTailscaleDarwin(stdout, stderr io.Writer) error {
	if _, err := exec.LookPath("brew"); err != nil {
		return errors.New("Homebrew is required to install the Tailscale app automatically")
	}
	return runCommand(stdout, stderr, "brew", "install", "--cask", "tailscale")
}

func installTailscaleFreeBSD(stdout, stderr io.Writer) error {
	if _, err := exec.LookPath("pkg"); err != nil {
		return errors.New("pkg is required to install Tailscale")
	}
	if runningAsRoot() {
		return runCommand(stdout, stderr, "pkg", "install", "-y", "tailscale")
	}
	if _, err := exec.LookPath("sudo"); err != nil {
		return errors.New("root or sudo is required to install Tailscale")
	}
	return runCommand(stdout, stderr, "sudo", "pkg", "install", "-y", "tailscale")
}

func installGoIfMissing(plan installPlan, stdout, stderr io.Writer) string {
	if p := findTool("go", goCandidates(plan)...); p != "" {
		fmt.Fprintln(stdout, "    Go is already installed.")
		return ""
	}
	fmt.Fprintln(stdout, "==> Go not found - installing the Go toolchain")

	var wingetErr error
	if plan.goos == "windows" && wingetAvailable() {
		err := runCommand(stdout, stderr, "winget", "install",
			"--id", "GoLang.Go", "-e",
			"--accept-source-agreements", "--accept-package-agreements")
		if err == nil {
			fmt.Fprintln(stdout, "    Go installed.")
			return ""
		}
		wingetErr = err
		fmt.Fprintf(stderr, "warning: winget could not install Go (%v); trying the official archive\n", err)
	}

	var extraPath string
	var err error
	if plan.goos == "windows" {
		extraPath, err = installGoWindowsArchive(plan)
	} else {
		extraPath, err = installGoUnixArchive(plan)
	}
	if err != nil {
		if wingetErr != nil {
			err = fmt.Errorf("%v; winget: %v", err, wingetErr)
		}
		fmt.Fprintf(stderr, "warning: Go was not installed automatically (%v). Get it from https://go.dev/dl/\n", err)
		return ""
	}
	fmt.Fprintln(stdout, "    Go installed.")
	return extraPath
}

func installGoUnixArchive(plan installPlan) (string, error) {
	goArch := map[string]string{
		"amd64": "amd64",
		"arm64": "arm64",
		"armv7": "armv6l",
	}[plan.arch]
	if goArch == "" {
		return "", fmt.Errorf("no Go archive for %s-%s", plan.goos, plan.arch)
	}
	versionText, err := fetchText("https://go.dev/VERSION?m=text")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(versionText)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "go") {
		return "", fmt.Errorf("unexpected version response from go.dev")
	}
	versionName := fields[0]
	filename := fmt.Sprintf("%s.%s-%s.tar.gz", versionName, plan.goos, goArch)

	tmpDir, err := os.MkdirTemp("", "tash-go-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	archive := filepath.Join(tmpDir, filename)
	if err := downloadFile("https://go.dev/dl/"+filename, archive); err != nil {
		return "", err
	}
	extractDir := filepath.Join(tmpDir, "extract")
	if err := extractTarGz(archive, extractDir); err != nil {
		return "", err
	}
	src := filepath.Join(extractDir, "go")
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		return "", errors.New("Go archive did not contain a go/ folder")
	}
	dest := filepath.Join(plan.userHome, ".local", "go")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	backup := dest + ".tash-old"
	_ = os.RemoveAll(backup)
	hadOld := false
	if _, err := os.Stat(dest); err == nil {
		if err := os.Rename(dest, backup); err != nil {
			return "", err
		}
		hadOld = true
	}
	if err := os.Rename(src, dest); err != nil {
		if hadOld {
			_ = os.Rename(backup, dest)
		}
		return "", err
	}
	_ = os.RemoveAll(backup)
	return filepath.Join(dest, "bin"), nil
}

func installGoWindowsArchive(plan installPlan) (string, error) {
	body, err := fetchText("https://go.dev/dl/?mode=json")
	if err != nil {
		return "", err
	}
	var releases []struct {
		Stable bool `json:"stable"`
		Files  []struct {
			Filename string `json:"filename"`
			OS       string `json:"os"`
			Arch     string `json:"arch"`
			Kind     string `json:"kind"`
			SHA256   string `json:"sha256"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(body), &releases); err != nil {
		return "", fmt.Errorf("parse go.dev release list: %w", err)
	}
	var filename, wantSHA string
	found := false
	for _, rel := range releases {
		if !rel.Stable {
			continue
		}
		for _, f := range rel.Files {
			if f.OS == "windows" && f.Arch == plan.arch && f.Kind == "archive" {
				filename = f.Filename
				wantSHA = f.SHA256
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return "", fmt.Errorf("no Go archive listed for windows-%s", plan.arch)
	}

	tmpDir, err := os.MkdirTemp("", "tash-go-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	archive := filepath.Join(tmpDir, filename)
	if err := downloadFile("https://go.dev/dl/"+filename, archive); err != nil {
		return "", err
	}
	if wantSHA != "" {
		actual, err := sha256File(archive)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(actual, wantSHA) {
			return "", fmt.Errorf("Go archive checksum mismatch (expected %s, got %s)", wantSHA, actual)
		}
	}
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		localAppData = filepath.Join(plan.userHome, "AppData", "Local")
	}
	root := filepath.Join(localAppData, "Programs", "Go")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	_ = os.RemoveAll(filepath.Join(root, "go"))
	if err := extractZip(archive, root); err != nil {
		return "", err
	}
	binDir := filepath.Join(root, "go", "bin")
	goExe := filepath.Join(binDir, "go.exe")
	if info, err := os.Stat(goExe); err != nil || info.IsDir() {
		return "", errors.New("Go archive did not contain go/bin/go.exe")
	}
	return binDir, nil
}
