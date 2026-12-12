package modelgroup_test

import (
	"context"
	"errors"
	"iter"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/openai/openai-go/v3"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/modelgroup"
)

func testSnapshot(members ...modelgroup.Member) *modelgroup.AtomicSnapshot {
	return modelgroup.NewAtomicSnapshot(modelgroup.Snapshot{
		WorkspaceID: "ws",
		GroupID:     "g1",
		Name:        "grp",
		Members:     members,
	})
}

func testRequest() *model.LLMRequest {
	return &model.LLMRequest{
		Model: "group:g1",
		Contents: []*genai.Content{
			genai.NewContentFromText("hi", genai.RoleUser),
		},
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{{Name: "fn"}}}},
		},
		Tools:       map[string]any{"fn": struct{}{}},
		CacheConfig: &model.ContextCacheConfig{TTL: time.Hour},
	}
}

func TestRotationABC(t *testing.T) {
	a, b, c := newFake("a"), newFake("b"), newFake("c")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
		modelgroup.Member{Provider: "pc", Model: "mc", LLM: c},
	)
	reg := modelgroup.NewRegistry()
	g := modelgroup.NewLLM(snap, reg, nil)
	req := testRequest()

	for i, want := range []string{"a", "b", "c"} {
		resps, err := collectGenerate(t, g, context.Background(), req, false)
		if err != nil || len(resps) == 0 || resps[0].Content.Parts[0].Text != "ok-"+want {
			t.Fatalf("gen %d: resps=%v err=%v want ok-%s", i, resps, err, want)
		}
	}
}

func TestSharedRegistryRotationAcrossCallers(t *testing.T) {
	a, b, c := newFake("a"), newFake("b"), newFake("c")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
		modelgroup.Member{Provider: "pc", Model: "mc", LLM: c},
	)
	reg := modelgroup.NewRegistry()
	g1 := modelgroup.NewLLM(snap, reg, nil)
	g2 := modelgroup.NewLLM(snap, reg, nil)
	req := testRequest()

	_, _ = collectGenerate(t, g1, context.Background(), req, false)
	_, _ = collectGenerate(t, g2, context.Background(), req, false)
	if c.requestCount() != 0 {
		t.Fatalf("third generation should start at C, but C already called: %d", c.requestCount())
	}
	_, err := collectGenerate(t, g1, context.Background(), req, false)
	if err != nil {
		t.Fatal(err)
	}
	if c.requestCount() != 1 {
		t.Fatalf("third gen want C once, got %d", c.requestCount())
	}
}

func TestFailover429OneTryThenB(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.failOpenAI(429, "rate_limit_exceeded", "rate limit")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	reg := modelgroup.NewRegistry()
	g := modelgroup.NewLLM(snap, reg, nil)
	req := testRequest()

	resps, err := collectGenerate(t, g, context.Background(), req, false)
	if err != nil || resps[0].Content.Parts[0].Text != "ok-b" {
		t.Fatalf("got %v err=%v", resps, err)
	}
	if a.requestCount() != 1 || b.requestCount() != 1 {
		t.Fatalf("counts a=%d b=%d want 1 each", a.requestCount(), b.requestCount())
	}
	// second generation starts at B (ticket 1)
	_, _ = collectGenerate(t, g, context.Background(), req, false)
	if b.requestCount() != 2 {
		t.Fatalf("second gen should start at B: b=%d", b.requestCount())
	}
	c := newFake("c")
	snap.Store(modelgroup.Snapshot{
		WorkspaceID: "ws", GroupID: "g1", Name: "grp",
		Members: []modelgroup.Member{
			{Provider: "pa", Model: "ma", LLM: a},
			{Provider: "pb", Model: "mb", LLM: b},
			{Provider: "pc", Model: "mc", LLM: c},
		},
	})
	_, _ = collectGenerate(t, g, context.Background(), req, false)
	if c.requestCount() != 1 {
		t.Fatalf("third gen should start at C: c=%d", c.requestCount())
	}
}

func TestMetadataOnlyPartialsThenFailFailovers(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.metadataOnlyThenFail(&openai.Error{StatusCode: 500, Code: "server", Message: "boom"})
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	resps, err := collectGenerate(t, g, context.Background(), testRequest(), true)
	if err != nil {
		t.Fatalf("want failover to B: err=%v", err)
	}
	var got string
	for _, r := range resps {
		if r == nil || r.Content == nil || len(r.Content.Parts) == 0 || r.Content.Parts[0].Text == "" {
			continue
		}
		got = r.Content.Parts[0].Text
	}
	if got != "ok-b" {
		t.Fatalf("want ok-b from member B, got %q in %v", got, resps)
	}
	if a.requestCount() != 1 || b.requestCount() != 1 {
		t.Fatalf("counts a=%d b=%d", a.requestCount(), b.requestCount())
	}
}

func TestMetadataOnlyPartialsWithTextFailDoesNotFailover(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.behavior = func(_ context.Context, _ *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			if !yield(&model.LLMResponse{
				Content: genai.NewContentFromText("x", genai.RoleModel),
				Partial: stream,
			}, nil) {
				return
			}
			yield(nil, &openai.Error{StatusCode: 500, Code: "server"})
		}
	}
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	_, err := collectGenerate(t, g, context.Background(), testRequest(), true)
	if err == nil {
		t.Fatal("want error after text partial")
	}
	if b.requestCount() != 0 {
		t.Fatal("B must not run after text reached downstream")
	}
}

func TestFailureAfterPartialDoesNotFailover(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.streamThenFail([]string{"hel"}, &openai.Error{StatusCode: 500, Code: "server"})
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	resps, err := collectGenerate(t, g, context.Background(), testRequest(), true)
	if err == nil {
		t.Fatal("want error after partial")
	}
	if b.requestCount() != 0 {
		t.Fatal("B must not be tried")
	}
	if len(resps) == 0 || resps[0].Content.Parts[0].Text != "hel" {
		t.Fatalf("partial missing: %v", resps)
	}
}

func TestFunctionCallEndsFailoverWithoutTryingNext(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.emitFunctionCall("tool")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	resps, err := collectGenerate(t, g, context.Background(), testRequest(), false)
	if err != nil {
		t.Fatal(err)
	}
	if b.requestCount() != 0 {
		t.Fatal("B must not run")
	}
	if len(resps[0].Content.Parts) == 0 || resps[0].Content.Parts[0].FunctionCall == nil {
		t.Fatalf("want function call: %#v", resps)
	}
}

func TestExhaustedErrorOrder(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.failOpenAI(429, "rate", "rate")
	b.failOpenAI(500, "srv", "srv")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	_, err := collectGenerate(t, g, context.Background(), testRequest(), false)
	var ex *modelgroup.ExhaustedError
	if !errors.As(err, &ex) {
		t.Fatalf("want ExhaustedError, got %v", err)
	}
	if len(ex.Attempts) != 2 || ex.Attempts[0].Provider != "pa" || ex.Attempts[1].Provider != "pb" {
		t.Fatalf("attempt order: %#v", ex.Attempts)
	}
}

func TestCallerCancelStopsAttempts(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	blockCtx, blockCancel := context.WithCancel(context.Background())
	a.blockOn(blockCtx)
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		blockCancel()
		cancel()
	}()
	_, err := collectGenerate(t, g, ctx, testRequest(), false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want cancel, got %v", err)
	}
	if b.requestCount() != 0 {
		t.Fatal("B should not start after caller cancel")
	}
}

func TestFirstOutputTimeoutFailover(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.behavior = func(ctx context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			<-ctx.Done()
		}
	}
	snap := modelgroup.NewAtomicSnapshot(modelgroup.Snapshot{
		WorkspaceID: "ws", GroupID: "g1", Name: "grp",
		Members: []modelgroup.Member{
			{Provider: "pa", Model: "ma", LLM: a},
			{Provider: "pb", Model: "mb", LLM: b},
		},
		FirstOutputTimeout: 30 * time.Millisecond,
	})
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	resps, err := collectGenerate(t, g, context.Background(), testRequest(), false)
	if err != nil || resps[0].Content.Parts[0].Text != "ok-b" {
		t.Fatalf("want B success, got %v err=%v", resps, err)
	}
}

func TestContentSafetyTerminal(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.failOpenAI(400, "safety", "content policy violation")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	_, err := collectGenerate(t, g, context.Background(), testRequest(), false)
	if err == nil {
		t.Fatal("want terminal error")
	}
	if b.requestCount() != 0 {
		t.Fatal("B must not run")
	}
}

func TestUnclassified400Terminal(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.failOpenAI(400, "invalid", "nope")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	_, err := collectGenerate(t, g, context.Background(), testRequest(), false)
	if err == nil || b.requestCount() != 0 {
		t.Fatalf("terminal 400: err=%v b=%d", err, b.requestCount())
	}
}

func TestRequestClonedPerMemberNeverMutatesCaller(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.failOpenAI(429, "rate", "rate")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	req := testRequest()
	origModel := req.Model
	var origCache = req.CacheConfig
	_, _ = collectGenerate(t, g, context.Background(), req, false)
	if req.Model != origModel || req.CacheConfig != origCache {
		t.Fatal("caller request mutated")
	}
	if a.lastRequest().Model != "ma" || b.lastRequest().Model != "mb" {
		t.Fatalf("member models: a=%s b=%s", a.lastRequest().Model, b.lastRequest().Model)
	}
	if a.lastRequest().CacheConfig != nil || b.lastRequest().CacheConfig != nil {
		t.Fatal("cache config should be nil on attempts")
	}
}

func TestRequestEqualityAcrossAttempts(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	a.failOpenAI(400, "context_length_exceeded", "context too long")
	req := testRequest()
	req.Contents[0].Parts = append(req.Contents[0].Parts, &genai.Part{
		InlineData: &genai.Blob{MIMEType: "image/png", Data: []byte{1, 2}},
	})
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	_, _ = collectGenerate(t, g, context.Background(), req, false)
	ra, rb := a.requestsCopy()[0], b.requestsCopy()[0]
	if diff := cmp.Diff(ra.Contents, rb.Contents); diff != "" {
		t.Fatalf("contents differ: %s", diff)
	}
	if diff := cmp.Diff(ra.Config.Tools, rb.Config.Tools); diff != "" {
		t.Fatalf("tools differ: %s", diff)
	}
}

func TestSnapshotImmutabilityDuringGeneration(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	blockCtx, blockCancel := context.WithCancel(context.Background())
	a.failOpenAI(429, "rate", "rate")
	a.blockOn(blockCtx)
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	c := newFake("c")
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = collectGenerate(t, g, context.Background(), testRequest(), false)
	}()
	time.Sleep(10 * time.Millisecond)
	snap.Store(modelgroup.Snapshot{
		WorkspaceID: "ws", GroupID: "g1",
		Members: []modelgroup.Member{{Provider: "pc", Model: "mc", LLM: c}},
	})
	blockCancel()
	<-done
	if b.requestCount() != 1 || c.requestCount() != 0 {
		t.Fatalf("in-flight generation kept original members: b=%d c=%d", b.requestCount(), c.requestCount())
	}
}

type testRecorder struct {
	attempts []modelgroup.Attempt
}

func (r *testRecorder) RecordAttempt(_ context.Context, a modelgroup.Attempt) {
	r.attempts = append(r.attempts, a)
}

func (r *testRecorder) RecordGenerationEnd(context.Context, modelgroup.GenerationEnd) {}

func TestConcurrentGenerationsDistinctStarts(t *testing.T) {
	a, b := newFake("a"), newFake("b")
	snap := testSnapshot(
		modelgroup.Member{Provider: "pa", Model: "ma", LLM: a},
		modelgroup.Member{Provider: "pb", Model: "mb", LLM: b},
	)
	reg := modelgroup.NewRegistry()
	g := modelgroup.NewLLM(snap, reg, nil)
	req := testRequest()
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, _ = collectGenerate(t, g, context.Background(), req, false)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, _ = collectGenerate(t, g, context.Background(), req, false)
	}()
	close(start)
	wg.Wait()
	if a.requestCount()+b.requestCount() != 2 {
		t.Fatalf("want 2 total attempts, a=%d b=%d", a.requestCount(), b.requestCount())
	}
}
