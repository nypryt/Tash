package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tash.dev/tash/internal/config"
	"tash.dev/tash/internal/platform"
	"tash.dev/tash/internal/tashnet"
)

const nasUsage = `Usage: tash nas <command> [flags]

Tashnet NAS is Tash's shared storage space (the NAS page in the dashboard). Any
device on the same Tashnet network key can browse, upload, download and manage
files in the local NAS folder or on a peer over the encrypted tailnet.

Commands:
  info [--json]                                   Show usage, quota and folder
  ls [path] [--peer IP] [--port N] [--json]       List the local or a peer's NAS
  upload <local> <remote> [--peer IP]             Upload a file into the NAS
  download <remote> <local> [--peer IP]           Download a file from the NAS
  mkdir <path> [--peer IP]                        Create a folder
  rm <path> [--recursive] [--yes] [--peer IP]     Delete a file or folder
  backup [dest.zip] [--peer IP]                   Archive the NAS with SHA-256 manifest
  restore <archive.zip> [--overwrite] [--yes]     Verify and restore a backup into the NAS
  verify [--update] [--json]                      Check for corruption and update baseline
  website [--dry-run] [--site URL]                Sync NAS details to your website account
  quota [SIZE] [--json]                           Show or change the allocation
  enable | disable [--json]                       Toggle sharing this device's NAS

SIZE accepts values such as 10G, 512M or 2T; bare numbers are GiB.
All commands accept --config PATH. Run "tash nas <command> --help" for flags.
`

func cmdNAS(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, nasUsage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Print(nasUsage)
		return 0
	case "info", "status":
		return nasInfo(args[1:])
	case "ls", "list", "dir":
		return nasLs(args[1:])
	case "upload", "put":
		return nasUpload(args[1:])
	case "download", "get":
		return nasDownload(args[1:])
	case "mkdir", "mkdirs":
		return nasMkdir(args[1:])
	case "rm", "delete", "remove":
		return nasRm(args[1:])
	case "backup", "archive":
		return nasBackup(args[1:])
	case "restore", "import":
		return nasRestore(args[1:])
	case "verify", "check", "integrity":
		return nasVerify(args[1:])
	case "website", "account", "web":
		return nasWebsite(args[1:])
	case "quota", "size", "allocate":
		return nasQuota(args[1:])
	case "enable", "on":
		return nasToggle(args[1:], true)
	case "disable", "off":
		return nasToggle(args[1:], false)
	}
	fmt.Fprintf(os.Stderr, "tash nas: unknown command %q\n\n%s", args[0], nasUsage)
	return 2
}

func nasFail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "tash nas: "+format+"\n", a...)
	return 1
}

func formatQuotaArg(n int64) string {
	if n <= 0 {
		n = config.DefaultNASQuotaBytes
	}
	switch {
	case n%(1<<30) == 0:
		return fmt.Sprintf("%dG", n>>30)
	case n%(1<<20) == 0:
		return fmt.Sprintf("%dM", n>>20)
	case n%(1<<10) == 0:
		return fmt.Sprintf("%dK", n>>10)
	default:
		return fmt.Sprintf("%dB", n)
	}
}

// nasRemote resolves the --peer/--port flags into a remote target. An empty
// peer IP means the local NAS.
func nasRemote(cfg config.Config, peer string, port int) (string, int, string, error) {
	peer = strings.TrimSpace(peer)
	if peer == "" {
		return "", 0, "", nil
	}
	if err := tashnet.ValidateKey(cfg.Tashnet.Key); err != nil {
		return "", 0, "", errors.New("Tashnet needs a valid network key to reach a peer — run `tash net key --new` or set one in Settings")
	}
	p := port
	if p <= 0 {
		p = cfg.Tashnet.Port
	}
	if p <= 0 {
		p = tashnet.DefaultPort
	}
	return peer, p, cfg.Tashnet.Key, nil
}

func nasInfo(args []string) int {
	fs := flag.NewFlagSet("tash nas info", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas info [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nShow whether the local NAS is enabled, its folder, quota and current usage.")
	}
	asJSON := fs.Bool("json", false, "emit JSON")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, path, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	info, err := tashnet.LocalNASInfo(cfg)
	if err != nil {
		return nasFail("%v", err)
	}
	dir, htmlErr := resolveLocalNASDir(cfg)
	if htmlErr != nil {
		return nasFail("%v", htmlErr)
	}
	if *asJSON {
		return printJSON(map[string]any{
			"enabled":     info.Enabled,
			"quota_bytes": info.QuotaBytes,
			"used_bytes":  info.UsedBytes,
			"free_bytes":  info.FreeBytes,
			"files":       info.Files,
			"dirs":        info.Dirs,
			"directory":   dir,
			"config":      path,
		})
	}
	state := "disabled"
	if info.Enabled {
		state = "enabled"
	}
	fmt.Printf("Tashnet NAS — %s\n", state)
	fmt.Printf("  folder   %s\n", dir)
	fmt.Printf("  quota    %s (%s)\n", tashnet.FormatNASBytes(info.QuotaBytes), formatQuotaArg(info.QuotaBytes))
	fmt.Printf("  used     %s · %d files · %d folders\n", tashnet.FormatNASBytes(info.UsedBytes), info.Files, info.Dirs)
	fmt.Printf("  free     %s\n", tashnet.FormatNASBytes(info.FreeBytes))
	fmt.Printf("  config   %s\n", path)
	if !info.Enabled {
		fmt.Println("  note     sharing is off — run `tash nas enable` to turn it on")
	}
	return 0
}

// resolveLocalNASDir returns the absolute NAS folder without creating files.
func resolveLocalNASDir(cfg config.Config) (string, error) {
	return cfg.NASDir(), nil
}

func nasLs(args []string) int {
	fs := flag.NewFlagSet("tash nas ls", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas ls [path] [--peer IP] [--port N] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nList a folder in the local NAS, or on a peer when --peer is given.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	peer := fs.String("peer", "", "peer Tailscale IP to browse instead of the local NAS")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(os.Stderr, "tash nas ls: provide at most one path")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	dir := "/"
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}
	ip, p, key, err := nasRemote(cfg, *peer, *port)
	if err != nil {
		return nasFail("%v", err)
	}
	var list *tashnet.NASList
	label := "Local NAS"
	if ip == "" {
		list, err = tashnet.LocalNASList(cfg, dir)
	} else {
		label = ip + " NAS"
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		list, err = tashnet.NASListFetch(ctx, ip, p, key, dir, 10*time.Second)
	}
	if err != nil {
		return nasFail("%v", err)
	}
	if *asJSON {
		return printJSON(list)
	}
	fmt.Printf("%s %s — %s used of %s\n", label, list.Path, tashnet.FormatNASBytes(list.Info.UsedBytes), tashnet.FormatNASBytes(list.Info.QuotaBytes))
	if len(list.Entries) == 0 {
		fmt.Println("  (empty folder)")
		return 0
	}
	rows := make([][]string, 0, len(list.Entries))
	for _, e := range list.Entries {
		kind := "FILE"
		size := tashnet.FormatNASBytes(e.Size)
		if e.Dir {
			kind = "DIR"
			size = "-"
		}
		when := "-"
		if !e.Modified.IsZero() {
			when = e.Modified.Local().Format("2006-01-02 15:04")
		}
		rows = append(rows, []string{kind, size, when, e.Path})
	}
	printTable([]string{"TYPE", "SIZE", "MODIFIED", "PATH"}, rows)
	return 0
}

func nasUpload(args []string) int {
	fs := flag.NewFlagSet("tash nas upload", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas upload <local-file> <remote-path> [--peer IP] [--port N] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nCopy a local file into the NAS. <remote-path> must include the file name, e.g. /backups/dump.tar.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	peer := fs.String("peer", "", "peer Tailscale IP (default: the local NAS)")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "tash nas upload: usage: tash nas upload <local-file> <remote-path>")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	ip, p, key, err := nasRemote(cfg, *peer, *port)
	if err != nil {
		return nasFail("%v", err)
	}
	local, remote := fs.Arg(0), fs.Arg(1)
	var entry tashnet.NASEntry
	if ip == "" {
		entry, err = tashnet.LocalNASUploadFile(cfg, local, remote)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), tashnetNASUploadTimeout)
		defer cancel()
		entry, err = tashnet.NASUpload(ctx, ip, p, key, remote, local, 1500*time.Millisecond)
	}
	if err != nil {
		return nasFail("%v", err)
	}
	if *asJSON {
		return printJSON(entry)
	}
	fmt.Printf("Uploaded %s to %s (%s)\n", local, entry.Path, tashnet.FormatNASBytes(entry.Size))
	return 0
}

const tashnetNASUploadTimeout = 30 * time.Minute

func nasDownload(args []string) int {
	fs := flag.NewFlagSet("tash nas download", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas download <remote-path> <local-file> [--peer IP] [--port N] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nCopy a file from the NAS to a local path.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	peer := fs.String("peer", "", "peer Tailscale IP (default: the local NAS)")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "tash nas download: usage: tash nas download <remote-path> <local-file>")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	ip, p, key, err := nasRemote(cfg, *peer, *port)
	if err != nil {
		return nasFail("%v", err)
	}
	remote, local := fs.Arg(0), fs.Arg(1)
	var n int64
	if ip == "" {
		n, err = tashnet.LocalNASDownload(cfg, remote, local)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), tashnetNASUploadTimeout)
		defer cancel()
		n, err = tashnet.NASDownload(ctx, ip, p, key, remote, local, 1500*time.Millisecond)
	}
	if err != nil {
		return nasFail("%v", err)
	}
	if *asJSON {
		return printJSON(map[string]any{"path": remote, "local": local, "bytes": n})
	}
	fmt.Printf("Saved %s to %s (%s)\n", remote, local, tashnet.FormatNASBytes(n))
	return 0
}

func nasMkdir(args []string) int {
	fs := flag.NewFlagSet("tash nas mkdir", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas mkdir <path> [--peer IP] [--port N] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nCreate a folder (and any missing parents) in the NAS.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	peer := fs.String("peer", "", "peer Tailscale IP (default: the local NAS)")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash nas mkdir: provide the folder path")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	ip, p, key, err := nasRemote(cfg, *peer, *port)
	if err != nil {
		return nasFail("%v", err)
	}
	path := fs.Arg(0)
	var entry tashnet.NASEntry
	if ip == "" {
		entry, err = tashnet.LocalNASMkdir(cfg, path)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		entry, err = tashnet.NASMkdir(ctx, ip, p, key, path, 10*time.Second)
	}
	if err != nil {
		return nasFail("%v", err)
	}
	if *asJSON {
		return printJSON(entry)
	}
	fmt.Printf("Created folder %s\n", entry.Path)
	return 0
}

func nasRm(args []string) int {
	fs := flag.NewFlagSet("tash nas rm", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas rm <path> [--recursive] [--yes] [--peer IP] [--port N] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nDelete a file or folder from the NAS. Non-empty folders need --recursive;")
		fmt.Fprintln(os.Stderr, "without --yes you are asked to confirm.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	peer := fs.String("peer", "", "peer Tailscale IP (default: the local NAS)")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	recursive := fs.Bool("recursive", false, "delete a folder and everything inside it")
	yes := fs.Bool("yes", false, "skip the confirmation prompt")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash nas rm: provide the path to delete")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	ip, p, key, err := nasRemote(cfg, *peer, *port)
	if err != nil {
		return nasFail("%v", err)
	}
	path := fs.Arg(0)
	target := "the local NAS"
	if ip != "" {
		target = ip
	}
	if !confirmPrompt(fmt.Sprintf("Delete %s from %s?", path, target), *yes) {
		fmt.Fprintln(os.Stderr, "Cancelled.")
		return 1
	}
	if ip == "" {
		err = tashnet.LocalNASDelete(cfg, path, *recursive)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		err = tashnet.NASDelete(ctx, ip, p, key, path, *recursive, 10*time.Second)
	}
	if err != nil {
		return nasFail("%v", err)
	}
	fmt.Printf("Deleted %s\n", path)
	return 0
}

func nasQuota(args []string) int {
	fs := flag.NewFlagSet("tash nas quota", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas quota [SIZE] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "\nShow or change the total space (in bytes) the NAS may use. Examples: 10G, 512M, 2T.")
		fmt.Fprintln(os.Stderr, "Bare numbers are GiB. Minimum 1M, maximum 10T.")
	}
	cfgPath := fs.String("config", "", "config file to update")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(os.Stderr, "tash nas quota: provide at most one size")
		return 2
	}
	cfg, path, err := loadConfig(*cfgPath, fs.NArg() == 1)
	if err != nil {
		return nasFail("%v", err)
	}
	if fs.NArg() == 1 {
		bytes, perr := tashnet.ParseNASQuota(fs.Arg(0))
		if perr != nil {
			return nasFail("%v", perr)
		}
		cfg.NAS.QuotaBytes = bytes
		if serr := saveConfig(path, cfg); serr != nil {
			return nasFail("save config: %v", serr)
		}
		if *asJSON {
			return printJSON(map[string]any{"quota_bytes": bytes, "quota": tashnet.FormatNASBytes(bytes), "config": path})
		}
		fmt.Printf("NAS space allocation set to %s (%s). Saved to %s\n", tashnet.FormatNASBytes(bytes), formatQuotaArg(bytes), path)
		return 0
	}
	if cfg.NAS.QuotaBytes <= 0 {
		cfg.NAS.QuotaBytes = config.DefaultNASQuotaBytes
	}
	if *asJSON {
		return printJSON(map[string]any{
			"quota_bytes": cfg.NAS.QuotaBytes,
			"quota":       tashnet.FormatNASBytes(cfg.NAS.QuotaBytes),
			"min_bytes":   config.MinNASQuotaBytes,
			"max_bytes":   config.MaxNASQuotaBytes,
			"enabled":     cfg.NAS.Enabled,
			"config":      path,
		})
	}
	fmt.Printf("NAS space allocation: %s (%s)\n", tashnet.FormatNASBytes(cfg.NAS.QuotaBytes), formatQuotaArg(cfg.NAS.QuotaBytes))
	fmt.Printf("  range   %s – %s\n", tashnet.FormatNASBytes(config.MinNASQuotaBytes), tashnet.FormatNASBytes(config.MaxNASQuotaBytes))
	fmt.Printf("  change  tash nas quota 25G\n")
	return 0
}

func nasToggle(args []string, enabled bool) int {
	name := "tash nas enable"
	if !enabled {
		name = "tash nas disable"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [--json] [--config PATH]\n", name)
		if enabled {
			fmt.Fprintln(os.Stderr, "\nAllow Tashnet peers on your network key to use this device's NAS folder.")
		} else {
			fmt.Fprintln(os.Stderr, "\nStop sharing this device's NAS over Tashnet. Files stay on disk.")
		}
	}
	cfgPath := fs.String("config", "", "config file to update")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, path, err := loadConfig(*cfgPath, true)
	if err != nil {
		return nasFail("%v", err)
	}
	cfg.NAS.Enabled = enabled
	if serr := saveConfig(path, cfg); serr != nil {
		return nasFail("save config: %v", serr)
	}
	state := "disabled"
	if enabled {
		state = "enabled"
	}
	if *asJSON {
		return printJSON(map[string]any{"enabled": enabled, "config": path})
	}
	fmt.Printf("NAS sharing %s. Saved to %s\n", state, path)
	return 0
}

func defaultNASBackupDir() string {
	home := platform.HomeDir()
	if strings.TrimSpace(home) == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	return filepath.Join(home, "Downloads", "TashNAS")
}

func nasBackup(args []string) int {
	fs := flag.NewFlagSet("tash nas backup", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas backup [dest.zip] [--peer IP] [--port N] [--website] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Archive the whole NAS into a zip with a SHA-256 manifest. Restore it later with")
		fmt.Fprintln(os.Stderr, "\"tash nas restore\" to detect corruption before anything is written.")
		fmt.Fprintln(os.Stderr, "--website also uploads the backup's file list to your Tash website account.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	peer := fs.String("peer", "", "back up a peer's NAS instead of the local NAS")
	port := fs.Int("port", 0, "peer agent port (default: config port)")
	website := fs.Bool("website", false, "also sync the backup details to your website account")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(os.Stderr, "tash nas backup: provide at most one destination archive path")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	dest := ""
	if fs.NArg() == 1 {
		dest = fs.Arg(0)
	} else {
		dest = filepath.Join(defaultNASBackupDir(), "nas-backup-"+time.Now().Format("20060102-150405")+".zip")
	}
	if fi, statErr := os.Stat(dest); statErr == nil && fi.IsDir() {
		dest = filepath.Join(dest, "nas-backup-"+time.Now().Format("20060102-150405")+".zip")
	}
	ip, p, key, rerr := nasRemote(cfg, *peer, *port)
	if rerr != nil {
		return nasFail("%v", rerr)
	}
	var res tashnet.NASBackupResult
	if ip == "" {
		res, err = tashnet.LocalNASBackup(cfg, dest)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), tashnetNASUploadTimeout)
		defer cancel()
		res, err = tashnet.NASBackupPeer(ctx, ip, p, key, dest, 1500*time.Millisecond)
	}
	if err != nil {
		return nasFail("%v", err)
	}
	if *website {
		if werr := uploadNASWebInfo(cfg, *cfgPath, res, ""); werr != nil {
			fmt.Fprintf(os.Stderr, "tash nas backup: website sync failed: %v\n", werr)
			if !*asJSON {
				fmt.Println("Backup saved locally; the website upload did not complete.")
			}
		} else if !*asJSON {
			fmt.Println("Backup details synced to your website account.")
		}
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("NAS backup saved to %s\n", res.Archive)
	fmt.Printf("  source   %s\n", res.Source)
	fmt.Printf("  files    %d files · %d folders · %s\n", res.Files, res.Dirs, tashnet.FormatNASBytes(res.Bytes))
	fmt.Printf("  manifest SHA-256 verified per file on restore\n")
	return 0
}

func nasRestore(args []string) int {
	fs := flag.NewFlagSet("tash nas restore", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas restore <archive.zip> [--overwrite] [--yes] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Verify a NAS backup archive against its SHA-256 manifest and restore it into")
		fmt.Fprintln(os.Stderr, "the local NAS. Existing files are skipped unless --overwrite is given.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	overwrite := fs.Bool("overwrite", false, "replace files that already exist in the NAS")
	yes := fs.Bool("yes", false, "skip the confirmation prompt")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "tash nas restore: provide the archive path")
		return 2
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	archive := fs.Arg(0)
	verb := "Restore"
	if *overwrite {
		verb = "Restore (overwriting existing files)"
	}
	if !confirmPrompt(fmt.Sprintf("%s from %s into the local NAS?", verb, archive), *yes) {
		fmt.Fprintln(os.Stderr, "Cancelled.")
		return 1
	}
	res, err := tashnet.LocalNASRestore(cfg, archive, *overwrite)
	if err != nil {
		return nasFail("%v", err)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Printf("Restored %d files (%s) into %s, skipped %d existing files.\n", res.Files, tashnet.FormatNASBytes(res.Bytes), cfg.NASDir(), res.Skipped)
	if res.Verified {
		fmt.Println("Archive checksums verified against the manifest before restoring.")
	}
	return 0
}

func nasVerify(args []string) int {
	fs := flag.NewFlagSet("tash nas verify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: tash nas verify [--update] [--json] [--config PATH]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Check the local NAS for interrupted uploads, symlinks and checksum changes")
		fmt.Fprintln(os.Stderr, "against the saved baseline. --update records the current files as the new baseline.")
	}
	cfgPath := fs.String("config", "", "config file to use")
	update := fs.Bool("update", false, "record the current NAS contents as the integrity baseline")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	cfg, _, err := loadConfig(*cfgPath, false)
	if err != nil {
		return nasFail("%v", err)
	}
	report, err := tashnet.LocalNASVerify(cfg, *update)
	if err != nil {
		return nasFail("%v", err)
	}
	if *asJSON {
		printJSON(report)
		if !report.OK {
			return 1
		}
		return 0
	}
	fmt.Printf("NAS integrity: %d files · %d folders · %s\n", report.Files, report.Dirs, tashnet.FormatNASBytes(report.Bytes))
	if report.OK {
		fmt.Println("OK — no corruption detected.")
	} else {
		fmt.Printf("Found %d issue(s):\n", len(report.Issues))
		for _, is := range report.Issues {
			fmt.Printf("  %-17s %s — %s\n", is.Kind, is.Path, is.Detail)
		}
	}
	if *update {
		fmt.Println("Integrity baseline updated.")
	} else {
		fmt.Println("Run `tash nas verify --update` to record the current state as the baseline.")
	}
	if !report.OK {
		return 1
	}
	return 0
}
