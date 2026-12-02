// Package version holds build metadata for mobi.
package version

// These variables are overridden at build time via -ldflags.
var (
	Version = "0.1.0"
	Commit  = "none"
	Date    = "unknown"
)
