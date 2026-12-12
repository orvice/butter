package modelgroup_test

import (
	"context"
	"iter"
	"sync"

	"github.com/openai/openai-go/v3"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type fakeLLM struct {
	name         string
	mu           sync.Mutex
	requests     []*model.LLMRequest
	behavior     func(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error]
	capabilities model.Capabilities
	blockUntil   context.Context
}

func newFake(name string) *fakeLLM {
	return &fakeLLM{name: name, capabilities: model.Capabilities{AcceptsOutputSchemaAndTools: true}}
}

func (f *fakeLLM) Name() string { return f.name }

func (f *fakeLLM) Capabilities() model.Capabilities { return f.capabilities }

func (f *fakeLLM) record(req *model.LLMRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
}

func (f *fakeLLM) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeLLM) requestsCopy() []*model.LLMRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*model.LLMRequest(nil), f.requests...)
}

func (f *fakeLLM) lastRequest() *model.LLMRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return nil
	}
	return f.requests[len(f.requests)-1]
}

func (f *fakeLLM) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	f.record(req)
	if f.blockUntil != nil {
		select {
		case <-f.blockUntil.Done():
		case <-ctx.Done():
			return func(yield func(*model.LLMResponse, error) bool) {}
		}
	}
	if f.behavior != nil {
		return f.behavior(ctx, req, stream)
	}
	return func(yield func(*model.LLMResponse, error) bool) {
		yield(&model.LLMResponse{
			Content:      genai.NewContentFromText("ok-"+f.name, genai.RoleModel),
			FinishReason: genai.FinishReasonStop,
		}, nil)
	}
}

func (f *fakeLLM) succeedText(text string) {
	f.behavior = func(_ context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			yield(&model.LLMResponse{
				Content:      genai.NewContentFromText(text, genai.RoleModel),
				FinishReason: genai.FinishReasonStop,
			}, nil)
		}
	}
}

func (f *fakeLLM) fail(err error) {
	f.behavior = func(_ context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			yield(nil, err)
		}
	}
}

func (f *fakeLLM) failOpenAI(status int, code, message string) {
	f.fail(&openai.Error{StatusCode: status, Code: code, Message: message, Type: "error"})
}

func (f *fakeLLM) streamThenFail(partials []string, err error) {
	f.behavior = func(_ context.Context, _ *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			for _, t := range partials {
				if !yield(&model.LLMResponse{
					Content: genai.NewContentFromText(t, genai.RoleModel),
					Partial: stream,
				}, nil) {
					return
				}
			}
			yield(nil, err)
		}
	}
}

func (f *fakeLLM) emitFunctionCall(name string) {
	f.behavior = func(_ context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			yield(&model.LLMResponse{
				Content: &genai.Content{
					Role: genai.RoleModel,
					Parts: []*genai.Part{{
						FunctionCall: &genai.FunctionCall{Name: name},
					}},
				},
				FinishReason: genai.FinishReasonStop,
			}, nil)
		}
	}
}

func (f *fakeLLM) metadataOnlyPartials() {
	f.behavior = func(_ context.Context, _ *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			if !yield(&model.LLMResponse{Partial: stream, TurnComplete: false}, nil) {
				return
			}
			yield(&model.LLMResponse{
				Content:      genai.NewContentFromText("late", genai.RoleModel),
				FinishReason: genai.FinishReasonStop,
			}, nil)
		}
	}
}

func (f *fakeLLM) metadataOnlyThenFail(err error) {
	f.behavior = func(_ context.Context, _ *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
		return func(yield func(*model.LLMResponse, error) bool) {
			if !yield(&model.LLMResponse{Partial: stream, TurnComplete: false}, nil) {
				return
			}
			yield(nil, err)
		}
	}
}

func (f *fakeLLM) blockOn(ctx context.Context) {
	f.blockUntil = ctx
}

func collectGenerate(t interface {
	Helper()
}, g model.LLM, ctx context.Context, req *model.LLMRequest, stream bool) ([]*model.LLMResponse, error) {
	t.Helper()
	var resps []*model.LLMResponse
	var lastErr error
	for resp, err := range g.GenerateContent(ctx, req, stream) {
		if err != nil {
			lastErr = err
			if resp != nil {
				resps = append(resps, resp)
			}
			return resps, lastErr
		}
		resps = append(resps, resp)
	}
	return resps, lastErr
}
