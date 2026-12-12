package app

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
)

func TestModelGroupIntegrationHealthyRotationABC(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(streamLabel(stream), func(t *testing.T) {
			h, gid := setupABCGroupHarness(t)
			ref := groupRef(gid)
			h.createLLMAgent("agent-a", ref, nil)
			h.createLLMAgent("agent-b", ref, nil)

			want := []string{"model-a", "model-b", "model-c", "model-a"}
			for i, model := range want {
				before := h.backend.CallCount(model)
				if _, err := h.run("agent-a", "", "turn", stream); err != nil {
					t.Fatalf("agent-a turn %d: %v", i, err)
				}
				if got := h.backend.CallCount(model); got != before+1 {
					t.Fatalf("turn %d: %s calls = %d want %d", i, model, got, before+1)
				}
			}
			// Second agent shares the registry cursor: next is B.
			if _, err := h.run("agent-b", "", "shared", stream); err != nil {
				t.Fatal(err)
			}
			if h.backend.CallCount("model-b") != 2 {
				t.Fatalf("shared rotation: model-b = %d want 2", h.backend.CallCount("model-b"))
			}

			// Per-run override to the same group still rotates.
			if _, err := h.run("agent-a", ref, "ov", stream); err != nil {
				t.Fatal(err)
			}
			if h.backend.CallCount("model-c") != 2 {
				t.Fatalf("override path should advance rotation to C again")
			}
		})
	}
}

func TestModelGroupIntegration429FailoverAdvancesCursor(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(streamLabel(stream), func(t *testing.T) {
			h, gid := setupABCGroupHarness(t)
			ref := groupRef(gid)
			h.createLLMAgent("rot429", ref, nil)

			h.backend.Script("model-a", func(w http.ResponseWriter, _ *http.Request) {
				httpOpenAIError(w, http.StatusTooManyRequests, "rate_limit_exceeded", "slow down")
			})
			h.backend.ScriptRequest("model-b", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
				openaifake.WriteReply(w, req, "ok-from-b")
			})

			out, err := h.run("rot429", "", "first", stream)
			if err != nil || !strings.Contains(out, "ok-from-b") {
				t.Fatalf("first = (%q, %v)", out, err)
			}
			if h.backend.CallCount("model-a") != 1 {
				t.Fatal("A tried once")
			}
			// Next generation starts at B.
			if _, err := h.run("rot429", "", "second", stream); err != nil {
				t.Fatal(err)
			}
			if h.backend.CallCount("model-b") != 2 {
				t.Fatalf("second gen should start at B: %d", h.backend.CallCount("model-b"))
			}
			if _, err := h.run("rot429", "", "third", stream); err != nil {
				t.Fatal(err)
			}
			if h.backend.CallCount("model-c") != 1 {
				t.Fatalf("third should hit C")
			}
			if _, err := h.run("rot429", "", "fourth", stream); err != nil {
				t.Fatal(err)
			}
			if h.backend.CallCount("model-a") != 2 {
				t.Fatalf("fourth wraps to A")
			}
		})
	}
}

func TestModelGroupIntegrationConcurrentDistinctStarts(t *testing.T) {
	h, gid := setupABCGroupHarness(t)
	h.createLLMAgent("conc", groupRef(gid), nil)

	var mu sync.Mutex
	var firstHits []string
	for _, model := range []string{"model-a", "model-b", "model-c"} {
		mid := model
		h.backend.ScriptRequest(mid, func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
			mu.Lock()
			firstHits = append(firstHits, mid)
			mu.Unlock()
			openaifake.WriteReply(w, req, "ok-"+mid)
		})
	}

	const n = 3
	start := make(chan struct{})
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			sess := h.ctxInfo("conc-" + string(rune('a'+i)))
			_, err := h.runner.Run(h.ctx, "conc", []*genai.Part{{Text: "p"}}, "", sess, nil, nil)
			errCh <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("parallel run: %v", err)
		}
	}
	mu.Lock()
	hits := append([]string(nil), firstHits...)
	mu.Unlock()
	if len(hits) != n {
		t.Fatalf("starts = %d want %d", len(hits), n)
	}
	seen := map[string]int{}
	for _, m := range hits {
		seen[m]++
	}
	for _, m := range []string{"model-a", "model-b", "model-c"} {
		if seen[m] != 1 {
			t.Fatalf("rotation starts = %v, want one hit each", hits)
		}
	}
}

func streamLabel(stream bool) string {
	if stream {
		return "streaming"
	}
	return "non_streaming"
}
