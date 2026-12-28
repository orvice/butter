package agentfile

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMatch(t *testing.T) {
	for name, tc := range map[string]struct {
		content, query, want string
	}{
		"whole short text":         {"Hello World", "world", "Hello World"},
		"80 bytes on either side":  {strings.Repeat("a", 100) + "KEY" + strings.Repeat("b", 100), "key", strings.Repeat("a", 80) + "KEY" + strings.Repeat("b", 80)},
		"whole characters":         {strings.Repeat("中", 50) + "目标" + strings.Repeat("文", 50), "目标", strings.Repeat("中", 27) + "目标" + strings.Repeat("文", 27)},
		"longer in lower case":     {strings.Repeat("Ⱥ", 300) + "x", "x", strings.Repeat("Ⱥ", 40) + "x"},
		"shorter in lower case":    {strings.Repeat("\u212a", 300) + "x" + strings.Repeat("y", 90), "x", strings.Repeat("\u212a", 27) + "x" + strings.Repeat("y", 80)},
		"matches a changed length": {"ȺȺ!", "ⱥⱥ", "ȺȺ!"},
	} {
		got, ok := Match(tc.content, tc.query)
		if !ok || got != tc.want {
			t.Errorf("%s: Match = %q, %v, want %q", name, got, ok, tc.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("%s: the snippet is not valid UTF-8: %q", name, got)
		}
	}
	if got, ok := Match("Hello", "bye"); ok || got != "" {
		t.Errorf("Match without an occurrence = %q, %v", got, ok)
	}
}
