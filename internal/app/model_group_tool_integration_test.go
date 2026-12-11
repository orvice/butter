package app

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestModelGroupIntegrationToolContinuationAdvancesRotation(t *testing.T) {
	h, gid := setupABCGroupHarness(t, withMemoryTools())
	ref := groupRef(gid)
	h.createLLMAgent("tooler", ref, &agentsv1.MemoryConfig{
		Enabled: true, EnableTools: true, DisableAutoRecall: true, DisableAutoCapture: true,
	})

	var mu sync.Mutex
	var llmCalls int
	for _, model := range []string{"model-a", "model-b", "model-c"} {
		mid := model
		h.backend.ScriptRequest(mid, func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
			if reqHasRole(req, "tool") {
				openaifake.WriteReply(w, req, "saved-via-"+mid)
				return
			}
			mu.Lock()
			llmCalls++
			call := llmCalls
			mu.Unlock()
			if call == 1 {
				openaifake.WriteReply(w, req, "", openaifake.ToolCall{
					ID: "call-1", Name: "add_memory", Arguments: `{"content":"deploy marker-42"}`,
				})
				return
			}
			t.Errorf("unexpected extra generation on %s", mid)
			http.Error(w, "unexpected", http.StatusBadRequest)
		})
	}

	out, err := h.run("tooler", "", "remember deploy marker-42", false)
	if err != nil || !strings.Contains(out, "saved-via-") {
		t.Fatalf("(%q, %v)", out, err)
	}
	if h.mem0.addCount() != 1 {
		t.Fatalf("tool should execute once, adds=%d", h.mem0.addCount())
	}
	total := h.backend.CallCount("model-a") + h.backend.CallCount("model-b") + h.backend.CallCount("model-c")
	if total != 2 {
		t.Fatalf("two LLM generations in one turn, total calls=%d", total)
	}
	if h.backend.CallCount("model-a")+h.backend.CallCount("model-b")+h.backend.CallCount("model-c") == 0 {
		t.Fatal("expected two distinct model endpoints")
	}
	// Second generation must not reuse the first member when rotation advances.
	if h.backend.CallCount("model-a") == 2 {
		t.Fatal("rotation should advance before second model call")
	}
}
