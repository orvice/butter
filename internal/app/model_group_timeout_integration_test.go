package app

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestModelGroupIntegrationFirstOutputTimeoutFailover(t *testing.T) {
	h := newModelGroupHarness(t)
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{{Name: "stall"}, {Name: "fast"}}, "")
	gid := h.createGroup("fo", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "stall"},
		{Provider: "fake", Model: "fast"},
	}, 1)
	h.createLLMAgent("fo", groupRef(gid), nil)

	h.backend.ScriptCall("stall", func(w http.ResponseWriter, r *http.Request, _ openaifake.ChatCompletionRequest) {
		<-r.Context().Done()
	})
	h.backend.ScriptRequest("fast", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, "quick")
	})

	out, err := h.run("fo", "", "wait", false)
	if err != nil || out != "quick" {
		t.Fatalf("(%q, %v)", out, err)
	}
	if h.backend.CallCount("fast") != 1 {
		t.Fatal("fast member served after timeout")
	}
}

func TestModelGroupIntegrationSlowStreamAfterFirstByteNotCut(t *testing.T) {
	h := newModelGroupHarness(t)
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{{Name: "slow"}}, "")
	gid := h.createGroup("slow", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "slow"},
	}, 1)
	h.createLLMAgent("slow", groupRef(gid), nil)

	h.backend.ScriptRequest("slow", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		if !req.Streaming() {
			openaifake.WriteReply(w, req, "done")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.Sleep(200 * time.Millisecond)
		openaifake.WriteReply(w, req, "rest")
	})

	out, err := h.run("slow", "", "stream", true)
	if err != nil || !strings.Contains(out, "rest") {
		t.Fatalf("slow continuation (%q, %v)", out, err)
	}
}
