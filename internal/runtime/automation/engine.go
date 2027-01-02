package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"butterfly.orx.me/core/log"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/netguard"
	"go.orx.me/apps/butter/internal/notify"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	defaultMaxStoredOutputBytes = 4096
	automationAuthorKind        = "system"
	// automationSessionPrefix marks every session coordinate the engine mints
	// for an invoke_agent turn; the resume listeners rely on it to skip
	// ordinary chat traffic (mirrors cron's cronSessionPrefix).
	automationSessionPrefix = "automation:"

	// RunLeaseKeyPrefix scopes the per-automation cross-instance run lock.
	RunLeaseKeyPrefix = "butter:automation:lease:run:"
	// RunLeaseTTL bounds how long a crashed instance blocks one automation.
	// It has to exceed a lease renewal gap, not a whole run — the guard
	// renews at TTL/3 while the run executes.
	RunLeaseTTL = 5 * time.Minute
	// StaleRunAge is how old a RUNNING run must be before reconciliation
	// declares its process dead and fails it. Generously above any sane run
	// duration so a long agent turn on another instance is never clobbered.
	StaleRunAge = 24 * time.Hour

	// placePatience is how long a step that invokes an agent waits while the
	// workspace has as many runs at the same time as it may. Automations often
	// fire at the same moment, and nobody is there to try again.
	placePatience = 10 * time.Minute
)

// RunGuard serializes runs of one automation across instances so the SKIP and
// QUEUE concurrency policies hold fleet-wide, not just per process. Acquire
// returns ok=false while another instance holds the key; the returned context
// is cancelled if the lease is lost mid-run. redislease.Guard satisfies this.
type RunGuard interface {
	Acquire(ctx context.Context, key string) (context.Context, func(), bool, error)
}

// Session coordinates for an invoke_agent turn are deterministic from the
// automation name, workspace, and run ID, so invokeAgent (which runs the turn)
// and waitForInput / the resume path all derive the same values.
func automationSessionAppName(name string) string       { return automationSessionPrefix + name }
func automationSessionUserID(workspaceID string) string { return automationSessionPrefix + workspaceID }
func automationSessionID(runID string) string           { return automationSessionPrefix + runID }

var ErrAutomationDisabled = errors.New("automation disabled")

// runGuardRetryInterval paces QUEUE-policy waits on the cross-instance lock.
// There is no fairness guarantee across instances, only exclusion. A var so
// tests can shrink the wait.
var runGuardRetryInterval = 2 * time.Second

type runnerService interface {
	ResolveAgentRef(workspaceID, agentID string) (string, bool)
	RunTurnSSE(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent runner.EventCallback, onCompaction runner.CompactionCallback) (*runner.TurnResult, error)
}

type notifySender interface {
	Send(ctx context.Context, workspaceID string, target *agentsv1.NotifyTarget, msg notify.Message) error
}

type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// sessionDeleter is the slice of the ADK session.Service the engine needs to
// delete a run's per-run session once its execution is terminal, so paused
// sessions do not accumulate (mirrors cron's cleanup, #134). Optional.
type sessionDeleter interface {
	Delete(ctx context.Context, req *session.DeleteRequest) error
}

type EngineOptions struct {
	Runner          runnerService
	NotifyGroupRepo configrepo.NotifyGroupRepository
	Notifier        notifySender
	HTTPClient      httpDoer
	// SessionService, if set, deletes a run's session when the run reaches a
	// terminal state via the resume path.
	SessionService sessionDeleter
	// RunGuard, if set, extends the SKIP/QUEUE/REPLACE concurrency policies
	// across instances. REPLACE cannot cancel a run on another instance, so
	// cross-instance it degrades to QUEUE. nil keeps the process-local gate.
	RunGuard RunGuard
	// Admission is the Gate that Runner asks. The engine asks it first, as only
	// the engine waits for a place. nil leaves it to Runner, which does not wait.
	Admission *admission.Gate
	// Context is the base context for resume-path work driven by listeners
	// (which carry no context of their own) and for background execution of
	// RunNowAsync. Defaults to context.Background().
	Context context.Context
}

// Engine executes automation definitions and records run/step state.
type Engine struct {
	defRepo  DefinitionRepo
	runRepo  RunRepo
	stepRepo StepRunRepo

	runner          runnerService
	notifyGroupRepo configrepo.NotifyGroupRepository
	notifier        notifySender
	telegram        notify.TelegramDelivery
	httpClient      httpDoer
	sessionSvc      sessionDeleter
	guard           RunGuard
	gate            *admission.Gate
	baseCtx         context.Context

	mu      sync.Mutex
	running map[string]*runningAutomation
}

type runningAutomation struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// SetTelegramDelivery wires the unified Telegram sender so notify-group steps
// can reach Telegram Destinations. Without it, Telegram targets fail
// explicitly rather than being skipped.
func (e *Engine) SetTelegramDelivery(delivery notify.TelegramDelivery) {
	e.telegram = delivery
	if sender, ok := e.notifier.(*notify.Sender); ok {
		sender.SetTelegramDelivery(delivery)
	}
}

// SetBarkDelivery wires the unified Bark sender so notify-group steps and
// deliveries can reach Bark Destinations. Without it, Bark targets fail
// explicitly rather than being skipped.
func (e *Engine) SetBarkDelivery(delivery notify.BarkDelivery) {
	if sender, ok := e.notifier.(*notify.Sender); ok {
		sender.SetBarkDelivery(delivery)
	}
}

func NewEngine(defRepo DefinitionRepo, runRepo RunRepo, stepRepo StepRunRepo, opts EngineOptions) *Engine {
	notifier := opts.Notifier
	if notifier == nil {
		notifier = notify.NewSender(nil)
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = netguard.Client(notify.DefaultHTTPTimeout)
	}
	baseCtx := opts.Context
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	return &Engine{
		defRepo:         defRepo,
		runRepo:         runRepo,
		stepRepo:        stepRepo,
		runner:          opts.Runner,
		notifyGroupRepo: opts.NotifyGroupRepo,
		notifier:        notifier,
		httpClient:      httpClient,
		sessionSvc:      opts.SessionService,
		guard:           opts.RunGuard,
		gate:            opts.Admission,
		baseCtx:         baseCtx,
		running:         make(map[string]*runningAutomation),
	}
}

// RunNow loads a workspace-scoped automation by name and executes it with a
// manual trigger, synchronously. Kept for callers that need the terminal run
// (tests, future synchronous triggers); the RPC layer uses RunNowAsync.
func (e *Engine) RunNow(ctx context.Context, workspaceID, name, triggerPayloadJSON string) (*agentsv1.AutomationRun, error) {
	a, err := e.loadEnabled(ctx, workspaceID, name)
	if err != nil {
		return nil, err
	}
	return e.Execute(ctx, a, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, triggerPayloadJSON)
}

// RunNowAsync accepts a manual run and executes it in the background on the
// engine's base context. The returned run is the accepted RUNNING record;
// callers observe progress through the run APIs. Detaching from the request
// context is the point: a client disconnect must not cancel a run mid-flight,
// and a long agent turn must not hold the HTTP request open.
func (e *Engine) RunNowAsync(ctx context.Context, workspaceID, name, triggerPayloadJSON string) (*agentsv1.AutomationRun, error) {
	a, err := e.loadEnabled(ctx, workspaceID, name)
	if err != nil {
		return nil, err
	}
	if err := e.checkExecutable(a); err != nil {
		return nil, err
	}
	if e.startsWithAgent(a, triggerPayloadJSON) {
		if err := e.gate.CheckDay(ctx, a.GetWorkspaceId()); err != nil {
			return nil, err
		}
	}
	run := e.newRun(a, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, triggerPayloadJSON)
	// Save on the request context so an acceptance failure surfaces to the
	// caller instead of into a log.
	if err := e.runRepo.Save(ctx, run); err != nil {
		return nil, err
	}
	accepted := proto.Clone(run).(*agentsv1.AutomationRun)
	go e.executeManaged(e.baseCtx, a, run, triggerPayloadJSON)
	return accepted, nil
}

// startsWithAgent reports whether a manual run would do nothing before it invokes an
// agent. Without one left in 24 hours such a run can only fail, so it is refused. One
// that does something else first, or nothing, as its conditions do not hold, can run.
func (e *Engine) startsWithAgent(a *agentsv1.Automation, triggerPayloadJSON string) bool {
	if len(a.GetSteps()) == 0 || a.GetSteps()[0].GetType() != agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT {
		return false
	}
	payload, err := parseJSONPayload(triggerPayloadJSON)
	if err != nil {
		return false
	}
	state := newExecutionState(a, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL, payload)
	skipped, _, err := conditionsSkipped(a.GetConditions(), state.roots)
	return err == nil && !skipped
}

func (e *Engine) loadEnabled(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error) {
	if e == nil || e.defRepo == nil {
		return nil, errors.New("automation engine definition repo is not configured")
	}
	a, err := e.defRepo.Get(ctx, workspaceID, name)
	if err != nil {
		return nil, err
	}
	if !a.GetEnabled() {
		return nil, ErrAutomationDisabled
	}
	return a, nil
}

func (e *Engine) checkExecutable(a *agentsv1.Automation) error {
	if e == nil || e.runRepo == nil || e.stepRepo == nil {
		return errors.New("automation engine repositories are not configured")
	}
	if a == nil {
		return errors.New("automation is required")
	}
	return nil
}

// Execute runs the provided automation definition synchronously. It is used
// by scheduled fires and RunNow; RunNowAsync shares everything after the run
// record is accepted.
func (e *Engine) Execute(ctx context.Context, a *agentsv1.Automation, triggerType agentsv1.AutomationTriggerType, triggerPayloadJSON string) (*agentsv1.AutomationRun, error) {
	if err := e.checkExecutable(a); err != nil {
		return nil, err
	}
	if triggerType == agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_UNSPECIFIED {
		triggerType = a.GetTrigger().GetType()
	}
	if triggerType == agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_UNSPECIFIED {
		triggerType = agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL
	}
	run := e.newRun(a, triggerType, triggerPayloadJSON)
	if err := e.runRepo.Save(ctx, run); err != nil {
		return nil, err
	}
	return e.executeManaged(ctx, a, run, triggerPayloadJSON), nil
}

// newRun builds the accepted RUNNING record. Acceptance and execution are
// separate so RunNowAsync can persist the record before detaching.
func (e *Engine) newRun(a *agentsv1.Automation, triggerType agentsv1.AutomationTriggerType, triggerPayloadJSON string) *agentsv1.AutomationRun {
	triggerPreview, _ := truncateUTF8(triggerPayloadJSON, effectiveMaxOutputBytes(a.GetPolicy()))
	if triggerPreview == "" {
		triggerPreview = "{}"
	}
	return &agentsv1.AutomationRun{
		Id:                 uuid.NewString(),
		AutomationName:     a.GetName(),
		TriggerType:        triggerType,
		Status:             agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING,
		TriggerPayloadJson: triggerPreview,
		StartedAt:          timestamppb.New(time.Now().UTC()),
		WorkspaceId:        a.GetWorkspaceId(),
	}
}

// executeManaged applies the concurrency policy and executes the accepted run
// to a terminal (or WAITING_INPUT) state. It never returns an error: every
// outcome, including a policy skip, is recorded on the run itself.
func (e *Engine) executeManaged(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, payload string) *agentsv1.AutomationRun {
	run = e.executeByPolicy(ctx, a, run, payload)
	// A run that paused for input is delivered too: the question must reach
	// someone. A run that finishes later is delivered by the resume path.
	e.deliver(ctx, a, run)
	return run
}

func (e *Engine) executeByPolicy(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, payload string) *agentsv1.AutomationRun {
	switch effectiveAutomationConcurrency(a.GetPolicy()) {
	case agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_ALLOW:
		return e.executeRun(ctx, a, run, payload)
	case agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_SKIP,
		agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_UNSPECIFIED:
		return e.executeWithConcurrency(ctx, a, run, payload, false, false)
	case agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_QUEUE:
		return e.executeWithConcurrency(ctx, a, run, payload, true, false)
	case agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_REPLACE:
		return e.executeWithConcurrency(ctx, a, run, payload, true, true)
	default:
		return e.finishRun(ctx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED,
			fmt.Sprintf("unsupported automation concurrency policy %s", a.GetPolicy().GetConcurrency()))
	}
}

func (e *Engine) executeWithConcurrency(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, payload string, wait, replace bool) *agentsv1.AutomationRun {
	key := automationID(a.GetWorkspaceId(), a.GetName())
	for {
		e.mu.Lock()
		active := e.running[key]
		if active == nil {
			runCtx, cancel := context.WithCancel(ctx)
			current := &runningAutomation{cancel: cancel, done: make(chan struct{})}
			e.running[key] = current
			e.mu.Unlock()

			defer func() {
				cancel()
				e.mu.Lock()
				if e.running[key] == current {
					delete(e.running, key)
				}
				e.mu.Unlock()
				close(current.done)
			}()
			// The local slot is won; now win the fleet. REPLACE cannot reach a
			// run on another instance, so cross-instance it waits like QUEUE.
			guardCtx, release, ok, err := e.acquireRunGuard(runCtx, key, wait)
			if err != nil {
				// Fail closed: proceeding without the lock is exactly the
				// double-run the policy exists to prevent.
				return e.finishRun(runCtx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED,
					fmt.Sprintf("acquire cross-instance run lock: %v", err))
			}
			if !ok {
				reason := "previous execution still running on another instance"
				if runCtx.Err() != nil {
					reason = "execution context ended before automation could start"
				}
				return e.finishRun(context.WithoutCancel(runCtx), run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED, reason)
			}
			defer release()
			return e.executeRun(guardCtx, a, run, payload)
		}

		if !wait {
			e.mu.Unlock()
			return e.finishRun(ctx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED, "previous execution still running")
		}
		if replace {
			active.cancel()
		}
		done := active.done
		e.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return e.finishRun(context.WithoutCancel(ctx), run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED, "execution context ended before automation could start")
		}
	}
}

// acquireRunGuard takes the automation's cross-instance lock. wait=false
// reports a held lock as ok=false immediately (SKIP); wait=true polls until
// the lock frees or ctx ends (QUEUE and cross-instance REPLACE).
func (e *Engine) acquireRunGuard(ctx context.Context, key string, wait bool) (context.Context, func(), bool, error) {
	if e.guard == nil {
		return ctx, func() {}, true, nil
	}
	leaseKey := RunLeaseKeyPrefix + key
	for {
		leaseCtx, release, ok, err := e.guard.Acquire(ctx, leaseKey)
		if err != nil || ok {
			return leaseCtx, release, ok, err
		}
		if !wait {
			return ctx, func() {}, false, nil
		}
		select {
		case <-ctx.Done():
			return ctx, func() {}, false, nil
		case <-time.After(runGuardRetryInterval):
		}
	}
}

// ReconcileStaleRuns fails RUNNING runs older than StaleRunAge: their process
// exited without finalizing them (crash or kill), and nothing else ever will.
// Safe to call from any instance — a legitimately running run is younger than
// the threshold, and re-finalizing an already-failed run is idempotent.
func (e *Engine) ReconcileStaleRuns(ctx context.Context) (int, error) {
	if e == nil || e.runRepo == nil {
		return 0, errors.New("automation engine repositories are not configured")
	}
	stale, err := e.runRepo.ListStaleRunning(ctx, time.Now().UTC().Add(-StaleRunAge))
	if err != nil {
		return 0, err
	}
	for _, run := range stale {
		e.finishRun(ctx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED,
			"interrupted: the process executing this run exited before it finished")
	}
	return len(stale), nil
}

func (e *Engine) executeRun(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, triggerPayloadJSON string) *agentsv1.AutomationRun {
	payload, err := parseJSONPayload(triggerPayloadJSON)
	if err != nil {
		return e.finishRun(ctx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED, fmt.Sprintf("invalid trigger payload: %v", err))
	}
	state := newExecutionState(a, run.GetTriggerType(), payload)
	if timeout := a.GetPolicy().GetTimeout().AsDuration(); timeout > 0 {
		state.deadline = time.Now().Add(timeout)
	}
	if skipped, reason, err := conditionsSkipped(a.GetConditions(), state.roots); err != nil {
		return e.finishRun(ctx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED, err.Error())
	} else if skipped {
		return e.finishRun(ctx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED, reason)
	}

	for i, step := range a.GetSteps() {
		if err := state.ended(ctx); err != nil {
			return e.finishRun(ctx, run, runStatusFromErr(err), err.Error())
		}
		stepRun, output, pending, err := e.executeStep(ctx, a, run, step, int32(i+1), state)
		if err != nil {
			status := agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED
			if stepRun.GetStatus() == agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_CANCELLED {
				status = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_CANCELLED
			}
			return e.finishRun(ctx, run, status, err.Error())
		}
		if len(pending) > 0 {
			// The invoked Workflow Agent paused on a Human Input node (ADR-0003).
			// The run is not finished: it waits for a human reply on its session
			// coordinates. Later steps do not run until a reply resumes the
			// workflow and HandleTurn finalizes the run (Option A).
			agentName, agentID := e.resolveWaitAgent(a, step.GetInvokeAgent())
			return e.waitForInput(ctx, a, run, agentName, agentID, pending)
		}
		state.recordStepOutput(step.GetName(), output)
	}

	return e.finishRun(ctx, run, agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED, "")
}

// waitForInput records a run paused on a Human Input node: WAITING_INPUT with
// the session coordinates a reply must address. finished_at stays unset — the
// run is not terminal — until a reply resumes it (HandleTurn) or the session is
// deleted (HandleSessionDeleted). The question is delivered through the
// automation's delivery target (executeManaged) and stays on the paused step's
// recorded output.
func (e *Engine) waitForInput(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, agentName, agentID string, pending []runner.PendingInput) *agentsv1.AutomationRun {
	run.Status = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT
	run.FinishedAt = nil
	run.DurationMs = 0
	run.Error = ""
	run.AgentName = agentName
	run.AgentId = agentID
	run.SessionAppName = automationSessionAppName(a.GetName())
	run.SessionUserId = automationSessionUserID(a.GetWorkspaceId())
	run.SessionId = automationSessionID(run.GetId())
	_ = e.runRepo.Save(context.WithoutCancel(ctx), run)
	log.FromContext(ctx).Info("automation run waiting for human input",
		"automation", a.GetName(),
		"workspace_id", a.GetWorkspaceId(),
		"run_id", run.GetId(),
		"agent", agentName,
		"pending_interrupts", len(pending),
	)
	return run
}

// HandleTurn observes the outcome of every agent turn (registered as a runner
// turn listener). It closes the resume loop: a human answers a paused
// automation workflow by messaging its per-run session — through ReplySession
// or any other entry point — and when a turn on that session ends with no
// pending Interrupt, the session's WAITING_INPUT run reaches SUCCEEDED with the
// resumed output. Mirrors cron's HandleTurn (ADR-0003).
//
// The initial pausing turn is invisible here: it is still Interrupted (early
// return), and it fires before waitForInput persists the WAITING_INPUT record.
func (e *Engine) HandleTurn(ctxInfo *agentsv1.ContextInfo, turn *runner.TurnResult, runErr error) {
	if ctxInfo == nil || turn == nil || runErr != nil || turn.Interrupted() {
		return
	}
	e.finalizeWaitingBySession(ctxInfo.GetWorkspaceId(), ctxInfo.GetChannelName(), ctxInfo.GetUserId(), ctxInfo.GetSessionId(),
		"completed by session reply", true,
		func(run *agentsv1.AutomationRun) {
			run.Status = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED
			e.recordResumedOutput(run, turn.Output)
		})
}

// HandleSessionDeleted observes session deletions (registered as a session
// delete listener on the SessionService RPC). Deleting a paused session is the
// documented way to abandon its workflow (ADR-0002), so the session's
// WAITING_INPUT run transitions to CANCELLED — otherwise it waits forever on a
// session that no longer exists (mirrors cron's HandleSessionDeleted, #132).
func (e *Engine) HandleSessionDeleted(workspaceID, appName, userID, sessionID string) {
	// cleanupSession=false: the session was already deleted; nothing to clean.
	e.finalizeWaitingBySession(workspaceID, appName, userID, sessionID,
		"cancelled by session deletion", false,
		func(run *agentsv1.AutomationRun) {
			run.Status = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_CANCELLED
			run.Error = "session deleted before a human answered"
		})
}

// finalizeWaitingBySession closes every WAITING_INPUT run recorded for the
// session coordinates: finalize sets the terminal state, then the record is
// persisted. action names the transition in logs; cleanupSession deletes the
// now-terminal run's session — pass false when the session is already gone.
func (e *Engine) finalizeWaitingBySession(workspaceID, appName, userID, sessionID, action string, cleanupSession bool, finalize func(run *agentsv1.AutomationRun)) {
	// Automation sessions are the only ones that can carry waiting runs; skip
	// the repo lookup for ordinary chat traffic.
	if !strings.HasPrefix(sessionID, automationSessionPrefix) {
		return
	}
	ctx := e.baseCtx
	logger := log.FromContext(ctx)
	waiting, err := e.runRepo.ListWaitingBySession(ctx, appName, userID, sessionID)
	if err != nil {
		logger.Error("failed to look up waiting automation runs", "session_id", sessionID, "err", err)
		return
	}
	now := time.Now().UTC()
	for _, run := range waiting {
		if run.GetWorkspaceId() != workspaceID {
			continue // another workspace has a session of this ID
		}
		finalize(run)
		run.FinishedAt = timestamppb.New(now)
		run.DurationMs = now.Sub(run.GetStartedAt().AsTime()).Milliseconds()
		if saveErr := e.runRepo.Save(ctx, run); saveErr != nil {
			logger.Error("failed to finalize waiting automation run",
				"automation", run.GetAutomationName(),
				"workspace_id", run.GetWorkspaceId(),
				"run_id", run.GetId(),
				"err", saveErr,
			)
			continue
		}
		logger.Info("waiting automation run "+action,
			"automation", run.GetAutomationName(),
			"workspace_id", run.GetWorkspaceId(),
			"run_id", run.GetId(),
			"duration_ms", run.GetDurationMs(),
		)
		if a, err := e.defRepo.Get(ctx, run.GetWorkspaceId(), run.GetAutomationName()); err == nil {
			e.deliver(ctx, a, run)
		}
		if cleanupSession {
			e.cleanupSession(run.GetWorkspaceId(), run.GetSessionAppName(), run.GetSessionUserId(), run.GetSessionId())
		}
	}
}

// recordResumedOutput writes the workflow's post-answer output onto the run's
// paused step — the highest-order step run, which is the invoke_agent step that
// waited. Automations store output on step runs (the run has no output field),
// so this is where the "real output" of a resumed run becomes observable.
func (e *Engine) recordResumedOutput(run *agentsv1.AutomationRun, output string) {
	if e.stepRepo == nil || strings.TrimSpace(output) == "" {
		return
	}
	steps, err := e.stepRepo.ListByRun(e.baseCtx, run.GetWorkspaceId(), run.GetId())
	if err != nil || len(steps) == 0 {
		return
	}
	paused := steps[len(steps)-1]
	paused.OutputJson = marshalJSON(map[string]any{"response": output})
	paused.Truncated = false
	if err := e.stepRepo.Save(e.baseCtx, paused); err != nil {
		log.FromContext(e.baseCtx).Warn("failed to record resumed automation step output",
			"run_id", run.GetId(), "step", paused.GetStepName(), "err", err)
	}
}

// cleanupSession deletes a terminal run's per-run session. Failures only log —
// a leftover session is debris, not an error the run should surface.
func (e *Engine) cleanupSession(workspaceID, appName, userID, sessionID string) {
	if e.sessionSvc == nil {
		return
	}
	if err := e.sessionSvc.Delete(workspace.WithID(e.baseCtx, workspaceID), &session.DeleteRequest{
		AppName:   appName,
		UserID:    userID,
		SessionID: sessionID,
	}); err != nil {
		log.FromContext(e.baseCtx).Warn("failed to delete finished automation session",
			"app_name", appName, "session_id", sessionID, "err", err)
	}
}

func (e *Engine) finishRun(ctx context.Context, run *agentsv1.AutomationRun, status agentsv1.AutomationRunStatus, errText string) *agentsv1.AutomationRun {
	finished := time.Now().UTC()
	run.Status = status
	run.FinishedAt = timestamppb.New(finished)
	run.DurationMs = finished.Sub(run.GetStartedAt().AsTime()).Milliseconds()
	run.Error = errText
	_ = e.runRepo.Save(context.WithoutCancel(ctx), run)
	return run
}

func (e *Engine) executeStep(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, step *agentsv1.AutomationStep, order int32, state *executionState) (*agentsv1.AutomationStepRun, string, []runner.PendingInput, error) {
	policy := effectiveStepPolicy(a.GetPolicy(), step.GetPolicy())
	inputJSON := stepInputJSON(step)
	inputPreview, _ := truncateUTF8(inputJSON, effectiveMaxOutputBytes(policy))
	now := time.Now().UTC()
	stepRun := &agentsv1.AutomationStepRun{
		Id:             uuid.NewString(),
		RunId:          run.GetId(),
		AutomationName: a.GetName(),
		StepName:       step.GetName(),
		StepType:       step.GetType(),
		Status:         agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_RUNNING,
		InputJson:      inputPreview,
		StartedAt:      timestamppb.New(now),
		Order:          order,
		WorkspaceId:    a.GetWorkspaceId(),
	}
	if err := e.stepRepo.Save(ctx, stepRun); err != nil {
		return nil, "", nil, err
	}

	output, invocationID, pending, attempts, err := e.executeStepWithRetry(ctx, a, run, step, policy, state)
	finished := time.Now().UTC()
	stepRun.AttemptCount = attempts
	stepRun.FinishedAt = timestamppb.New(finished)
	stepRun.DurationMs = finished.Sub(stepRun.GetStartedAt().AsTime()).Milliseconds()
	stepRun.InvocationId = invocationID
	stepRun.OutputJson, stepRun.Truncated = truncateOutputJSON(output, effectiveMaxOutputBytes(policy))
	if err != nil {
		stepRun.Status = stepStatusFromErr(err)
		stepRun.Error = err.Error()
	} else {
		// A step that paused on a Human Input node still ran its turn without
		// error and produced the node's question as output — it is SUCCEEDED;
		// the run (not the step) carries the WAITING_INPUT signal via pending.
		stepRun.Status = agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_SUCCEEDED
	}
	if saveErr := e.stepRepo.Save(context.WithoutCancel(ctx), stepRun); saveErr != nil && err == nil {
		return stepRun, output, pending, saveErr
	}
	return stepRun, output, pending, err
}

func (e *Engine) executeStepWithRetry(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, step *agentsv1.AutomationStep, policy *agentsv1.AutomationPolicy, state *executionState) (string, string, []runner.PendingInput, int32, error) {
	totalAttempts := int32(1)
	if retry := policy.GetRetry(); retry != nil && retry.GetMaxAttempts() > 0 {
		totalAttempts += retry.GetMaxAttempts()
	}

	var output, invocationID string
	for attempt := int32(1); ; attempt++ {
		place, err := e.waitForPlace(ctx, a, step, state)
		if err != nil {
			// The retries are for what fails by chance, and not for a limit.
			return output, invocationID, nil, attempt - 1, err
		}
		var pending []runner.PendingInput
		output, invocationID, pending, err = e.attemptStep(ctx, a, run, step, policy.GetTimeout().AsDuration(), place, state)
		if err == nil {
			return output, invocationID, pending, attempt, nil
		}
		if ended := state.ended(ctx); ended != nil {
			return output, invocationID, nil, attempt, ended
		}
		if attempt == totalAttempts {
			return output, invocationID, nil, attempt, err
		}
		if err := state.sleep(ctx, policy.GetRetry().GetBackoff().AsDuration()); err != nil {
			return output, invocationID, nil, attempt, err
		}
	}
}

// waitForPlace gets an attempt to invoke an agent its place among the runs of the
// workspace (ADR-0024). Other steps need none. The time this takes does not count
// for the timeout of the run.
func (e *Engine) waitForPlace(ctx context.Context, a *agentsv1.Automation, step *agentsv1.AutomationStep, state *executionState) (*admission.Turn, error) {
	if e.gate == nil || step.GetType() != agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT {
		return nil, nil
	}
	start := time.Now()
	place, err := e.gate.Wait(ctx, a.GetWorkspaceId(), nil, placePatience)
	if quota.Exceeded(err, agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS) {
		return nil, fmt.Errorf("waited %v for other runs to end: %w", placePatience, err)
	}
	if !state.deadline.IsZero() {
		state.deadline = state.deadline.Add(time.Since(start))
	}
	return place, err
}

// attemptStep executes a step once, within its timeout and that of the run, and
// gives the place back.
func (e *Engine) attemptStep(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, step *agentsv1.AutomationStep, timeout time.Duration, place *admission.Turn, state *executionState) (string, string, []runner.PendingInput, error) {
	defer place.Release()
	ctx, cancel := state.within(admission.With(ctx, place))
	defer cancel()
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return e.executeStepAction(ctx, a, run, step, state)
}

func (e *Engine) executeStepAction(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, step *agentsv1.AutomationStep, state *executionState) (string, string, []runner.PendingInput, error) {
	step, err := renderStepTemplates(step, state)
	if err != nil {
		return "", "", nil, fmt.Errorf("render step %q: %w", step.GetName(), err)
	}
	switch step.GetType() {
	case agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT:
		return e.invokeAgent(ctx, a, run, step.GetInvokeAgent())
	case agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK:
		out, err := e.callWebhook(ctx, step.GetCallWebhook())
		return out, "", nil, err
	case agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP:
		out, err := e.sendNotifyGroup(ctx, a.GetWorkspaceId(), step.GetSendNotifyGroup())
		return out, "", nil, err
	default:
		return "", "", nil, fmt.Errorf("unsupported automation step type %s", step.GetType())
	}
}

// resolveWaitAgent derives the (runtime name, agent_id) pair a paused run
// records so a human reply addresses the right agent. Falls back to the
// step's agent_id when resolution misses — the run already paused, so the
// record must still carry the reference.
func (e *Engine) resolveWaitAgent(a *agentsv1.Automation, step *agentsv1.AutomationInvokeAgentStep) (string, string) {
	name, ok := e.runner.ResolveAgentRef(a.GetWorkspaceId(), step.GetAgentId())
	if !ok {
		return "", step.GetAgentId()
	}
	return name, step.GetAgentId()
}

func (e *Engine) invokeAgent(ctx context.Context, a *agentsv1.Automation, run *agentsv1.AutomationRun, step *agentsv1.AutomationInvokeAgentStep) (string, string, []runner.PendingInput, error) {
	if e.runner == nil {
		return "", "", nil, errors.New("runner service is not configured")
	}
	if step.GetAgentId() == "" {
		return "", "", nil, errors.New("invoke_agent.agent_id is required")
	}
	agentName, ok := e.runner.ResolveAgentRef(a.GetWorkspaceId(), step.GetAgentId())
	if !ok {
		return "", "", nil, fmt.Errorf("agent %q not found in workspace %q", step.GetAgentId(), a.GetWorkspaceId())
	}
	input := step.GetInput()
	if input == "" {
		input = "execute"
	}
	invocationID := uuid.NewString()
	ctxInfo := &agentsv1.ContextInfo{
		Uuid:        invocationID,
		ChannelName: automationSessionAppName(a.GetName()),
		SessionId:   automationSessionID(run.GetId()),
		UserId:      automationSessionUserID(a.GetWorkspaceId()),
		Source:      agentsv1.ContextSource_CONTEXT_SOURCE_API,
		ChannelType: "automation",
		ChatType:    agentsv1.ChatType_CHAT_TYPE_PRIVATE,
		WorkspaceId: a.GetWorkspaceId(),
	}
	turn, err := e.runner.RunTurnSSE(ctx, agentName, []*genai.Part{genai.NewPartFromText(input)}, step.GetModelOverride(), ctxInfo, nil, nil)
	if turn == nil {
		turn = &runner.TurnResult{}
	}
	out := marshalJSON(map[string]any{"invocation_id": invocationID, "response": turn.Output})
	if err != nil {
		return out, invocationID, nil, err
	}
	return out, invocationID, turn.Pending, nil
}

func (e *Engine) callWebhook(ctx context.Context, step *agentsv1.AutomationCallWebhookStep) (string, error) {
	if e.httpClient == nil {
		return "", errors.New("http client is not configured")
	}
	if step.GetUrl() == "" {
		return "", errors.New("call_webhook.url is required")
	}
	method := strings.ToUpper(strings.TrimSpace(step.GetMethod()))
	if method == "" {
		method = http.MethodPost
	}
	body := []byte("{}")
	if strings.TrimSpace(step.GetPayloadJson()) != "" {
		if !json.Valid([]byte(step.GetPayloadJson())) {
			return "", errors.New("call_webhook.payload_json must be valid JSON")
		}
		body = []byte(step.GetPayloadJson())
	}
	req, err := http.NewRequestWithContext(ctx, method, step.GetUrl(), bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range step.GetHeaders() {
		req.Header.Set(k, v)
	}
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return marshalJSON(map[string]any{"error": err.Error()}), fmt.Errorf("call webhook: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	out := marshalJSON(map[string]any{
		"status_code": resp.StatusCode,
		"body":        string(respBody),
	})
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	return out, nil
}

func (e *Engine) sendNotifyGroup(ctx context.Context, workspaceID string, step *agentsv1.AutomationSendNotifyGroupStep) (string, error) {
	if e.notifyGroupRepo == nil || e.notifier == nil {
		return "", errors.New("notify group repository or sender is not configured")
	}
	if step.GetNotifyGroupName() == "" {
		return "", errors.New("send_notify_group.notify_group_name is required")
	}
	group, err := e.notifyGroupRepo.GetNotifyGroup(ctx, workspaceID, step.GetNotifyGroupName())
	if err != nil {
		return "", fmt.Errorf("load notify group %q: %w", step.GetNotifyGroupName(), err)
	}
	if !group.GetEnabled() {
		return marshalJSON(map[string]any{"notify_group": group.GetName(), "delivered": 0}), nil
	}
	delivered := 0
	var errs []string
	msg := notify.Message{Title: step.GetTitle(), Text: step.GetMessage()}
	for _, target := range group.GetTargets() {
		if target == nil || !target.GetEnabled() {
			continue
		}
		if err := e.notifier.Send(ctx, group.GetWorkspaceId(), target, msg); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", target.GetName(), err))
			continue
		}
		delivered++
	}
	out := marshalJSON(map[string]any{
		"notify_group": group.GetName(),
		"delivered":    delivered,
		"errors":       errs,
	})
	if len(errs) > 0 && delivered == 0 {
		return out, errors.New(strings.Join(errs, "; "))
	}
	return out, nil
}

type executionState struct {
	roots map[string]any
	steps map[string]any
	// deadline is when the timeout of the run is over, zero without one. It is
	// not in the context since it moves while a step waits for a place.
	deadline time.Time
}

// within bounds ctx by the timeout of the run.
func (s *executionState) within(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.deadline.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, s.deadline)
}

// ended returns why the run cannot go on, if it was stopped or its timeout is over.
func (s *executionState) ended(ctx context.Context) error {
	ctx, cancel := s.within(ctx)
	defer cancel()
	return ctx.Err()
}

// sleep waits for d. If the run ends before, it returns why.
func (s *executionState) sleep(ctx context.Context, d time.Duration) error {
	ctx, cancel := s.within(ctx)
	defer cancel()
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
	return ctx.Err()
}

func newExecutionState(a *agentsv1.Automation, triggerType agentsv1.AutomationTriggerType, payload any) *executionState {
	steps := make(map[string]any)
	roots := map[string]any{
		"payload": payload,
		"context": map[string]any{
			"automation_name": a.GetName(),
			"workspace_id":    a.GetWorkspaceId(),
			"trigger_type":    triggerType.String(),
			"steps":           steps,
		},
		"steps": steps,
	}
	return &executionState{roots: roots, steps: steps}
}

func (s *executionState) recordStepOutput(name, output string) {
	if s == nil || name == "" {
		return
	}
	var parsed any
	if strings.TrimSpace(output) != "" && json.Unmarshal([]byte(output), &parsed) == nil {
		s.steps[name] = parsed
		return
	}
	s.steps[name] = output
}

func conditionsSkipped(conditions []*agentsv1.AutomationCondition, roots map[string]any) (bool, string, error) {
	for _, cond := range conditions {
		ok, err := conditionMatches(cond, roots)
		if err != nil {
			return false, "", err
		}
		if !ok {
			return true, fmt.Sprintf("condition %q did not match", cond.GetSelector()), nil
		}
	}
	return false, "", nil
}

func conditionMatches(cond *agentsv1.AutomationCondition, roots map[string]any) (bool, error) {
	value, exists := selectValue(roots, cond.GetSelector())
	actual := valueToString(value)
	switch cond.GetOperator() {
	case agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_EQUALS:
		return exists && actual == cond.GetValue(), nil
	case agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_NOT_EQUALS:
		return !exists || actual != cond.GetValue(), nil
	case agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_CONTAINS:
		return exists && strings.Contains(actual, cond.GetValue()), nil
	case agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_REGEX_MATCH:
		if !exists {
			return false, nil
		}
		return regexp.MatchString(cond.GetValue(), actual)
	case agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_EXISTS:
		return exists, nil
	case agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_NOT_EXISTS:
		return !exists, nil
	default:
		return false, fmt.Errorf("unsupported automation condition operator %s", cond.GetOperator())
	}
}

func selectValue(root any, selector string) (any, bool) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return nil, false
	}
	current := root
	for _, part := range strings.Split(selector, ".") {
		if part == "" {
			return nil, false
		}
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[part]
			if !ok {
				return nil, false
			}
			current = next
		default:
			return nil, false
		}
	}
	return current, true
}

func valueToString(v any) string {
	switch typed := v.(type) {
	case nil:
		return ""
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(typed)
	}
}

func parseJSONPayload(raw string) (any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func stepInputJSON(step *agentsv1.AutomationStep) string {
	if step == nil {
		return "{}"
	}
	b, err := protojson.Marshal(step)
	if err != nil {
		return marshalJSON(map[string]any{"name": step.GetName(), "type": step.GetType().String()})
	}
	return string(b)
}

func marshalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func effectiveAutomationConcurrency(policy *agentsv1.AutomationPolicy) agentsv1.AutomationConcurrencyPolicy {
	if policy == nil || policy.GetConcurrency() == agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_UNSPECIFIED {
		return agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_ALLOW
	}
	return policy.GetConcurrency()
}

func effectiveStepPolicy(base, override *agentsv1.AutomationPolicy) *agentsv1.AutomationPolicy {
	out := &agentsv1.AutomationPolicy{}
	if base != nil {
		out.Timeout = base.GetTimeout()
		out.Retry = base.GetRetry()
		out.Concurrency = base.GetConcurrency()
		out.MaxOutputBytes = base.GetMaxOutputBytes()
	}
	if override != nil {
		if override.GetTimeout() != nil {
			out.Timeout = override.GetTimeout()
		}
		if override.GetRetry() != nil {
			out.Retry = override.GetRetry()
		}
		if override.GetMaxOutputBytes() > 0 {
			out.MaxOutputBytes = override.GetMaxOutputBytes()
		}
	}
	if out.Timeout != nil && out.Timeout.AsDuration() < 0 {
		out.Timeout = durationpb.New(0)
	}
	return out
}

func effectiveMaxOutputBytes(policy *agentsv1.AutomationPolicy) int32 {
	if policy != nil && policy.GetMaxOutputBytes() > 0 {
		return policy.GetMaxOutputBytes()
	}
	return defaultMaxStoredOutputBytes
}

func truncateOutputJSON(s string, maxBytes int32) (string, bool) {
	if strings.TrimSpace(s) == "" {
		return "{}", false
	}
	return truncateUTF8(s, maxBytes)
}

func truncateUTF8(s string, maxBytes int32) (string, bool) {
	if maxBytes <= 0 || len(s) <= int(maxBytes) {
		return s, false
	}
	max := int(maxBytes)
	for max > 0 && !utf8.ValidString(s[:max]) {
		max--
	}
	return s[:max], true
}

func runStatusFromErr(err error) agentsv1.AutomationRunStatus {
	if errors.Is(err, context.Canceled) {
		return agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_CANCELLED
	}
	return agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED
}

func stepStatusFromErr(err error) agentsv1.AutomationStepRunStatus {
	if errors.Is(err, context.Canceled) {
		return agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_CANCELLED
	}
	return agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_FAILED
}
