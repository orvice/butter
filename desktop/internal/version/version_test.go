package version

import (
	"runtime/debug"
	"testing"
)

func TestRevision(t *testing.T) {
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "0123456789"}
	for want, settings := range map[string][]debug.BuildSetting{
		"":         {{Key: "vcs.modified", Value: "true"}},
		"0123456":  {rev, {Key: "vcs.modified", Value: "false"}},
		"0123456+": {rev, {Key: "vcs.modified", Value: "true"}},
	} {
		if got := revisionOf(settings); got != want {
			t.Errorf("%v: %q, want %q", settings, got, want)
		}
	}
}
