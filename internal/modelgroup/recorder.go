package modelgroup

import "time"

// Outcome is the result of a single member attempt.
type Outcome string

const (
	OutcomeSuccess   Outcome = "success"
	OutcomeFailed    Outcome = "failed"
	OutcomeAbandoned Outcome = "abandoned"
)

// Attempt records one member try within a generation.
type Attempt struct {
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
	RecordAttempt(Attempt)
	RecordGenerationEnd(GenerationEnd)
}

// NopRecorder discards events.
type NopRecorder struct{}

func (NopRecorder) RecordAttempt(Attempt)           {}
func (NopRecorder) RecordGenerationEnd(GenerationEnd) {}