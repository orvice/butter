package modelgroup

import (
	"context"
	"log/slog"

	"butterfly.orx.me/core/log"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type observabilityRecorder struct{}

func (observabilityRecorder) RecordAttempt(ctx context.Context, a Attempt) {
	logger := log.FromContext(ctx)
	attrs := attemptLogAttrs(a)
	logger.Info("model group attempt", attrs...)

	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() {
		return
	}
	span.AddEvent("butter.model_group.attempt", trace.WithAttributes(attemptTraceAttrs(a)...))
}

func (observabilityRecorder) RecordGenerationEnd(ctx context.Context, end GenerationEnd) {
	attemptCount := len(end.Attempts)
	recovered := !end.Exhausted && end.ServingProvider != "" && attemptCount > 1

	logger := log.FromContext(ctx)
	logger.Info("model group generation end",
		slog.String("group_id", end.GroupID),
		slog.String("group_name", end.GroupName),
		slog.Int("attempt_count", attemptCount),
		slog.Bool("exhausted", end.Exhausted),
		slog.Bool("recovered", recovered),
		slog.String("serving_provider", end.ServingProvider),
		slog.String("serving_model", end.ServingModel),
	)

	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() {
		return
	}
	span.SetAttributes(
		attribute.String("butter.model_group.group_id", end.GroupID),
		attribute.String("butter.model_group.group_name", end.GroupName),
		attribute.Int("butter.model_group.attempt_count", attemptCount),
		attribute.Bool("butter.model_group.exhausted", end.Exhausted),
		attribute.Bool("butter.model_group.recovered", recovered),
		attribute.String("butter.model_group.final_provider", end.ServingProvider),
		attribute.String("butter.model_group.final_model", end.ServingModel),
	)
	if end.Exhausted {
		span.SetStatus(codes.Error, "model group exhausted")
	}
}

func attemptLogAttrs(a Attempt) []any {
	attrs := []any{
		slog.String("group_id", a.GroupID),
		slog.String("group_name", a.GroupName),
		slog.Int("attempt_index", a.Index),
		slog.String("provider", a.Provider),
		slog.String("model", a.Model),
		slog.Duration("duration", a.Duration),
		slog.String("outcome", string(a.Outcome)),
		slog.String("reason", string(a.Reason)),
	}
	if a.SwitchReason != "" {
		attrs = append(attrs, slog.String("switch_reason", string(a.SwitchReason)))
	}
	return attrs
}

func attemptTraceAttrs(a Attempt) []attribute.KeyValue {
	attrs := []attribute.KeyValue{
		attribute.String("butter.model_group.group_id", a.GroupID),
		attribute.String("butter.model_group.group_name", a.GroupName),
		attribute.Int("butter.model_group.attempt_index", a.Index),
		attribute.String("butter.model_group.provider", a.Provider),
		attribute.String("butter.model_group.model", a.Model),
		attribute.Int64("butter.model_group.duration_ms", a.Duration.Milliseconds()),
		attribute.String("butter.model_group.outcome", string(a.Outcome)),
		attribute.String("butter.model_group.reason", string(a.Reason)),
	}
	if a.SwitchReason != "" {
		attrs = append(attrs, attribute.String("butter.model_group.switch_reason", string(a.SwitchReason)))
	}
	return attrs
}
