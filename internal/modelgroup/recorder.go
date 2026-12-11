package modelgroup

import (
	"context"
	"time"
)

// Outcome is the result of a single member attempt.
type Outcome string

const (
	OutcomeSuccess   Outcome = "success"
	OutcomeFailed    Outcome = "failed"
	OutcomeAbandoned Outcome = "abandoned"
)

// Attempt records one member try within a generation.
type Attempt struct {
	GroupID      string
	GroupName    string
	Index        int
	Provider     string
	Model        string
	Duration     time.Duration
	Outcome      Outcome
	Reason       Reason
	SwitchReason Reason
}

// GenerationEnd summarizes the generation for observability (T6).
type GenerationEnd struct {
	GroupID         string
	GroupName       string
	Attempts        []Attempt
	ServingProvider string
	ServingModel    string
	Exhausted       bool
}

// Recorder receives attempt and generation events.
type Recorder interface {
	RecordAttempt(ctx context.Context, attempt Attempt)
	RecordGenerationEnd(ctx context.Context, end GenerationEnd)
}

// NopRecorder discards events.
type NopRecorder struct{}

func (NopRecorder) RecordAttempt(context.Context, Attempt)           {}
func (NopRecorder) RecordGenerationEnd(context.Context, GenerationEnd) {}

// DefaultRecorder returns the production recorder (structured logs + OTel on the active span).
func DefaultRecorder() Recorder { return observabilityRecorder{} }