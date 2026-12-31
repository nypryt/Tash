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

Check for a newer Tash version on the active release channel and download its
source archive, or download the source for an explicit version or git ref
(including an older version for a downgrade).

Flags:
  --beta             use the preview branch instead of stable main
  --version VERSION  resolve and download this version (e.g. 1.2.2)
  --ref REF          download this git branch, tag or commit ref
  --check            only check/resolve; do not download
  --dest DIR         folder for the source archive (default Downloads/Tash)
  --json             print machine-readable output

Downgrading keeps your existing data and config.json preserves fields written
by newer Tash versions, so re-upgrading later keeps those settings.

Examples:
  tash update
  tash update --version 1.2.2
  tash update --ref V.1.2.1 --dest ./src
  tash update --version 1.2.2 --check --json
`

type updateResult struct {
	Current   string `json:"current"`
	Target    string `json:"target,omitempty"`
	Ref       string `json:"ref,omitempty"`
	Version   string `json:"version,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Available bool   `json:"available"`
	Compare   int    `json:"compare,omitempty"`
	Action    string `json:"action,omitempty"`
	Path      string `json:"path,omitempty"`
	SourceURL string `json:"source_url,omitempty"`
	Error     string `json:"error,omitempty"`
}

func cmdUpdate(args []string) int {
	fs := flag.NewFlagSet("tash update", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprint(os.Stderr, updateUsage) }
	beta := fs.Bool("beta", false, "use the preview branch instead of stable main")
	ver := fs.String("version", "", "version to resolve and download (e.g. 1.2.2)")
	refFlag := fs.String("ref", "", "git branch, tag or commit ref to download")
	checkOnly := fs.Bool("check", false, "only check or resolve, do not download")
	dest := fs.String("dest", "", "folder for the downloaded source archive")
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
		res.SourceURL = update.SourceURLForRef(ref)
		res.Action = compareAction(res.Compare)
		if *checkOnly {
			break
		}
		path, err := update.DownloadSourceRef(ctx, nil, ref, *dest)
		if err != nil {
			return fail(err)
		}
		res.Path = path
	default:
		info, err := update.Check(ctx, nil, *beta)
		if err != nil {
			return fail(err)
		}
		res.Version = info.Latest
		res.Channel = info.Branch
		res.SourceURL = info.SourceURL
		res.Available = info.Available
		res.Compare = update.CompareVersions(info.Latest, version.Version)
		res.Action = compareAction(res.Compare)
		if info.Available && !*checkOnly {
			path, err := update.DownloadSource(ctx, nil, *beta, *dest)
			if err != nil {
				return fail(err)
			}
			res.Path = path
		}
	}

	if *asJSON {
		return printJSONResult(res)
	}
	switch {
	case res.Path != "":
		fmt.Printf("Downloaded Tash %s source (%s) to %s\n", res.Version, res.Ref, res.Path)
		switch res.Compare {
		case -1:
			fmt.Println("This is an older version (downgrade). Existing data is kept and config.json preserves fields from newer versions, so re-upgrading later keeps your settings.")
		case 0:
			fmt.Println("This is the same version as the running Tash.")
		case 1:
			fmt.Println("This is newer than the running Tash.")
		}
	case res.Target != "":
		fmt.Printf("Tash %s resolved to ref %s (running %s — %s)\n", res.Version, res.Ref, res.Current, res.Action)
		if res.Compare < 0 {
			fmt.Println("Downgrades are supported: config.json preserves fields from newer versions so re-upgrading works.")
		}
	case res.Available:
		fmt.Printf("Tash %s is available on %s (running %s) — use --dest to download the source\n", res.Version, res.Channel, version.Version)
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
