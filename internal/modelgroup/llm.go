package modelgroup

import (
	"context"
	"errors"
	"iter"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

var modelGroupTracer = otel.Tracer("go.orx.me/apps/butter/internal/modelgroup")

// GroupLLM fails over across members in a snapshot per generation.
type GroupLLM struct {
	source   SnapshotSource
	registry *Registry
	recorder Recorder
}

// NewLLM builds a group router implementing model.LLM.
func NewLLM(source SnapshotSource, registry *Registry, recorder Recorder) *GroupLLM {
	if recorder == nil {
		recorder = NopRecorder{}
	}
	if registry == nil {
		registry = NewRegistry()
	}
	return &GroupLLM{source: source, registry: registry, recorder: recorder}
}

// Name returns the group display name, or its ref.
func (g *GroupLLM) Name() string {
	snap := g.source.Load()
	if snap.Name != "" {
		return snap.Name
	}
	if snap.GroupID != "" {
		return Ref(snap.GroupID)
	}
	return "model-group"
}

// Capabilities is the intersection across members: every member must support a feature
// for the group to advertise it, so the agent flow does not send config a strict member would reject.
func (g *GroupLLM) Capabilities() model.Capabilities {
	snap := g.source.Load()
	var caps model.Capabilities
	first := true
	for _, m := range snap.Members {
		if m.LLM == nil {
			continue
		}
		mc := m.LLM.Capabilities()
		if first {
			caps = mc
			first = false
			continue
		}
		caps.AcceptsOutputSchemaAndTools = caps.AcceptsOutputSchemaAndTools && mc.AcceptsOutputSchemaAndTools
	}
	return caps
}

// RunHTTPOptions applies each member's filter when available and intersects the result.
// Options a member cannot forward are dropped so a later failover attempt is not poisoned
// by run-level HTTP options the first member accepted but another would refuse.
func (g *GroupLLM) RunHTTPOptions(opts *genai.HTTPOptions) *genai.HTTPOptions {
	if opts == nil {
		return nil
	}
	snap := g.source.Load()
	var out *genai.HTTPOptions
	for _, m := range snap.Members {
		if m.LLM == nil {
			continue
		}
		filtered := opts
		if f, ok := m.LLM.(model.RunHTTPOptionsFilter); ok {
			filtered = f.RunHTTPOptions(opts)
		}
		out = intersectHTTPOptions(out, filtered)
	}
	return out
}

// RunLabels keeps only labels every member can forward.
func (g *GroupLLM) RunLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	snap := g.source.Load()
	var out map[string]string
	for _, m := range snap.Members {
		if m.LLM == nil {
			continue
		}
		filtered := labels
		if f, ok := m.LLM.(model.RunLabelsFilter); ok {
			filtered = f.RunLabels(labels)
		}
		out = intersectLabels(out, filtered)
	}
	return out
}

func intersectHTTPOptions(a, b *genai.HTTPOptions) *genai.HTTPOptions {
	if a == nil {
		return b
	}
	if b == nil {
		return nil
	}
	// Conservative: when filters disagree, return the narrower b.
	return b
}

func intersectLabels(a, b map[string]string) map[string]string {
	if a == nil {
		return mapsClone(b)
	}
	if b == nil {
		return nil
	}
	out := make(map[string]string)
	for k, v := range a {
		if bv, ok := b[k]; ok && bv == v {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mapsClone(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// GenerateContent rotates members and fails over before first output.
func (g *GroupLLM) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		snap := g.source.Load()
		members := append([]Member(nil), snap.Members...)
		if len(members) == 0 {
			_ = yield(nil, errors.New("modelgroup: no members"))
			return
		}
		ticket := g.registry.NextTicket(snap.WorkspaceID, snap.GroupID)
		start := int(ticket % uint64(len(members)))
		timeout := DefaultFirstOutputTimeout(snap.FirstOutputTimeout)

		ctx, genSpan := modelGroupTracer.Start(ctx, "model_group.generate_content", trace.WithAttributes(
			attribute.String("butter.model_group.group_id", snap.GroupID),
			attribute.String("butter.model_group.group_name", snap.Name),
		))
		defer genSpan.End()

		var records []Attempt
		var summaries []AttemptSummary
		attemptIndex := 0

		for i := 0; i < len(members); i++ {
			if err := ctx.Err(); err != nil {
				g.recorder.RecordGenerationEnd(ctx, GenerationEnd{
					GroupID: snap.GroupID, GroupName: snap.Name,
					Attempts: records, Exhausted: true,
				})
				_ = yield(nil, err)
				return
			}

			member := members[(start+i)%len(members)]
			if member.LLM == nil {
				continue
			}

			started := time.Now()
			hadOutput, attemptErr, terminal, stopped := g.runAttempt(ctx, member, req, stream, timeout, yield)
			duration := time.Since(started)
			if stopped {
				return
			}

			var reason Reason
			var outcome Outcome
			var switchReason Reason

			if attemptErr == nil && hadOutput {
				outcome = OutcomeSuccess
				reason = ReasonSuccess
				rec := g.attemptRecord(snap, attemptIndex, member, duration, outcome, reason, "")
				records = append(records, rec)
				g.recorder.RecordAttempt(ctx, rec)
				g.recorder.RecordGenerationEnd(ctx, GenerationEnd{
					GroupID:         snap.GroupID,
					GroupName:       snap.Name,
					Attempts:        records,
					ServingProvider: member.Provider,
					ServingModel:    member.Model,
				})
				return
			}

			if terminal {
				outcome = OutcomeFailed
				reason, _ = classifyAttemptFailure(attemptErr, nil)
				rec := g.attemptRecord(snap, attemptIndex, member, duration, outcome, reason, "")
				records = append(records, rec)
				g.recorder.RecordAttempt(ctx, rec)
				g.recorder.RecordGenerationEnd(ctx, GenerationEnd{
					GroupID: snap.GroupID, GroupName: snap.Name, Attempts: records, Exhausted: true,
				})
				if attemptErr != nil && !hadOutput {
					if !yield(nil, attemptErr) {
						return
					}
				}
				return
			}

			outcome = OutcomeFailed
			reason, _ = classifyAttemptFailure(attemptErr, nil)
			switchReason = reason
			if reason == ReasonTimeout {
				outcome = OutcomeAbandoned
			}
			rec := g.attemptRecord(snap, attemptIndex, member, duration, outcome, reason, switchReason)
			records = append(records, rec)
			g.recorder.RecordAttempt(ctx, rec)
			summaries = append(summaries, AttemptSummary{
				Provider: member.Provider, Model: member.Model, Reason: reason,
			})
			attemptIndex++
		}

		ex := &ExhaustedError{
			GroupID:   snap.GroupID,
			GroupName: snap.Name,
			Attempts:  summaries,
		}
		g.recorder.RecordGenerationEnd(ctx, GenerationEnd{
			GroupID: snap.GroupID, GroupName: snap.Name, Attempts: records, Exhausted: true,
		})
		_ = yield(nil, ex)
	}
}

func (g *GroupLLM) attemptRecord(snap Snapshot, index int, member Member, duration time.Duration, outcome Outcome, reason, switchReason Reason) Attempt {
	return Attempt{
		GroupID:      snap.GroupID,
		GroupName:    snap.Name,
		Index:        index,
		Provider:     member.Provider,
		Model:        member.Model,
		Duration:     duration,
		Outcome:      outcome,
		Reason:       reason,
		SwitchReason: switchReason,
	}
}

func classifyAttemptFailure(err error, resp *model.LLMResponse) (Reason, FailoverAction) {
	if err != nil {
		return ClassifyError(err)
	}
	return ClassifyLLMResponse(resp)
}

type streamItem struct {
	resp *model.LLMResponse
	err  error
}

func (g *GroupLLM) runAttempt(
	parentCtx context.Context,
	member Member,
	req *model.LLMRequest,
	stream bool,
	firstOutputTimeout time.Duration,
	yield func(*model.LLMResponse, error) bool,
) (hadOutput bool, err error, terminal bool, stopped bool) {
	attemptCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	clone := CloneRequestForMember(req, member.Model)
	items := make(chan streamItem, 8)
	done := make(chan struct{})

	var forwardedOutput atomic.Bool
	var timer *time.Timer
	var timerOnce sync.Once

	stopTimer := func() {
		timerOnce.Do(func() {
			if timer != nil {
				timer.Stop()
			}
		})
	}

	startTimer := func() {
		timerOnce.Do(func() {
			timer = time.AfterFunc(firstOutputTimeout, func() {
				cancel()
			})
		})
	}
	startTimer()

	go func() {
		defer close(done)
		defer close(items)
		seq := member.LLM.GenerateContent(attemptCtx, clone, stream)
		for resp, seqErr := range seq {
			if attemptCtx.Err() != nil && !forwardedOutput.Load() {
				continue
			}
			if seqErr != nil {
				items <- streamItem{resp: resp, err: seqErr}
				return
			}
			items <- streamItem{resp: resp}
		}
	}()

	for {
		select {
		case <-parentCtx.Done():
			stopTimer()
			cancel()
			<-done
			return forwardedOutput.Load(), parentCtx.Err(), true, false
		case item, ok := <-items:
			if !ok {
				stopTimer()
				<-done
				if forwardedOutput.Load() {
					return true, nil, false, false
				}
				if attemptCtx.Err() != nil && parentCtx.Err() == nil {
					return false, errFirstOutputTimeout, false, false
				}
				return false, nil, false, false
			}
			if item.err != nil {
				stopTimer()
				cancel()
				<-done
				if forwardedOutput.Load() {
					if !yield(item.resp, item.err) {
						return true, item.err, true, true
					}
					return true, item.err, true, false
				}
				_, action := ClassifyError(item.err)
				if action == ActionTerminal {
					if !yield(item.resp, item.err) {
						return false, item.err, true, true
					}
					return false, item.err, true, false
				}
				return false, item.err, false, false
			}
			if responseHasOutput(item.resp) {
				forwardedOutput.Store(true)
				stopTimer()
			}
			if !yield(item.resp, nil) {
				stopTimer()
				cancel()
				<-done
				return forwardedOutput.Load(), nil, true, true
			}
			if forwardedOutput.Load() && item.resp != nil {
				if r, action := ClassifyLLMResponse(item.resp); action == ActionTerminal && r != ReasonSuccess {
					stopTimer()
					cancel()
					<-done
					return true, nil, true, false
				}
			}
		}
	}
}

var errFirstOutputTimeout = errors.New("modelgroup: first output timeout")

func responseHasOutput(resp *model.LLMResponse) bool {
	if resp == nil || resp.Content == nil {
		return false
	}
	for _, p := range resp.Content.Parts {
		if p == nil {
			continue
		}
		if p.Text != "" {
			return true
		}
		if p.FunctionCall != nil {
			return true
		}
	}
	return false
}