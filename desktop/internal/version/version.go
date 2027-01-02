// Package version reports the build the window runs.
package version

import (
	"fmt"
	"runtime/debug"
)

// String is the packaged app's version (mygo.json) plus the short VCS
// revision, when the build has one. A plain binary has no version.
func String(packaged string) string {
	if packaged == "" {
		packaged = "dev"
	}
	rev := revision()
	if rev == "" {
		return packaged
	}
	return fmt.Sprintf("%s (%s)", packaged, rev)
}

func revision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value[:min(len(s.Value), 7)]
		}
	}
	return ""
}
