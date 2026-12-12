package modelgroup_test

import (
	"context"
	"errors"
	"testing"

	"github.com/openai/openai-go/v3"
	"go.orx.me/apps/butter/internal/modelgroup"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestClassifyOpenAI429Failover(t *testing.T) {
	r, a := modelgroup.ClassifyError(&openai.Error{StatusCode: 429})
	if r != modelgroup.ReasonRateLimited || a != modelgroup.ActionFailover {
		t.Fatalf("got %s %v", r, a)
	}
}

func TestClassifySafetyTerminal(t *testing.T) {
	r, a := modelgroup.ClassifyError(&openai.Error{StatusCode: 400, Message: "content policy safety"})
	if r != modelgroup.ReasonContentSafety || a != modelgroup.ActionTerminal {
		t.Fatalf("got %s %v", r, a)
	}
}

func TestClassifyContextLength400Failover(t *testing.T) {
	r, a := modelgroup.ClassifyError(&openai.Error{StatusCode: 400, Code: "context_length_exceeded"})
	if r != modelgroup.ReasonRequestRejected || a != modelgroup.ActionFailover {
		t.Fatalf("got %s %v", r, a)
	}
}

func TestClassifyLLMResponseSafety(t *testing.T) {
	r, a := modelgroup.ClassifyLLMResponse(&model.LLMResponse{ErrorCode: string(genai.BlockedReasonSafety)})
	if r != modelgroup.ReasonContentSafety || a != modelgroup.ActionTerminal {
		t.Fatalf("got %s %v", r, a)
	}
}

func TestClassifyContextCanceledTerminal(t *testing.T) {
	r, a := modelgroup.ClassifyError(context.Canceled)
	if r != modelgroup.ReasonContextCanceled || a != modelgroup.ActionTerminal {
		t.Fatalf("got %s %v", r, a)
	}
	_ = errors.New("unused")
}
