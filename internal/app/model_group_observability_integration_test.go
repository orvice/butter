package app

import (
	"net/http"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
)

func TestModelGroupIntegrationLogsAndTraceWithoutCredentials(t *testing.T) {
	h, gid := setupABCGroupHarness(t, withTraceAndLogs())
	h.createLLMAgent("obs", groupRef(gid), nil)

	h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
		httpOpenAIError(w, 429, "rate_limit", "slow")
	})
	h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, "clean-obs")
	})

	out, err := h.run("obs", "", "hi", true)
	if err != nil || !strings.Contains(out, "clean-obs") {
		t.Fatalf("(%q, %v)", out, err)
	}
	logs := h.logBuf.String()
	if strings.Contains(logs, h.secretKey) {
		t.Fatalf("logs leaked credential: %s", logs)
	}
	if !strings.Contains(logs, "model group attempt") || !strings.Contains(logs, "model group generation end") {
		t.Fatalf("missing attempt logs: %s", logs)
	}

	spans := h.trace.spans()
	if len(spans) == 0 {
		t.Fatal("no spans")
	}
	wantTrace := spans[0].SpanContext().TraceID()
	attempts := 0
	for _, span := range spans {
		if span.SpanContext().TraceID() != wantTrace {
			t.Fatal("multiple traces")
		}
		for _, ev := range span.Events() {
			if ev.Name == "butter.model_group.attempt" {
				attempts++
			}
		}
		for _, attr := range span.Attributes() {
			key := string(attr.Key)
			if strings.Contains(strings.ToLower(attr.Value.AsString()), "sk-") {
				t.Fatalf("trace leaked secret in %s", key)
			}
		}
	}
	if attempts < 2 {
		t.Fatalf("want >=2 attempt events, got %d", attempts)
	}
}
