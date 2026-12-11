package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/agent/remoteagent"
	"google.golang.org/adk/v2/agent/workflowagents/loopagent"
	"google.golang.org/adk/v2/agent/workflowagents/parallelagent"
	"google.golang.org/adk/v2/agent/workflowagents/sequentialagent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/mcptoolset"

	"go.orx.me/apps/butter/internal/a2ui"
	"go.orx.me/apps/butter/internal/a2uitool"
	"go.orx.me/apps/butter/internal/aguitool"
	"go.orx.me/apps/butter/internal/mcpcodemode"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/runtime/opencode"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const defaultMCPTimeout = 5 * time.Second

// MCPHTTPClientFactory creates the HTTP client used by MCP transports. A nil
// client means the MCP SDK should use its default client.
type MCPHTTPClientFactory interface {
	HTTPClientForMCP(ctx context.Context, srv *agentsv1.MCPServer) (*http.Client, error)
}

// ToolsetFactory creates built-in, per-agent toolsets such as agent_files.
type ToolsetFactory func(ctx context.Context, pb *agentsv1.Agent) ([]tool.Toolset, error)

// AgentPool maps agent_id → proto for ID-based child resolution. Agents that
// declare child_agent_ids require a pool; an agent without children needs
// none.
type AgentPool map[string]*agentsv1.Agent

// NewFromProto creates an ADK agent from an agentsv1.Agent proto config.
// providers is the list of model provider mappings used to resolve LLM backends.
// mcpRegistry is the shared MCP server config pool; agents reference entries by ID.
// remoteAgentRegistry is the shared remote agent config pool; agents reference entries by ID.
//
// The resources own the live MCP connections the whole tree opened; the caller
// must Close them when it discards the agent.
func NewFromProto(ctx context.Context, pb *agentsv1.Agent, providers []agentsv1.ModelProvider, mcpRegistry []agentsv1.MCPServer, remoteAgentRegistry []agentsv1.RemoteAgent, daemonRegistry *daemon.Registry) (agent.Agent, *Resources, error) {
	return NewFromProtoWithMCPHTTPClientFactory(ctx, pb, providers, mcpRegistry, remoteAgentRegistry, daemonRegistry, nil)
}

// NewFromProtoWithMCPHTTPClientFactory creates an ADK agent with a custom MCP
// HTTP client factory for static headers, OAuth2 bearer injection, and tests.
func NewFromProtoWithMCPHTTPClientFactory(ctx context.Context, pb *agentsv1.Agent, providers []agentsv1.ModelProvider, mcpRegistry []agentsv1.MCPServer, remoteAgentRegistry []agentsv1.RemoteAgent, daemonRegistry *daemon.Registry, httpFactory MCPHTTPClientFactory) (agent.Agent, *Resources, error) {
	return NewFromProtoWithToolsetFactory(ctx, pb, providers, mcpRegistry, remoteAgentRegistry, daemonRegistry, httpFactory, nil, nil, nil)
}

// NewFromProtoWithToolsetFactory creates an ADK agent with custom MCP HTTP,
// built-in toolset, and box-backed (PI, CURSOR) agent factories. Children are declared via
// child_agent_ids and resolved from the pool; embedded sub_agents are never
// consumed (issue #241). pb is the root of the tree it builds, so its Card
// Policy starts from a run's root (ADR-0014).
//
// The returned Resources own the live MCP connections of every agent in the
// tree, children included; the caller must Close them when it discards the
// tree. A failed build closes whatever it had already opened.
func NewFromProtoWithToolsetFactory(ctx context.Context, pb *agentsv1.Agent, providers []agentsv1.ModelProvider, mcpRegistry []agentsv1.MCPServer, remoteAgentRegistry []agentsv1.RemoteAgent, daemonRegistry *daemon.Registry, httpFactory MCPHTTPClientFactory, toolsetFactory ToolsetFactory, boxBuilders *BoxAgentBuilders, wire *ModelGroupWire, pool ...AgentPool) (agent.Agent, *Resources, error) {
	b := &treeBuilder{
		providers:           providers,
		modelGroupWire:      wire,
		mcpRegistry:         mcpRegistry,
		remoteAgentRegistry: remoteAgentRegistry,
		daemonRegistry:      daemonRegistry,
		httpFactory:         httpFactory,
		toolsetFactory:      toolsetFactory,
		boxBuilders:         boxBuilders,
		resources:           &Resources{},
	}
	if len(pool) > 0 {
		b.pool = pool[0]
	}
	a, err := b.build(ctx, pb, a2ui.CardPolicy{})
	if err != nil {
		// Every MCP toolset the tree opened is registered here, so a failure
		// half-way through building children cannot leave connections behind.
		return nil, nil, errors.Join(err, b.resources.Close())
	}
	return a, b.resources, nil
}

// treeBuilder holds what every agent of one tree is built with.
type treeBuilder struct {
	providers           []agentsv1.ModelProvider
	modelGroupWire      *ModelGroupWire
	mcpRegistry         []agentsv1.MCPServer
	remoteAgentRegistry []agentsv1.RemoteAgent
	daemonRegistry      *daemon.Registry
	httpFactory         MCPHTTPClientFactory
	toolsetFactory      ToolsetFactory
	boxBuilders         *BoxAgentBuilders
	pool                AgentPool
	// resources collects the live connections every agent of this tree opens.
	resources *Resources
}

// build builds pb under a parent whose Card Policy is parentCardPolicy.
// Every child is built afresh under pb's own policy, so each LLM agent's
// render_ui toolset carries the policy of its place in the tree; Workflow
// node agents are among the children.
func (b *treeBuilder) build(ctx context.Context, pb *agentsv1.Agent, parentCardPolicy a2ui.CardPolicy) (agent.Agent, error) {
	if pb == nil {
		return nil, fmt.Errorf("agent config is nil")
	}

	mcpServers, err := resolveMCPServers(pb, b.mcpRegistry)
	if err != nil {
		return nil, fmt.Errorf("agent %q: %w", pb.GetName(), err)
	}

	cardPolicy := parentCardPolicy.Narrow(pb.GetConfig().GetResultCards())

	subAgents := make([]agent.Agent, 0, len(pb.GetChildAgentIds()))
	for _, childID := range pb.GetChildAgentIds() {
		childPb, ok := b.pool[childID]
		if !ok {
			return nil, fmt.Errorf("agent %q: child_agent_id %q not found in agent pool", pb.GetName(), childID)
		}
		sa, err := b.build(ctx, childPb, cardPolicy)
		if err != nil {
			return nil, fmt.Errorf("building child agent %q (id=%s): %w", childPb.GetName(), childID, err)
		}
		subAgents = append(subAgents, sa)
	}

	remoteSubAgents, err := resolveRemoteAgents(pb, b.remoteAgentRegistry, b.daemonRegistry)
	if err != nil {
		return nil, fmt.Errorf("agent %q: %w", pb.GetName(), err)
	}
	subAgents = append(subAgents, remoteSubAgents...)

	switch pb.GetType() {
	case agentsv1.AgentType_AGENT_TYPE_LLM, agentsv1.AgentType_AGENT_TYPE_UNSPECIFIED:
		return newLLMAgent(ctx, pb, mcpServers, subAgents, b.providers, b.modelGroupWire, b.httpFactory, b.toolsetFactory, cardPolicy, b.resources)
	case agentsv1.AgentType_AGENT_TYPE_LOOP:
		return newLoopAgent(pb, subAgents)
	case agentsv1.AgentType_AGENT_TYPE_SEQUENTIAL:
		return newSequentialAgent(pb, subAgents)
	case agentsv1.AgentType_AGENT_TYPE_PARALLEL:
		return newParallelAgent(pb, subAgents)
	case agentsv1.AgentType_AGENT_TYPE_WORKFLOW:
		return newWorkflowAgent(pb, subAgents, b.pool)
	case agentsv1.AgentType_AGENT_TYPE_PI:
		return newPiAgent(pb, b.boxBuilders.pi(), cardPolicy)
	case agentsv1.AgentType_AGENT_TYPE_CURSOR:
		return newCursorAgent(pb, b.boxBuilders.cursor())
	default:
		return nil, fmt.Errorf("unsupported agent type: %v", pb.GetType())
	}
}

func newLLMAgent(ctx context.Context, pb *agentsv1.Agent, mcpServers []*agentsv1.MCPServer, subAgents []agent.Agent, providers []agentsv1.ModelProvider, wire *ModelGroupWire, httpFactory MCPHTTPClientFactory, toolsetFactory ToolsetFactory, cardPolicy a2ui.CardPolicy, resources *Resources) (agent.Agent, error) {
	logger := log.FromContext(ctx)
	acfg := pb.GetConfig()

	mcpNames := make([]string, 0, len(mcpServers))
	for _, s := range mcpServers {
		mcpNames = append(mcpNames, s.GetName())
	}

	subAgentNames := make([]string, 0, len(subAgents))
	for _, sa := range subAgents {
		subAgentNames = append(subAgentNames, sa.Name())
	}

	logger.Info("initializing LLM agent",
		"agent", pb.GetName(),
		"model", acfg.GetModel(),
		"mcp_servers", mcpNames,
		"mcp_code_mode", acfg.GetMcpCodeMode(),
		"mcp_tool_search", acfg.GetMcpToolSearch(),
		"sub_agents", subAgentNames,
		"output_key", acfg.GetOutputKey(),
		"disallow_transfer_to_parent", acfg.GetDisallowTransferToParent(),
		"disallow_transfer_to_peers", acfg.GetDisallowTransferToPeers(),
	)

	m, err := ResolveAgentModel(ctx, acfg.GetModel(), pb.GetWorkspaceId(), providers, wire)
	if err != nil {
		return nil, fmt.Errorf("agent %q: creating model %q: %w", pb.GetName(), acfg.GetModel(), err)
	}

	var toolsets []tool.Toolset
	mcpSet, err := buildMCPToolsets(ctx, mcpServers, httpFactory)
	if err != nil {
		return nil, fmt.Errorf("agent %q: building MCP toolsets: %w", pb.GetName(), err)
	}
	if mcpSet != nil {
		// Registered before anything else can fail: the tree's resources close
		// this toolset whenever the build or the agent later goes away.
		resources.Add(mcpSet)
		mcpToolset, err := mcpToolsetFor(acfg, mcpSet)
		if err != nil {
			return nil, fmt.Errorf("agent %q: %w", pb.GetName(), err)
		}
		toolsets = append(toolsets, mcpToolset)
	}
	if toolsetFactory != nil {
		extraToolsets, err := toolsetFactory(ctx, pb)
		if err != nil {
			return nil, fmt.Errorf("agent %q: building built-in toolsets: %w", pb.GetName(), err)
		}
		for _, ts := range extraToolsets {
			// Skill, file, and memory toolsets can hold watchers or clients of
			// their own; the tree's resources release them like MCP sessions.
			if c, ok := ts.(io.Closer); ok {
				resources.Add(c)
			}
			toolsets = append(toolsets, ts)
		}
	}
	// AG-UI client-declared frontend tools. Resolved per invocation from the
	// run's context; inert (zero tools) for every non-AG-UI run.
	toolsets = append(toolsets, aguitool.NewToolset())
	// render_ui for A2UI-capable AG-UI runs; inert (zero tools) otherwise,
	// and wherever the Card Policy of this agent's place turns cards off.
	toolsets = append(toolsets, a2uitool.NewToolset(cardPolicy))

	cfg := llmagent.Config{
		Name:                     pb.GetName(),
		Description:              pb.GetDescription(),
		SubAgents:                subAgents,
		Model:                    m,
		Instruction:              acfg.GetInstruction(),
		GlobalInstruction:        acfg.GetGlobalInstruction(),
		DisallowTransferToParent: acfg.GetDisallowTransferToParent(),
		DisallowTransferToPeers:  acfg.GetDisallowTransferToPeers(),
		OutputKey:                acfg.GetOutputKey(),
		Toolsets:                 toolsets,
	}

	switch acfg.GetIncludeContents() {
	case agentsv1.LLMIncludeContents_LLM_INCLUDE_CONTENTS_NONE:
		cfg.IncludeContents = llmagent.IncludeContentsNone
	case agentsv1.LLMIncludeContents_LLM_INCLUDE_CONTENTS_DEFAULT:
		cfg.IncludeContents = llmagent.IncludeContentsDefault
	}

	return llmagent.New(cfg)
}

// mcpToolsetFor decides how an LLM agent's MCP tools reach its model: one
// `codemode` tool (mcp_code_mode), the eager tools plus search_tools
// (mcp_tool_search), or every tool natively (neither, the default). The two
// opt-in modes exclude each other. The tree's resources close mcpSet itself,
// once, whichever wraps it.
func mcpToolsetFor(acfg *agentsv1.AgentConfig, mcpSet *mcpToolsets) (tool.Toolset, error) {
	switch {
	case acfg.GetMcpCodeMode() && acfg.GetMcpToolSearch():
		return nil, errMCPToolSearchWithCodeMode
	case acfg.GetMcpCodeMode():
		return mcpcodemode.New(mcpSet, mcpcodemode.Limits{}), nil
	case acfg.GetMcpToolSearch():
		return newMCPToolSearch(mcpSet), nil
	default:
		return mcpSet, nil
	}
}

func newLoopAgent(pb *agentsv1.Agent, subAgents []agent.Agent) (agent.Agent, error) {
	maxIter := uint(pb.GetConfig().GetMaxIterations())

	return loopagent.New(loopagent.Config{
		AgentConfig: agent.Config{
			Name:        pb.GetName(),
			Description: pb.GetDescription(),
			SubAgents:   subAgents,
		},
		MaxIterations: maxIter,
	})
}

func newSequentialAgent(pb *agentsv1.Agent, subAgents []agent.Agent) (agent.Agent, error) {
	return sequentialagent.New(sequentialagent.Config{
		AgentConfig: agent.Config{
			Name:        pb.GetName(),
			Description: pb.GetDescription(),
			SubAgents:   subAgents,
		},
	})
}

func newParallelAgent(pb *agentsv1.Agent, subAgents []agent.Agent) (agent.Agent, error) {
	return parallelagent.New(parallelagent.Config{
		AgentConfig: agent.Config{
			Name:        pb.GetName(),
			Description: pb.GetDescription(),
			SubAgents:   subAgents,
		},
	})
}

// resolveMCPServers looks up mcp_server_ids in the registry and returns the
// agent's inline mcp_servers merged with the resolved entries. Inline servers
// with the same name win. The agent proto is never mutated.
func resolveMCPServers(pb *agentsv1.Agent, registry []agentsv1.MCPServer) ([]*agentsv1.MCPServer, error) {
	cfg := pb.GetConfig()
	merged := cfg.GetMcpServers()
	if cfg == nil || len(cfg.GetMcpServerIds()) == 0 {
		return merged, nil
	}
	// Copy so appends never write into the proto's backing array.
	merged = append([]*agentsv1.MCPServer(nil), merged...)

	// Build lookup from registry.
	byID := make(map[string]*agentsv1.MCPServer, len(registry))
	// The registry spans Workspaces, so an ID is only resolved among the
	// agent's own: two Workspaces may each own an MCP server with the same
	// ID, and a run must never reach the other one's endpoint or headers.
	hostWorkspace := pb.GetWorkspaceId()
	for i := range registry {
		if ws := registry[i].GetWorkspaceId(); hostWorkspace != "" && ws != "" && ws != hostWorkspace {
			continue
		}
		if id := registry[i].GetId(); id != "" {
			byID[id] = &registry[i]
		}
	}

	// Collect inline server names for collision detection.
	inlineNames := make(map[string]struct{}, len(merged))
	for _, s := range merged {
		inlineNames[s.GetName()] = struct{}{}
	}

	// Resolve each referenced ID.
	for _, id := range cfg.GetMcpServerIds() {
		srv, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown mcp_server_id %q", id)
		}
		// Skip if an inline server already has the same name.
		if _, exists := inlineNames[srv.GetName()]; exists {
			continue
		}
		merged = append(merged, srv)
		inlineNames[srv.GetName()] = struct{}{}
	}

	return merged, nil
}

// buildMCPToolsets creates the agent's ADK MCP toolset from its MCP server
// configs. Only HTTP-based transports (streamable HTTP and SSE) are supported.
//
// The servers are joined into one toolset so that tools two servers expose
// under the same name are renamed apart instead of failing the run with ADK's
// "duplicate tool"; see mcpToolsets. The set is the owner of every per-server
// toolset it wraps, so closing it closes every MCP session the agent holds.
//
// A failure part-way through closes the servers already set up and reports the
// cause alongside any close error.
func buildMCPToolsets(ctx context.Context, servers []*agentsv1.MCPServer, httpFactory MCPHTTPClientFactory) (*mcpToolsets, error) {
	if len(servers) == 0 {
		return nil, nil
	}

	entries := make([]mcpToolsetEntry, 0, len(servers))
	for _, srv := range servers {
		transport, err := mcpTransport(ctx, srv, httpFactory)
		if err != nil {
			return nil, closeMCPToolsets(entries, fmt.Errorf("mcp server %q: %w", srv.GetName(), err))
		}

		cfg := mcptoolset.Config{
			Transport: transport,
		}
		if len(srv.GetToolFilter()) > 0 {
			cfg.ToolFilter = tool.StringPredicate(srv.GetToolFilter())
		}

		ts, err := mcptoolset.New(cfg)
		if err != nil {
			return nil, closeMCPToolsets(entries, fmt.Errorf("mcp server %q: %w", srv.GetName(), err))
		}
		entries = append(entries, mcpToolsetEntry{server: srv.GetName(), toolset: ts, eager: srv.GetEagerTools()})
	}
	return newMCPToolsets(entries), nil
}

// closeMCPToolsets rolls back the servers a failed build had already set up,
// keeping cause as the error a caller sees first.
func closeMCPToolsets(entries []mcpToolsetEntry, cause error) error {
	if err := newMCPToolsets(entries).Close(); err != nil {
		return errors.Join(cause, fmt.Errorf("closing the MCP toolsets of the failed build: %w", err))
	}
	return cause
}

// MCPTimeout returns the effective timeout for MCP probe operations.
// A zero value preserves the historical default.
func MCPTimeout(srv *agentsv1.MCPServer) (time.Duration, error) {
	if srv == nil || srv.GetTimeoutSeconds() == 0 {
		return defaultMCPTimeout, nil
	}
	if srv.GetTimeoutSeconds() < 0 {
		return 0, fmt.Errorf("timeout_seconds must be greater than or equal to 0")
	}
	return time.Duration(srv.GetTimeoutSeconds()) * time.Second, nil
}

// MCPProbeTool is a single tool exposed by an MCP server, surfaced alongside
// the server's configured allow-list verdict.
type MCPProbeTool struct {
	Name        string
	Description string
	Allowed     bool
}

// MCPProbeResult summarizes a live connectivity probe of an MCP server.
type MCPProbeResult struct {
	// Tools is the full list of tools the server advertised. The Allowed
	// field reflects the configured tool_filter (true when there is no filter).
	Tools []MCPProbeTool
	// ToolCount is the number of tools that pass the configured tool_filter.
	ToolCount int
}

// ProbeMCPServer connects to the configured MCP server transport, runs the
// MCP handshake, and lists the exposed tools.
func ProbeMCPServer(ctx context.Context, srv *agentsv1.MCPServer) (*MCPProbeResult, error) {
	return ProbeMCPServerWithFactory(ctx, srv, nil)
}

// ProbeMCPServerWithFactory connects using the same HTTP client factory used
// by runtime MCP toolsets.
func ProbeMCPServerWithFactory(ctx context.Context, srv *agentsv1.MCPServer, httpFactory MCPHTTPClientFactory) (*MCPProbeResult, error) {
	if srv == nil {
		return nil, fmt.Errorf("nil mcp server")
	}
	transport, err := mcpTransport(ctx, srv, httpFactory)
	if err != nil {
		return nil, err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "butter-probe", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer session.Close()

	listResult, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, fmt.Errorf("list tools: %w", err)
	}

	filterSet := map[string]struct{}{}
	hasFilter := false
	if filter := srv.GetToolFilter(); len(filter) > 0 {
		hasFilter = true
		for _, name := range filter {
			filterSet[name] = struct{}{}
		}
	}

	tools := make([]MCPProbeTool, 0, len(listResult.Tools))
	allowed := 0
	for _, t := range listResult.Tools {
		allow := true
		if hasFilter {
			_, allow = filterSet[t.Name]
		}
		if allow {
			allowed++
		}
		tools = append(tools, MCPProbeTool{
			Name:        t.Name,
			Description: t.Description,
			Allowed:     allow,
		})
	}
	return &MCPProbeResult{Tools: tools, ToolCount: allowed}, nil
}

// mcpTransport builds an MCP transport from the proto config.
func mcpTransport(ctx context.Context, srv *agentsv1.MCPServer, httpFactory MCPHTTPClientFactory) (mcp.Transport, error) {
	var httpClient *http.Client
	if httpFactory != nil {
		client, err := httpFactory.HTTPClientForMCP(ctx, srv)
		if err != nil {
			return nil, err
		}
		httpClient = client
	} else if len(srv.GetHeaders()) > 0 {
		httpClient = &http.Client{
			Transport: &headerTransport{
				base:    http.DefaultTransport,
				headers: srv.GetHeaders(),
			},
		}
	}

	// An explicitly configured timeout_seconds bounds runtime calls: a server
	// that accepts the connection but never finishes the response would
	// otherwise hang an agent run indefinitely (cron runs have no request
	// deadline). The timeout applies to the whole request/response exchange of
	// message POSTs (which carry tool-call responses, including the streamable
	// HTTP / SSE body the MCP SDK waits on), so a server that streams headers
	// and then stalls the body still gets cancelled. The long-lived standalone
	// SSE listener (a GET) is exempted so server-initiated messages keep
	// flowing for the agent's lifetime.
	if secs := srv.GetTimeoutSeconds(); secs > 0 {
		if httpClient == nil {
			httpClient = &http.Client{}
		}
		base := httpClient.Transport
		if base == nil {
			base = http.DefaultTransport
		}
		httpClient.Transport = &responseHeaderTimeoutTransport{
			base:      base,
			timeout:   time.Duration(secs) * time.Second,
			transport: srv.GetTransport(),
		}
	}

	switch srv.GetTransport() {
	case agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP:
		return &mcp.StreamableClientTransport{
			Endpoint:   srv.GetUrl(),
			HTTPClient: httpClient,
		}, nil
	case agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_SSE:
		return &mcp.SSEClientTransport{
			Endpoint:   srv.GetUrl(),
			HTTPClient: httpClient,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported transport %v, only streamable_http and sse are supported", srv.GetTransport())
	}
}

// responseHeaderTimeoutTransport bounds MCP requests by timeout. Exactly how
// it bounds a request depends on the request and the MCP transport, because
// the MCP SDK relies on long-lived streams that must not be killed:
//
//   - Message POSTs (streamable HTTP tool calls, SSE message sends): the whole
//     exchange — headers plus the response body the SDK reads — must finish
//     within timeout, so a server that streams headers then stalls the body
//     cannot hang the agent.
//   - The streamable HTTP standalone listener (a GET) is exempted once headers
//     arrive: it is a long-lived stream of server-initiated messages that may
//     stay idle for the agent's lifetime.
//   - The legacy SSE stream (a GET) is also long-lived, but the SDK blocks on
//     its body for the initial "endpoint" event before Connect returns. We
//     bound it only until the first bytes arrive (the handshake), then leave
//     the stream unbounded.
type responseHeaderTimeoutTransport struct {
	base      http.RoundTripper
	timeout   time.Duration
	transport agentsv1.MCPServerTransport
}

func (t *responseHeaderTimeoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancelCause(req.Context())
	timer := time.AfterFunc(t.timeout, func() {
		cancel(fmt.Errorf("mcp request exceeded %s", t.timeout))
	})
	resp, err := t.base.RoundTrip(req.WithContext(ctx))
	if err != nil {
		timer.Stop()
		cancel(nil)
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			return nil, fmt.Errorf("%w: %w", cause, err)
		}
		return nil, err
	}

	switch {
	case req.Method == http.MethodGet && t.transport == agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP:
		// Standalone listener: may stay idle, so stop bounding at headers.
		timer.Stop()
		resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: func() { cancel(nil) }}
	case req.Method == http.MethodGet:
		// Legacy SSE stream: bound the handshake until the first complete SSE
		// event (the endpoint event the SDK waits on) has been delivered, then
		// leave the long-lived stream unbounded.
		resp.Body = &stopTimerOnSSEEventBody{
			ReadCloser: resp.Body,
			stop:       func() { timer.Stop() },
			cancel:     func() { cancel(nil) },
		}
	default:
		// Message exchange: keep the timer running so an unfinished body read
		// is cancelled. A normally consumed body stops the timer on close.
		resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: func() {
			timer.Stop()
			cancel(nil)
		}}
	}
	return resp, nil
}

type cancelOnCloseBody struct {
	io.ReadCloser
	cancel func()
}

func (b *cancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// stopTimerOnSSEEventBody stops the handshake timer once a complete SSE event
// (delimited by a blank line) has been read from a long-lived SSE stream — the
// MCP SDK only returns from Connect after the full endpoint event, so stopping
// on the first partial bytes could let a stalled mid-event server hang. After
// the first complete event the stream is left unbounded. The context is
// released on Close.
type stopTimerOnSSEEventBody struct {
	io.ReadCloser
	once   sync.Once
	stop   func()
	cancel func()
	tail   []byte // trailing bytes carried between reads to catch a split delimiter
	done   bool   // a complete event boundary has been seen
}

func (b *stopTimerOnSSEEventBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 && !b.done {
		b.scan(p[:n])
	}
	return n, err
}

// scan looks for an SSE event boundary (a blank line) across read chunks,
// keeping a few trailing bytes so a delimiter split between reads is detected.
func (b *stopTimerOnSSEEventBody) scan(data []byte) {
	buf := make([]byte, 0, len(b.tail)+len(data))
	buf = append(buf, b.tail...)
	buf = append(buf, data...)
	if bytes.Contains(buf, []byte("\n\n")) || bytes.Contains(buf, []byte("\r\n\r\n")) {
		b.done = true
		b.tail = nil
		b.once.Do(b.stop)
		return
	}
	const keep = 3 // longest delimiter prefix worth carrying ("\r\n\r")
	if len(buf) > keep {
		buf = buf[len(buf)-keep:]
	}
	b.tail = buf
}

func (b *stopTimerOnSSEEventBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.stop)
	b.cancel()
	return err
}

// headerTransport is an http.RoundTripper that injects custom headers.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	return t.base.RoundTrip(req)
}

// resolveRemoteAgents looks up remote_agent_ids in the registry and creates
// ADK agents for each. Supports A2A and DAEMON protocols.
func resolveRemoteAgents(pb *agentsv1.Agent, registry []agentsv1.RemoteAgent, daemonRegistry *daemon.Registry) ([]agent.Agent, error) {
	cfg := pb.GetConfig()
	if cfg == nil || len(cfg.GetRemoteAgentIds()) == 0 {
		return nil, nil
	}

	// Build lookup from registry.
	byID := make(map[string]*agentsv1.RemoteAgent, len(registry))
	// The registry spans Workspaces, so an ID is only resolved among the
	// agent's own: two Workspaces may each own a Remote Agent with the same
	// ID, and a run must never reach the other one's endpoint or runtime.
	hostWorkspace := pb.GetWorkspaceId()
	for i := range registry {
		if ws := registry[i].GetWorkspaceId(); hostWorkspace != "" && ws != "" && ws != hostWorkspace {
			continue
		}
		if id := registry[i].GetId(); id != "" {
			byID[id] = &registry[i]
		}
	}

	var agents []agent.Agent
	for _, id := range cfg.GetRemoteAgentIds() {
		ra, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown remote_agent_id %q", id)
		}

		switch ra.GetProtocol() {
		case agentsv1.RemoteAgentProtocol_REMOTE_AGENT_PROTOCOL_A2A:
			if ra.GetUrl() == "" {
				return nil, fmt.Errorf("remote agent %q: A2A protocol requires non-empty url", ra.GetName())
			}
			a, err := remoteagent.NewA2A(remoteagent.A2AConfig{
				Name:            ra.GetName(),
				Description:     fmt.Sprintf("Remote A2A agent: %s", ra.GetName()),
				AgentCardSource: ra.GetUrl(),
			})
			if err != nil {
				return nil, fmt.Errorf("creating remote agent %q: %w", ra.GetName(), err)
			}
			agents = append(agents, a)

		case agentsv1.RemoteAgentProtocol_REMOTE_AGENT_PROTOCOL_OPENCODE_HTTP:
			if strings.TrimSpace(ra.GetUrl()) == "" {
				return nil, fmt.Errorf("remote agent %q: OPENCODE_HTTP protocol requires non-empty url", ra.GetName())
			}
			bridge, err := opencode.NewBridge(ra)
			if err != nil {
				return nil, fmt.Errorf("creating opencode bridge for %q: %w", ra.GetName(), err)
			}
			a, err := bridge.BuildAgent(ra.GetName(), fmt.Sprintf("OpenCode HTTP agent: %s", ra.GetName()))
			if err != nil {
				return nil, fmt.Errorf("creating remote agent %q: %w", ra.GetName(), err)
			}
			agents = append(agents, a)

		case agentsv1.RemoteAgentProtocol_REMOTE_AGENT_PROTOCOL_DAEMON:
			runtimeID := strings.TrimSpace(ra.GetDaemonRuntimeId())
			if runtimeID == "" {
				return nil, fmt.Errorf("remote agent %q: DAEMON protocol requires non-empty daemon_runtime_id", ra.GetName())
			}
			acpRuntime := strings.TrimSpace(ra.GetAcpRuntime())
			if !isSupportedAcpRuntime(acpRuntime) {
				return nil, fmt.Errorf("remote agent %q: DAEMON protocol requires acp_runtime to be one of opencode, codex", ra.GetName())
			}
			if daemonRegistry == nil {
				return nil, fmt.Errorf("remote agent %q: daemon registry not available", ra.GetName())
			}
			workspaceID := ra.GetWorkspaceId()
			if workspaceID == "" {
				workspaceID = pb.GetWorkspaceId()
			}
			if workspaceID == "" {
				return nil, fmt.Errorf("remote agent %q: DAEMON protocol requires workspace_id", ra.GetName())
			}
			bridge := daemon.NewBridge(daemonRegistry, workspaceID, runtimeID, acpRuntime)
			bridge.SetHostAgentID(pb.GetAgentId())
			a, err := bridge.BuildAgent(ra.GetName(), fmt.Sprintf("Daemon agent: %s", ra.GetName()))
			if err != nil {
				return nil, fmt.Errorf("creating daemon agent %q: %w", ra.GetName(), err)
			}
			agents = append(agents, a)

		default:
			return nil, fmt.Errorf("remote agent %q: unsupported protocol %v", ra.GetName(), ra.GetProtocol())
		}
	}

	return agents, nil
}

func isSupportedAcpRuntime(runtime string) bool {
	switch runtime {
	case "opencode", "codex":
		return true
	default:
		return false
	}
}
