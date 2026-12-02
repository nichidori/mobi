// Package version holds build metadata for mobi.
package version

// These variables are overridden at build time via -ldflags.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)
