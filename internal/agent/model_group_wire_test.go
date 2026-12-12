package agent

import (
	"testing"

	"go.orx.me/apps/butter/internal/modelgroup"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestGroupRefValid_workspaceScoped(t *testing.T) {
	groups := []agentsv1.ModelGroup{{
		GroupId: "g-1", WorkspaceId: "ws-a",
		Members: []*agentsv1.ModelGroupMember{{Provider: "p", Model: "m"}},
	}}
	ref := modelgroup.Ref("g-1")
	if !GroupRefValid("ws-a", ref, groups) {
		t.Fatal("expected group in ws-a")
	}
	if GroupRefValid("ws-b", ref, groups) {
		t.Fatal("foreign workspace must not resolve group")
	}
}
