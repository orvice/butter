package runner

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func modelGroupObservabilityFixture(t *testing.T, scriptA http.HandlerFunc) (*Service, []agentsv1.Agent, *fakeBackend) {
	t.Helper()
	backend := newFakeBackend(t)
	backend.Script("model-a", scriptA)
	backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, "clean-reply-from-b")
	})

	agents := []agentsv1.Agent{{
		Name: "obs-agent", AgentId: "obs-agent", WorkspaceId: "ws-a",
		Config: &agentsv1.AgentConfig{Model: modelgroup.Ref("g-obs")},
	}}
	models := []*agentsv1.ModelConfig{{Name: "model-a"}, {Name: "model-b"}}
	groups := []agentsv1.ModelGroup{{
		GroupId: "g-obs", WorkspaceId: "ws-a", Name: "Obs Group",
		Members: []*agentsv1.ModelGroupMember{
			{Provider: "fake", Model: "model-a"},
			{Provider: "fake", Model: "model-b"},
		},
	}}
	const secretKey = "sk-observability-never-log-this"
	backendURL, err := url.Parse(backend.URL())
	if err != nil {
		t.Fatalf("parse backend url: %v", err)
	}
	backendURL.User = url.UserPassword("admin", "plaintext-in-base")
	providers := []agentsv1.ModelProvider{{
		Name:        "fake",
		Type:        "openai",
		BaseUrl:     backendURL.String(),
		ApiKey:      secretKey,
		WorkspaceId: "ws-a",
		Models:      models,
	}}

	svc, err := NewService(context.Background(), agents, providers, groups,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, agents, backend
}

func TestModelGroupRecoveryLogsAndTracesWithoutLeakingCredentials(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	exporter := installTraceProvider(t)

	svc, agents, _ := modelGroupObservabilityFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"type":"rate_limit","message":"slow down"}}`, http.StatusTooManyRequests)
	}))
	ci := turnCtxInfo(&agents[0])

	reply, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "hi"}}, "", ci, nil, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(reply, "clean-reply-from-b") {
		t.Fatalf("reply = %q, want successful member response without error text", reply)
	}
	if strings.Contains(strings.ToLower(reply), "rate") || strings.Contains(reply, "429") {
		t.Fatalf("user-visible reply leaked failure: %q", reply)
	}

	out := logs.String()
	if strings.Contains(out, "sk-observability-never-log-this") || strings.Contains(out, "plaintext-in-base") {
		t.Fatalf("logs leaked provider credentials: %s", out)
	}
	if !strings.Contains(out, "model group attempt") || !strings.Contains(out, "model group generation end") {
		t.Fatalf("missing model group logs: %s", out)
	}
	if !strings.Contains(out, `"recovered":true`) {
		t.Fatalf("recovery not distinguished in logs: %s", out)
	}

	spans := exporter.spans()
	if len(spans) == 0 {
		t.Fatal("no spans exported")
	}
	wantTrace := spans[0].SpanContext().TraceID()
	attemptEvents := 0
	var finalProvider string
	for _, span := range spans {
		if got := span.SpanContext().TraceID(); got != wantTrace {
			t.Fatalf("span %q belongs to trace %s, want %s", span.Name(), got, wantTrace)
		}
		for _, ev := range span.Events() {
			if ev.Name == "butter.model_group.attempt" {
				attemptEvents++
			}
		}
		for _, attr := range span.Attributes() {
			if string(attr.Key) == "butter.model_group.final_provider" {
				finalProvider = attr.Value.AsString()
			}
		}
	}
	if attemptEvents < 2 {
		t.Fatalf("want >=2 attempt events for recovery, got %d", attemptEvents)
	}
	if finalProvider != "fake" {
		t.Fatalf("final_provider = %q", finalProvider)
	}
}

func TestModelGroupRecoveryStreamingReplyIsClean(t *testing.T) {
	svc, agents, _ := modelGroupObservabilityFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"type":"rate_limit","message":"slow down"}}`, http.StatusTooManyRequests)
	}))
	ci := turnCtxInfo(&agents[0])

	var streamed strings.Builder
	onEvent := func(evt *session.Event) {
		if evt == nil || evt.Content == nil {
			return
		}
		for _, part := range evt.Content.Parts {
			if part != nil && part.Text != "" {
				streamed.WriteString(part.Text)
			}
		}
	}
	result, err := svc.RunTurnSSE(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "stream"}}, "", ci, onEvent, nil)
	if err != nil {
		t.Fatalf("RunTurnSSE: %v", err)
	}
	text := result.Output
	if text == "" {
		text = streamed.String()
	}
	if !strings.Contains(text, "clean-reply-from-b") {
		t.Fatalf("streaming reply = %q", text)
	}
	if strings.Contains(strings.ToLower(text), "rate") {
		t.Fatalf("streaming reply leaked failure: %q", text)
	}
}

func TestModelGroupFirstAttemptSuccessNotMarkedRecovered(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	backend := newFakeBackend(t)
	backend.Answer("model-a", "only-a")
	agents := []agentsv1.Agent{{
		Name: "single", AgentId: "single", WorkspaceId: "ws-a",
		Config: &agentsv1.AgentConfig{Model: modelgroup.Ref("g1")},
	}}
	groups := []agentsv1.ModelGroup{{
		GroupId: "g1", WorkspaceId: "ws-a",
		Members: []*agentsv1.ModelGroupMember{{Provider: "fake", Model: "model-a"}},
	}}
	providers := []agentsv1.ModelProvider{{
		Name: "fake", Type: "openai", BaseUrl: backend.URL(), WorkspaceId: "ws-a",
		Models: []*agentsv1.ModelConfig{{Name: "model-a"}},
	}}
	svc, err := NewService(context.Background(), agents, providers, groups,
		nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Run(context.Background(), agents[0].GetName(), []*genai.Part{{Text: "x"}}, "", turnCtxInfo(&agents[0]), nil, nil); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	if strings.Contains(out, `"recovered":true`) {
		t.Fatalf("first-attempt success should not be recovered: %s", out)
	}
	if !strings.Contains(out, `"exhausted":false`) {
		t.Fatalf("expected non-exhausted generation: %s", out)
	}
}
