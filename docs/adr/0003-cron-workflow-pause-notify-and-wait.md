# A cron-triggered workflow that pauses notifies and waits; resume goes through ReplySession

> **Update.** `CronJobService` and `internal/runtime/cron` were removed: a scheduled
> job is now an Automation (SCHEDULE trigger + one INVOKE_AGENT step) and the decision
> below is implemented by `internal/runtime/automation` unchanged in spirit — the
> run is `WAITING_INPUT`, the question is delivered through the automation's
> `delivery` with the `ReplySession` coordinates, and a confirmed reply finishes the
> run (`Engine.HandleTurn`). Sessions are per run (`automation:<run-id>`), and
> historical `cron:<job>:<exec-id>` sessions stay readable. Read "cron execution" as
> "automation run" and `cron:` as `automation:` below.

Cron executions have no human on the other end, but workflow agents may pause on a Human
Input node. Instead of forbidding such combinations (which would kill the
approval-style scheduled job — the most valuable HITL scenario), the scheduler detects a
run that ended in a pending interrupt, delivers the node's question through the job's
existing delivery/notify configuration, and records the execution as `WAITING_INPUT`
with the session coordinates. A human resumes by sending a message to that session via
the existing `ReplySession` RPC (or dashboard UI on top of it) — no new resume plumbing,
because interrupt detection lives in the runner (ADR 0002) and applies to every entry
point.

Cron sessions are per-execution (`cron:<job>:<exec-id>`), not per-job: the schedule
keeps firing while an execution waits, and a rerun sharing the waiting execution's
session would have its input consumed as the human's answer (ADR 0002 answers FIFO) and
would close the waiting record with unrelated output. The recorded session coordinates
carry the full ID, so `ReplySession` resume is unaffected; the trade-off is that cron
runs of one job no longer share conversation history.

Direct reply-from-Telegram resume (mapping channel identities onto cron sessions) was
considered and deferred: it is an independent, large piece of session-identity plumbing.
No interrupt timeout in phase 1; a paused execution waits until answered or its session
is cleared.

The "session is cleared" arm is reconciled through the `SessionService.DeleteSession`
RPC only: a session-delete listener (synchronous, mirroring the runner's turn
listeners) cancels the deleted session's `WAITING_INPUT` executions, recording the
reason and delivering per `notify_on`, where cancellations count as failures. Sessions
removed out of band (direct database cleanup) are not reconciled — a lazy sweep was
considered and deferred because the only out-of-band deletion is the scheduler's own
terminal-state cleanup, which removes sessions whose executions are already closed.

Per-execution sessions do not accumulate: the scheduler deletes a run's session once
its execution reaches a terminal state (on the run itself, or when a reply completes a
waiting execution). A `WAITING_INPUT` execution's session persists — it holds the
pending Interrupt — until answered or abandoned, and the abandon path skips cleanup
because the session is already gone. Cleanup failures only log; sessions of paused
executions are the only cron sessions `ListSessions` should show besides in-flight
runs.
