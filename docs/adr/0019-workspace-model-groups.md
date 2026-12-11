# ADR-0019: Workspace Model Groups

- Status: Accepted
- Date: 2026-12-11
- Issue: KON-210 (GitHub orvice/butter#553)
- Builds on: CONTEXT.md (Model Group terms), ADR-0018 (one Langfuse trace per invocation)

## Context

Operators run multiple provider models for the same Agent and want resilience
when a model is rate-limited, slow to start, or temporarily unavailable.
Butter already resolves a single model reference (alias or `ModelConfig.name`)
through workspace-scoped `ModelProvider` records, applies ContextGuard using
the Effective Context Window, and records each model call on the invocation's
Langfuse trace (ADR-0018).

We needed a first-class workspace object that:

- Appears in every model selector surface like any other model choice.
- Rotates starting members fairly across traffic without cross-Pod coordination.
- Fails over only while a generation has not yet produced user-visible LLM output.
- Preserves the caller's request (history, images, tools, tool results) across attempts.
- Does not weaken ContextGuard or create a second trace per failover attempt.

## Decision

### Reference format

A Model Group is selected with the literal prefix `group:` plus the group's
immutable `group_id` (UUID). Anything that does not parse as `group:` keeps
today's single-model semantics. Model Provider writes reject model **alias** or
**name** values starting with `group:` so the prefix cannot collide with catalog
entries. Helpers live in `internal/modelgroup` (`RefPrefix`, `ParseRef`, `Ref`).

### Rotation semantics

`internal/modelgroup.Registry` holds a process-local atomic cursor per
`(workspace_id, group_id)`. The cursor advances **once per generation** at the
start of `GroupLLM.GenerateContent` (including each ADK model call after a tool
result). Member order for that generation is snapshotted at start; rotation picks
`start = ticket mod len(members)` and walks members circularly at most once each.
The Registry survives runner reloads; snapshot edits apply on the next generation.
A new Pod starts at member index 0. If membership length changes, the ticket is
taken modulo the new length.

### Failover boundary

Failover is **pre-output only**. The first downstream text or function-call part
ends the failover window; partial chunks with empty content do not count. Eligible
errors include connection failures, first-output timeout, HTTP 429, 5xx, 401/403,
404/unavailable model, and explicit 400-class rejections of context length,
images, or tools (see `ClassifyError` / `ClassifyLLMResponse`). Terminal errors
— caller cancel, enclosing deadline exceeded, content-safety rejection, and
unclassified 4xx — return immediately with no further member. After output has
started, the error is yielded to the caller (interruption), never replayed on
another member. When every member fails pre-output, Butter returns
`*modelgroup.ExhaustedError` with message `group <name> exhausted: [provider/model: reason, …]`
(credential-free).

### Request handling and SDK retries

Each attempt deep-clones `*model.LLMRequest`, sets `req.Model` to the member's
actual model name, and leaves the caller's request untouched. Group members are
constructed with provider SDK auto-retry **disabled** (OpenAI
`WithMaxRetries(0)`; Gemini `HTTPRetryOptions.Attempts = 1`). Directly selected
single models keep existing construction and retry policy.

### Capacity

ContextGuard capacity for a Group Reference is **Group Context Capacity**: the
minimum known context window across members (configured `context_window_tokens`,
then embedded metadata). Members with unknown capacity are ignored for the
minimum; if none are known, use the 128,000-token unknown-model fallback.
Agent Context Override (`context_guard.max_tokens`) still wins first; precedence
otherwise matches the single-model path. Per-turn override refs (`model_override`,
AG-UI `butterModel.override`, and so on) resolve capacity from the overridden ref.

### Workspace scope

Group refs resolve only against the **active workspace's** Model Groups; members
resolve only against that workspace's providers. A foreign or missing group ref
is an explicit error — never the Gemini default. Single-model resolution is
unchanged.

### Classification and capabilities

Error classification is centralized in `internal/modelgroup` so failover vs
terminal behavior stays consistent across providers. `GroupLLM.Capabilities` and
HTTP option / label filters intersect member capabilities conservatively so the
agent flow does not advertise features a strict member would reject.

### Persistence, guards, and hot reload

`ModelGroupService` (proto + config store) owns CRUD. Deletes are refused with
`failed_precondition` while `group:<group_id>` is referenced from Agent
`config.model`, Automation `invoke_agent.model_override`, or Telegram Destination
`config.model` / `selectable_models`. Provider delete or model removal that would
break a group member is refused and lists affected **group display names**.
Successful mutations reload the runner snapshot (`AtomicSnapshot.Store` per group);
in-flight generations keep the snapshot captured at generation start.

### Observability (ADR-0018)

`modelgroup.DefaultRecorder` logs one **info** line per attempt and per generation
end (`group_id`, attempt index, provider, model, duration, outcome/reason,
`switch_reason`, serving member, `exhausted`, `recovered`). When Langfuse tracing
is enabled, `GroupLLM` opens a `model_group.generate_content` child span on the
**same invocation trace**: ordered `butter.model_group.attempt` span events and
summary attributes (`final_provider`, `final_model`, `recovered`, …). No second
trace is created for failover.

## Considered Options

- **Weighted or fixed-primary routing** — Operators could pin a "primary" model
  and use others only on failure. Rejected: hides fairness goals, complicates
  rotation reasoning, and encourages stale primaries that never see traffic.
- **Cooldowns and circuit breakers per member** — Would need shared state or
  heuristics across Pods and generations. Rejected for v1: rotation plus
  pre-output failover is enough without cross-Pod coordination or time-based
  bans that are hard to explain in the UI.
- **Cross-Pod rotation coordination** — Redis or similar could globalize the
  cursor. Rejected: adds infrastructure and failure modes; process-local
  rotation is predictable and matches "fair share over time" within each Pod.
- **Failover after partial output / replay** — Could retry another member after
  streaming started. Rejected: duplicates or contradicts user-visible text,
  breaks tool-call contracts, and makes interruptions ambiguous.

## Consequences

- **Fairness is per process** — Two Pods rotate independently; global evenness
  requires traffic spread or an external load balancer, not Butter alone.
- **Conservative capacity** — Group Context Capacity uses the **minimum** known
  member window, so ContextGuard may compact earlier than the member that
  eventually serves the turn.
- **Conservative capabilities** — A group advertises only capability flags every
  member shares; heterogeneous tool or schema support may require separate groups.
- **Rename-safe refs** — Display name edits do not touch saved `group:<group_id>`
  references; only `group_id` appears in configuration.
- **Operational clarity** — Exhaustion returns one typed error with an ordered
  attempt summary; partial-output failures are visible as normal LLM errors on the
  member that started streaming.
- **Docs and selectors** — Dashboard management lives under `/model-groups`;
  product selectors treat groups like models (`group:<id>` on the wire); detailed
  selector UX is covered by parallel dashboard work (T8).