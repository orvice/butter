package modelgroup_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/modelgroup"
)

func TestParseRef(t *testing.T) {
	id, ok := modelgroup.ParseRef("group:abc")
	if !ok || id != "abc" {
		t.Fatalf("ParseRef = %q, %v want abc, true", id, ok)
	}
	if _, ok := modelgroup.ParseRef("gemini"); ok {
		t.Fatal("bare model should not parse as group")
	}
	if _, ok := modelgroup.ParseRef("group:"); ok {
		t.Fatal("empty id rejected")
	}
	if modelgroup.Ref("x") != "group:x" {
		t.Fatal("Ref mismatch")
	}
}
