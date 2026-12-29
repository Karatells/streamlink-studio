// Package version knows which build this is.
package version

import "runtime/debug"

// Both are set at build time with -ldflags -X, see the Makefile.
var (
	Version = "dev"
	Commit  = "" // full hash
)

// CurrentCommit returns the commit this binary was built from.
func CurrentCommit() string {
	if Commit != "" {
		return Commit
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}
