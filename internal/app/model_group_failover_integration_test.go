package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestModelGroupIntegrationRequestPreservedOnFailover(t *testing.T) {
	h := newModelGroupHarness(t)
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{{Name: "model-a"}, {Name: "model-b"}}, "")
	gid := h.createGroup("preserve", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "model-a"},
		{Provider: "fake", Model: "model-b"},
	}, 0)
	h.createLLMAgent("preserve", groupRef(gid), nil)

	h.backend.ScriptRequest("model-a", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		httpOpenAIError(w, 400, "context_length_exceeded", "too long")
	})
	h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, "ok-preserved")
	})

	parts := []*genai.Part{
		{Text: "history-marker-unique-99"},
		genai.NewPartFromBytes([]byte{9, 9}, "image/png"),
	}
	if _, err := h.runner.Run(h.ctx, "preserve", parts, "", h.ctxInfo("preserve-sess"), nil, nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	reqsA := h.backend.Requests("model-a")
	reqsB := h.backend.Requests("model-b")
	if len(reqsA) == 0 || len(reqsB) == 0 {
		t.Fatal("expected requests on both members")
	}
	if !reqJSONEqual(reqsA[len(reqsA)-1], reqsB[len(reqsB)-1]) {
		t.Fatal("failover should preserve message history between members")
	}
}

func TestModelGroupIntegrationFailoverMatrixBeforeOutput(t *testing.T) {
	cases := []struct {
		name     string
		script   func(h *modelGroupHarness)
		terminal bool
	}{
		{
			name: "429",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 429, "rate_limit", "rate")
				})
				h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
					openaifake.WriteReply(w, req, "ok-b")
				})
			},
		},
		{
			name: "500",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 500, "server", "boom")
				})
				h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
					openaifake.WriteReply(w, req, "ok-b")
				})
			},
		},
		{
			name: "503",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 503, "unavailable", "try later")
				})
				h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
					openaifake.WriteReply(w, req, "ok-b")
				})
			},
		},
		{
			name: "401",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 401, "auth", "bad key")
				})
				h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
					openaifake.WriteReply(w, req, "ok-b")
				})
			},
		},
		{
			name: "403",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 403, "forbidden", "nope")
				})
				h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
					openaifake.WriteReply(w, req, "ok-b")
				})
			},
		},
		{
			name: "404",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 404, "model_not_found", "missing")
				})
				h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
					openaifake.WriteReply(w, req, "ok-b")
				})
			},
		},
		{
			name: "context_length_400",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 400, "context_length_exceeded", "too long")
				})
				h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
					openaifake.WriteReply(w, req, "ok-b")
				})
			},
		},
		{
			name: "content_safety_terminal",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 400, "safety", "content policy violation")
				})
			},
			terminal: true,
		},
		{
			name: "unclassified_400_terminal",
			script: func(h *modelGroupHarness) {
				h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
					httpOpenAIError(w, 400, "invalid", "nope")
				})
			},
			terminal: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, gid := setupABPairHarness(t)
			h.createLLMAgent("matrix", groupRef(gid), nil)
			tc.script(h)
			out, err := h.run("matrix", "", "x", false)
			if tc.terminal {
				if err == nil || h.backend.CallCount("model-b") != 0 {
					t.Fatalf("want terminal error without B, err=%v b=%d", err, h.backend.CallCount("model-b"))
				}
				return
			}
			if err != nil || !strings.Contains(out, "ok-b") {
				t.Fatalf("out=%q err=%v", out, err)
			}
			if h.backend.CallCount("model-b") != 1 || h.backend.CallCount("model-a") != 1 {
				t.Fatalf("a=%d b=%d", h.backend.CallCount("model-a"), h.backend.CallCount("model-b"))
			}
		})
	}
}

func setupABPairHarness(t *testing.T, opts ...mgHarnessOption) (*modelGroupHarness, string) {
	t.Helper()
	h := newModelGroupHarness(t, opts...)
	h.seedFakeProvider("fake", []*agentsv1.ModelConfig{{Name: "model-a"}, {Name: "model-b"}}, "")
	gid := h.createGroup("ab", []*agentsv1.ModelGroupMember{
		{Provider: "fake", Model: "model-a"},
		{Provider: "fake", Model: "model-b"},
	}, 0)
	return h, gid
}

func TestModelGroupIntegrationConnectionRefusedFailover(t *testing.T) {
	h := newModelGroupHarness(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	h.seedFakeProvider("good", []*agentsv1.ModelConfig{{Name: "model-b"}}, "")
	h.seedFakeProvider("bad", []*agentsv1.ModelConfig{{Name: "model-a"}}, "http://"+addr)

	gid := h.createGroup("conn", []*agentsv1.ModelGroupMember{
		{Provider: "bad", Model: "model-a"},
		{Provider: "good", Model: "model-b"},
	}, 0)
	h.createLLMAgent("conn", groupRef(gid), nil)
	h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		openaifake.WriteReply(w, req, "reachable")
	})

	out, err := h.run("conn", "", "ping", false)
	if err != nil || !strings.Contains(out, "reachable") {
		t.Fatalf("(%q, %v)", out, err)
	}
}

func TestModelGroupIntegrationCallerCancelAbortsAttempt(t *testing.T) {
	h, gid := setupABPairHarness(t)
	h.createLLMAgent("cancel", groupRef(gid), nil)

	block := make(chan struct{})
	h.backend.ScriptCall("model-a", func(w http.ResponseWriter, r *http.Request, _ openaifake.ChatCompletionRequest) {
		<-block
	})

	ctx, cancel := context.WithCancel(h.ctx)
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		_, runErr = h.runner.Run(ctx, "cancel", []*genai.Part{{Text: "x"}}, "", h.ctxInfo("cancel-sess"), nil, nil)
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	<-done
	close(block)
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("err = %v want canceled", runErr)
	}
	if h.backend.CallCount("model-b") != 0 {
		t.Fatal("no failover after caller cancel")
	}
}

func TestModelGroupIntegrationDeadlineExceededAbortsAttempt(t *testing.T) {
	h, gid := setupABPairHarness(t)
	h.createLLMAgent("deadline", groupRef(gid), nil)

	h.backend.ScriptCall("model-a", func(w http.ResponseWriter, r *http.Request, _ openaifake.ChatCompletionRequest) {
		<-r.Context().Done()
	})

	ctx, cancel := context.WithTimeout(h.ctx, 40*time.Millisecond)
	defer cancel()
	_, err := h.runner.Run(ctx, "deadline", []*genai.Part{{Text: "x"}}, "", h.ctxInfo("deadline-sess"), nil, nil)
	if err == nil || h.backend.CallCount("model-b") != 0 {
		t.Fatalf("want deadline/cancel without failover: err=%v b=%d", err, h.backend.CallCount("model-b"))
	}
}

func TestModelGroupIntegrationPartialStreamNoFailover(t *testing.T) {
	h, gid := setupABPairHarness(t)
	h.createLLMAgent("partial", groupRef(gid), nil)
	h.backend.ScriptCall("model-a", func(w http.ResponseWriter, r *http.Request, req openaifake.ChatCompletionRequest) {
		if !req.Streaming() {
			openaifake.WriteReply(w, req, "hel")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		raw, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "hel"}}},
		})
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
			return
		}
		_ = r.Context()
	})

	_, err := h.runTurn("partial", "", "x", true)
	if err == nil {
		t.Fatal("want error after partial delivery")
	}
	if h.backend.CallCount("model-b") != 0 {
		t.Fatal("must not failover after partial output")
	}
}

func TestModelGroupIntegrationExhaustionSummary(t *testing.T) {
	h, gid := setupABCGroupHarness(t)
	h.createLLMAgent("exh", groupRef(gid), nil)
	for _, m := range []string{"model-a", "model-b", "model-c"} {
		mid := m
		h.backend.Script(mid, func(w http.ResponseWriter, _ *http.Request) {
			httpOpenAIError(w, 429, "rate", "rate limited")
		})
	}
	_, err := h.run("exh", "", "x", false)
	if err == nil {
		t.Fatal("want exhaustion")
	}
	msg := err.Error()
	if !strings.Contains(msg, "exhausted") || strings.Contains(msg, h.secretKey) {
		t.Fatalf("user error: %q", msg)
	}
	var ex *modelgroup.ExhaustedError
	if errors.As(err, &ex) {
		if len(ex.Attempts) != 3 {
			t.Fatalf("attempts = %d", len(ex.Attempts))
		}
	}
	for _, m := range []string{"model-a", "model-b", "model-c"} {
		if h.backend.CallCount(m) != 1 {
			t.Fatalf("%s calls = %d want 1", m, h.backend.CallCount(m))
		}
	}
}

func TestModelGroupIntegrationClientDisconnectVisibleToFake(t *testing.T) {
	h, gid := setupABPairHarness(t)
	h.createLLMAgent("disc", groupRef(gid), nil)
	var sawCancel sync.WaitGroup
	sawCancel.Add(1)
	h.backend.ScriptCall("model-a", func(w http.ResponseWriter, r *http.Request, _ openaifake.ChatCompletionRequest) {
		<-r.Context().Done()
		sawCancel.Done()
	})

	ctx, cancel := context.WithCancel(h.ctx)
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()
	_, _ = h.runner.Run(ctx, "disc", []*genai.Part{{Text: "x"}}, "", h.ctxInfo("disc-sess"), nil, nil)
	done := make(chan struct{})
	go func() {
		sawCancel.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("fake did not observe client disconnect")
	}
}
