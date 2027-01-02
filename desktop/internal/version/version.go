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
	return revisionOf(info.Settings)
}

// revisionOf has a "+" after the revision of files that were changed.
func revisionOf(settings []debug.BuildSetting) string {
	rev, changed := "", ""
	for _, s := range settings {
		switch {
		case s.Key == "vcs.revision":
			rev = s.Value[:min(len(s.Value), 7)]
		case s.Key == "vcs.modified" && s.Value == "true":
			changed = "+"
		}
	}
	if rev == "" {
		return ""
	}
	return rev + changed
}
