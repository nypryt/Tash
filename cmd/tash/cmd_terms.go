package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"tash.dev/tash/internal/legal"
	"tash.dev/tash/internal/version"
)

const termsUsage = `Usage: tash terms [flags]

Read the Tash Terms & Conditions. The Terms must be accepted during
installation and before first use of the dashboard or of any command that
changes your system (catalog, net, nas, plugins).

Flags:
  --accept        Accept the current Terms version and save it to config.json
  --json          Print the Terms, version and acceptance state as JSON
  --config PATH   Use a specific config.json
`

func cmdTerms(args []string) int {
	fs := flag.NewFlagSet("tash terms", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, termsUsage)
	}
	accept := fs.Bool("accept", false, "accept the current Terms & Conditions")
	asJSON := fs.Bool("json", false, "emit terms and acceptance state as JSON")
	cfgPath := fs.String("config", "", "config file to use")
	if err := parseFlags(fs, args); err != nil {
		return flagExit(err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "tash terms: unexpected argument %q\n", fs.Arg(0))
		return 2
	}

	if *accept {
		cfg, path, err := loadConfig(*cfgPath, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tash terms:", err)
			return 1
		}
		cfg.AcceptTerms(legal.Version)
		if err := saveConfig(path, cfg); err != nil {
			fmt.Fprintln(os.Stderr, "tash terms: save config:", err)
			return 1
		}
		if *asJSON {
			return printJSON(map[string]any{
				"accepted":      true,
				"terms_version": legal.Version,
				"config":        path,
			})
		}
		fmt.Printf("Accepted Tash Terms & Conditions v%s.\nSaved to %s\n", legal.Version, path)
		return 0
	}

	cfg, path, err := loadConfig(*cfgPath, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash terms:", err)
		return 1
	}
	accepted := cfg.HasAcceptedTerms(legal.Version)

	if *asJSON {
		return printJSON(map[string]any{
			"version":        legal.Version,
			"accepted":       accepted,
			"terms_version":  cfg.TermsVersion,
			"config":         path,
			"owner":          version.Company,
			"creators":       version.Creators(),
			"license":        version.License,
			"license_name":   version.LicenseName,
			"text":           legal.Text,
		})
	}

	fmt.Print(legal.Text)
	fmt.Println()
	if accepted {
		fmt.Printf("Status: accepted (Terms v%s) for %s\n", legal.Version, path)
	} else {
		fmt.Printf("Status: NOT accepted yet for %s\n", path)
		fmt.Printf("Read the Terms above, then run \"tash terms --accept\" or launch \"tash\" to accept them.\n")
	}
	return 0
}

// termsGateArgs inspects command arguments placed after the subcommand to find
// the config path, whether help was requested and whether acceptance is
// required at all.
func configPathFromArgs(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if a == "--config" || a == "-config" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if strings.HasPrefix(a, "--config=") {
			return strings.TrimPrefix(a, "--config=")
		}
		if strings.HasPrefix(a, "-config=") {
			return strings.TrimPrefix(a, "-config=")
		}
	}
	return ""
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		switch a {
		case "-h", "--help", "-help", "help":
			return true
		}
	}
	return false
}

// requireTermsAcceptance gates commands that can change the machine or share
// data over Tashnet behind accepting the current Terms & Conditions version.
// It returns (exitCode, true) when the command may proceed.
func requireTermsAcceptance(args []string) (int, bool) {
	if wantsHelp(args) {
		return 0, true
	}
	cfg, path, err := loadConfig(configPathFromArgs(args), false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tash:", err)
		return 1, false
	}
	if cfg.HasAcceptedTerms(legal.Version) {
		return 0, true
	}
	fmt.Fprintf(os.Stderr, `tash: the Tash Terms & Conditions (v%s) have not been accepted yet.

Before using Tash you must read and accept the Terms, including the
warranty disclaimer and limitation of liability: Nypr Studioz, Opencode
and Nypr are not responsible for any damage arising from the installation
or use of Tash.

  Read them:    tash terms
  Accept them:  tash terms --accept

Config checked: %s
`, legal.Version, path)
	return 1, false
}
