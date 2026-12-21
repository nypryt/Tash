// Package version holds build and product metadata for Tash.
package version

import (
	"fmt"
	"runtime"
)

// These values are injected at build time with -ldflags -X.
var (
	Version = "1.1.0"
	Commit  = "pre-release"
	Date    = "12-21-26"
)

const (
	AppName     = "Tash"
	Codename    = "Nebula"
	Tagline     = "Lightweight AIO TUI Dashboard"
	Company     = "Nypr Studioz"
	CreatorOne  = "Opencode"
	CreatorTwo  = "Nypr"
	Copyright   = "Copyright © 2026 Nypr Studioz. All rights reserved."
<<<<<<< HEAD
	License     = "Apache-2.0"
	LicenseName = "Apache License 2.0"
=======
	License     = "PolyFoam Noncommerical License"
	LicenseName = "PolyFoam Noncommercial License 1.0"
>>>>>>> c6b5e7a (Fix catalog scrolling and add NAS feature)
	RepoURL     = "https://github.com/nypryt/Tash"
	DocsURL     = "https://github.com/nypryt/Tash#readme"
	IssuesURL   = "https://github.com/nypryt/Tash/issues"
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
