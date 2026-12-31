package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"tash.dev/tash/internal/update"
	"tash.dev/tash/internal/version"
)

const updateUsage = `Usage: tash update [flags]

Check for a newer Tash version on the active release channel and install Tash
itself over the running executable, or install an explicit version or git ref
(including an older version for a downgrade).

Flags:
  --beta             use the preview branch instead of stable main
  --version VERSION  resolve and install this version (e.g. 1.2.2)
  --ref REF          install this git branch, tag or commit ref
  --check            only check/resolve; do not download or install
  --dest DIR         install the Tash binary into DIR instead of replacing
                     the running executable
  --json             print machine-readable output

Published releases download the matching platform binary, verify it against
the release SHA256SUMS, check that it reports the expected version and
atomically replace the executable (rolling back on failure). Refs without a
published binary are built from source using the installed Go toolchain and
installed the same way. Restart Tash after an in-place update.

Downgrading keeps your existing data and config.json preserves fields written
by newer Tash versions, so re-upgrading later keeps those settings.

Examples:
  tash update
  tash update --beta
  tash update --version 1.2.2
  tash update --ref V.1.2.1 --dest ./bin
  tash update --version 1.2.2 --check --json
`

type updateResult struct {
	Current         string `json:"current"`
	Target          string `json:"target,omitempty"`
	Ref             string `json:"ref,omitempty"`
	Version         string `json:"version,omitempty"`
	Channel         string `json:"channel,omitempty"`
	Available       bool   `json:"available"`
	Compare         int    `json:"compare,omitempty"`
	Action          string `json:"action,omitempty"`
	Path            string `json:"path,omitempty"`
	Executable      string `json:"executable,omitempty"`
	Method          string `json:"method,omitempty"`
	Artifact        string `json:"artifact,omitempty"`
	URL             string `json:"url,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
	Backup          string `json:"backup,omitempty"`
	RestartRequired bool   `json:"restart_required,omitempty"`
	Error           string `json:"error,omitempty"`
}

func cmdUpdate(args []string) int {
	fs := flag.NewFlagSet("tash update", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprint(os.Stderr, updateUsage) }
	beta := fs.Bool("beta", false, "use the preview branch instead of stable main")
	ver := fs.String("version", "", "version to resolve and install (e.g. 1.2.2)")
	refFlag := fs.String("ref", "", "git branch, tag or commit ref to install")
	checkOnly := fs.Bool("check", false, "only check or resolve, do not download or install")
	dest := fs.String("dest", "", "install the Tash binary into this folder instead of replacing the running executable")
	asJSON := fs.Bool("json", false, "print machine-readable output")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "tash update: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *ver != "" && *refFlag != "" {
		fmt.Fprintln(os.Stderr, "tash update: use either --version or --ref, not both")
		return 2
	}
	ctx := context.Background()
	res := updateResult{Current: version.Version}
	fail := func(err error) int {
		res.Error = err.Error()
		if *asJSON {
			_ = printJSONResult(res)
		} else {
			fmt.Fprintln(os.Stderr, "tash update:", err)
		}
		return 1
	}
	installed := false
	applyResult := func(r update.Result) {
		res.Version = r.Version
		res.Ref = r.Ref
		res.Action = r.Action
		res.Path = r.Executable
		res.Executable = r.Executable
		res.Method = r.Method
		res.Artifact = r.Artifact
		res.URL = r.URL
		res.SHA256 = r.SHA256
		res.Backup = r.Backup
		res.RestartRequired = r.RestartRequired
		res.Compare = update.CompareVersions(r.Version, version.Version)
		installed = true
	}
	runInstall := func(ref, found string) (int, bool) {
		targetPath, err := update.ResolveTargetPath(*dest)
		if err != nil {
			return fail(err), false
		}
		result, err := update.Install(ctx, nil, update.InstallOptions{
			Ref: ref, Version: found, TargetPath: targetPath,
		})
		if err != nil {
			return fail(err), false
		}
		applyResult(result)
		return 0, true
	}

	switch {
	case *refFlag != "" || *ver != "":
		target := *ver
		if *refFlag != "" {
			target = *refFlag
		}
		if !update.ValidRef(target) {
			return fail(fmt.Errorf("invalid version or ref %q", target))
		}
		res.Target = target
		var ref, found string
		var err error
		if *refFlag != "" {
			ref = *refFlag
			found, err = update.FetchVersionAtRef(ctx, nil, ref)
		} else {
			ref, found, err = update.ResolveVersion(ctx, nil, *ver)
		}
		if err != nil {
			return fail(err)
		}
		res.Ref, res.Version = ref, found
		res.Compare = update.CompareVersions(found, version.Version)
		res.Action = compareAction(res.Compare)
		if *checkOnly {
			break
		}
		if code, ok := runInstall(ref, found); !ok {
			return code
		}
	default:
		info, err := update.Check(ctx, nil, *beta)
		if err != nil {
			return fail(err)
		}
		res.Version = info.Latest
		res.Channel = info.Branch
		res.Available = info.Available
		res.Compare = update.CompareVersions(info.Latest, version.Version)
		res.Action = compareAction(res.Compare)
		if info.Available && !*checkOnly {
			if code, ok := runInstall(info.Branch, info.Latest); !ok {
				return code
			}
		}
	}

	if *asJSON {
		return printJSONResult(res)
	}
	switch {
	case installed:
		fmt.Printf("Installed Tash %s (%s) to %s\n", res.Version, res.Method, res.Path)
		if res.SHA256 != "" {
			fmt.Printf("Verified SHA-256: %s\n", res.SHA256)
		}
		switch res.Compare {
		case -1:
			fmt.Println("Downgrade installed. Existing data was kept and config.json preserves fields from newer versions, so re-upgrading later keeps your settings.")
		case 0:
			fmt.Println("Reinstalled the selected version.")
		default:
			fmt.Println("Tash upgraded successfully.")
		}
		if res.RestartRequired {
			fmt.Println("Restart Tash to use the new version. Existing data and config were not changed.")
		} else {
			fmt.Printf("Run %s to use it. Existing data and config were not changed.\n", res.Path)
		}
		if res.Backup != "" {
			fmt.Printf("Previous executable kept at %s until the next update.\n", res.Backup)
		}
	case res.Target != "":
		fmt.Printf("Tash %s resolved to ref %s (running %s — %s)\n", res.Version, res.Ref, res.Current, res.Action)
		if res.Compare < 0 {
			fmt.Println("Downgrades are supported: config.json preserves fields from newer versions so re-upgrading works.")
		}
	case res.Available:
		fmt.Printf("Tash %s is available on %s (running %s) — run without --check to install it\n", res.Version, res.Channel, version.Version)
	default:
		fmt.Printf("Tash is up to date — v%s is the latest on %s\n", res.Version, res.Channel)
	}
	return 0
}

func compareAction(cmp int) string {
	switch {
	case cmp < 0:
		return "downgrade"
	case cmp > 0:
		return "upgrade"
	default:
		return "reinstall"
	}
}

func printJSONResult(res updateResult) int {
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash update:", err)
		return 1
	}
	fmt.Println(string(b))
	return 0
}
