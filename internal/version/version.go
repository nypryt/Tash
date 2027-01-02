// Package version holds build and product metadata for Tash.
package version

import (
	"fmt"
	"runtime"
)

// These values are injected at build time with -ldflags -X.
var (
	Version = "1.2.4"
	Commit  = "release"
	Date    = "01-02-27"
)

const (
	AppName          = "Tash"
	Codename         = "Solstice"
	Tagline          = "Your Network , At A Glace."
	Company          = "Nypr Studioz"
	CreatorOne       = "Opencode"
	CreatorTwo       = "Nypr"
	Copyright        = "Copyright © 2026 Nypr Studioz. All rights reserved."
	License          = "PolyForm-Noncommercial-1.0.0"
	LicenseName      = "PolyForm Noncommercial License 1.0.0"
	WebsiteURL       = "https://tashsite.pages.dev"
	WebsiteSourceURL = "https://github.com/nypryt/tashsite"
	RepoURL          = "https://github.com/nypryt/Tash"
	DocsURL          = "https://tashsite.pages.dev/docs"
	IssuesURL        = "https://github.com/nypryt/Tash/issues"
	Protocol         = 1
	SchemaVer        = 3
	TermsVer         = "1.0"
	TashnetTag       = "Tashnet"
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
