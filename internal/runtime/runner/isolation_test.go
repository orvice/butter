package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/plugin"
	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"google.golang.org/protobuf/proto"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// modelEndpoint answers every request with the API key it came with.
func modelEndpoint(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"1","object":"chat.completion","model":"m","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"` + key + `"}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func isolationAgent(workspaceID, id, model string) agentsv1.Agent {
	return agentsv1.Agent{
		WorkspaceId: workspaceID, AgentId: id, Name: id, Type: agentsv1.AgentType_AGENT_TYPE_LLM,
		Config: &agentsv1.AgentConfig{Model: model},
	}
}

func isolationService(t *testing.T, agents []agentsv1.Agent, providers []agentsv1.ModelProvider) *Service {
	t.Helper()
	svc, err := NewService(t.Context(), agents, providers, nil, nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// An agent runs on its workspace's provider, whatever another workspace calls
// its models and however large it says they are.
func TestAnAgentUsesOnlyTheProvidersOfItsWorkspace(t *testing.T) {
	url := modelEndpoint(t)
	provider := func(workspaceID, name string, window uint32) agentsv1.ModelProvider {
		return agentsv1.ModelProvider{
			WorkspaceId: workspaceID, Name: name, Type: "openai", BaseUrl: url, ApiKey: "key-" + workspaceID,
			Models: []*agentsv1.ModelConfig{{Name: "shared", Alias: "fast", ContextWindowTokens: window}, {Name: "other"}},
		}
	}
	svc := isolationService(t, []agentsv1.Agent{
		isolationAgent("ws-a", "same", "shared"), isolationAgent("ws-b", "same", "shared"), isolationAgent("ws-b", "b-alias", "fast"),
	}, []agentsv1.ModelProvider{provider("ws-a", "p", 100_000), provider("ws-b", "p", 32_000)})

	for name, tc := range map[string]struct{ workspaceID, agent, override, want string }{
		"first workspace":  {"ws-a", "same", "", "key-ws-a"},
		"second workspace": {"ws-b", "same", "", "key-ws-b"},
		"by alias":         {"ws-b", "b-alias", "", "key-ws-b"},
		"override, first":  {"ws-a", "same", "other", "key-ws-a"},
		"override":         {"ws-b", "same", "other", "key-ws-b"},
		"override, alias":  {"ws-b", "same", "fast", "key-ws-b"},
	} {
		out, err := svc.Run(t.Context(), tc.agent, []*genai.Part{{Text: "hi"}}, tc.override, &agentsv1.ContextInfo{
			WorkspaceId: tc.workspaceID, ChannelName: "test", UserId: "u", SessionId: name,
		}, nil, nil)
		if err != nil || out != tc.want {
			t.Errorf("%s: ran with %q, %v, want %q", name, out, err, tc.want)
		}
	}

	for _, tc := range []struct{ workspaceID, agent, want string }{
		{"ws-c", "same", "not available"}, {"ws-a", "b-alias", "not available"}, {"", "same", "several workspaces"},
	} {
		_, err := svc.Run(t.Context(), tc.agent, []*genai.Part{{Text: "hi"}}, "", &agentsv1.ContextInfo{
			WorkspaceId: tc.workspaceID, ChannelName: "test", UserId: "u", SessionId: "refused",
		}, nil, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("running %q in %q: %v, want an error with %q", tc.agent, tc.workspaceID, err, tc.want)
		}
	}

	if err := svc.ReloadProtoAgents(t.Context(), nil, []agentsv1.ModelProvider{provider("ws-a", "p", 100_000), provider("ws-a", "q", 100_000)}, nil, nil, nil); err == nil {
		t.Error("an alias used twice in one workspace was accepted")
	}
}

// The model of an agent is gone: it does not run on another workspace's, and it
// keeps nobody from starting or from changing something else.
func TestAnAgentThatCannotBeBuiltAffectsNoOther(t *testing.T) {
	url := modelEndpoint(t)
	// agents returns "broken", whose workspace ws-b has no provider, "fine", and
	// those named "workspace/id".
	agents := func(more ...string) []agentsv1.Agent {
		list := make([]agentsv1.Agent, 0, 2+len(more))
		for _, name := range append([]string{"ws-b/broken", "ws-a/fine"}, more...) {
			workspaceID, id, _ := strings.Cut(name, "/")
			list = append(list, isolationAgent(workspaceID, id, "shared"))
		}
		list[0].Config.ContextGuard = &agentsv1.ContextGuardConfig{Strategy: agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_THRESHOLD}
		return list
	}
	providersOf := func(workspaceIDs ...string) []agentsv1.ModelProvider {
		list := make([]agentsv1.ModelProvider, 0, len(workspaceIDs))
		for _, id := range workspaceIDs {
			list = append(list, agentsv1.ModelProvider{WorkspaceId: id, Name: "p", Type: "openai", BaseUrl: url, ApiKey: "key-" + id, Models: []*agentsv1.ModelConfig{{Name: "shared"}}})
		}
		return list
	}
	svc := isolationService(t, agents(), providersOf("ws-a"))
	reload := func(agents []agentsv1.Agent, providers []agentsv1.ModelProvider) error {
		return svc.ReloadProtoAgents(t.Context(), agents, providers, nil, nil, nil)
	}
	check := func(when, workspaceID, id string, want bool) {
		t.Helper()
		if _, ok := svc.ResolveAgentRef(workspaceID, id); ok != want {
			t.Errorf("%s: %s is available = %v, want %v", when, id, ok, want)
		}
	}
	check("after the start", "ws-a", "fine", true)
	check("after the start", "ws-b", "broken", false)

	for range 2 {
		if err := reload(agents("ws-a/new"), providersOf("ws-a")); err != nil {
			t.Errorf("a change elsewhere: %v", err)
		}
	}
	check("after a change elsewhere", "ws-a", "new", true)

	if err := reload(agents("ws-c/wrong"), providersOf("ws-a")); err == nil {
		t.Error("a new agent that cannot be built was accepted")
	}
	check("after the refused change", "ws-a", "new", true)

	if err := reload(agents(), providersOf("ws-a", "ws-b")); err != nil {
		t.Errorf("adding the provider: %v", err)
	}
	check("with a provider of its own", "ws-b", "broken", true)

	// It works now, so breaking it again is an error.
	if err := reload(agents(), providersOf("ws-a")); err == nil {
		t.Error("removing the provider an agent uses was accepted")
	}
}

func TestModelCapacitiesAreThoseOfTheWorkspace(t *testing.T) {
	provider := func(workspaceID string, window uint32) agentsv1.ModelProvider {
		return agentsv1.ModelProvider{WorkspaceId: workspaceID, Name: "p", Models: []*agentsv1.ModelConfig{{Name: "shared", ContextWindowTokens: window}}}
	}
	for workspaceID, want := range map[string]int{"ws-a": 100_000, "ws-b": 32_000, "ws-c": 7} {
		registry, err := newConfiguredModelRegistry(workspaceID, []agentsv1.ModelProvider{provider("ws-a", 100_000), provider("ws-b", 32_000)}, fakeModelRegistry{contextWindows: map[string]int{"shared": 7}})
		if err != nil {
			t.Fatal(err)
		}
		if got := registry.ContextWindow("shared"); got != want {
			t.Errorf("%s: the capacity is %d, want %d", workspaceID, got, want)
		}
	}
}

// The plugins every agent gets, such as Memory Recall and Langfuse, run with and
// without a context guard, before and after a reload.
func TestEveryWorkspaceHasTheBasePlugins(t *testing.T) {
	url := modelEndpoint(t)
	var ran []string
	base, err := plugin.New(plugin.Config{Name: "base", BeforeModelCallback: func(ctx agent.Context, _ *model.LLMRequest) (*model.LLMResponse, error) {
		ran = append(ran, ctx.AgentName())
		return nil, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	agents := []agentsv1.Agent{isolationAgent("ws-a", "guarded", "shared"), isolationAgent("ws-b", "plain", "shared")}
	agents[0].Config.ContextGuard = &agentsv1.ContextGuardConfig{Strategy: agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_THRESHOLD}
	models := []*agentsv1.ModelConfig{{Name: "shared"}}
	providers := []agentsv1.ModelProvider{
		{WorkspaceId: "ws-a", Name: "p", Type: "openai", BaseUrl: url, ApiKey: "a", Models: models},
		{WorkspaceId: "ws-b", Name: "p", Type: "openai", BaseUrl: url, ApiKey: "b", Models: models},
	}
	svc, err := NewService(t.Context(), agents, providers, nil, nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{Plugins: []*plugin.Plugin{base}})
	if err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"start", "reload"} {
		if when == "reload" {
			if err := svc.ReloadProtoAgents(t.Context(), agents, providers, nil, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		ran = nil
		for i := range agents {
			if _, err := svc.Run(t.Context(), agents[i].GetName(), []*genai.Part{{Text: "hi"}}, "", &agentsv1.ContextInfo{
				WorkspaceId: agents[i].GetWorkspaceId(), ChannelName: "test", UserId: "u", SessionId: when,
			}, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(ran, []string{"guarded", "plain"}) {
			t.Errorf("after the %s the base plugin ran for %v", when, ran)
		}
	}
}

// The base plugins may have room for more behind them: each workspace must get a
// guard of its own there, not that of the workspace merged last.
func TestWorkspacesDoNotShareAGuard(t *testing.T) {
	models := []*agentsv1.ModelConfig{{Name: "shared"}}
	providers := []agentsv1.ModelProvider{
		{WorkspaceId: "ws-a", Name: "p", Type: "openai", ApiKey: "a", Models: models},
		{WorkspaceId: "ws-b", Name: "p", Type: "openai", ApiKey: "b", Models: models},
	}
	agents := map[agentKey]*agentsv1.Agent{}
	for _, workspaceID := range []string{"ws-a", "ws-b"} {
		a := isolationAgent(workspaceID, "same", "shared")
		a.Config.ContextGuard = &agentsv1.ContextGuardConfig{Strategy: agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_THRESHOLD}
		agents[keyOf(&a)] = &a
	}
	configs, err := buildPluginConfigs(t.Context(), adkrunner.PluginConfig{Plugins: make([]*plugin.Plugin, 0, 16)}, agents, providers, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, b := configs["ws-a"].Plugins, configs["ws-b"].Plugins
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("%d and %d plugins", len(a), len(b))
	}
	for i := range a {
		if a[i] == b[i] {
			t.Errorf("plugin %d, %s, is shared", i, a[i].Name())
		}
	}
}

// The guard summarizes a long conversation with the model of the agent. An agent
// of the same name in another workspace has another model, or no guard at all.
func TestAGuardIsNotAppliedToANamesake(t *testing.T) {
	url := modelEndpoint(t)
	models := []*agentsv1.ModelConfig{{Name: "shared"}}
	providers := []agentsv1.ModelProvider{
		{WorkspaceId: "ws-a", Name: "p", Type: "openai", BaseUrl: url, ApiKey: "key-ws-a", Models: models},
		{WorkspaceId: "ws-b", Name: "p", Type: "openai", BaseUrl: url, ApiKey: "key-ws-b", Models: models},
	}
	agents := []agentsv1.Agent{isolationAgent("ws-a", "same", "shared"), isolationAgent("ws-b", "same", "shared")}
	agents[0].Config.ContextGuard = &agentsv1.ContextGuardConfig{Strategy: agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_SLIDING_WINDOW, MaxTurns: 2}
	svc := isolationService(t, agents, providers)
	for _, workspaceID := range []string{"ws-a", "ws-b"} {
		info := &agentsv1.ContextInfo{WorkspaceId: workspaceID, ChannelName: "app-" + workspaceID, UserId: "u", SessionId: "s"}
		for range 4 {
			if _, err := svc.Run(t.Context(), "same", []*genai.Part{{Text: "hi"}}, "", info, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		sess, err := svc.GetSession(t.Context(), info.GetChannelName(), "s", "u")
		if err != nil {
			t.Fatal(err)
		}
		guarded := false
		for key, value := range sess.State().All() {
			if strings.HasPrefix(key, "__context_guard_summary_") {
				guarded = true
				if value != "key-"+workspaceID {
					t.Errorf("%s: summarized by %v", workspaceID, value)
				}
			}
		}
		if guarded != (workspaceID == "ws-a") {
			t.Errorf("%s: guarded = %v", workspaceID, guarded)
		}
	}
}

type recordedRuns struct{ saved map[string]*agentsv1.Invocation }

func (r recordedRuns) Save(_ context.Context, inv *agentsv1.Invocation) error {
	r.saved[inv.GetWorkspaceId()] = proto.Clone(inv).(*agentsv1.Invocation)
	return nil
}

func TestARunIsRecordedForTheAgentOfItsWorkspace(t *testing.T) {
	url := modelEndpoint(t)
	var agents []agentsv1.Agent
	var providers []agentsv1.ModelProvider
	for _, workspaceID := range []string{"ws-a", "ws-b"} {
		agents = append(agents, agentsv1.Agent{WorkspaceId: workspaceID, Name: "same", AgentId: "id-" + workspaceID, Type: agentsv1.AgentType_AGENT_TYPE_LLM, Config: &agentsv1.AgentConfig{Model: "shared"}})
		providers = append(providers, agentsv1.ModelProvider{WorkspaceId: workspaceID, Name: "p", Type: "openai", BaseUrl: url, ApiKey: "k", Models: []*agentsv1.ModelConfig{{Name: "shared"}}})
	}
	svc := isolationService(t, agents, providers)
	runs := recordedRuns{map[string]*agentsv1.Invocation{}}
	svc.SetInvocationRecorder(runs)
	for _, workspaceID := range []string{"ws-a", "ws-b"} {
		if _, err := svc.Run(t.Context(), "same", []*genai.Part{{Text: "hi"}}, "", &agentsv1.ContextInfo{WorkspaceId: workspaceID, ChannelName: "test", UserId: "u", SessionId: workspaceID}, nil, nil); err != nil {
			t.Fatal(err)
		}
		if inv := runs.saved[workspaceID]; inv.GetAgentId() != "id-"+workspaceID || inv.GetAgentName() != "same" {
			t.Errorf("%s: recorded for %q, %q", workspaceID, inv.GetAgentId(), inv.GetAgentName())
		}
	}
}
