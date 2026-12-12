package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestModelGroupIntegrationFunctionCallThenStreamInterruptNoFailover(t *testing.T) {
	h, gid := setupABPairHarness(t, withMemoryTools())
	h.createLLMAgent("fc-int", groupRef(gid), &agentsv1.MemoryConfig{
		Enabled: true, EnableTools: true, DisableAutoRecall: true, DisableAutoCapture: true,
	})

	h.backend.ScriptRequest("model-a", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		if reqHasRole(req, "tool") {
			t.Fatal("model-a should not receive tool-result generation after rotation advanced")
		}
		openaifake.WriteReply(w, req, "", openaifake.ToolCall{
			ID: "call-1", Name: "add_memory", Arguments: `{"content":"marker-fc-int"}`,
		})
	})
	h.backend.ScriptCall("model-b", func(w http.ResponseWriter, r *http.Request, req openaifake.ChatCompletionRequest) {
		if !req.Streaming() {
			openaifake.WriteReply(w, req, "should-not-complete")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		raw, _ := json.Marshal(map[string]any{
			"id": "cmpl-test", "object": "chat.completion.chunk", "choices": []any{
				map[string]any{"index": 0, "delta": map[string]any{"content": "part"}, "finish_reason": nil},
			},
		})
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
		}
	})

	_, err := h.runTurn("fc-int", "", "remember marker-fc-int", true)
	if err == nil {
		t.Fatal("want interruption error after partial output in continuation stream")
	}
	if h.backend.CallCount("model-a") != 1 || h.backend.CallCount("model-b") != 1 {
		t.Fatalf("want one call each before interruption, a=%d b=%d", h.backend.CallCount("model-a"), h.backend.CallCount("model-b"))
	}
	if h.mem0.addCount() > 1 {
		t.Fatalf("tool must run at most once, got %d", h.mem0.addCount())
	}
}

func TestModelGroupIntegrationTextStreamInterruptNoFailover(t *testing.T) {
	h, gid := setupABPairHarness(t)
	h.createLLMAgent("txt-int", groupRef(gid), nil)
	h.backend.ScriptCall("model-a", func(w http.ResponseWriter, r *http.Request, req openaifake.ChatCompletionRequest) {
		if !req.Streaming() {
			openaifake.WriteReply(w, req, "partial")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		raw, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "partial"}}},
		})
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
		}
	})

	_, err := h.runTurn("txt-int", "", "hello", true)
	if err == nil {
		t.Fatal("want interruption error after text partial")
	}
	if h.backend.CallCount("model-b") != 0 {
		t.Fatal("must not failover after text output")
	}
}

type responsesRequestCapture struct {
	server *httptest.Server
	mu     sync.Mutex
	bodies []map[string]any
}

func newResponsesCapture(t *testing.T) *responsesRequestCapture {
	t.Helper()
	c := &responsesRequestCapture{}
	c.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		c.mu.Lock()
		c.bodies = append(c.bodies, body)
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"resp_test","object":"response","model":"model-b","status":"completed","output":[{"type":"message","id":"msg_test","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok-b","annotations":[]}]}]}`)
	}))
	t.Cleanup(c.server.Close)
	return c
}

func inputTextFromResponsesBody(body map[string]any) string {
	in, _ := body["input"].([]any)
	for i := len(in) - 1; i >= 0; i-- {
		m, _ := in[i].(map[string]any)
		if m["role"] != "user" {
			continue
		}
		if content, ok := m["content"].(string); ok {
			return content
		}
		if parts, ok := m["content"].([]any); ok {
			var b strings.Builder
			for _, p := range parts {
				pm, _ := p.(map[string]any)
				if pm["type"] == "input_text" {
					b.WriteString(fmt.Sprint(pm["text"]))
				}
			}
			return b.String()
		}
	}
	return ""
}

func TestModelGroupIntegrationFailoverPreservesSemanticsAcrossOpenAIAPIs(t *testing.T) {
	h := newModelGroupHarness(t)
	chat := h.backend
	responses := newResponsesCapture(t)

	h.seedFakeProvider("chat-prov", []*agentsv1.ModelConfig{{Name: "model-a"}}, chat.URL())
	if _, err := h.store.CreateModelProvider(h.ctx, mgTestWS, &agentsv1.ModelProvider{
		Name: "resp-prov", Type: "openai", BaseUrl: responses.server.URL, ApiKey: h.secretKey,
		WorkspaceId: mgTestWS, OpenaiApi: "responses",
		Models: []*agentsv1.ModelConfig{{Name: "model-b"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.runtime.ReloadRunner(h.ctx); err != nil {
		t.Fatal(err)
	}

	gid := h.createGroup("proto", []*agentsv1.ModelGroupMember{
		{Provider: "chat-prov", Model: "model-a"},
		{Provider: "resp-prov", Model: "model-b"},
	}, 0)
	h.createLLMAgent("proto", groupRef(gid), nil)

	marker := "semantic-marker-771"
	chat.ScriptRequest("model-a", func(w http.ResponseWriter, _ openaifake.ChatCompletionRequest) {
		httpOpenAIError(w, 429, "rate", "slow")
	})

	if _, err := h.run("proto", "", marker, false); err != nil {
		t.Fatalf("run: %v", err)
	}
	if chat.CallCount("model-a") != 1 {
		t.Fatalf("chat calls = %d", chat.CallCount("model-a"))
	}
	responses.mu.Lock()
	n := len(responses.bodies)
	last := responses.bodies[n-1]
	responses.mu.Unlock()
	if n == 0 {
		t.Fatal("responses member never called")
	}
	chatUser := chat.LastInput("model-a")
	respUser := inputTextFromResponsesBody(last)
	if chatUser == "" || respUser == "" || !strings.Contains(chatUser, marker) || !strings.Contains(respUser, marker) {
		t.Fatalf("user content diverged: chat=%q responses=%q", chatUser, respUser)
	}
}
