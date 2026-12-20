// Package version holds build and product metadata for Tash.
package version

import (
	"fmt"
	"runtime"
)

// These values are injected at build time with -ldflags -X.
var (
	Version = "1.0.0"
	Commit  = "pre-release"
	Date    = "12-20-26"
)

const (
	AppName     = "Tash"
	Codename    = "Nebula"
	Tagline     = "Lightweight AIO TUI Dashboard"
	Company     = "Nypr Studioz"
	CreatorOne  = "Opencode"
	CreatorTwo  = "Nypr"
	Copyright   = "Copyright © 2026 Nypr Studioz. All rights reserved."
	License     = "Apache-2.0"
	LicenseName = "Apache License 2.0"
	RepoURL     = "https://github.com/tash-project/tash"
	DocsURL     = "https://github.com/tash-project/tash#readme"
	IssuesURL   = "https://github.com/tash-project/tash/issues"
	Protocol    = 1
	SchemaVer   = 1
	TermsVer    = "1.0"
	TashnetTag  = "Tashnet"
)

// Creators returns the project creators in display order.
func Creators() []string {
	return []string{CreatorOne, CreatorTwo}
}

// CreatorsLine returns the creators as a comma-separated display string.
func CreatorsLine() string {
	return CreatorOne + ", " + CreatorTwo
}

// Short returns the human version string.
func Short() string {
	return fmt.Sprintf("%s %s (%s)", AppName, Version, Codename)
}

// Full returns a detailed build string.
func Full() string {
	return fmt.Sprintf("%s %s %q commit=%s built=%s %s/%s",
		AppName, Version, Codename, Commit, Date, runtime.GOOS, runtime.GOARCH)
}
