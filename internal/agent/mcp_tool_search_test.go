package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.mongodb.org/mongo-driver/v2/mongo"
	mongooptions "go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolsearch"
	"google.golang.org/genai"

	mongosession "go.orx.me/apps/butter/internal/runtime/session/mongo"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// toolSearchServer is a real MCP server whose tools have no side effects: each
// returns a fixed text and counts its calls, so a test can tell a tool the
// model could not call from one that ran.
type toolSearchServer struct {
	url   string
	srv   *mcp.Server
	calls sync.Map // tool name -> *atomic.Int32
}

func (s *toolSearchServer) called(name string) int32 {
	if v, ok := s.calls.Load(name); ok {
		return v.(*atomic.Int32).Load()
	}
	return 0
}

func newToolSearchServer(t *testing.T, label string, toolNames ...string) *toolSearchServer {
	t.Helper()
	s := &toolSearchServer{srv: mcp.NewServer(&mcp.Implementation{Name: label, Version: "0"}, nil)}
	for _, name := range toolNames {
		s.add(name, label+" "+name+" lookup")
	}
	httpSrv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.srv }, nil))
	t.Cleanup(httpSrv.Close)
	s.url = httpSrv.URL
	return s
}

func (s *toolSearchServer) add(name, description string) {
	mcp.AddTool(s.srv, &mcp.Tool{Name: name, Description: description}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		v, _ := s.calls.LoadOrStore(name, &atomic.Int32{})
		v.(*atomic.Int32).Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ran " + name}}}, nil, nil
	})
}

func (s *toolSearchServer) config(name string, filter, eager []string) *agentsv1.MCPServer {
	return &agentsv1.MCPServer{
		Name:       name,
		Url:        s.url,
		Transport:  agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
		ToolFilter: filter,
		EagerTools: eager,
	}
}

// scriptedLLM is a model that answers each step from a script and records the
// tools every request declared and what the previous step's tools returned.
type scriptedLLM struct {
	mu sync.Mutex
	// next returns the calls to make at this step, or none for a final answer.
	next func(step int, declared []string) []*genai.FunctionCall

	step     int
	declared [][]string
	results  [][]string
}

func (*scriptedLLM) Name() string                     { return "scripted" }
func (*scriptedLLM) Capabilities() model.Capabilities { return model.Capabilities{} }

func (m *scriptedLLM) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		m.mu.Lock()
		defer m.mu.Unlock()
		var declared []string
		if req.Config != nil {
			for _, gt := range req.Config.Tools {
				for _, d := range gt.FunctionDeclarations {
					declared = append(declared, d.Name)
				}
			}
		}
		var results []string
		if n := len(req.Contents); n > 0 {
			for _, p := range req.Contents[n-1].Parts {
				if fr := p.FunctionResponse; fr != nil {
					results = append(results, fmt.Sprintf("%s=%v", fr.Name, fr.Response))
				}
			}
		}
		step := m.step
		m.step++
		m.declared = append(m.declared, declared)
		m.results = append(m.results, results)

		calls := m.next(step, declared)
		if len(calls) == 0 {
			yield(&model.LLMResponse{Content: genai.NewContentFromText("done", genai.RoleModel)}, nil)
			return
		}
		parts := make([]*genai.Part, len(calls))
		for i, c := range calls {
			parts[i] = &genai.Part{FunctionCall: c}
		}
		yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: parts}}, nil)
	}
}

func call(id, name string, args map[string]any) *genai.FunctionCall {
	return &genai.FunctionCall{ID: id, Name: name, Args: args}
}

func sorted(names []string) []string {
	out := slices.Clone(names)
	slices.Sort(out)
	return out
}

func assertNames(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(sorted(got), sorted(want)) {
		t.Errorf("%s = %v, want %v", what, sorted(got), sorted(want))
	}
}

// newToolSearchRunner builds the agent the way newLLMAgent wires MCP tool
// search (the servers' toolset set under newMCPToolSearch) around a scripted
// model, over a real runner.
func newToolSearchRunner(t *testing.T, llm model.LLM, svc session.Service, servers ...*agentsv1.MCPServer) *runner.Runner {
	t.Helper()
	set, err := buildMCPToolsets(context.Background(), servers, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The streamable transport holds a stream open; close before httptest
	// tears the servers down.
	t.Cleanup(func() { _ = set.Close() })
	toolset, err := mcpToolsetFor(&agentsv1.AgentConfig{McpToolSearch: true}, set)
	if err != nil {
		t.Fatal(err)
	}
	a, err := llmagent.New(llmagent.Config{Name: "searcher", Model: llm, Toolsets: []tool.Toolset{toolset}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := runner.New(runner.Config{AppName: "app", Agent: a, SessionService: svc, AutoCreateSession: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func runTurn(t *testing.T, r *runner.Runner, text string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, err := range r.Run(ctx, "user", "session", genai.NewContentFromText(text, genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	}
}

// With the switch off the agent keeps today's behavior: every MCP tool is
// native from the first model step and there is no search_tools.
func TestMCPToolSearchOffDeclaresEveryToolFirst(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page", "list_pages")
	set, err := buildMCPToolsets(context.Background(), []*agentsv1.MCPServer{docs.config("docs", nil, []string{"search"})}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = set.Close() })

	toolset, err := mcpToolsetFor(&agentsv1.AgentConfig{}, set)
	if err != nil {
		t.Fatal(err)
	}
	if toolset != tool.Toolset(set) {
		t.Fatalf("toolset = %T, want the plain MCP set", toolset)
	}
	llm := &scriptedLLM{next: func(int, []string) []*genai.FunctionCall { return nil }}
	a, err := llmagent.New(llmagent.Config{Name: "plain", Model: llm, Toolsets: []tool.Toolset{toolset}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := runner.New(runner.Config{AppName: "app", Agent: a, SessionService: session.InMemoryService(), AutoCreateSession: true})
	if err != nil {
		t.Fatal(err)
	}
	runTurn(t, r, "hi")
	assertNames(t, "first-step tools", llm.declared[0], []string{"search", "read_page", "list_pages"})
}

func TestMCPToolSearchFirstStepDeclaresOnlyEagerAndSearchTools(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page", "list_pages")
	llm := &scriptedLLM{next: func(int, []string) []*genai.FunctionCall { return nil }}
	r := newToolSearchRunner(t, llm, session.InMemoryService(), docs.config("docs", nil, []string{"search"}))

	runTurn(t, r, "hi")

	assertNames(t, "first-step tools", llm.declared[0], []string{toolsearch.ToolName, "search"})
}

func TestMCPToolSearchWithoutAnEagerListDeclaresOnlySearchTools(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page")
	llm := &scriptedLLM{next: func(int, []string) []*genai.FunctionCall { return nil }}
	r := newToolSearchRunner(t, llm, session.InMemoryService(), docs.config("docs", nil, nil))

	runTurn(t, r, "hi")

	assertNames(t, "first-step tools", llm.declared[0], []string{toolsearch.ToolName})
}

// An eager list that covers every tool leaves nothing to discover, so
// search_tools is not offered.
func TestMCPToolSearchAllEagerOffersNoSearchTool(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page")
	llm := &scriptedLLM{next: func(int, []string) []*genai.FunctionCall { return nil }}
	r := newToolSearchRunner(t, llm, session.InMemoryService(), docs.config("docs", nil, []string{"search", "read_page"}))

	runTurn(t, r, "hi")

	assertNames(t, "first-step tools", llm.declared[0], []string{"search", "read_page"})
}

// A discovered tool is declared from the next model step and is then called as
// a native tool: the MCP server sees the call. A tool name with dots is used
// as a state key by ADK's discovery.
func TestMCPToolSearchDiscoversThenCallsNatively(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read.page", "list_pages")
	llm := &scriptedLLM{next: func(step int, declared []string) []*genai.FunctionCall {
		switch step {
		case 0:
			return []*genai.FunctionCall{call("1", toolsearch.ToolName, map[string]any{"query": "select:read.page"})}
		case 1:
			if slices.Contains(declared, "read.page") {
				return []*genai.FunctionCall{call("2", "read.page", map[string]any{})}
			}
		}
		return nil
	}}
	r := newToolSearchRunner(t, llm, session.InMemoryService(), docs.config("docs", nil, []string{"search"}))

	runTurn(t, r, "read the page")

	if len(llm.declared) != 3 {
		t.Fatalf("model steps = %d, want 3 (search, call, answer): %v", len(llm.declared), llm.declared)
	}
	assertNames(t, "step 0 tools", llm.declared[0], []string{toolsearch.ToolName, "search"})
	assertNames(t, "step 1 tools", llm.declared[1], []string{toolsearch.ToolName, "search", "read.page"})
	if docs.called("read.page") != 1 {
		t.Errorf("read.page ran %d times, want 1", docs.called("read.page"))
	}
	if docs.called("list_pages") != 0 || docs.called("search") != 0 {
		t.Error("a tool nobody called ran")
	}
	if got := strings.Join(llm.results[2], ";"); !strings.Contains(got, "ran read.page") {
		t.Errorf("the model's last step saw %q, want read.page's result", got)
	}
}

// Two servers expose "search": the set renames both, and an eager entry names
// the server and the tool's own name, so only that server's tool is eager. The
// other stays discoverable under its exposed name and runs on its own server.
func TestMCPToolSearchMatchesEagerToolsBeyondRenames(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page")
	wiki := newToolSearchServer(t, "wiki", "search", "get_page")
	llm := &scriptedLLM{next: func(step int, declared []string) []*genai.FunctionCall {
		switch step {
		case 0:
			return []*genai.FunctionCall{call("1", toolsearch.ToolName, map[string]any{"query": "select:wiki__search"})}
		case 1:
			if slices.Contains(declared, "wiki__search") {
				return []*genai.FunctionCall{call("2", "wiki__search", map[string]any{})}
			}
		}
		return nil
	}}
	r := newToolSearchRunner(t, llm, session.InMemoryService(),
		docs.config("docs", nil, []string{"search"}),
		wiki.config("wiki", nil, []string{"get_page"}),
	)

	runTurn(t, r, "go")

	// docs' search is eager under its qualified name; wiki's search is not.
	assertNames(t, "step 0 tools", llm.declared[0], []string{toolsearch.ToolName, "docs__search", "get_page"})
	assertNames(t, "step 1 tools", llm.declared[1], []string{toolsearch.ToolName, "docs__search", "get_page", "wiki__search"})
	if wiki.called("search") != 1 || docs.called("search") != 0 {
		t.Errorf("search ran docs=%d wiki=%d, want wiki only", docs.called("search"), wiki.called("search"))
	}
}

// Eager names that no server lists, or that a tool_filter leaves out, are
// ignored.
func TestMCPToolSearchIgnoresUnlistedEagerTools(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page", "secret")
	llm := &scriptedLLM{next: func(int, []string) []*genai.FunctionCall { return nil }}
	r := newToolSearchRunner(t, llm, session.InMemoryService(),
		docs.config("docs", []string{"search", "read_page"}, []string{"secret", "no_such_tool", "read_page"}))

	runTurn(t, r, "hi")

	assertNames(t, "first-step tools", llm.declared[0], []string{toolsearch.ToolName, "read_page"})
}

// A tool the server's tool_filter removes is not discoverable and cannot be
// called, even if its name is forced into the session's discovery state or the
// model asks for it by name.
func TestMCPToolSearchFilteredToolIsNeitherDiscoverableNorCallable(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page", "delete_page")
	svc := session.InMemoryService()
	llm := &scriptedLLM{next: func(step int, _ []string) []*genai.FunctionCall {
		switch step {
		case 0:
			return []*genai.FunctionCall{
				call("1", toolsearch.ToolName, map[string]any{"query": "select:delete_page"}),
				call("2", toolsearch.ToolName, map[string]any{"query": "delete page"}),
			}
		case 1:
			// Not declared, but a model can still emit the call.
			return []*genai.FunctionCall{call("3", "delete_page", map[string]any{})}
		}
		return nil
	}}
	r := newToolSearchRunner(t, llm, svc, docs.config("docs", []string{"search", "read_page"}, []string{"search"}))

	// Forced into the discovery state, as if a filter were added after the
	// tool was found.
	if _, err := svc.Create(context.Background(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "session",
		State: map[string]any{"tool_search:discovered:searcher:delete_page": 0},
	}); err != nil {
		t.Fatal(err)
	}

	runTurn(t, r, "delete it")

	for i, declared := range llm.declared {
		if slices.Contains(declared, "delete_page") {
			t.Errorf("step %d declared the filtered tool: %v", i, declared)
		}
	}
	if n := docs.called("delete_page"); n != 0 {
		t.Errorf("the filtered tool ran %d times", n)
	}
	// Both searches found nothing to reveal.
	searched := strings.Join(llm.results[1], ";")
	if strings.Contains(searched, "name:delete_page") {
		t.Errorf("search offered the filtered tool: %s", searched)
	}
	if !strings.Contains(searched, "tools not found: delete_page") {
		t.Errorf("select: of the filtered tool = %s, want it reported as not found", searched)
	}
	if got := strings.Join(llm.results[2], ";"); !strings.Contains(got, "no tool with that name is available") {
		t.Errorf("a call to the filtered tool got %q, want it refused as unknown", got)
	}
}

// A tool the server stops offering is no longer declared on a later step, even
// though an earlier step discovered it; it comes back when the server lists it
// again.
func TestMCPToolSearchDroppedToolIsNoLongerDeclared(t *testing.T) {
	docs := newToolSearchServer(t, "docs", "search", "read_page", "list_pages")
	svc := session.InMemoryService()
	llm := &scriptedLLM{next: func(step int, _ []string) []*genai.FunctionCall {
		if step == 0 {
			return []*genai.FunctionCall{call("1", toolsearch.ToolName, map[string]any{"query": "select:read_page"})}
		}
		return nil
	}}
	r := newToolSearchRunner(t, llm, svc, docs.config("docs", nil, []string{"search"}))

	runTurn(t, r, "discover")
	assertNames(t, "after discovery", llm.declared[1], []string{toolsearch.ToolName, "search", "read_page"})

	docs.srv.RemoveTools("read_page")
	llm.step = 0
	llm.next = func(int, []string) []*genai.FunctionCall { return nil }
	runTurn(t, r, "again")
	assertNames(t, "after the tool went away", llm.declared[len(llm.declared)-1], []string{toolsearch.ToolName, "search"})

	docs.add("read_page", "docs read_page lookup")
	runTurn(t, r, "back")
	assertNames(t, "after the tool came back", llm.declared[len(llm.declared)-1], []string{toolsearch.ToolName, "search", "read_page"})
}

// A server tool that carries the search tool's own name is qualified instead
// of being hidden behind (or colliding with) it.
func TestMCPToolSearchQualifiesAToolNamedLikeTheSearchTool(t *testing.T) {
	docs := newToolSearchServer(t, "docs", toolsearch.ToolName, "read_page")
	llm := &scriptedLLM{next: func(int, []string) []*genai.FunctionCall { return nil }}
	r := newToolSearchRunner(t, llm, session.InMemoryService(),
		docs.config("docs", nil, []string{toolsearch.ToolName}))

	runTurn(t, r, "hi")

	assertNames(t, "first-step tools", llm.declared[0], []string{toolsearch.ToolName, "docs__" + toolsearch.ToolName})
}

// The discovery state survives a session reload through MongoDB: each turn
// reads the session back from the database, so a discovered tool whose name
// holds dots must be declared and callable on the next turn. Needs
// BUTTER_TEST_MONGO_URI, like the session service's own tests.
func TestMCPToolSearchDiscoverySurvivesMongoReload(t *testing.T) {
	uri := os.Getenv("BUTTER_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("BUTTER_TEST_MONGO_URI not set; skipping mongo integration test")
	}
	client, err := mongo.Connect(mongooptions.Client().ApplyURI(uri).SetTimeout(10 * time.Second))
	if err != nil {
		t.Fatalf("connect mongo: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	db := client.Database(fmt.Sprintf("butter_toolsearch_test_%d", time.Now().UnixNano()))
	t.Cleanup(func() { _ = db.Drop(context.Background()) })
	svc, err := mongosession.New(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}

	docs := newToolSearchServer(t, "docs", "search", "read.page", "read", "list_pages")
	llm := &scriptedLLM{next: func(step int, _ []string) []*genai.FunctionCall {
		if step == 0 {
			// "read" and "read.page" collide as paths when a dotted key is
			// stored unescaped.
			return []*genai.FunctionCall{
				call("1", toolsearch.ToolName, map[string]any{"query": "select:read.page"}),
				call("2", toolsearch.ToolName, map[string]any{"query": "select:read"}),
			}
		}
		return nil
	}}
	r := newToolSearchRunner(t, llm, svc, docs.config("docs", nil, []string{"search"}))
	if _, err := svc.Create(context.Background(), &session.CreateRequest{AppName: "app", UserID: "user", SessionID: "session"}); err != nil {
		t.Fatal(err)
	}

	runTurn(t, r, "discover")
	assertNames(t, "turn 1, after discovery", llm.declared[1], []string{toolsearch.ToolName, "search", "read.page", "read"})

	// A new turn: the session comes back from MongoDB.
	llm.step = 0
	llm.next = func(step int, declared []string) []*genai.FunctionCall {
		if step == 0 && slices.Contains(declared, "read.page") {
			return []*genai.FunctionCall{call("3", "read.page", map[string]any{})}
		}
		return nil
	}
	runTurn(t, r, "use it")

	first := llm.declared[len(llm.declared)-2]
	assertNames(t, "turn 2, first step", first, []string{toolsearch.ToolName, "search", "read.page", "read"})
	if docs.called("read.page") != 1 {
		t.Errorf("read.page ran %d times after the reload, want 1", docs.called("read.page"))
	}
	if docs.called("list_pages") != 0 {
		t.Error("an undiscovered tool ran")
	}
}

func TestValidateMCPToolSearch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		typ      agentsv1.AgentType
		search   bool
		codeMode bool
		wantErr  string
	}{
		{"llm on", agentsv1.AgentType_AGENT_TYPE_LLM, true, false, ""},
		{"unspecified on", agentsv1.AgentType_AGENT_TYPE_UNSPECIFIED, true, false, ""},
		{"llm off", agentsv1.AgentType_AGENT_TYPE_LLM, false, false, ""},
		{"code mode alone", agentsv1.AgentType_AGENT_TYPE_LLM, false, true, ""},
		{"both on llm", agentsv1.AgentType_AGENT_TYPE_LLM, true, true, "mutually exclusive"},
		{"both unspecified", agentsv1.AgentType_AGENT_TYPE_UNSPECIFIED, true, true, "mutually exclusive"},
		{"loop", agentsv1.AgentType_AGENT_TYPE_LOOP, true, false, "only supported on LLM agents"},
		{"sequential", agentsv1.AgentType_AGENT_TYPE_SEQUENTIAL, true, false, "only supported on LLM agents"},
		{"parallel", agentsv1.AgentType_AGENT_TYPE_PARALLEL, true, false, "only supported on LLM agents"},
		{"workflow", agentsv1.AgentType_AGENT_TYPE_WORKFLOW, true, false, "only supported on LLM agents"},
		{"workflow off", agentsv1.AgentType_AGENT_TYPE_WORKFLOW, false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pb := &agentsv1.Agent{Name: "a", Type: tc.typ, Config: &agentsv1.AgentConfig{McpToolSearch: tc.search, McpCodeMode: tc.codeMode}}
			err := ValidateMCPToolSearch(pb)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("err = %v, want none", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Errorf("err = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

// The mutual exclusion also holds where validation did not run, for example a
// config written straight to the database: the build refuses it.
func TestNewFromProtoRefusesToolSearchWithCodeMode(t *testing.T) {
	pb := &agentsv1.Agent{
		AgentId: "both", Name: "both",
		Config: &agentsv1.AgentConfig{
			Model:         "m1",
			McpToolSearch: true,
			McpCodeMode:   true,
			McpServers: []*agentsv1.MCPServer{{
				Name:      "srv",
				Url:       newTestMCPServer(t, "search"),
				Transport: agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
			}},
		},
	}
	_, _, err := NewFromProto(context.Background(), pb, workflowProviders(), nil, nil, nil)
	if err == nil || !errors.Is(err, errMCPToolSearchWithCodeMode) {
		t.Fatalf("err = %v, want %v", err, errMCPToolSearchWithCodeMode)
	}
}

// An LLM agent with tool search builds, and releases its MCP connections once.
func TestNewFromProtoMCPToolSearch(t *testing.T) {
	url := newTestMCPServer(t, "search", "read_page")
	pb := &agentsv1.Agent{
		AgentId: "searcher", Name: "searcher",
		Config: &agentsv1.AgentConfig{
			Model:         "m1",
			McpToolSearch: true,
			McpServers: []*agentsv1.MCPServer{{
				Name:       "srv",
				Url:        url,
				Transport:  agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
				EagerTools: []string{"search"},
			}},
		},
	}
	a, res, err := NewFromProto(context.Background(), pb, workflowProviders(), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name() != "searcher" {
		t.Errorf("agent name = %q", a.Name())
	}
	if err := res.Close(); err != nil {
		t.Errorf("closing resources: %v", err)
	}
}
