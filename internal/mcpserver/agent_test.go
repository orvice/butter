package mcpserver

import (
	"maps"
	"slices"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Every field of an agent is either one that update_agent can change or one
// that somebody decided to leave out, so a new one gets that decision too.
func TestAgentFieldsAreSorted(t *testing.T) {
	for _, tc := range []struct {
		message  protoreflect.MessageDescriptor
		editable map[string]string
		leftOut  []string
	}{
		{(&agentsv1.Agent{}).ProtoReflect().Descriptor(), agentFields, []string{
			"config", // field by field, below
			"metadata", "enable_a2a", "enable_openai_api", "enable_agui",
			"name", "sub_agents", "type", "agent_id", "lifecycle_status", "legacy_name", "version",
			"created_at", "updated_at", "deleted_at", "workspace_id",
		}},
		{(&agentsv1.AgentConfig{}).ProtoReflect().Descriptor(), agentConfigFields, []string{"mcp_servers"}},
	} {
		got := append(slices.Collect(maps.Keys(tc.editable)), tc.leftOut...)
		var want []string
		for i := range tc.message.Fields().Len() {
			want = append(want, string(tc.message.Fields().Get(i).Name()))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: sorted fields\n%v\nand there are\n%v", tc.message.Name(), got, want)
		}
	}
}
