package repotest_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"go.orx.me/apps/butter/internal/repo/planediagnostic/repotest"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

func TestMemoryStoreConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) plane.DiagnosticStore { return plane.NewMemoryDiagnosticStore() })
}

func TestSummariesAreValidText(t *testing.T) {
	s := plane.SafeDiagnosticSummary(errors.New("x" + strings.Repeat("错", 100) + "\x00"))
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) || len(s) > 256 {
		t.Errorf("summary = %q", s)
	}
}
