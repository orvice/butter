package agent

import (
	"errors"
	"fmt"
	"slices"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolsearch"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// ValidateMCPToolSearch checks where config.mcp_tool_search may be set. Like
// MCP Code Mode it only means something on an LLM agent, which is the only one
// that offers MCP tools to a model, and the two are two answers to the same
// question (how the model gets its MCP tools), so both together are refused.
// PI and CURSOR agents reject the field through rejectBoxOwnedFields. A
// partial patch that does not name a type is not checked: the stored agent's
// type decides, and the runtime ignores the flag off an LLM agent.
func ValidateMCPToolSearch(pb *agentsv1.Agent) error {
	cfg := pb.GetConfig()
	if !cfg.GetMcpToolSearch() {
		return nil
	}
	if cfg.GetMcpCodeMode() {
		return fmt.Errorf("agent %q: config.mcp_tool_search and config.mcp_code_mode are mutually exclusive", pb.GetName())
	}
	switch pb.GetType() {
	case agentsv1.AgentType_AGENT_TYPE_UNSPECIFIED, agentsv1.AgentType_AGENT_TYPE_LLM:
		return nil
	case agentsv1.AgentType_AGENT_TYPE_PI, agentsv1.AgentType_AGENT_TYPE_CURSOR:
		// Reported by the box-agent validation, with its box-side hint.
		return nil
	default:
		return fmt.Errorf("agent %q: config.mcp_tool_search is only supported on LLM agents, not %v", pb.GetName(), pb.GetType())
	}
}

// mcpToolSearch is MCP Tool Search: ADK's toolsearch gating applied to an
// agent's MCP tools. The model starts with each server's eager tools and
// search_tools; a tool it finds with search_tools is declared as a native
// tool from its next step on, and is called through the same toolset (renaming,
// tool_filter, OAuth and timeouts unchanged) as without tool search.
//
// Which tools are eager is decided per listing, not per build: the name a tool
// is exposed under depends on which servers are reachable and what they list
// (see mcpToolsets), and an eager entry names a server and the tool's original
// name, so a tool two servers share is matched by the server it came from
// whatever it is renamed to.
//
// Everything the model may discover comes from the base toolset's listing,
// which already applies each server's tool_filter, so a filtered tool is never
// found and never declared. A tool a server stops listing is dropped from the
// declared tools even where an earlier turn found it: toolsearch only declares
// discovered names the base still returns.
//
// The set stays the owner of the MCP sessions; closing it (through the tree's
// resources) closes them, and this toolset holds none of its own.
type mcpToolSearch struct {
	set *mcpToolsets
}

var _ tool.Toolset = (*mcpToolSearch)(nil)

func newMCPToolSearch(set *mcpToolsets) *mcpToolSearch { return &mcpToolSearch{set: set} }

func (*mcpToolSearch) Name() string { return "mcp_tool_search" }

// Tools lists search_tools, the eager tools, and the tools this agent has
// discovered in the session. It runs before every model step, so a tool found
// in one step is declared in the next.
func (m *mcpToolSearch) Tools(ctx agent.ReadonlyContext) ([]tool.Tool, error) {
	// A server tool named like the search tool cannot be gated by toolsearch;
	// reserving the name qualifies it as <server>__search_tools instead of
	// letting it vanish.
	listed, err := m.set.list(ctx, toolsearch.ToolName)
	if err != nil {
		return nil, err
	}
	tools := make([]tool.Tool, len(listed))
	var core []string
	for i, l := range listed {
		tools[i] = l.tool
		if l.eager {
			core = append(core, l.tool.Name())
		}
	}
	// toolsearch binds its core names and its base to one gating toolset, and
	// the base's names change with what the servers list, so the gate is
	// built over this listing. It lives for one model step: the flow reads
	// the tools once per step and calls them from that list.
	gate, err := toolsearch.New(&listedToolset{tools: tools}, toolsearch.Config{CoreToolNames: core})
	if err != nil {
		return nil, fmt.Errorf("mcp tool search: %w", err)
	}
	return gate.Tools(ctx)
}

// listedToolset is a fixed tool list as a toolset.
type listedToolset struct{ tools []tool.Tool }

func (*listedToolset) Name() string { return "mcp_tools" }

func (l *listedToolset) Tools(agent.ReadonlyContext) ([]tool.Tool, error) {
	return slices.Clone(l.tools), nil
}

// errMCPToolSearchWithCodeMode is returned at build time for a config that
// validation would have refused, such as one written to the database directly.
var errMCPToolSearchWithCodeMode = errors.New("config.mcp_tool_search and config.mcp_code_mode are mutually exclusive")
