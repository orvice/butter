package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/adk/v2/plugin"
	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/modelgroup"
	memoryconfigmem "go.orx.me/apps/butter/internal/repo/memoryconfig/memory"
	"go.orx.me/apps/butter/internal/runtime/mem0memory"
	"go.orx.me/apps/butter/internal/runtime/memoryconn"
	"go.orx.me/apps/butter/internal/runtime/memoryhook"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/runtime/tracing"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const mgTestWS = "ws-mg-integ"

type modelGroupHarness struct {
	t       *testing.T
	ctx     context.Context
	backend *openaifake.Backend
	store   *ConfigStore
	cfg     *config.AppConfig
	runtime *ConfigRuntime
	runner  *runner.Service

	groupSvc    *application.ModelGroupServiceServer
	providerSvc *application.ModelProviderServiceServer
	agentSvc    *application.AgentServiceServer

	secretKey string
	mem0      *mem0TestServer

	logBuf *bytes.Buffer
	trace  *mgTraceRecorder
}

type mgHarnessOption func(*modelGroupHarness)

func withMemoryTools() mgHarnessOption {
	return func(h *modelGroupHarness) {
		h.mem0 = newMem0TestServer(h.t)
		repo := memoryconfigmem.New()
		if _, err := repo.Put(h.ctx, mgTestWS, &agentsv1.WorkspaceMemoryConfig{
			BaseUrl: h.mem0.URL(), Enabled: true,
		}, nil); err != nil {
			h.t.Fatalf("memory config: %v", err)
		}
		memSvc := mem0memory.New(memoryconn.NewResolver(repo, nil))
		memSvc.HTTPClient = h.mem0.Client()
		h.runner = h.newRunnerService(memSvc, true)
		h.runtime.SetRunnerService(h.runner)
	}
}

func withTraceAndLogs() mgHarnessOption {
	return func(h *modelGroupHarness) {
		h.logBuf = &bytes.Buffer{}
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(h.logBuf, nil)))
		h.t.Cleanup(func() { slog.SetDefault(prev) })
		h.trace = installMGTraceProvider(h.t)
	}
}

func newModelGroupHarness(t *testing.T, opts ...mgHarnessOption) *modelGroupHarness {
	t.Helper()
	ctx := workspace.WithID(context.Background(), mgTestWS)
	backend := openaifake.New(t)

	store := NewConfigStore()
	cfg := &config.AppConfig{}
	if err := store.SyncToConfig(ctx, cfg); err != nil {
		t.Fatalf("SyncToConfig: %v", err)
	}

	runnerSvc, err := runner.NewService(ctx, cfg.Agents, cfg.ModelProviders, cfg.ModelGroups,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	runtime := NewConfigRuntime(store, cfg)
	runtime.SetRunnerService(runnerSvc)

	guard := application.NewModelGroupReferenceGuard(store, store, nil, nil)
	groupSvc := application.NewModelGroupServiceServer(store, store)
	groupSvc.SetRuntime(runtime)
	groupSvc.SetReferenceGuard(guard)
	providerSvc := application.NewModelProviderServiceServer(store)
	providerSvc.SetRuntime(runtime)
	providerSvc.SetModelGroupGuard(guard)
	agentSvc := application.NewAgentServiceServer(store)
	agentSvc.SetRuntime(runtime)
	agentSvc.SetModelGroupRepo(store)

	h := &modelGroupHarness{
		t: t, ctx: ctx, backend: backend, store: store, cfg: cfg,
		runtime: runtime, runner: runnerSvc,
		groupSvc: groupSvc, providerSvc: providerSvc, agentSvc: agentSvc,
		secretKey: "sk-mg-integration-never-log",
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

func (h *modelGroupHarness) newRunnerService(memorySvc *mem0memory.Service, memoryPlugin bool) *runner.Service {
	h.t.Helper()
	sessions := session.InMemoryService()
	plug := adkrunner.PluginConfig{}
	if memoryPlugin {
		plug.Plugins = []*plugin.Plugin{memoryhook.InjectionPlugin()}
	}
	svc, err := runner.NewService(h.ctx, h.cfg.Agents, h.cfg.ModelProviders, h.cfg.ModelGroups,
		h.cfg.MCPServerConfigs, h.cfg.RemoteAgents, nil, sessions, memorySvc, nil, plug)
	if err != nil {
		h.t.Fatalf("NewService: %v", err)
	}
	if memorySvc != nil {
		svc.SetMemoryHooks(memoryhook.New(memorySvc, sessions))
	}
	return svc
}

func (h *modelGroupHarness) seedFakeProvider(name string, models []*agentsv1.ModelConfig, baseURL string) {
	h.t.Helper()
	if baseURL == "" {
		baseURL = h.backend.URL()
	}
	_, err := h.store.CreateModelProvider(h.ctx, mgTestWS, &agentsv1.ModelProvider{
		Name: name, Type: "openai", BaseUrl: baseURL, ApiKey: h.secretKey,
		WorkspaceId: mgTestWS, Models: models,
	})
	if err != nil {
		h.t.Fatalf("CreateModelProvider %s: %v", name, err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		h.t.Fatalf("ReloadRunner: %v", err)
	}
}

func (h *modelGroupHarness) createGroup(name string, members []*agentsv1.ModelGroupMember, timeoutSec uint32) string {
	h.t.Helper()
	resp, err := h.groupSvc.CreateModelGroup(h.ctx, connect.NewRequest(&agentsv1.CreateModelGroupRequest{
		ModelGroup: &agentsv1.ModelGroup{
			Name: name, Members: members, FirstOutputTimeoutSeconds: timeoutSec,
		},
	}))
	if err != nil {
		h.t.Fatalf("CreateModelGroup: %v", err)
	}
	return resp.Msg.GetModelGroup().GetGroupId()
}

func (h *modelGroupHarness) updateGroup(group *agentsv1.ModelGroup) {
	h.t.Helper()
	if _, err := h.groupSvc.UpdateModelGroup(h.ctx, connect.NewRequest(&agentsv1.UpdateModelGroupRequest{
		ModelGroup: group,
	})); err != nil {
		h.t.Fatalf("UpdateModelGroup: %v", err)
	}
}

func (h *modelGroupHarness) createLLMAgent(agentID, modelRef string, memory *agentsv1.MemoryConfig) {
	h.t.Helper()
	_, err := h.agentSvc.CreateAgent(h.ctx, connect.NewRequest(&agentsv1.CreateAgentRequest{
		Agent: &agentsv1.Agent{
			Name: agentID, AgentId: agentID, WorkspaceId: mgTestWS,
			Type:   agentsv1.AgentType_AGENT_TYPE_LLM,
			Config: &agentsv1.AgentConfig{Model: modelRef, Memory: memory},
		},
	}))
	if err != nil {
		h.t.Fatalf("CreateAgent: %v", err)
	}
}

func (h *modelGroupHarness) ctxInfo(sessionID string) *agentsv1.ContextInfo {
	return &agentsv1.ContextInfo{
		Uuid: sessionID, SessionId: sessionID, UserId: "u1",
		ChannelName: "mg-integ", WorkspaceId: mgTestWS,
		Source: agentsv1.ContextSource_CONTEXT_SOURCE_API,
	}
}

func (h *modelGroupHarness) run(agent, override, input string, stream bool) (string, error) {
	ci := h.ctxInfo(agent + "-sess")
	parts := []*genai.Part{{Text: input}}
	if stream {
		return h.runner.RunSSE(h.ctx, agent, parts, override, ci, nil, nil)
	}
	return h.runner.Run(h.ctx, agent, parts, override, ci, nil, nil)
}

func (h *modelGroupHarness) runTurn(agent, override, input string, stream bool) (*runner.TurnResult, error) {
	ci := h.ctxInfo(agent + "-turn")
	parts := []*genai.Part{{Text: input}}
	if stream {
		return h.runner.RunTurnSSE(h.ctx, agent, parts, override, ci, nil, nil)
	}
	return h.runner.RunTurn(h.ctx, agent, parts, override, ci, nil, nil)
}

func abcModels() []*agentsv1.ModelConfig {
	return []*agentsv1.ModelConfig{
		{Name: "model-a"}, {Name: "model-b"}, {Name: "model-c"},
	}
}

func abcMembers(provider string) []*agentsv1.ModelGroupMember {
	return []*agentsv1.ModelGroupMember{
		{Provider: provider, Model: "model-a"},
		{Provider: provider, Model: "model-b"},
		{Provider: provider, Model: "model-c"},
	}
}

func setupABCGroupHarness(t *testing.T, opts ...mgHarnessOption) (*modelGroupHarness, string) {
	t.Helper()
	h := newModelGroupHarness(t, opts...)
	h.seedFakeProvider("fake", abcModels(), "")
	gid := h.createGroup("rot", abcMembers("fake"), 0)
	return h, gid
}

// --- mem0 fake for memory-tool integration ---

type mem0TestServer struct {
	srv  *httptest.Server
	mu   sync.Mutex
	adds []map[string]any
}

func newMem0TestServer(t *testing.T) *mem0TestServer {
	t.Helper()
	m := &mem0TestServer{}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.mu.Lock()
		defer m.mu.Unlock()
		switch r.URL.Path {
		case "/search":
			_, _ = w.Write([]byte(`{"results":[]}`))
		case "/memories":
			m.adds = append(m.adds, body)
			_, _ = w.Write([]byte(`{"results":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mem0TestServer) URL() string          { return m.srv.URL }
func (m *mem0TestServer) Client() *http.Client { return m.srv.Client() }

func (m *mem0TestServer) addCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.adds)
}

// --- trace recorder (runner/tracing_test pattern) ---

var mgSpanRec = &mgTraceRecorder{}

type mgTraceRecorder struct {
	mu         sync.Mutex
	savedSpans []sdktrace.ReadOnlySpan
}

func (r *mgTraceRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.savedSpans = nil
}

func (r *mgTraceRecorder) spans() []sdktrace.ReadOnlySpan {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sdktrace.ReadOnlySpan(nil), r.savedSpans...)
}

func (r *mgTraceRecorder) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.savedSpans = append(r.savedSpans, spans...)
	return nil
}

func (r *mgTraceRecorder) Shutdown(context.Context) error { return nil }

func installMGTraceProvider(t *testing.T) *mgTraceRecorder {
	t.Helper()
	prev := otel.GetTracerProvider()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(sdktrace.NewSimpleSpanProcessor(mgSpanRec)),
		sdktrace.WithIDGenerator(tracing.NewIDGenerator()),
	)
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	mgSpanRec.reset()
	return mgSpanRec
}

func httpOpenAIError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":{"type":%q,"code":%q,"message":%q}}`, code, code, message)
}

func reqHasRole(req openaifake.ChatCompletionRequest, role string) bool {
	for _, m := range req.Messages {
		if m.Role == role {
			return true
		}
	}
	return false
}

func reqJSONEqual(a, b openaifake.ChatCompletionRequest) bool {
	aj, _ := json.Marshal(a.Messages)
	bj, _ := json.Marshal(b.Messages)
	return bytes.Equal(aj, bj)
}

func groupRef(id string) string { return modelgroup.Ref(id) }
