package telegram

import (
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/modelgroup"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestMatchModelSelectionByDisplayName(t *testing.T) {
	groupID := "g-1"
	ref := modelgroup.Ref(groupID)
	groups := []*agentsv1.ModelGroup{{GroupId: groupID, Name: "Primary Pool"}}
	selectable := []string{"fast", ref}

	got, ok := matchModelSelection("Primary Pool", selectable, groups)
	if !ok || got != ref {
		t.Fatalf("match = %q, %v; want %q", got, ok, ref)
	}
	if got, ok := matchModelSelection("fast", selectable, groups); !ok || got != "fast" {
		t.Fatalf("alias match = %q, %v", got, ok)
	}
	if _, ok := matchModelSelection("missing", selectable, groups); ok {
		t.Fatal("unexpected match for unknown name")
	}
}

func TestListModelChoicesShowsGroupDisplayName(t *testing.T) {
	ref := modelgroup.Ref("g-2")
	text := listModelChoices([]string{ref}, []*agentsv1.ModelGroup{{GroupId: "g-2", Name: "Failover"}}, ref, ref)
	if !strings.Contains(text, "Failover") || !strings.Contains(text, "* Failover") {
		t.Fatalf("list = %q", text)
	}
}
