package modelgroup_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"go.orx.me/apps/butter/internal/modelgroup"
)

func TestDefaultRecorderLogsAttemptAndGenerationEnd(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	rec := modelgroup.DefaultRecorder()
	ctx := context.Background()
	rec.RecordAttempt(ctx, modelgroup.Attempt{
		GroupID: "g1", GroupName: "grp",
		Index: 0, Provider: "pa", Model: "ma",
		Duration:     12 * time.Millisecond,
		Outcome:      modelgroup.OutcomeFailed,
		Reason:       modelgroup.ReasonRateLimited,
		SwitchReason: modelgroup.ReasonRateLimited,
	})
	rec.RecordGenerationEnd(ctx, modelgroup.GenerationEnd{
		GroupID: "g1", GroupName: "grp",
		Attempts: []modelgroup.Attempt{
			{Index: 0, Provider: "pa", Model: "ma", Outcome: modelgroup.OutcomeFailed, Reason: modelgroup.ReasonRateLimited},
			{Index: 1, Provider: "pb", Model: "mb", Outcome: modelgroup.OutcomeSuccess, Reason: modelgroup.ReasonSuccess},
		},
		ServingProvider: "pb",
		ServingModel:    "mb",
	})

	out := logs.String()
	if !strings.Contains(out, "model group attempt") || !strings.Contains(out, "model group generation end") {
		t.Fatalf("missing attempt/end log lines: %s", out)
	}
	if !strings.Contains(out, `"recovered":true`) {
		t.Fatalf("recovery not logged distinctly: %s", out)
	}
	if !strings.Contains(out, `"switch_reason":"rate_limited"`) {
		t.Fatalf("switch_reason missing: %s", out)
	}
}

func TestDefaultRecorderNeverLogsProviderSecrets(t *testing.T) {
	secretKey := "sk-super-secret-test-key-7f3a"
	baseWithUser := "http://user:pass-in-url@proxy.example/v1"

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	// Credentials are not part of Attempt fields; this test guards against future regressions.
	rec := modelgroup.DefaultRecorder()
	ctx := context.WithValue(context.Background(), struct{ k string }{"credentials"}, baseWithUser+secretKey)
	_ = baseWithUser
	rec.RecordAttempt(ctx, modelgroup.Attempt{
		GroupID: "g1", GroupName: "grp",
		Index: 0, Provider: "openai-prod", Model: "gpt-4o",
		Duration: time.Millisecond, Outcome: modelgroup.OutcomeSuccess, Reason: modelgroup.ReasonSuccess,
	})
	rec.RecordGenerationEnd(ctx, modelgroup.GenerationEnd{
		GroupID: "g1", GroupName: "grp",
		Attempts:        []modelgroup.Attempt{{Provider: "openai-prod", Model: "gpt-4o"}},
		ServingProvider: "openai-prod",
		ServingModel:    "gpt-4o",
	})

	out := logs.String()
	if strings.Contains(out, secretKey) || strings.Contains(out, "pass-in-url") {
		t.Fatalf("logs leaked credentials: %s", out)
	}
}

func TestDefaultRecorderTracesOrderedAttemptsOnActiveSpan(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	tracer := tp.Tracer("test")
	ctx, span := tracer.Start(context.Background(), "invoke_agent")

	rec := modelgroup.DefaultRecorder()
	rec.RecordAttempt(ctx, modelgroup.Attempt{
		GroupID: "g1", GroupName: "grp",
		Index: 0, Provider: "pa", Model: "ma",
		Duration: 5 * time.Millisecond,
		Outcome:  modelgroup.OutcomeFailed, Reason: modelgroup.ReasonRateLimited,
		SwitchReason: modelgroup.ReasonRateLimited,
	})
	rec.RecordAttempt(ctx, modelgroup.Attempt{
		GroupID: "g1", GroupName: "grp",
		Index: 1, Provider: "pb", Model: "mb",
		Duration: 8 * time.Millisecond,
		Outcome:  modelgroup.OutcomeSuccess, Reason: modelgroup.ReasonSuccess,
	})
	rec.RecordGenerationEnd(ctx, modelgroup.GenerationEnd{
		GroupID: "g1", GroupName: "grp",
		Attempts: []modelgroup.Attempt{
			{Index: 0, Provider: "pa", Model: "ma"},
			{Index: 1, Provider: "pb", Model: "mb"},
		},
		ServingProvider: "pb",
		ServingModel:    "mb",
	})
	span.End()

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("span count = %d", len(spans))
	}
	events := spans[0].Events()
	if len(events) != 2 {
		t.Fatalf("attempt events = %d, want 2", len(events))
	}
	if events[0].Name != "butter.model_group.attempt" || events[1].Name != "butter.model_group.attempt" {
		t.Fatalf("unexpected event names: %#v", events)
	}
	if got := eventAttr(events[0], "butter.model_group.attempt_index"); got.AsInt64() != 0 {
		t.Fatalf("first attempt index = %v", got)
	}
	if got := eventAttr(events[1], "butter.model_group.attempt_index"); got.AsInt64() != 1 {
		t.Fatalf("second attempt index = %v", got)
	}
	attrs := spans[0].Attributes()
	if !hasAttr(attrs, "butter.model_group.final_provider", "pb") {
		t.Fatalf("final provider missing on span: %#v", attrs)
	}
	if !hasAttr(attrs, "butter.model_group.recovered", true) {
		t.Fatalf("recovered flag missing: %#v", attrs)
	}
}

func eventAttr(ev sdktrace.Event, key string) attribute.Value {
	for _, a := range ev.Attributes {
		if string(a.Key) == key {
			return a.Value
		}
	}
	return attribute.Value{}
}

func hasAttr(attrs []attribute.KeyValue, key string, want any) bool {
	for _, a := range attrs {
		if string(a.Key) != key {
			continue
		}
		switch w := want.(type) {
		case string:
			return a.Value.AsString() == w
		case bool:
			return a.Value.AsBool() == w
		}
	}
	return false
}
