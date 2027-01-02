# Butter API Reference

This document is written for app and dashboard developers who need to call
Butter directly. It covers the wire-level conventions that matter when copying
the API into another client project. The canonical schemas are the protobuf
files in `proto/agents/v1/*.proto`; this page explains how those RPCs are
mounted, authenticated, and used from browser/mobile/server apps.

## App Developer Quick Start

### Base URL and RPC URL shape

Use your deployment origin as `BUTTER_BASE_URL`. All ConnectRPC calls are under
`/api`:

```
{BUTTER_BASE_URL}/api/agents.v1.<Service>/<Method>
```

Examples:

```
POST https://butter.example.com/api/agents.v1.AuthService/Login
POST https://butter.example.com/api/agents.v1.AgentService/ListAgents
POST https://butter.example.com/api/agents.v1.AgentService/StreamAgent
```

REST-only endpoints (`/ping`, `/status`, `/a2a/*`, `/api/uploads/*`,
`/api/workspaces/:workspace_id/mcp`,
`/api/workspaces/:workspace_id/mcp-gateway/:server_id`) are documented separately
below.

### Minimum app flow

1. Call `AuthService.Login` or complete the OAuth flow. These public methods do
   not require a Bearer token.
2. Store `LoginResponse.token` as the app session token.
3. Let the user pick a workspace from `LoginResponse.workspaces`.
4. For workspace-scoped calls, send both:

```
Authorization: Bearer <token>
X-Workspace-ID: <workspace-id>
```

5. Use `AgentService.StreamAgent` for chat streaming, `InvokeAgent` for a
   one-shot response, and `/api/uploads/*` for multipart uploads.

### Request headers

| Header | Required | Use |
|--------|----------|-----|
| `Authorization: Bearer <token>` | Required except public endpoints | Dashboard session token, root token, or API token |
| `X-Workspace-ID: <workspace-id>` | Required for workspace-scoped RPCs when using a user session or root token | Selects the active workspace |
| `Content-Type: application/json` | Required for plain JSON HTTP calls | Connect JSON request body |
| `Content-Type: application/proto` | Used by generated Connect clients with binary protobuf | Smaller/faster payloads; not convenient for curl |
| `Connect-Protocol-Version: 1` | Sent by Connect-Web clients | Allowed by CORS and safe to include |

The server CORS middleware allows `Authorization`, `Content-Type`,
`X-Workspace-ID`, and `Connect-Protocol-Version`.

### Field naming

Generated protobuf clients use their language-native field names. In the
current TypeScript client that means camelCase, for example `agentId` and
`modelOverride`.

Plain JSON HTTP calls should use proto field names, which are snake_case:
`agent_id`, `model_override`, `display_name`, `expires_at`. The server also
accepts camelCase on JSON input for compatibility, but JSON responses use
snake_case.

### Agent references: `agent_id`

Agents are identified by an **immutable, workspace-unique slug** called the
Agent ID (`agent_id`, e.g. `"assistant"`). Every interface that invokes or
binds an agent now addresses it **strictly by `agent_id`**; the mutable
display name lives in `display_name` and never participates in lookup.

`agent_id` is **required** wherever an agent is invoked or bound —
`InvokeAgent`, `StreamAgent`, `ReplySession`, channel / automation
create-update, the A2A endpoints, and
the OpenAI-compatible API. A missing `agent_id` fails with `invalid_argument`
("agent_id is required"); an id that matches no agent fails with `not_found` —
there is never a fallback to the name.

The legacy `agent_name` request fields still exist on the wire for backward
compatibility but **never select an agent**. On lookup interfaces
(`GetAgent`, `DeleteAgent`, the runtime-status RPCs) a request without
`agent_id` — or carrying a legacy `names` filter — is rejected with
`invalid_argument`. Names survive only as read-only output: invocation and
execution history carries `agent_name` as a display snapshot, and
`ListAgentInvocations` still accepts a legacy name filter for those
historical rows.

Consumer records (channels, automations) must carry
an `agent_id`; the read-only cutover verifier (`VerifyAgentIDCutover`, also
run non-fatally at startup) reports any record that still references an agent
only by legacy name instead of silently rewriting it.

### Agent ContextGuard configuration

`Agent.config.context_guard` is an opt-in input-context policy for an ADK LLM
Agent. It is independent of maximum output tokens: `max_tokens` in this
message is the Agent Context Override for the input context window, not the
number of tokens the provider may generate.

The supported wire shapes are:

```json
{
  "config": {
    "context_guard": {
      "strategy": "CONTEXT_GUARD_STRATEGY_THRESHOLD",
      "max_tokens": 48000
    }
  }
}
```

```json
{
  "config": {
    "context_guard": {
      "strategy": "CONTEXT_GUARD_STRATEGY_SLIDING_WINDOW",
      "max_turns": 8
    }
  }
}
```

Use no `context_guard` field for **Off**. Threshold compaction accepts an
optional positive `max_tokens` Agent Context Override; zero or unset inherits
model metadata. `max_turns` must be zero or unset for this strategy. Sliding
Window compaction accepts an optional positive `max_turns` content-entry limit;
zero or unset keeps the existing default of 20. `max_tokens` is invalid with
Sliding Window because the dependency does not use it for that strategy.
Negative values, an unspecified strategy, and unknown strategy values are
rejected with `invalid_argument` and a field-specific message. ContextGuard is
valid only on `AGENT_TYPE_LLM` and legacy `AGENT_TYPE_UNSPECIFIED` Agents;
Loop, Sequential, Parallel, Workflow, Pi, and other box-backed Agents must
configure context management on their standalone LLM children instead.

For every guarded model callback, ADK supplies the actual provider-facing Model
ID selected for that request. Butter resolves the Effective Context Window with
this single precedence rule:

| Priority | Metadata source | Condition | Effective Context Window |
|---:|---|---|---:|
| 1 | Agent Context Override | Threshold strategy has positive `context_guard.max_tokens` | Agent `max_tokens` |
| 2 | Model Context Capacity | The actual selected `ModelConfig.name` has positive `context_window_tokens` | Model `context_window_tokens` |
| 2b | Group Context Capacity | The selected ref is `group:<group_id>` | Minimum known member capacity (configured then embedded; unknown members skipped) |
| 3 | Embedded metadata | The actual selected Model ID has a positive Crush/catwalk context window | Embedded context window |
| 4 | Unknown-model fallback | No earlier source supplies a value | 128,000 tokens |

Sliding Window starts at priority 2 because an Agent Context Override is invalid
for that strategy. Aliases never form metadata keys: Butter resolves an alias to
`ModelConfig.name` before ADK creates the callback request. The value feeds
ContextGuard's existing safety buffer; it is not an exact provider hard limit or
a request firewall. For windows below 200,000 tokens the dependency keeps a 20%
buffer; for windows at or above 200,000 it keeps a fixed 20,000-token buffer.
Agents without `context_guard` remain unchanged even when model metadata exists.

Resolution examples:

- **Default model:** an Agent configured with actual Model ID `custom-large`, no
  Agent override, and `custom-large.context_window_tokens = 64000` resolves to
  64,000 from `model`.
- **Alias:** if the Agent's model is alias `fast` and `fast` maps to actual ID
  `vendor-fast-v3` with capacity 32,000, lookup and provider requests use
  `vendor-fast-v3`; the alias has no separate context metadata.
- **Agent override:** a Threshold Agent with `max_tokens = 48000` resolves to
  48,000 from `agent`, even if the selected Model advertises a larger capacity
  or the caller switches Models for the turn.
- **Per-turn model override:** an Agent with no Agent override may default to a
  128,000-token Model, but `model_override = "small"` resolves alias `small` to
  its actual ID and uses that selected Model's 16,000-token capacity for the
  callback.
- **Model Group:** an Agent or override with `group:<group_id>` uses Group
  Context Capacity (minimum known member window) for priorities 2–4 unless an
  Agent Context Override is set.

Model Context Capacity is configured per `ModelConfig` with the unsigned
`context_window_tokens` field. Zero or omission delegates to embedded metadata;
for example, `{"name":"custom-model","alias":"custom","context_window_tokens":64000}`.
The registry is keyed by the actual `name`, not the alias. Within a workspace,
every non-zero capacity for the same actual Model ID must match; zero values do
not conflict, and neither do other workspaces. A mismatch rejects runtime reload with a
deterministic error naming the Model ID and sorted values, and the Model
Provider mutation is rolled back. `DefaultMaxTokens` output metadata continues
to come from the embedded registry unchanged.

Each guarded callback emits one structured `effective context window resolved`
log record with `agent`, `strategy`, `selected_model_id`, `metadata_source`,
`configured_agent_override`, `configured_model_capacity`, and
`effective_context_window`. `metadata_source` is one of `agent`, `model`,
`embedded`, or `fallback`. The record contains metadata only: prompts,
summaries, state values, tools, and message payloads are never attached.

A successful Agent or Model Provider runtime reload rebuilds this resolver and
the ContextGuard plugin, advances the runner runtime generation, and invalidates
default runner and model-override Agent caches. Cache entries built concurrently
against an older generation are discarded instead of being published. The
session service is retained, so history and ContextGuard state keys survive;
the existing post-ContextGuard compaction notifier and its callback contract are
unchanged.

### Agent memory configuration

`Agent.config.memory` opts an Agent into mem0-backed long-term memory
(ADR-0013). Memory also needs the workspace's `WorkspaceMemoryConfig` (see
[WorkspaceMemoryConfigService](#workspacememoryconfigservice)) to be present
and enabled. Without it, a memory-enabled Agent runs normally, without memory.

```json
{
  "config": {
    "memory": {
      "enabled": true,
      "enable_tools": true,
      "top_k": 8,
      "threshold": 0.4
    }
  }
}
```

| Field | Type | Default | Meaning |
|---|---|---|---|
| `enabled` | bool | `false` | Master switch; the other fields have no effect while it is off |
| `disable_auto_recall` | bool | `false` | Skip the automatic per-turn Memory Recall |
| `disable_auto_capture` | bool | `false` | Skip the automatic per-turn Memory Capture |
| `enable_tools` | bool | `false` | Mount the `search_memory` / `add_memory` tools (LLM roots only) |
| `allow_agent_scope_write` | bool | `false` | Let `add_memory` write Agent Memory (`scope: "agent"`) |
| `top_k` | int32 | 5 | Memories recalled per turn across both scopes; 1–50 |
| `threshold` | float | 0.3 | Minimum mem0 relevance score; 0–1 |

The booleans are phrased so their zero values are the defaults: enabling
memory turns on recall and capture, while the tools stay off until requested.
Out-of-range `top_k` / `threshold` values are rejected with
`invalid_argument`. `AGENT_TYPE_PI` and `AGENT_TYPE_CURSOR` Agents reject the
field, because their behavior is configured on the ButterBox. The field is
operational config, stored in the database and never in Git-backed Agent
Content.

**Only the invocation's root Agent's `memory` applies.** A memory-enabled
Agent running as another Agent's sub-agent follows its root's settings. A
composite or Workflow root still drives memory for the whole tree.

- **Memory Recall.** Before each turn, the runner searches Workspace Memory
  and the root Agent's Agent Memory, using the user's message as the query.
  When the message is shorter than 20 characters, the previous user message
  is prepended. The top `top_k` results are appended to the system
  instruction of **every model call in that turn**, including LLM sub-agents,
  as a dated `<memories>` block of at most 4,000 characters. The block is
  never written to the session. Recall has a 2 s timeout.
- **Memory Capture.** After each successful turn, the user's input and the
  agents' final replies from that turn are sent to Workspace Memory in the
  background. Tool calls and thoughts are left out, images become
  `[image]`, and common secret shapes are redacted first. Capture runs
  detached from the reply, with a 60 s timeout.
- **Memory tools.** These are mounted only when the root Agent is itself an
  LLM Agent with `enable_tools`, and the workspace config is enabled.
  - `search_memory(query, scope?, top_k?)`: `scope` is `"workspace"` (the
    default) or `"agent"`. `top_k` is capped at 20.
  - `add_memory(content, scope?)`: `content` is at most 2,000 characters.
    The call waits for mem0's extraction and returns what was stored.
  
  The model never chooses whose memory it touches: the workspace, Agent ID,
  and provenance come from the server. Failures come back to the model as
  tool errors, and the turn continues.

Every mem0 failure degrades to "no memory" and never fails a turn.
**Workspace Memory is shared** by every member, entry point (dashboard, API,
OpenAI-compatible API, AG-UI, A2A, Telegram, automation), and
memory-enabled Agent of the workspace. Anyone who can talk to a
memory-enabled Agent can therefore influence what the others recall. This
includes everyone who can reach a Telegram Bot whose Destination has an empty
`allowed_user_ids`.

### Agent Card Policy

`Agent.config.result_cards` holds an Agent's Card Policy: whether the models at
and below it in a run may render [result cards](#result-cards-render_ui) in an
A2UI run, and how readily they should (ADR-0014). An Agent without it behaves
as before.

```json
{
  "config": {
    "result_cards": {
      "generation": "RESULT_CARD_GENERATION_DISABLED"
    }
  }
}
```

```json
{
  "config": {
    "result_cards": {
      "presentation": "RESULT_CARD_PRESENTATION_PREFERRED"
    }
  }
}
```

| Field | Type | Default | Meaning |
|---|---|---|---|
| `generation` | enum | unset: inherit | `RESULT_CARD_GENERATION_DISABLED` turns result cards off for this Agent and every Agent below it in the run |
| `presentation` | enum | unset: inherit | `RESULT_CARD_PRESENTATION_AUTO` lets the model decide; `RESULT_CARD_PRESENTATION_PREFERRED` asks it to show structured results in a card as well as in text |

- **Generation only narrows.** Unset inherits the parent's setting, and a
  run's root allows cards. Nothing below a disabled Agent can turn them back
  on, so there is no `ENABLED` value.
- **It follows the run's tree.** An Agent run directly answers only to its own
  policy. Run as a sub-agent or a Workflow node, it answers to every Agent on
  the path from the run's root, itself included.
- **Presentation is a hint.** The nearest explicit value on that path wins,
  and a run's root uses `AUTO`. `PREFERRED` adds one sentence to `render_ui`'s
  description, so it reaches only the model calls that can render a card and
  never the instruction. It never forces a card, and it does nothing where
  generation is disabled or the run did not negotiate A2UI.
- **A disabled Agent has no `render_ui`.** Its model is not offered the tool. A
  call it copies from the thread's history gets a "tool not found" error back,
  and the run goes on. The cards already in a thread stay in it and in the
  [UI snapshot](#ui-snapshot), and Human Input forms are not affected.
- **A change applies from the next run.** The policy is resolved when the
  runner builds its agent trees, and a run keeps the trees it started with.

Unknown enum values are rejected with `invalid_argument`. `AGENT_TYPE_PI` and
`AGENT_TYPE_CURSOR` Agents reject the field, while composite Agents accept it
to narrow their subtree. Like `memory`, it is operational config, stored in
the database and never in Git-backed Agent Content.

### Plain JSON examples

Login:

```bash
curl -sS "$BUTTER_BASE_URL/api/agents.v1.AuthService/Login" \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"secret"}'
```

Response:

```json
{
  "token": "session-token",
  "user": {
    "id": "u-123",
    "username": "admin",
    "display_name": "Admin",
    "role": "admin"
  },
  "expires_at": "2026-06-11T08:00:00Z",
  "workspaces": [
    { "id": "w-123", "name": "Default", "slug": "default" }
  ]
}
```

List agents in a workspace:

```bash
curl -sS "$BUTTER_BASE_URL/api/agents.v1.AgentService/ListAgents" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $BUTTER_TOKEN" \
  -H "X-Workspace-ID: $BUTTER_WORKSPACE_ID" \
  -d '{"page_size":50}'
```

Invoke an agent once:

```bash
curl -sS "$BUTTER_BASE_URL/api/agents.v1.AgentService/InvokeAgent" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $BUTTER_TOKEN" \
  -H "X-Workspace-ID: $BUTTER_WORKSPACE_ID" \
  -d '{
    "agent_id": "assistant",
    "input": "Summarize today'\''s channel activity.",
    "app_name": "external-app",
    "user_id": "u-123"
  }'
```

`agent_id` is the agent's immutable slug and is **required**; the legacy
`agent_name` field is ignored on this RPC.

### TypeScript Connect-Web client

Install the Connect runtime and generate TypeScript protobuf code from
`proto/agents/v1/*.proto` with Buf or your preferred protobuf pipeline:

```bash
npm install @connectrpc/connect @connectrpc/connect-web @bufbuild/protobuf
```

Client setup:

```ts
import { Code, ConnectError, createClient, type Interceptor } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { AuthService } from "./gen/agents/v1/auth_pb";
import { AgentService } from "./gen/agents/v1/agent_service_pb";

const BUTTER_BASE_URL = "https://butter.example.com";

const authInterceptor: Interceptor = (next) => async (req) => {
  const token = localStorage.getItem("butter_token");
  const workspaceId = localStorage.getItem("butter_workspace_id");
  if (token) req.header.set("Authorization", `Bearer ${token}`);
  if (workspaceId) req.header.set("X-Workspace-ID", workspaceId);
  return next(req);
};

const transport = createConnectTransport({
  baseUrl: `${BUTTER_BASE_URL}/api`,
  useBinaryFormat: true,
  interceptors: [authInterceptor],
});

export const authClient = createClient(AuthService, transport);
export const agentClient = createClient(AgentService, transport);

export function isAuthError(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.Unauthenticated;
}
```

Login and store the selected workspace:

```ts
const login = await authClient.login({ username: "admin", password: "secret" });
localStorage.setItem("butter_token", login.token);

const workspace = login.workspaces[0];
if (workspace) {
  localStorage.setItem("butter_workspace_id", workspace.id);
}
```

Stream chat:

```ts
const stream = agentClient.streamAgent({
  agentId: "assistant",
  message: "What changed in this workspace?",
  appName: "external-app",
  userId: "u-123",
  sessionId: "",
});

for await (const msg of stream) {
  switch (msg.event.case) {
    case "started":
      console.log("invocation", msg.event.value.invocationId);
      break;
    case "textDelta":
      appendAssistantText(msg.event.value.text);
      break;
    case "runEvent":
      console.log("agent event", msg.event.value.contentJson);
      break;
    case "final":
      console.log("final", msg.event.value.response);
      break;
  }
}
```

Abort/cancel a stream from the browser:

```ts
const controller = new AbortController();
const stream = agentClient.streamAgent(
  { agentId: "assistant", message: "Run a long task" },
  { signal: controller.signal },
);

controller.abort();
```

If you received a `started.invocation_id`, you can also call
`AgentService.CancelAgentInvocation` to cancel server-side work.

## Authentication

All endpoints require Bearer token authentication except `GET /ping`,
`OPTIONS` preflights, the MCP OAuth callback, the Telegram webhook callback,
the daemon connector methods (which authenticate daemon credentials inside the
connector), the [MCP Gateway](#mcp-gateway) (which takes only its own keys), and the public `AuthService.Login` /
`AuthService.ListOAuthProviders` / `AuthService.BeginOAuthFlow` /
`AuthService.CompleteOAuthFlow` RPCs.

```
Authorization: Bearer <token>
```

Three token sources are accepted by `AuthMiddleware` (tried in order):

1. **Dashboard user session** — issued by `AuthService.Login`. The middleware looks up the hashed token in **Redis** (key `butter:auth:session:<sha256(token)>`) and asynchronously updates `last_used_at`.
2. **Root token** — the single value of `apiToken` in `config.yaml`. Compared with constant-time. Intended for ops / CLI.
3. **DB-stored API tokens** — managed at runtime via `APITokenService` and daemon credential issuance. Stored as `sha256` hashes; only the prefix is visible. User API tokens are `kind=API_TOKEN_KIND_USER` with `api:*` scope and are bound to one workspace. Daemon credentials are `kind=API_TOKEN_KIND_DAEMON` with `daemon:connect` scope and are accepted only by the `DaemonConnectorService` methods. Successful auth updates `last_used_at` asynchronously.

`401 Unauthorized` on failure.

## Workspace selection

Most product data belongs to a workspace. Clients select the active workspace
via:

```
X-Workspace-ID: <workspace-id>
```

The header is required for most methods on these app-facing services:

| Service | Scope |
|---------|-------|
| `AgentService` | Agent config, invocation, runtime status, chat stream |
| `AgentFileService` | Agent file spaces and files |
| `SkillService` | Workspace Skills and Skill resources |
| `MCPServerService` | Workspace MCP server config, status, OAuth, tool listing |
| `MCPGatewayService` | Keys of the MCP Gateway, and the log of what was called with them |
| `QuotaService` | What the workspace uses of its limits (`GetMyUsage` needs no workspace) |
| `GlobalMCPServerService` | Global MCP presets and workspace installation |
| `ModelProviderService` | Workspace model provider config |
| `ModelGroupService` | Workspace model failover groups |
| `NotifyGroupService` | Workspace notification groups |
| `BarkDestinationService` | Bark devices (server + encrypted device key + push defaults), rotate key, test push |
| `RemoteAgentService` | Workspace remote agent config/status |
| `TelegramChannelService` | Telegram bot transports: create, rotate credential, enable, status |
| `TelegramDestinationService` | Telegram addresses (chat + optional forum topic), policy, test send |
| `TelegramAdminService` | Platform Telegram settings (webhook base URL, if it is not that of the deployment); global admin only |
| `TelegramProcessingService` | Telegram update processing records and reply resend |
| `DeploymentAdminService` | Where the deployment is reached from outside: public and dashboard base URL; global admin only |
| `AuthAdminService` | How people sign in to the deployment: sign-up list, session time, OAuth providers; global admin only |
| `LinearAppService` | Linear Apps (a Linear OAuth app routed to one Agent): CRUD, write-only secrets, install, installations |
| `LinearAdminService` | Platform Linear settings (public base URL, if it is not that of the deployment); global admin only |
| `LinearProcessingService` | Linear delivery processing records and reply resend |
| `ChannelService` | **Deprecated.** Legacy generic channels: read and delete only |
| `AutomationService` | Workspace automation definitions, runs, and step runs |
| `APITokenService` | Tokens are listed within the selected workspace; only owners/admins create or revoke them |
| `DaemonService` | Workspace daemon configs, credentials, online daemon/task views |
| `GitHostService` | Platform Git endpoint allowlist |
| `WorkspaceRepoBindingService` | Workspace Git repository binding and Agent Content |
| `ButterBoxService` | Workspace ButterBoxes (pi / Cursor agent VMs): CRUD, write-only token, status, pi and Cursor model catalogs |

The header is not required for `AuthService`, `AuthAdminService`,
`DeploymentAdminService`, `WorkspaceService`, or `DashboardService`. `SessionService` creates, reads, lists,
and deletes sessions by workspace, `app_name`, `user_id` and `session_id`;
without the header a caller reaches only their own sessions (see
[Session access](#session-access)). `ReplySession` requires `X-Workspace-ID`,
except from a global admin. `GlobalMCPServerService` list/create/update/delete are
global/admin operations; `InstallGlobalMCPServer` installs into the current
workspace unless an admin explicitly passes `workspace_id`.

Resolution rules:

- A **user session** must be a member of the workspace identified by `X-Workspace-ID`; global `admin` users bypass the membership check.
- An **API token** ignores any caller-supplied header and uses the workspace bound to the token at creation time.
- The **root token** accepts the `X-Workspace-ID` header verbatim.

If the header is missing on a workspace-scoped RPC the server returns
`failed_precondition` with message
`workspace required (set X-Workspace-ID header)`.

On login, `AuthService.Login` returns the user's accessible workspaces in `LoginResponse.workspaces`; the dashboard uses that list to render the workspace picker before storing the chosen id in `X-Workspace-ID`.

## REST Endpoints

### Health Check

```
GET /ping
```

Returns server health status. No authentication required.

### Service Status

```
GET /status
```

Returns runtime status for the config storage backend. Requires Bearer token authentication when `apiToken` is configured.
`collections` counts what all workspaces have together, so only global admins and the root token get it.

**Response:**

```json
{
  "service": "butter",
  "storage": {
    "configured_backend": "postgres",
    "active_backend": "postgres",
    "persistent": true,
    "collections": {
      "agents": 3,
      "mcp_servers": 2,
      "remote_agents": 1,
      "channels": 2
    }
  }
}
```

### A2A Protocol

A2A routes are addressed by `:agent_ref`, which **is** the agent's immutable
`agent_id` — the legacy-name match was removed. Only an agent that has an
`agent_id` and `enable_a2a: true` is reachable; any other ref returns
`agent not found`. The agent card advertises the `agent_id` URL.

**Workspace scoping.** A2A routes sit behind the same auth middleware as the
rest of the API, and `:agent_ref` is resolved **only inside the caller's
workspace**. `agent_id` is unique per workspace (ADR-0010), so two workspaces
may each expose an A2A agent with the same `agent_id`; a request reaches the
one in its own workspace and never the other. The task runs with the caller's
workspace, so the runner enforces the same boundary.

- Authenticate with `Authorization: Bearer <token>`. A **user session** or the
  **root token** must also send `X-Workspace-ID: <workspace-id>`; a session must
  be a member of that workspace (global `admin` users bypass the check). An
  **API token** uses the workspace it was created in and ignores the header.
- A caller with no workspace (no `X-Workspace-ID` for a session or root token)
  is rejected with `400` `{"error": "workspace required (set X-Workspace-ID header)"}`
  on both routes, before any agent is looked up.
- An unknown workspace, or one the session is not a member of, is rejected by the
  middleware with `403` `workspace access denied`.
- An agent in another workspace, a disabled agent and a missing agent are
  indistinguishable: the card route returns `404 agent not found`, and
  `POST` returns the JSON-RPC error `-32001 agent not found`.
- When a [limit](#quotas) of the workspace refuses the run, the answer is the
  JSON-RPC error `-32029` with the reason in `message`. The agent did not run. Other
  failures of a run are `-32000`.

#### Get Agent Card

```
GET /a2a/:agent_ref/.well-known/agent.json
```

Returns agent metadata for A2A discovery. Only available for agents with `enable_a2a: true`.

**Response:**

```json
{
  "name": "assistant",
  "description": "A general-purpose assistant",
  "url": "http://host/a2a/assistant",
  "version": "0.1.0",
  "capabilities": {
    "streaming": false
  }
}
```

#### Send Task

```
POST /a2a/:agent_ref
```

Sends a task to an agent using JSON-RPC 2.0.

**Request:**

```json
{
  "jsonrpc": "2.0",
  "id": "req-1",
  "method": "tasks/send",
  "params": {
    "id": "task-1",
    "message": {
      "role": "user",
      "parts": [{ "type": "text", "text": "Hello" }]
    }
  }
}
```

**Response:**

```json
{
  "jsonrpc": "2.0",
  "id": "req-1",
  "result": {
    "id": "task-1",
    "status": { "state": "completed" },
    "output": {
      "role": "agent",
      "parts": [{ "type": "text", "text": "Hi there!" }]
    }
  }
}
```

---

### AG-UI Protocol

```
POST /api/agui/:agent_id
```

Runs an agent and streams the turn as [AG-UI](https://docs.ag-ui.com) events over
SSE, so any AG-UI client (CopilotKit, custom React, CLI) can drive a Butter agent
without a bespoke integration.

The path segment is the agent's immutable `agent_id`. Auth and workspace
selection are the same as the rest of `/api` — `Authorization: Bearer <token>`
plus `X-Workspace-ID`. Which agents a caller reaches depends on the token:

- A **dashboard session token** (a signed-in user) reaches every agent in the
  workspace that the runner can run, whatever its `enable_agui`. This is how
  the dashboard's Chat opens any agent.
- An **API token** or the **root token** reaches only agents with
  `enable_agui: true`. The flag opts an agent in to programmatic AG-UI access,
  as `enable_a2a` and `enable_openai_api` do for their protocols.

Every other request for an agent returns `404` before the stream opens. An
agent the runner cannot run (one that is provisioning, being deleted or
deleted, or not loaded yet) is `404` too, whoever asks. The
[UI snapshot](#ui-snapshot), [thread history](#thread-history),
[stop](#stopping-a-run) and [attach](#attaching-to-a-run) endpoints follow the
same rules.

**Request body** is an AG-UI `RunAgentInput`. Both camelCase and snake_case keys
are accepted:

```json
{
  "threadId": "t-1",
  "runId": "run-1",
  "messages": [{ "id": "m1", "role": "user", "content": "hi" }],
  "tools": [],
  "context": [],
  "state": null,
  "forwardedProps": null
}
```

**Model selection:** send `forwardedProps.butterModel = {"override":"model-alias"}`
(or a configured model name, or `group:<group_id>`) to override an LLM agent's
model for this run. Omitting the extension, omitting `override`, or sending an
empty string uses the agent's configured model. This does not modify the agent
configuration, thread identity, conversation history, or shared state. The
override must resolve in the agent's workspace (alias, actual model name, or
Model Group ref). Unknown models or groups, malformed extensions, unknown
`butterModel` fields, and non-empty overrides on Pi, Cursor or composite agents
are refused with HTTP 400 before streaming; an unavailable catalog returns 503.
Legacy unspecified agent types are treated as LLM agents. Both request-bound and
detached runs use the override, and Invocation records keep it in `model_override`.

The dashboard Chat offers this picker before the first message and in an LLM
thread's composer, disabled while a run is active. The choice applies to subsequent
runs (including interrupt replies and frontend tool continuations) while that
thread remains open on the page; reopening or reloading returns to Agent default.

**Response** is `text/event-stream`, one AG-UI event per frame:

```
data: {"type":"RUN_STARTED","threadId":"t-1","runId":"run-1"}

data: {"type":"TEXT_MESSAGE_START","messageId":"…","role":"assistant"}

data: {"type":"TEXT_MESSAGE_CONTENT","messageId":"…","delta":"Hi"}

data: {"type":"TEXT_MESSAGE_END","messageId":"…"}

data: {"type":"RUN_FINISHED","threadId":"t-1","runId":"run-1","outcome":{"type":"success"}}
```

Emitted events: `RUN_STARTED`, `TEXT_MESSAGE_START` / `_CONTENT` / `_END`,
`TOOL_CALL_START` / `_ARGS` / `_END`, `TOOL_CALL_RESULT`, `STATE_SNAPSHOT` /
`STATE_DELTA`, `CUSTOM` (`butter.a2ui`, only for clients that negotiated A2UI —
see [A2UI surfaces](#a2ui-surfaces-result-cards-and-forms)), `RUN_FINISHED`, and
`RUN_ERROR`. `STEP_STARTED` / `STEP_FINISHED` are **not** emitted — ADK exposes no
per-node signal that could produce an honest step boundary.

Once the stream opens the status is always `200`, so a mid-run failure arrives as
a `RUN_ERROR` event rather than an HTTP error. Validation failures happen before
the stream and return a normal status with `{"error": "…"}`.

A run that a [limit](#quotas) of the workspace refuses is answered in a stream, too,
with exactly two events, with and without `forwardedProps.butterRun`:

```
data: {"type":"RUN_STARTED","threadId":"t-1","runId":"run-1"}
data: {"type":"RUN_ERROR","code":"quota_exceeded","message":"limit reached: at most 5 agent runs at the same time per workspace, and 5 are in use","runId":"run-1"}
```

Nothing ran and nothing is kept: no Invocation record, no Run Log to attach to, no
`lastRun`, and no session for a new thread. Keep the input and let the user send it
again; the same `runId` may be used. An answer to a paused workflow is not refused by the
limit of 24 hours, but needs a place among the runs at the same time. The result of a
frontend tool is an ordinary run; when it is refused the call stays open, and the result
can be sent again.

#### Sessions

`threadId` is **not** used as a session ID directly. The server-side session is
authoritative (AG-UI "stateful" mode) and is derived as `agui-{threadId}`, scoped
to the workspace and the authenticated user. All API tokens of a workspace count
as one user. Consequences:

- Only the **trailing user message** of `messages` is sent to the agent, its
  text and images (see [Message content](#message-content)). The rest is the
  client's own history; replaying it would duplicate the conversation.
- Within a workspace, a `threadId` belongs to whoever first ran it. A run on a
  `threadId` another user holds is refused **before the stream opens** with `403`
  and `{"error": "threadId is not available; start a new thread"}`; nothing runs.
  Generate a fresh `threadId` (a UUID) for every new thread. The same `threadId`
  in another workspace is another thread.
- A thread stays with the agent it was first run with, so one thread's history
  is one agent's. A run on it through another agent's route is refused **before
  the stream opens** with `403` and
  `{"error": "threadId belongs to another agent; start a new thread"}`: nothing
  runs, and nothing is appended to the thread. A thread created before A2UI
  existed records no agent and still runs with any agent.

Turns on one session are serialized **across the whole fleet**: a Redis lease
per `(workspace, caller, threadId)` admits one run at a time, on any Pod (without Redis,
an in-process lease does the same within the one process). While a run is in
flight, a second `POST` for the same thread is rejected **before the stream
opens** with `409 Conflict` and `{"error": "…"}` — retry after the current run
finishes. Unrelated callers and threads run concurrently. If the lease
infrastructure itself is unavailable the request fails with `503` rather than
running unserialized. Every check that reads the thread's session (the thread
checks above, tool results, the shared-state baseline and form submissions)
runs under that lease, so no other run slips in between. The lease is renewed
while the run goes on, and a renewal that fails is retried until the lease
would really have lapsed. A run that loses its lease mid-flight (its renewals
failed for a whole lease TTL, or another holder took it) is cancelled and
reported in-band as a `RUN_ERROR` mentioning the lost lease; the client may
retry on the same `threadId`.

A thread is titled by the server. After a successful run, a session that has
no title yet gets one in the background, generated as by
[`GenerateSessionTitle`](#generatesessiontitle); a failed run adds none, and an
existing title, including one set with `UpdateSessionTitle`, is never
replaced. Neither the response nor the thread's next run waits for the title,
so it shows in `ListSessions` (app `agui`) a moment after the run ends.
Clients need not call `GenerateSessionTitle` for AG-UI threads.

#### Detached runs

By default a run lives inside its request: a client that disconnects (or
aborts the fetch, which is how AG-UI clients stop a run) cancels the run. A
client can instead ask for a **detached run**, one that keeps going when its
client leaves, with a Butter extension next to `butterA2UI`:

```json
{ "forwardedProps": { "butterRun": { "detach": true } } }
```

- **Shape.** `butterRun` is an object with a boolean `detach` and nothing
  else. Any other value, a missing `detach` or an unknown key is `400` before
  the stream opens. `{"detach": false}`, `null` or no `butterRun` at all is
  the default run, unchanged.
- **Bound threads only.** A detached run needs the thread's
  [UI binding](#a2ui-surfaces-result-cards-and-forms), which every thread the
  AG-UI endpoint creates carries. On a thread created before bindings existed,
  detaching is refused **before the stream opens** with `400` and
  `{"error": "…", "code": "thread_unbound"}`; run it without `butterRun`, or
  start a new thread. The thread checks of [Sessions](#sessions) (`403`) and
  every other validation still answer before anything is detached.
- **The run holds the thread.** The run, not the request, holds the thread's
  lease, until its terminal state is recorded and its terminal event is in
  its run log. Disconnecting, reloading or leaving the page ends only the
  response: the run goes on to its end, and everything it produces is
  persisted in the session as usual. A second `POST` on the thread meanwhile
  is `409`, as for any run.
- **The response observes the run's log.** A detached run's events go to its
  run log, and the response replays that log from `RUN_STARTED` and follows
  it: while it stays connected it receives every event up to `RUN_FINISHED`
  or `RUN_ERROR`, and it ends once the thread is free for the next run. A
  client that left can follow the run again with
  [`GET …/run`](#attaching-to-a-run), which serves the same sequence. While
  the run is quiet, the stream carries an SSE comment (`: heartbeat`) every
  15 seconds; AG-UI clients skip it. Two things differ from a run without
  the opt-in:
  - the stream always opens with a `STATE_SNAPSHOT`, right after
    `RUN_STARTED`, even when the client's `state` matches the session's;
  - consecutive `TEXT_MESSAGE_CONTENT` deltas of one message may arrive
    joined into one, after up to 50 ms.

  When the log cannot carry the run to its end, the stream ends with the
  [fallback marker](#the-fallback-marker) instead.
- **One run per `runId`.** `runId` names the request on its thread. A `POST`
  that repeats a `runId` the thread already ran detached is refused **before
  the stream opens** with `409` and `{"error": "…", "code": "run_exists"}`, so
  a retried request never runs the agent twice. Send a new `runId` for every
  run (the server generates one when it is missing); another thread may use
  the same one.
- **Invocation record.** A detached run has its own
  [Invocation](#invocation-object), with `source` `agui-detached`, `app_name`
  `agui` and the thread-scoped `request_id`
  `agui:{workspace}:{user}:agui-{threadId}:{runId}`.
  It goes `QUEUED` → `RUNNING` → `SUCCEEDED`, `FAILED` or `CANCELLED`.
  `CANCELLED` means a person stopped the run (see
  [Stopping a run](#stopping-a-run)). Every operational end is `FAILED`, with
  its reason in `error`, and the stream's `RUN_ERROR` carries the same reason:
  - the run exceeded the maximum run duration (`agui.max_run_duration` in the
    server config, 30 minutes by default);
  - a graceful shutdown of the server (on SIGTERM or SIGINT) ended it;
  - it lost the thread's lease.

  A failed run is never rerun: send the message again, as a new run.
- **Stop.** Aborting the request only detaches its observer. To end the run
  on purpose, from any Pod, send a [Stop](#stopping-a-run).
- **After a reload.** While the run goes on, the thread history and the UI
  snapshot answer at once with `running` and the thread as the run found it
  (see [Reads during a run](#reads-during-a-run)), and
  [attaching](#attaching-to-a-run) streams the rest of the run. The reads
  show the run's result once it ends.

Without the opt-in nothing changes: a disconnect cancels the run, and the run
is recorded as before. A Stop does not reach such a run, and it has no log to
attach to.

#### Stopping a run

```
POST /api/agui/:agent_id/threads/:thread_id/stop
```

Stops the thread's [detached run](#detached-runs), on whichever Pod runs it.
It takes no body and answers at once; it never waits for the run to end.

- **Checks.** The same auth, workspace header, `agent_id` and binding rules as
  the [thread history](#thread-history): the caller must reach the agent
  (`404` otherwise), and the thread must be the caller's, in this workspace,
  bound to this agent. Any other thread reaches nothing and answers `204`, so
  the endpoint reveals nothing about threads the caller does not own.
- **`202 Accepted`** when a detached run is in flight: the Stop is accepted,
  and the run ends shortly after. The body names the run that will end:

  ```json
  { "threadId": "t-1", "runId": "run-1", "invocationId": "0199…" }
  ```

- **`204 No Content`** when no detached run is in flight: the thread is idle,
  its run already ended, or its run was started without
  `forwardedProps.butterRun`. A Stop never reaches such a run, which still
  ends only when its request is aborted.
- **Idempotent.** A second Stop before the run ends answers `202` again and
  changes nothing; one after it answers `204`.
- **The stopped run** cancels its turn (a Pi or Cursor agent aborts its box
  session) and its [Invocation](#invocation-object) ends `CANCELLED`, with
  `error` `stopped by user`. A Stop accepted before the run settled always
  ends it `CANCELLED`, even when its turn had just finished. Its observers
  receive a `RUN_ERROR` with the stop code, which tells a Stop apart from a
  failure:

  ```
  data: {"type":"RUN_ERROR","code":"stopped","message":"stopped by user","runId":"run-1"}
  ```

- **Only that run.** A Stop reaches the run that held the thread when the
  Stop was accepted, never a later run on the thread: a Stop sent after a run
  ended answers `204` and leaves the next run alone.
- **Errors.** `400` without a `threadId`; `503` when the session store or the
  run state cannot be reached. Retry those.

[`CancelAgentInvocation`](#cancelagentinvocation) on a detached run's
Invocation, and [`DeleteSession`](#deletesession) on its thread, stop the run
the same way.

#### Attaching to a run

```
GET /api/agui/:agent_id/threads/:thread_id/run
```

Streams the thread's [detached run](#detached-runs) as AG-UI events over SSE,
from whichever Pod serves the request, so a client that reloaded, or opened
the thread elsewhere, follows the run again. It never starts a run.

Every detached run writes its events to a **run log**, kept in Redis (in
memory without Redis). The run's own `POST` response and every attach replay
that log, so they all see the same sequence.

- **Checks.** The same auth, workspace header, `agent_id` and binding rules
  as the [thread history](#thread-history). Any other thread answers `204`,
  so the endpoint reveals nothing about threads the caller does not own.
- **`204 No Content`** when there is no log to follow:
  - the thread is idle;
  - its detached run ended more than 5 minutes ago (the log's retention);
  - its run was started without `forwardedProps.butterRun`;
  - the thread was deleted.
- **`200 OK`** otherwise, with `text/event-stream`:
  - **Replay, then live.** The stream starts at the run's `RUN_STARTED`,
    under the run's own `runId`, carries every event the run sent so far,
    then each new one as it comes, and ends with the run's `RUN_FINISHED` or
    `RUN_ERROR`. A run that ended within the retention is replayed whole.
  - **Heartbeats.** While the run is quiet, the stream carries `: heartbeat`
    every 15 seconds; AG-UI clients skip it.
  - **Self-contained.** The stream opens with a `STATE_SNAPSHOT`, and its
    `butter.a2ui` events move the client on from the surfaces as they stood
    when the run started. That is what the thread reads return during the
    run (see [Reads during a run](#reads-during-a-run)), so the reads and the
    replay together rebuild the whole thread. One exception: when the run's
    first turn answered a form, the snapshot read during the run no longer
    lists that form, and the replay still ends by marking it answered.
    Ignore an envelope for a surface you do not hold.
  - **Observers are independent.** Disconnecting ends only that observer; the
    run, and every other observer, go on.
- **Errors.** `400` without a `threadId`; `503` when the session store, the
  run state or the run log cannot be read. Retry those.

A typical client, after a reload: read the [thread history](#thread-history)
and the [UI snapshot](#ui-snapshot); when the history reports `running`,
attach and render the replay as the reply in progress. When attaching answers
`204`, or the stream ends with the fallback marker, poll the history until
`running` is gone, then read the history and the UI snapshot again.

##### The fallback marker

An observer that cannot follow the run from `RUN_STARTED` to its end ends its
stream with a Butter `CUSTOM` event instead of the run's end, and the client
reads the thread instead:

```
data: {"type":"CUSTOM","name":"butter.fallback","value":{"threadId":"t-1","runId":"run-1","reason":"truncated"}}
```

- **`reason`** says why:
  - `truncated`: the log stopped short of the run's end. The run's events
    outgrew the log's limits, the log fell behind its store, or the run ended
    without its last events reaching the log.
  - `expired`: the log is gone, after its retention or because the thread
    was deleted.
  - `lost`: the run lost the thread without its end reaching the log, as
    when the server running it died; also when the log could not be read for
    15 seconds.
- **The run is not affected.** It goes on to its end, and its Invocation
  record and the thread's session hold everything it produced.
- **It can end any observer**, the run's own `POST` response included.
- **Always a valid stream.** A stream that carried no event yet opens with
  `RUN_STARTED` before the marker.
- **No `RUN_ERROR` follows** it: the run did not fail.

##### Limits

- **Size.** A run log holds at most 50,000 events and 8 MiB of encoded
  events. A run that outgrows either goes on; its log ends there, and its
  observers get the marker (`truncated`).
- **Text.** Consecutive `TEXT_MESSAGE_CONTENT` deltas of one message are
  joined in the log, each held at most 50 ms.
- **Retention.** A log lasts while its run goes on, and 5 minutes after the
  run ended. The run of a server that died stops renewing its log, which
  lapses within 5 minutes, as its run state does. Deleting the thread drops
  the log at once.
- **The run never waits for the log.** Its events are queued and written in
  the background. If the log's store falls more than 8 MiB behind, the log
  stops short (`truncated`). A run that ended waits at most 10 seconds for
  its last events to reach the log before it frees the thread.

#### Message content

The trailing user message's `content` is a string or an array of AG-UI content
parts. A string is one text part. Each part of an array becomes one part of
the turn, in order:

| Part | Shape |
|---|---|
| Text | `{"type": "text", "text": "…"}`. Blank text is dropped. |
| Image | `{"type": "image", "source": {"type": "data", "value": "<base64>", "mimeType": "image/png"}}` |
| Image, legacy shape | `{"type": "binary", "mimeType": "image/png", "data": "<base64>"}` |

```json
{
  "id": "m1",
  "role": "user",
  "content": [
    { "type": "text", "text": "What is in this picture?" },
    { "type": "image", "source": { "type": "data", "value": "iVBORw0KGgo…", "mimeType": "image/png" } }
  ]
}
```

This is how `@assistant-ui/react-ag-ui` sends image attachments. A message with
only an image is a valid turn.

The limits are the ones [`StreamAgent`](#streamagent) applies to `parts`:

- `mimeType` is `image/jpeg`, `image/png`, `image/gif` or `image/webp`;
- an image is at most 10 MiB once decoded, and a message carries at most 10;
- a text part, string content included, is at most 1 MiB;
- a message is at most 20 MiB, its text plus its decoded image bytes.

A message that breaks a limit is a `400` before the stream opens, and nothing
runs. These parts are a `400` too:

- an image with a `url` source: the server never fetches a URL, so send the
  image inline as a `data` source;
- a `binary` part without `data`, which is a `url` or `id` reference;
- `audio`, `video` and `document` parts.

**Request size.** The request body is capped at 32 MiB. One message at the
limits fits, with its images base64-encoded. A larger body is a `413` with
`{"error": "request body exceeds 33554432 bytes; send only the trailing message"}`
before anything runs.

Only the trailing message is read, so send only that: the trailing user
message, or the trailing tool results. A client that re-sends the whole
transcript also re-sends every earlier image, and a thread with enough of them
outgrows the cap. `@assistant-ui/react-ag-ui` does re-send it on every run:
its `resumeTranscript: "appended"` option trims only the runs that answer an
Interrupt. Trim `messages` before the request goes out.

#### Human-in-the-loop

When a Workflow Agent pauses on a Human Input node, the run ends with an
interrupt outcome rather than an error:

```json
{
  "type": "RUN_FINISHED",
  "threadId": "t-1",
  "runId": "run-1",
  "outcome": {
    "type": "interrupt",
    "interrupts": [{ "id": "int-7", "reason": "human_input", "message": "Approve?" }]
  }
}
```

Answer it by posting to the same `threadId` with a `resume` array addressing the
interrupt by id:

```json
{
  "threadId": "t-1",
  "runId": "run-2",
  "messages": [],
  "resume": [{ "interruptId": "int-7", "status": "resolved", "payload": "approved" }]
}
```

Addressed resume takes precedence over Butter's implicit oldest-first matching,
so answering out of order works when several interrupts are pending. A resume
may answer any subset of the pending interrupts — at most one entry per
`interruptId`, a duplicate is `400` — and the rest stay pending: Butter has no
cancel. The `RUN_FINISHED` outcome lists the interrupts the run raised; for a
client that negotiated [A2UI](#a2ui-surfaces-result-cards-and-forms) it lists
**every** interrupt still open on the thread, however the others were answered,
so the client's pending set and its forms match the session.

A Human Input node with a [form](#humaninputform-object) appends field
instructions to its question (`message`), so clients without A2UI can still tell
the user what to answer; they may reply in plain text or JSON text. A2UI clients
also receive the form itself — see [Human Input forms](#human-input-forms).

#### Frontend tools

`tools` declares tools that execute **on the client**. Each declaration is
`{name, description, parameters}` where `parameters` is a JSON Schema for the
arguments; it is passed to the model untouched. The declarations apply to that
one run only — Butter never executes them.

When the agent calls a frontend tool, the server emits the standard
`TOOL_CALL_START` / `TOOL_CALL_ARGS` / `TOOL_CALL_END` sequence and the run ends
with a plain success `RUN_FINISHED` — no `TOOL_CALL_RESULT` follows. The
trailing unanswered tool call is the signal: execute the tool, then start a new
run on the same `threadId` whose `messages` **end with** the result as a
tool-role message:

```json
{
  "threadId": "t-1",
  "runId": "run-2",
  "tools": [ … same declarations … ],
  "messages": [
    { "id": "m1", "role": "user", "content": "deploy it" },
    { "id": "m2", "role": "assistant", "toolCalls": [
      { "id": "fc-1", "type": "function", "function": { "name": "confirm", "arguments": "{…}" } }
    ]},
    { "id": "m3", "role": "tool", "toolCallId": "fc-1", "content": "{\"approved\":true}" }
  ]
}
```

The result is paired to the pending call by `toolCallId` and validated against
the server-side session before anything runs: a result without `toolCallId`, a
duplicate result, or a `toolCallId` the session is not waiting on is a `400`,
and completed work is never re-run — the agent resumes from history with the
result injected. JSON-object `content` is passed to the model as-is; any other
string is wrapped as `{"result": "…"}`; a tool message carrying `error` is
surfaced to the model as `{"error": "…"}`. Send the same `tools` on the
follow-up request so the resumed turn can keep calling them.

#### Shared state

Shared state is the server-side session's state map (what agents write via
`output_key` and tool state writes), and the **server owns it** — state flows
server → client only:

- When the client's `state` is absent or diverges from the authoritative
  state, the run opens with a `STATE_SNAPSHOT` right after `RUN_STARTED` that
  replaces the client's mirror. A client-modified `state` is never adopted;
  the corrective snapshot is the conflict answer, in-band and visible.
- When the client's `state` matches, no snapshot is sent.
- State changes during the run arrive as `STATE_DELTA` events carrying RFC
  6902 (JSON Patch) operations against the client's current mirror, including
  a trailing delta before `RUN_FINISHED` for writes that land at the end of
  the turn (`output_key`).
- ADK's scoped keys (`app:…`, `user:…`, `temp:…`) never leave the server.

`state` must be a JSON object (or null); anything else is `400`. Send the
mirror back on each request — it is how the server knows whether the client
needs a re-baseline.

#### A2UI surfaces (result cards and forms)

Butter can render [A2UI v0.9.1](https://a2ui.org/specification/v0.9.1-a2ui/)
surfaces inside the conversation: **read-only result cards** a model produces,
and **forms** for Workflow Human Input nodes. AG-UI stays the transport; A2UI is
the content format. Everything below is a Butter extension of AG-UI, not an
A2UI-standard AG-UI binding.

**Negotiation.** A client opts in per run through `forwardedProps`:

```json
{ "forwardedProps": { "butterA2UI": { "version": "v0.9.1", "catalogs": ["butter-basic-v1"] } } }
```

The declaration only selects what the server already ships — it never uploads
components or schemas. Without it, or with a version or catalog Butter does not
serve, the run is plain AG-UI: no `CUSTOM` events and no `render_ui` tool. A
`butterA2UI` value that is not shaped like the object above is `400`. A2UI also
needs the thread's **UI binding**: a session created by the AG-UI endpoint is
bound to its creator's principal, workspace, `agent_id` and `threadId`. A
session created before A2UI existed has no binding: the run is plain text chat
and no UI is exposed or accepted. Reusing a bound `threadId` under another
agent is refused before the stream opens, and under another workspace it is
another thread (see [Sessions](#sessions)).

**Events.** Each A2UI message arrives as one AG-UI `CUSTOM` event named
`butter.a2ui`:

```json
{
  "type": "CUSTOM",
  "name": "butter.a2ui",
  "value": {
    "version": "v0.9.1",
    "surfaceId": "card-3f2a…",
    "kind": "card",
    "revision": 2,
    "seq": 0,
    "threadId": "t-1",
    "runId": "run-2",
    "messageId": "…",
    "envelope": { "version": "v0.9.1", "updateComponents": { "surfaceId": "card-3f2a…", "components": [ … ] } },
    "fallback": "Deploy summary: production, healthy."
  }
}
```

- `envelope` is one complete A2UI server-to-client message (`createSurface`,
  `updateComponents`, `updateDataModel` or `deleteSurface`); token streams are
  never split into envelopes.
- `revision` is server-assigned per surface and grows with every persisted
  change; `seq` orders the envelopes of one revision. Apply an event only when
  `(revision, seq)` is past what you applied for that surface, so a replay
  never overwrites newer content; a deleted surface never returns.
- `threadId` / `runId` / `messageId` associate the envelope with the run and
  assistant message that produced it.
- `fallback` is readable text for when the surface cannot be rendered.
- `kind: "form"` events also carry `form` (see [Human Input forms](#human-input-forms)).

Events are sent only after the change they describe is persisted; a client that
misses them (disconnect, refresh) recovers from the [UI snapshot](#ui-snapshot).

**Catalog `butter-basic-v1`.** Components follow A2UI's basic catalog where one
exists; every component is `{"id", "component", …properties}` and references
children by id (templates are not supported). Text is plain text: no HTML,
and no URLs of any kind (`scheme://…`, `javascript:`), in component text, data
or `fallback` — links belong in the model's text answer.

| Component | Properties | Who may use it |
|---|---|---|
| `Card` | `child` | model, forms |
| `Column` / `Row` | `children`, `justify?`, `align?` | model, forms |
| `Text` | `text`, `variant?` (`h1`–`h5`, `caption`, `body`) | model, forms |
| `KeyValue` | `label`, `value` | model |
| `Status` | `text`, `tone?` (`neutral`, `info`, `success`, `warning`, `error`) | model |
| `Divider` | `axis?` | model |
| `FluidAIWorkloads` | no model properties; fixed read-only illustration | model |
| `AnalyticsChart` | `data` (up to 24 `{label, value}` points or a data-model path), `title?` | model |
| `CodeBlock` | `code` (bounded plain text or a data-model path), `language?`, `title?` | model |
| `HaloProgress` | `value` (finite number or data-model path), `max?` (default 100), `label?`, `tone?` | model |
| `TextField` | `name`, `label`, `value`, `variant?`, `hint?`, `required?`, `maxLength?` | server-built forms only |
| `ChoicePicker` | `name`, `label`, `value`, `options`, `variant: "mutuallyExclusive"`, `hint?`, `required?` | server-built forms only |
| `Button` | `child`, `variant?`, `action` | server-built forms only |

A text property is a literal string or `{"path": "/key"}` bound to the
surface's data model; function calls are not part of the catalog.

##### Result cards: `render_ui`

In a negotiated, bound run every LLM agent is offered a `render_ui` tool,
unless its [Card Policy](#agent-card-policy) turns cards off. Pi agents can
also use the host-tool relay described below; Cursor, remote agents and
non-AG-UI entry points do not get this tool:

```json
{
  "surface_id": "card-3f2a…",
  "messages": [
    { "updateComponents": { "components": [ … ] } },
    { "updateDataModel": { "path": "/", "value": { … } } }
  ],
  "fallback": "Plain-text version of the card"
}
```

- Omit `surface_id` to create a card; the server assigns the id and returns it
  (`{"surface_id", "revision", "status": "created"}`). A new card needs an
  `updateComponents` message with a `root` component and a `fallback`.
  `createSurface` is never accepted from the model.
- Pass an existing `surface_id` of **this conversation** to update the card
  (send only the components that change and/or new data) or remove it with
  `{"deleteSurface": {}}`. The client re-renders the same surface; deleting
  frees its slot. A form is never addressable.
- A call is validated whole — catalog, properties, references, cycles,
  lifecycle and limits — before anything is written. An invalid call changes
  nothing and returns a readable tool error the model can act on. Limits: 100
  components per card, 64 KiB of messages per call, 20 cards per session, and
  256 KiB of stored components and data per card.
- After 3 failed calls in a row within one run, `render_ui` refuses every
  further call in that run and tells the model to answer in text. A
  successful call resets the count; the next run starts from zero.
- Cards live in a hidden namespace of the session's state (`butter:a2ui:*`),
  never in AG-UI shared state: `STATE_*` events do not carry them and a
  client's `state` cannot create or change them.

**Pi Result Cards (ButterBox host-tools v1).** Deploy a Box containing
[butter-box#30](https://github.com/orvice/butter-box/pull/30) first. Butter
checks the live session's extension readiness, protocol version and pinned
contract SHA-256 before enabling `render_ui` on that submission. An old Box,
missing extension or incompatible contract stays text-only. The runner reads
`ListHostCalls`, applies the same catalog/limits/failure guard as the ADK tool,
records the call/result and card delta in the session, then returns the exact
receipt via `RespondHostCall`. A lost receipt response retries that receipt,
not the prompt or the card write. The existing `butter.a2ui`, UI Snapshot,
Thread History and Run Log formats are unchanged.

Pi keeps its box-owned behavior configuration: its own `config.result_cards`
field is still rejected. A parent Agent's `DISABLED` policy suppresses the
relay; Box v1 owns the tool description and does not support the parent's
`PREFERRED` presentation hint. No instruction is injected to emulate it.
Host authorization cannot renew in v1 and is bounded to 24 hours: a run with
no finite deadline, or a deadline beyond the Box's advertised maximum, stays
text-only rather than silently shortening execution. Ordinary text runs keep
`max_run_seconds=0`'s unlimited behavior. Pi's native extension dialogs are
not Human Input Forms; form/approval mapping remains deferred.

##### Human Input forms

A Human Input node with a `form` pauses as usual (`RUN_FINISHED` with an
interrupt outcome) and, for A2UI clients, also streams a server-built form
surface bound to that interrupt. The form's `CUSTOM` values carry:

```json
"form": {
  "interruptId": "ask-8c1…",
  "token": "…",
  "revision": 1,
  "title": "Deploy approval",
  "question": "Approve this deploy?",
  "fields": [
    { "name": "env", "label": "Environment", "required": true, "type": "single_choice",
      "options": [{ "value": "prod", "label": "Production" }, { "value": "staging", "label": "Staging" }] },
    { "name": "reason", "label": "Reason", "hint": "Why now?", "type": "text", "maxLength": 200 }
  ]
}
```

The binding (surface, token, revision, interrupt) and the field rules are fixed
by the server when the node pauses and persisted with its Interrupt; neither the
model nor the client can choose them, and later edits to the node's config do
not change a form already shown. The form's data model holds only the
client's local draft — nothing is sent until the user submits.

Submit through the existing `resume` branch, with a `butterForm` payload:

```json
{
  "threadId": "t-1",
  "runId": "run-3",
  "messages": [],
  "forwardedProps": { "butterA2UI": { "version": "v0.9.1", "catalogs": ["butter-basic-v1"] } },
  "resume": [{
    "interruptId": "ask-8c1…",
    "status": "resolved",
    "payload": { "butterForm": {
      "version": "v0.9.1",
      "surfaceId": "form-5d0…",
      "revision": 1,
      "token": "…",
      "values": { "env": "prod", "reason": "hotfix" }
    } }
  }]
}
```

Under the thread's session lease, before anything runs, the server checks the
caller's binding, that `surfaceId` / `token` / `revision` belong to a form of
this session built for exactly this `interruptId`, that the interrupt is still
pending, and the field rules. A rejection answers before the stream opens —
nothing is appended, the agent does not run, and no other interrupt is answered
instead:

| Status | `code` | When |
|---|---|---|
| `400` | `form_unknown` | unknown, forged or expired form (wrong token, surface or interrupt, a thread without a UI binding, or a thread of another workspace); another user's or agent's thread is refused earlier with `403` (see [Sessions](#sessions)) |
| `409` | `form_answered` | the form was already submitted |
| `409` | `form_stale` | `revision` is not the form's current one |
| `422` | `form_invalid` | invalid values, listed per field: `{"error": "…", "code": "form_invalid", "fieldErrors": {"reason": "must be at most 200 characters"}}` |

A malformed `butterForm` wrapper is a plain `400`, and a busy thread the usual
`409` before any of these checks. Branch on `code`, not on the message.

Values must be strings: a single-choice answer is one of the option values.
Unknown fields, missing required fields, over-long text (characters, not
bytes; text is trimmed) and non-option choices are rejected. An accepted
submission is delivered to the workflow as the ordinary string payload of the
interrupt — a JSON object text with **every configured field, in configured
order, and nothing else**; an unanswered optional field is `""`:

```json
{"env":"prod","reason":"hotfix","note":""}
```

That string is what the session stores. Note that ADK's workflow engine parses
a JSON answer when it resumes and hands the successor node the parsed object:
an AGENT successor receives it re-encoded as JSON text with the keys in
alphabetical order, and a ROUTER successor matches that JSON text against its
route labels (so it takes the default edge unless a label is the whole JSON
text). The same holds for any reply a person types as JSON. The run then
marks the form answered with `updateDataModel` on `/status` (value
`"answered"`, revision 2) so clients disable it; the same happens when the
interrupt is answered any other way (plain resume, implicit text reply).
Resubmitting an answered form is `409` with `code: "form_answered"`;
exactly-once execution across systems is not promised. `status: "cancelled"`
stays rejected.

Text replies keep their existing semantics (implicit oldest-first resume,
ADR-0002): the form's rules bind only form submissions.

##### UI snapshot

```
GET /api/agui/:agent_id/threads/:thread_id/ui
```

Returns a thread's current read-only cards and unanswered forms, rebuilt from
the persisted session; it never starts a run. Use it after a refresh or a
dropped stream, then keep applying live `CUSTOM` events (the `(revision, seq)`
rule makes the two safe to combine).

```json
{
  "version": "v0.9.1",
  "catalogId": "butter-basic-v1",
  "threadId": "t-1",
  "surfaces": [
    { "surfaceId": "card-3f2a…", "kind": "card", "revision": 2, "runId": "run-1", "messageId": "…",
      "fallback": "…", "envelopes": [ { "version": "v0.9.1", "createSurface": { … } }, … ] },
    { "surfaceId": "form-5d0…", "kind": "form", "revision": 1, "fallback": "…", "form": { … }, "envelopes": [ … ] }
  ]
}
```

Each surface's `envelopes` rebuild it from nothing. The same auth, workspace
header and `agent_id` rules as `POST` apply; a thread without a session,
without a binding, or bound to another user, workspace or agent answers with
no surfaces rather than revealing it. The read takes no lease and never waits
for a run: while one is in flight it answers with `running` and the surfaces
as the run found them (see [Reads during a run](#reads-during-a-run)).

The dashboard's Chat (`/chat`) opens the thread its URL names
(`?thread=<id>`), with the agent the thread's binding names. When it opens a thread it reads the
snapshot together with the [thread history](#thread-history) and shows each
restored surface in the reply that produced it. A surface whose reply is not
in the history appears on its own, with a note that it comes from earlier in
the conversation. An unsent form draft is not restored.

#### Thread history

```
GET /api/agui/:agent_id/threads/:thread_id/messages
```

Returns a thread's conversation as AG-UI messages, rebuilt from the persisted
session; it never starts a run. A client hydrates its thread with it and keeps
sending only the trailing message, as before.

```json
{
  "threadId": "t-1",
  "messages": [
    { "id": "…", "role": "user", "content": "Which tickets expire soon?" },
    { "id": "…", "role": "assistant", "content": "Two tickets expire this month.",
      "toolCalls": [{ "id": "call-1", "type": "function", "function": { "name": "queryRecords", "arguments": "{…}" } }] },
    { "id": "result:call-1", "role": "tool", "toolCallId": "call-1", "content": "{…}" }
  ],
  "interrupts": [{ "id": "…", "reason": "human_input", "message": "Approve the refund?" }],
  "surfaces": [{ "surfaceId": "card-3f2a…", "messageId": "…" }]
}
```

- **`messages`** is AG-UI `Message[]`, oldest first.
  - **A user turn is a `user` message.** Its `content` is the text while the turn was only text. A turn that carried images has AG-UI content parts instead, its text and its images in the order sent. Each image is inline, as a `data` source in the shape a client sends (see [Message content](#message-content)), so an image-only turn is kept, and a thread with many images makes a large response.
  - **Each run is one `assistant` message.** Everything the agent produced between two user turns goes in it, as the run streamed it.
  - **Tool calls** keep the session's FunctionCall IDs. Each result follows as a `tool` message whose content is the result's JSON.
  - **Answers to Human Input nodes are `user` messages.** A typed answer is its text. A form's answer is the title, then one `Label: value` line per field. The question it answered is part of the assistant message before it.
- **Hidden, as in the live stream:** thoughts, the request-input handshake, and `render_ui` calls.
  - A card shows up through `surfaces` instead.
  - A tool call appears only with its result, or while the session still waits for a result from the client. So a client that cancels unresolved calls before sending never sends a result the server would reject.
- **`interrupts`** are the Interrupts still open, exactly as the last run's `RUN_FINISHED` reported them. Attach them to the last assistant message.
- **`surfaces`** gives, for each surface the UI snapshot restores, the assistant message that produced it (`messageId`).
- **`running`** names the run in flight, `{"runId": "…", "invocationId": "…"}`, and is absent when there is none. While it is present, `messages` end with the turn that started the run. The rest of the run comes through the run itself, which a detached run's client can [attach to](#attaching-to-a-run); see [Reads during a run](#reads-during-a-run).
- **`lastRun`** reports how the thread's latest run ended when it did not succeed, so a client can show the outcome after a reload and offer the input again: `{"status": "failed", "error": "…", "input": "…"}`.
  - `status` is `failed`, or `cancelled` when a person stopped the run.
  - `error` is the reason the run's [Invocation](#invocation-object) records, meant to be shown as it is.
  - `input` is the text the user sent, as the record keeps it: a longer text is cut to its first 4096 bytes and ends with `…`, and a turn with no text, such as a form answer, tool results or only images, has none.
  - It comes from the run's Invocation record: a detached run's own, or the runner's for a run without the opt-in, where a client that disconnected reads as `failed`.
  - It is absent while a run is in flight, and once a later run succeeds.

The same auth, workspace header, `agent_id` and binding rules as the UI
snapshot apply, and like it the read takes no lease. A thread the caller does
not own answers with an empty history, with neither `running` nor `lastRun`.

#### Reads during a run

The UI snapshot and the thread history never wait for a run. While a run
holds the thread, detached or not, each answers `200` at once with the run it
found, and leaves out what the run has stored so far:

```json
{ "running": { "runId": "run-2", "invocationId": "0199b2c4-…" } }
```

- **Kept:** the events from before the run, and the turn the run started
  from: the user's message, a Human Input answer or tool results. A client
  already shows that turn, and a reply it resumes belongs under it.
- **Left out:** everything else the run has stored, though it is already
  persisted. That covers its text, tool calls and results, the Interrupts it
  raised, and the cards it created, changed or deleted. It reaches a client
  through the run itself (for a detached run, also by
  [attaching](#attaching-to-a-run)), or in the first read after the run ends.
- **Answered Interrupts:** an Interrupt that the run's first turn answered is
  not in `interrupts`, and its form is not in the snapshot.
- **The UI snapshot** is cut at the same point: the cards as they stood before
  the run, and the forms still open after its first turn.
- **Consistency:** a read holds no lock. It starts over when a run starts or
  ends while it reads, so it never shows half a run. When a run has just
  started and not yet stored its first turn, the read waits a moment for it,
  under a second in all, then answers without it.
- **After the run** the reads show everything it stored, and no `running`. A
  detached run's state is kept, marked ended, as long as its log, so that
  attaching still finds the run; the reads never take it for a run in flight.
- **A server that dies mid-run:** its run reads as running until its run
  state lapses with its lease, at most 5 minutes later.
- **Errors:** `503` when the run state or the session cannot be read, or when
  runs kept starting and ending through every attempt of one read. Retry. An
  empty thread is only ever one without messages.

The history and the snapshot are separate reads. A client that loads both
together, as the dashboard's Chat does, can compare their `running` to tell
whether a run started or ended in between. Runs without the opt-in are read
the same way: their threads no longer answer `409` to reads either.

The dashboard's Chat treats a thread as running when either read names a
run. It shows the conversation the reads return with the run's reply as
running, and [attaches](#attaching-to-a-run) to the run the history names:
the replay rebuilds the reply, which then streams on as the run goes, as for
a run the page started. The run's `butter.a2ui` events move its cards and forms, its
`STATE_*` events the shared state, and its `RUN_FINISHED` or `RUN_ERROR` ends
the reply, with the questions the run left open or the notice of a run that
failed or was stopped. Stop [stops the run](#stopping-a-run), then ends the
stream at once.

Chat waits the run out instead, as a typical client does:
- when attaching answers `204` or fails;
- when the stream ends with the [fallback marker](#the-fallback-marker) or
  breaks off;
- when the stream replays another run than the one the history named, or
  only the snapshot named a run. That run started after the history was
  read, and the history lacks its turn;
- when a run it started itself ends its own `POST` stream with the fallback
  marker. The reply keeps what streamed, as running, and the page does not
  attach: the run's log would end the same way.

It then keeps the composer disabled, and reads the history again with backoff
(one second, then doubling up to five), and once the history names no run,
the snapshot too. When neither names a run, it shows the thread as that read
has it, in place of what streamed. A Stop sent meanwhile has the next read go
out at once. While it waits, a read that fails with `502`, `503` or `504`, or
gets no answer, is tried again; any other failure ends the wait, and the page
offers Retry. The read that opens the thread is never tried again on its own,
and no read is retried on a `409`.

#### Not supported yet

These are rejected with `400` rather than silently ignored, so a client never
believes a capability took effect:

| Field | Reason |
|---|---|
| `resume[].status: "cancelled"` | Butter cannot abandon a pending Interrupt or tool call; the workflow would stay paused forever |
| Content parts with a `url` source, and `binary` parts without `data` | The server never fetches a URL; send images inline |
| `audio`, `video` and `document` content parts | Only text and images reach the agent |

A missing `threadId`, a `resume` entry without `interruptId`, a nameless or
duplicate tool declaration, and a `messages` array with no trailing user
message (or tool results) are also `400`, and so is a message past the
[content limits](#message-content). A request body over 32 MiB is `413`.

---

### Uploads

All upload endpoints use the same auth middleware as the rest of `/api`.
They require S3-compatible static storage to be enabled with `static.s3_bucket`
in config. See [storage.md](storage.md) for full object storage setup,
authorization details, and response examples.

Uploads intentionally stay as **REST multipart** endpoints (not ConnectRPC):
browsers upload via `FormData`, and the dashboard persists the returned URL
through `AuthService.UpdateProfile` (user avatars) or agent metadata updates
(agent icons). See [storage.md](storage.md) §7.

#### Upload current user avatar

```
POST /api/uploads/avatar
```

Multipart form:

| Field | Required | Description |
|-------|----------|-------------|
| `file` | yes | Avatar image bytes |
| `content_type` | no | Overrides the form part content type; must be PNG, JPEG, GIF, or WebP |

Uploads an avatar for the authenticated user and returns:

```json
{
  "key": "butter/avatars/user/u-123/20260518123045-9f3a1b2c.png",
  "url": "https://cdn.example.com/butter/avatars/user/u-123/20260518123045-9f3a1b2c.png",
  "content_type": "image/png",
  "size": 24580
}
```

#### Upload avatar for owner

```
POST /api/uploads/avatar/:owner_kind/:owner_id
```

Uploads an avatar for another owner. Admins may upload for any owner. Non-admin
users may upload their own `user` avatar and may upload `agent` icons in their
current workspace.

The agent need not exist yet, so a client can upload the icon first and create the
agent with the returned `url` in `metadata.icon_url`. Do that soon: of the icons that
no agent of the workspace shows, only the 10 newest are kept, and of the pictures a
user does not show as well. An icon is for the workspace it was uploaded in. See
[storage.md](storage.md) §7.

#### Upload static asset

```
POST /api/uploads/static
```

Admin only. Multipart form:

| Field | Required | Description |
|-------|----------|-------------|
| `file` | yes | Asset bytes |
| `name` | no | Object name; defaults to the uploaded filename |
| `content_type` | no | Overrides the form part content type |

Stores the asset under `<static.key_prefix>/static/<name>` and returns the same
response shape as avatar uploads.

### Workspace MCP Endpoint

```
ANY /api/workspaces/:workspace_id/mcp
```

Connect an MCP client with Streamable HTTP and send
`Authorization: Bearer <token>`. An API token is bound to its workspace and the
URL must name that workspace. For a signed-in user, access follows workspace
membership or global admin status.

| Tool | Result |
|------|--------|
| `workspace_info` | Current workspace |
| `list_agents`, `get_agent` | Configured agents, and one agent with its `version`, its credentials redacted |
| `update_agent` | Updated agent and new `version` (dedicated token required) |
| `list_mcp_servers` | Configured external MCP servers with credentials redacted; `url` is the address only, without path and query |
| `list_automations` | Names, enabled states, and trigger types of automation definitions |
| `get_automation` | One automation definition and its opaque `version` |
| `list_automation_runs`, `get_automation_run` | Runs (newest first) and one run with each step's status; the run id is the same one Dashboard and the mobile app show |
| `create_automation` | Creates a manual or scheduled automation with agent steps (dedicated token required) |
| `run_automation` | Starts an automation now and returns the run to follow with `get_automation_run` (dedicated token required) |
| `update_automation` | Updated definition and new `version` (dedicated token required) |

The tools that write take a dedicated token. A workspace owner or global admin gets
one in Dashboard **API Tokens** by choosing one or both options:

| Option | Scope | Tools |
|--------|-------|-------|
| **Allow editing automations through MCP** | `mcp:automations:write` | `create_automation`, `run_automation`, `update_automation` |
| **Allow editing agents through MCP** | `mcp:agents:write` | `update_agent` |

Such a token works only at this endpoint, and has no file tools. General API tokens
and signed-in users can use the read tools and the existing file tools.

#### Updating an agent

Read the agent with `get_agent` and pass the returned version to `update_agent`:

```json
{
  "agent_id": "planner",
  "expected_version": "<version from get_agent>",
  "changes": {
    "description": "Plans the week",
    "config": { "instruction": "You plan the week.", "mcp_server_ids": ["notion"] }
  }
}
```

`changes` accepts `display_name`, `description`, `labels`, `child_agent_ids`, and
in `config` every field of [AgentConfig](#agentconfig-object) but `mcp_servers`.
Each named field replaces that field as a whole, so send full lists and full nested
objects. Fields that are not named are kept, also in `config`. `null` or an empty
value clears a field.

- The update is checked like one from the Dashboard and takes effect from the
  agent's next turn. If the agent cannot be rebuilt with it, for example because it
  names an MCP server that does not exist, nothing is changed.
- If somebody saved the agent since it was read, the tool refuses: read it again
  before retrying.
- Inline `mcp_servers`, `metadata`, and the switches `enable_a2a`,
  `enable_openai_api` and `enable_agui` are changed in the Dashboard. The first two
  can hold credentials, which `get_agent` redacts; an update leaves them as they are.
- In a workspace whose Agent Content comes from a Git repository, `description`,
  `instruction` and `global_instruction` are refused and have to be changed there.
- Agents cannot be created, deleted or restored here.

#### Updating an automation

For an update, first read the automation with `get_automation` and pass the
returned version to `update_automation`:

```json
{
  "name": "daily-summary",
  "expected_version": "<version from get_automation>",
  "changes": { "enabled": false }
}
```

`changes` accepts `enabled`, `trigger`, `conditions`, `steps`, and `policy`; fields not named are kept. The same
`AutomationService` update (partial merge plus `expected_version` conflict check) backs Dashboard, the mobile app and this tool.
Each supplied field replaces that field. Use `conditions: []` to clear conditions
or `policy: null` to clear the policy. For steps, send the full ordered list.
If another update has saved a newer version, read it again before retrying.
Successful changes take effect through the automation scheduler. In a
multi-instance deployment, the scheduler leader picks up changes from other
instances on its next lease tick.

Webhook connection settings and trigger tokens are omitted from reads. Include
each existing Webhook step by its name and type when sending the step list.
You can move it or replace its execution policy. Use Dashboard to add, remove,
or configure a Webhook step or trigger.

### MCP Gateway

```
POST   /api/workspaces/:workspace_id/mcp-gateway/:server_id
DELETE /api/workspaces/:workspace_id/mcp-gateway/:server_id
```

Lets an MCP client such as Claude Code or Cursor use an MCP server of a workspace
with a gateway key. Butter adds the server's own credentials, lets through only the
tools that the key may use, and [records each call](#mcpgatewayservice). The client
never sees the credentials. The reasons behind the design are in
[ADR-0023](adr/0023-mcp-gateway.md).

Each server has an address of its own and keeps its tool names. It has to belong to
the workspace (install a global preset first) and to have the transport
`MCP_SERVER_TRANSPORT_STREAMABLE_HTTP`. `:server_id` is the `id` of the
[MCPServer](#mcpserver-object), percent-encoded if an older ID needs it. One with a
`/` in it cannot be reached.

#### Sending the key

Owners and admins create keys with
[`CreateMCPGatewayKey`](#createmcpgatewaykey) or in the dashboard. A client sends its
key in either header:

```
Authorization: Bearer mgw_...
X-MCP-Key: mgw_...
```

When `X-MCP-Key` is there, only it counts, even if it is wrong and the other one is
right. Nothing but a gateway key works here, and a gateway key works nowhere else:
sessions, the root token and API tokens are answered with `401`, also with
`auth.allow_unauthenticated`. The answers have no CORS headers, so pages of other
websites cannot read them.

#### Configuring clients

**Claude Code** ([documentation](https://code.claude.com/docs/en/mcp)):

```bash
claude mcp add --transport http butter-notion \
  "https://butter.example.com/api/workspaces/<workspace_id>/mcp-gateway/notion" \
  --header "Authorization: Bearer mgw_..."
```

This adds the server to the current project; `--scope user` adds it to all of yours.
In a `.mcp.json` that a team shares, leave the key to an environment variable. The
entry needs its `type`:

```json
{
  "mcpServers": {
    "butter-notion": {
      "type": "http",
      "url": "https://butter.example.com/api/workspaces/<workspace_id>/mcp-gateway/notion",
      "headers": { "Authorization": "Bearer ${BUTTER_MCP_KEY}" }
    }
  }
}
```

Prefer `Authorization` here: Claude Code reports a refused key as a failed
connection, whereas it takes a `401` after any other header for a server to sign in
to. It gives a server 60 seconds to begin an answer. For slower tools, set `timeout`
(in milliseconds) in the entry, or `MCP_TIMEOUT`.

**Cursor** ([documentation](https://cursor.com/docs/mcp)), in `~/.cursor/mcp.json`, or
in `.cursor/mcp.json` for one project:

```json
{
  "mcpServers": {
    "butter-notion": {
      "url": "https://butter.example.com/api/workspaces/<workspace_id>/mcp-gateway/notion",
      "headers": { "Authorization": "Bearer mgw_..." }
    }
  }
}
```

Cursor also replaces `${env:NAME}` in `headers`.

Both clients were tried with both headers against Butter (Claude Code 2.1.358 and the
Cursor CLI 2026.07.16): they connect, and Cursor listed only the tools that the key may
use.

#### What is passed on

- **Requests**: `initialize`, `server/discover`, `ping`, `tools/list`, `tools/call`.
- **Notifications**: `notifications/initialized`, `notifications/cancelled`,
  `notifications/progress`, `notifications/roots/list_changed`.
- **Responses** of the client to what the server asks during a call.
- **`DELETE`** with an `Mcp-Session-Id`, which ends a session.

Everything else is refused, `resources/*` and `prompts/*` included. So are batches,
fields that are repeated, unknown to JSON-RPC or another spelling of a known one, text
that is not valid UTF-8, calls without an `id`, and `Mcp-Method`, `Mcp-Name` and `MCP-Protocol-Version` headers that
contradict the body.

The server gets the message, its own credentials, and of the client's headers only
`MCP-Protocol-Version`, `Mcp-Session-Id`, `Mcp-Method`, `Mcp-Name` and `Mcp-Param-*`.
A query in the client's address is dropped.

In the answers, `tools/list` has only the tools that both the key and the server's
`tool_filter` allow, and `initialize` and `server/discover` offer no capability but
`tools`, without `listChanged`. Where the newer protocol says how long an answer may be
cached, it becomes `cacheScope: "private"` and `ttlMs: 0`.

#### Status codes

Clients are told about a refusal in the way of their protocol. The newer one is
version `2026-07-28` and later, named in the `MCP-Protocol-Version` header or in the
message. Everything else counts as the older one, where a `404` would end the
session.

| Case | Newer | Older | JSON-RPC error |
|------|-------|-------|----------------|
| The key is missing, unknown, expired, revoked or of another workspace | 401 | 401 | none: `{"error":"invalid MCP gateway key"}` |
| The key may not use the server, or there is none | 404 | 404 | `-32600` |
| The message is not accepted | 400 | 400 | `-32700`, `-32600`, `-32602`, or `-32020` for a header that contradicts the body |
| The message is larger than 4 MiB | 413 | 413 | `-32600` |
| The method is not passed on | 404 | 200 | `-32601` |
| The key may not use the tool, or there is none | 400 | 200 | `-32602` |
| The server cannot be reached, takes too long, refuses its credentials, has another transport, or gives an answer that cannot be used | 200 | 200 | `-32603` |
| The server answers 400 or 404 | as the server | as the server | the server's |
| A notification or a response was taken | 202 | 202 | |
| Any method but `POST` and `DELETE` | 405 | 405 | |
| The server's `url` leads back to the gateway | 508 | 508 | |
| Butter is starting or stopping, or cannot check the key | 503 | 503 | |

- A message without an `id` has nothing to answer to. It is refused with `400`, and
  with `502` if the server fails.
- When an answer breaks off after it has begun, a stream ends with the JSON-RPC error as
  its last event. A JSON answer, or a stream that is cut in the middle of an event, just
  ends.
- Of a `400` or `404` of the server, its JSON-RPC error is passed on, without the text if
  that repeats a part of the `url`. Clients need these two: by the first they tell the
  versions of the protocol apart, and the second ends a session.
- The texts of `-32603` are Butter's own, and never what the server said: that can
  repeat its `url` with a key in it. A server that has to be authorized again is
  reported like this too, since a `401` would make clients try to sign in themselves.
- `DELETE` answers `204`, `404` or `405` as the server does, `405` without an
  `Mcp-Session-Id`, and `502` for anything else.

#### Limits and times

| What | Limit |
|------|-------|
| A message of the client | 4 MiB |
| An answer, or one event of it, to anything but `tools/call` | 8 MiB |
| A result of `tools/call` | none; it is passed on as it arrives |
| A whole call, when the server has `timeout_seconds` | `timeout_seconds` |
| A call without it | 5 minutes without any data |
| The client, for its request and for taking each 32 KiB of an answer | 30 seconds |
| An idle stream | a comment every 15 seconds keeps proxies from closing it |
| When Butter stops | calls get 10 seconds to end |

When a server of the older protocol drops the stream of an answer, the gateway fetches
the rest with `Last-Event-ID`. The client keeps its one stream and sees no event IDs.

---

## RPC Endpoints

All RPC endpoints are served by [ConnectRPC](https://connectrpc.com) handlers
mounted under `/api/<package>.<Service>/<Method>`. Every endpoint
simultaneously speaks three protocols on the same URL:

- **Connect** — JSON or binary protobuf, the default for the dashboard.
- **gRPC-Web** — `application/grpc-web` / `application/grpc-web+proto`, usable
  from browsers without HTTP/2.
- **gRPC / HTTP/2-compatible Connect streams** — long-lived streams such as
  `DaemonConnectorService.Connect` use the h2c listener at
  `http://localhost:8081/api` for local cleartext HTTP/2, or an HTTPS endpoint
  that preserves HTTP/2 in production.

For the dashboard, **`application/proto` (binary protobuf)** is the canonical
wire format (`useBinaryFormat: true` in `front/src/api/transport.ts`). The
server also accepts Connect JSON and gRPC-Web on the same URLs. When using
JSON, responses use proto field names (snake_case) via `connectx.HandlerOptions()`
(`UseProtoNames=true`); both snake_case and camelCase are accepted on input.

---

### AuthService

Manages dashboard user authentication. `Login` is public; all other methods require a Bearer token. User management methods are admin-only.

#### Login

```
POST /api/agents.v1.AuthService/Login
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `username` | string | Required |
| `password` | string | Required |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `token` | string | Dashboard session token |
| `user` | User | Authenticated dashboard user |
| `expires_at` | timestamp | Session expiry |
| `workspaces` | Workspace[] | Workspaces this user can access |

#### Me

```
POST /api/agents.v1.AuthService/Me
```

**Request:** `{}`

**Response:** `{ "user": User }`

#### Logout

```
POST /api/agents.v1.AuthService/Logout
```

Revokes the current session token.

**Request:** `{}`
**Response:** `{}`

#### ListUsers

```
POST /api/agents.v1.AuthService/ListUsers
```

Admin only.

**Request:** `{}`

**Response:** `{ "users": User[] }`

#### CreateUser

```
POST /api/agents.v1.AuthService/CreateUser
```

Admin only.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `username` | string | Required |
| `password` | string | Required |
| `display_name` | string | Optional |
| `role` | string | User role, e.g. `admin` |
| `disabled` | bool | Whether the user starts disabled |

**Response:** `{ "user": User }`

#### UpdateUserPassword

```
POST /api/agents.v1.AuthService/UpdateUserPassword
```

Admin only.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Required user id |
| `password` | string | Required new password |

**Response:** `{ "user": User }`

#### SetUserDisabled

```
POST /api/agents.v1.AuthService/SetUserDisabled
```

Admin only.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Required user id |
| `disabled` | bool | New disabled state |

**Response:** `{ "user": User }`

#### UpdateProfile

```
POST /api/agents.v1.AuthService/UpdateProfile
```

Updates the authenticated user's display name and avatar. Avatar URLs
are typically produced by `POST /api/uploads/avatar` (see
[storage.md](storage.md)); pass an empty `avatar_url` to clear it.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `display_name` | string | Required, non-empty |
| `avatar_url` | string | Optional. Empty string clears the stored avatar. |

**Response:** `{ "user": User }`

#### ChangePassword

```
POST /api/agents.v1.AuthService/ChangePassword
```

Changes the authenticated user's own password. Requires a password-backed user
session; OAuth-only users may not have a current password hash.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `current_password` | string | Required current password |
| `new_password` | string | Required new password |

**Response:** `{ "user": User }`

Returns `permission_denied` when `current_password` is incorrect.

#### ListOAuthProviders

```
POST /api/agents.v1.AuthService/ListOAuthProviders
```

Public endpoint (no Bearer token required). Returns the OAuth providers that
people can sign in through now, by name. They come from `AuthAdminService` or
the configuration file, so the answer can change while the server runs.

**Request:** `{}`

**Response:** `{ "providers": OAuthProvider[] }`

| OAuthProvider | Type | Description |
|-------|------|-------------|
| `name` | string | Provider key, e.g. `github` |
| `display_name` | string | Human-readable label, e.g. `GitHub` |

#### BeginOAuthFlow

```
POST /api/agents.v1.AuthService/BeginOAuthFlow
```

Public endpoint. Returns the authorization URL to redirect the user to, plus
a `state` token that must be passed back to `CompleteOAuthFlow`.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `provider` | string | Provider key (e.g. `github`) |
| `redirect_uri` | string | Client callback URI stored with the OAuth state. Informational only: the provider always returns to its configured `redirect_url`, so this never selects where the browser lands |
| `native` | NativeOAuthClient | Optional. A native App begins its sign-in here; see [Native App sign-in](#native-app-sign-in) |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `authorize_url` | string | Redirect the user here |
| `state` | string | Opaque state token (valid for 10 minutes) |

#### CompleteOAuthFlow

```
POST /api/agents.v1.AuthService/CompleteOAuthFlow
```

Public endpoint. Exchanges the provider authorization code for a session, mirroring `LoginResponse`.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `provider` | string | Provider key used by `BeginOAuthFlow` |
| `code` | string | Authorization code from provider |
| `state` | string | State token from `BeginOAuthFlow` |

**Response:** Same shape as `Login` response (`token`, `user`, `expires_at`, `workspaces`).

For a state begun with `native`, the response carries **no session**: `token`
is empty and `native_handoff.return_url` is set instead (next section).

The first sign-in creates the account, if the sign-up list lets it: the one set with
[`UpdateAuthSettings`](#authadminservice), or else `auth.oauth_signup_emails` of
the configuration file. The list holds addresses (`ann@example.com`), domains (`@example.com`, without
subdomains) or `*` for anyone, and is matched, ignoring case, against the
addresses the provider has verified. GitHub lists those only for a token with
the scope `user:email`. Anyone else gets `permission_denied`; with the default,
an empty list, that is everyone. Existing accounts sign in whatever the list
says: disable them with `SetUserDisabled`.

#### Native App sign-in

A native App cannot be the provider's callback (the provider returns to one
fixed, configured `redirect_url`), and a session token must never travel in a
URL. The App therefore signs in with a PKCE-bound, one-time handoff:

1. The App generates a random `code_verifier` (43–128 characters of
   `[A-Za-z0-9-._~]`) and calls `BeginOAuthFlow` with
   `native: { return_uri, code_challenge }`, where `code_challenge` is
   `base64url(SHA-256(code_verifier))` without padding (RFC 7636 `S256`).
   `return_uri` must exactly equal one of the server's
   `auth.native_return_uris`; with an empty list, native sign-in is refused
   (`invalid_argument`).
2. The App opens `authorize_url` in the **system browser** (never an embedded
   web view). The provider returns to the web callback page, which calls
   `CompleteOAuthFlow`. The server performs the provider exchange and answers
   `native_handoff.return_url`: the allow-listed `return_uri` plus
   `handoff` (a random one-time code) and `state` query parameters. The page
   navigates to it, which opens the App.
3. The App checks `state` against its pending flow and calls the public
   `RedeemOAuthHandoff`.

```
POST /api/agents.v1.AuthService/RedeemOAuthHandoff
```

| Request field | Type | Description |
|-------|------|-------------|
| `provider` | string | Provider key used by `BeginOAuthFlow` |
| `state` | string | State from `BeginOAuthFlow` |
| `handoff_code` | string | `handoff` from the return URL |
| `code_verifier` | string | The verifier whose challenge was sent to Begin |

**Response:** Same shape as `Login`. The session is minted only here.

Properties: the handoff is stored hashed, single-use and valid for 2 minutes,
and bound to its provider and state. A wrong verifier spends it
(`permission_denied`), so an app that only intercepted the link cannot
redeem it, and a replay finds nothing; a malformed verifier is rejected
(`invalid_argument`) without spending it. A user disabled after the browser leg
is refused at redeem. A web sign-in (no `native`) is unchanged.

---

| User | Type | Description |
|-------|------|-------------|
| `id` | string | User id |
| `username` | string | Login username |
| `display_name` | string | Display name |
| `avatar_url` | string | Avatar URL (CDN-aware, see [storage.md](storage.md)) |
| `email` | string | Email address, usually populated by OAuth providers |
| `provider` | string | OAuth provider name; empty for password users |
| `external_id` | string | Provider-issued external account id |
| `role` | string | User role |
| `disabled` | bool | Whether login is disabled |
| `created_at` | timestamp | RFC3339 timestamp |
| `updated_at` | timestamp | RFC3339 timestamp |

---

### DeploymentAdminService

Where the deployment is reached from outside
([ADR-0025](adr/0025-platform-settings-before-the-configuration-file.md)). For global
admins and the root token only; others get `permission_denied`. No `X-Workspace-ID`. A
change holds from the next use on, at every Pod, without a restart. The dashboard has it
at `/admin/endpoints`.

```
POST /api/agents.v1.DeploymentAdminService/GetDeploymentSettings
POST /api/agents.v1.DeploymentAdminService/UpdateDeploymentSettings
```

**Request:** `{}` / `{ "settings": DeploymentSettings }`

**Response:** `{ "settings": DeploymentSettings, "addresses": PublicAddress[] }`

| DeploymentSettings | Type | Description |
|-------|------|-------------|
| `public_base_url` | string | Where Telegram, Linear, Plane, Git hosts and the authorization servers of MCP servers reach Butter |
| `dashboard_base_url` | string | Where people open the dashboard |
| `updated_at` | Timestamp | Output only |

Both are an origin without a path, `https`, or `http` for localhost. Empty means not set.
`UpdateDeploymentSettings` replaces both; without `settings` it answers
`invalid_argument`.

`addresses` has one entry for each purpose:

| PublicAddress | Type | Description |
|-------|------|-------------|
| `use` | enum | `PUBLIC_ADDRESS_USE_TELEGRAM`, `…_LINEAR`, `…_PLANE`, `…_MCP_OAUTH`, `…_GIT_WEBHOOKS`, `…_DASHBOARD` |
| `base_url` | string | The address in use; empty if there is none |
| `source` | enum | `PUBLIC_ADDRESS_SOURCE_PLATFORM` (`TelegramSettings`, `LinearSettings` or `PlaneSettings`), `…_DEPLOYMENT` (these settings), `…_CONFIGURATION` (`mcp_oauth.callback_base_url`, `git.webhook_base_url`, `mcp_oauth.dashboard_base_url`), or `…_UNSPECIFIED` for none. They are asked in this order |
| `configuration_base_url` | string | What the configuration file has for this purpose, in use or not. It has nothing for Telegram, Linear and Plane |

A `public_base_url` with `http` does not count for Telegram, which delivers only to
`https`. What is registered at Linear, Plane, a Git host, or an OAuth client made by hand
does not change with these settings. Telegram is told by Butter within a minute.

---

### AuthAdminService

How people sign in to the deployment ([ADR-0025](adr/0025-platform-settings-before-the-configuration-file.md)).
For global admins and the root token only; others get `permission_denied`. No
`X-Workspace-ID`. Everything here can also be in the `auth` section of the
configuration file, which applies where nothing is set here. A change holds from the
next sign-in on, at every Pod, without a restart. The dashboard has it at
`/admin/sign-in`.

#### GetAuthSettings / UpdateAuthSettings

```
POST /api/agents.v1.AuthAdminService/GetAuthSettings
POST /api/agents.v1.AuthAdminService/UpdateAuthSettings
```

**Request:** `{}` / `{ "settings": AuthSettings }`

**Response:** `{ "settings": AuthSettings, "defaults": AuthSettings }`. `settings` is
what is set here; `defaults` is what applies for the fields it lacks.

| AuthSettings | Type | Description |
|-------|------|-------------|
| `oauth_signup` | `{ "emails": string[] }` | Who may create an account by signing in through an OAuth provider: addresses, domains such as `@example.com`, or `*`. **Left out**, `auth.oauth_signup_emails` applies; with an **empty list**, nobody may |
| `session_ttl_seconds` | int32 (optional) | How long a sign-in lasts: 300 to 31536000. Left out, `auth.session_ttl` applies. Sign-ins from before a change keep the time they were given |
| `updated_at` | Timestamp | Output only |

`UpdateAuthSettings` replaces all settings: read them first, and send back what should
stay. Without `settings` it answers `invalid_argument`. Entries are stored in lower
case; one that is no address, domain or `*` is refused, not skipped as in the
configuration file.

#### ListLoginProviders / PutLoginProvider / DeleteLoginProvider

```
POST /api/agents.v1.AuthAdminService/ListLoginProviders
POST /api/agents.v1.AuthAdminService/PutLoginProvider
POST /api/agents.v1.AuthAdminService/DeleteLoginProvider
```

`ListLoginProviders` always returns every provider Butter knows, `github` and
`google`, those that are not set up included.

| LoginProvider | Type | Description |
|-------|------|-------------|
| `name` | string | `github` or `google` |
| `enabled` | bool | Whether people can sign in through it |
| `client_id` | string | Required if enabled |
| `redirect_url` | string | Required if enabled, and the same as registered at the provider: `<dashboard>/auth/oauth/callback/<name>`. `https`, or `http` for localhost |
| `scopes` | string[] | Empty means those Butter needs |
| `display_name` | string | The name on the sign-in page; empty means the provider's own |
| `client_secret_set` | bool | Output only. The secret itself is never returned |
| `source` | enum | Output only. `LOGIN_PROVIDER_SOURCE_UNSPECIFIED` (not set up), `…_CONFIGURATION`, `…_ADMIN` |
| `updated_at` | Timestamp | Output only, for `…_ADMIN` |

`PutLoginProvider` takes `{ "provider": LoginProvider, "client_secret"?: string }` and
returns `{ "provider": LoginProvider }`. The entry replaces the whole one in the
configuration file, also if it is not enabled. Without `client_secret`, the secret in
use stays, the one of the configuration file included, provided that `client_id` is the
same. Otherwise an enabled provider gets `invalid_argument`.

`DeleteLoginProvider` takes `{ "name": string }`, deletes the entry with its secret, and
returns the provider as the configuration file has it. `not_found` if nothing was set
here.

---

### AgentService

Manages agent configurations.

#### ListAgents

```
POST /api/agents.v1.AgentService/ListAgents
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `page_size` | int32 | Page size (default 50) |
| `page_token` | string | Opaque token returned by previous response |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `agents` | Agent[] | Page of agents |
| `next_page_token` | string | Token for next page (empty if last) |
| `total` | int32 | Total agents across all pages |

#### GetAgent

```
POST /api/agents.v1.AgentService/GetAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | Look up by immutable Agent ID. **Required** — a request without it fails with `invalid_argument` |
| `name` | string | Deprecated legacy field. Never selects an agent |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `agent` | Agent | Agent configuration |

#### CreateAgent

```
POST /api/agents.v1.AgentService/CreateAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent` | Agent | Agent to create |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `agent` | Agent | Created agent |
| `agent_id_reused` | bool | An agent with this ID was deleted for good before (see `DeleteAgent`). The new one continues what is stored under the ID: content in Git, memories and run history. Tell the user |

With as many agents as the workspace may have: `resource_exhausted` with a
[`QuotaExceeded`](#quotas) detail.

**V2 create contract:**

- `agent.agent_id` is **required** — an immutable, workspace-unique slug
  matching `^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$` (1–64 lowercase
  alphanumerics and hyphens, starting and ending alphanumeric). The reserved
  slugs `user`, `system`, `admin`, `start`, `default`, `api`, `new` are
  rejected, as is an `agent_id` already used in the workspace
  (`already_exists`).
- Embedded `agent.sub_agents` are **rejected** (`invalid_argument`): create
  child agents as independent records and reference them via
  `child_agent_ids` (validated against the workspace's agents).
- New agents are created with `lifecycle_status: ACTIVE`.

#### UpdateAgent

```
POST /api/agents.v1.AgentService/UpdateAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent` | Agent | Agent to update, located by `agent.agent_id` (**required**). `agent.name` is server-controlled and never selects the record |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `agent` | Agent | Updated agent |

`lifecycle_status` cannot be changed here, and `agent.name` is preserved by
the server. Embedded `sub_agents` are read-only legacy state: any change to
them is rejected, while unchanged round-trips of historical records are
allowed. Composition is expressed via `child_agent_ids`.

#### DeleteAgent

```
POST /api/agents.v1.AgentService/DeleteAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | Identify by immutable Agent ID. **Required** — a request without it fails with `invalid_argument` |
| `name` | string | Deprecated legacy field. Never selects an Agent; use `agent_id` |

**Response:** `{}`

A deleted agent keeps its ID and can be restored with `RestoreAgent`, as long as it is
one of the 50 that were deleted last in the workspace. The older ones are deleted for
good, with their operations: `RestoreAgent` answers `not_found`, and the ID can be used
for a new agent.

#### InvokeAgent

```
POST /api/agents.v1.AgentService/InvokeAgent
```

One-shot agent run. If `session_id` is empty an ephemeral id `invoke-<uuid>` is generated.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | **Required.** Immutable Agent ID of the agent to invoke. Missing → `invalid_argument`; unknown → `not_found` (never falls back to the name) |
| `agent_name` | string | Ignored. Retained on the wire for backward compatibility only |
| `input` | string | Required input text |
| `app_name` | string | Defaults to `"api"` |
| `user_id` | string | Defaults to the signed-in person; to `"api"` for an API token |
| `session_id` | string | Reuse an existing session; empty creates a new one |
| `model_override` | string | Optional model alias, actual model name, or `group:<group_id>` |

`model_override` values starting with `group:` are validated against the
caller workspace before the runner starts. Unknown group ids return
`invalid_argument`. At runtime, missing or foreign workspace groups fail the turn
with an explicit error (no Gemini default). Exhaustion after pre-output failover
surfaces as `group <name> exhausted: [provider/model: reason, …]`; an error after
partial LLM output is returned as-is with no member replay.

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `session_id` | string | The session id used (echoed back) |
| `response` | string | Final agent response text |

#### StreamAgent

```
POST /api/agents.v1.AgentService/StreamAgent
```

**Synchronous server-streaming** RPC retained for compatibility. Replaces the removed
`POST /api/chat/stream` SSE endpoint. The client opens a Connect server stream,
sends one `StreamAgentRequest`, then reads `StreamAgentResponse` messages until
the server closes the stream after `final` or aborts with a `connect.Error`.
The dashboard's Chat runs on the [AG-UI endpoint](#ag-ui-protocol) instead.

Requires the same Bearer token as other `/api` RPCs. Non-admin callers must set
`X-Workspace-ID` so the runner invocation is workspace-scoped (same rule as
`InvokeAgent`).

**Request (`StreamAgentRequest`):**

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | **Required.** Immutable Agent ID of the agent to invoke. Missing → `invalid_argument`; unknown → aborts with `not_found` (never falls back to the name) |
| `agent_name` | string | Ignored. Retained on the wire for backward compatibility only |
| `message` | string | User prompt. Required when `parts` is empty; ignored when `parts` is set |
| `app_name` | string | ADK app name; defaults to `"api"` |
| `user_id` | string | ADK user id; defaults to the signed-in person, or `"api"` for an API token |
| `session_id` | string | Reuse an existing session; empty creates `chat-<uuid>` |
| `model_override` | string | Optional model alias, actual model name, or `group:<group_id>` (same validation and runtime semantics as `InvokeAgent`) |
| `parts` | `InputPart[]` | Multimodal input (text + inline images). When non-empty it is used as the user input and `message` is ignored; when empty, `message` is used as before |

**Multimodal input (`InputPart`, defined in `agents/v1/content.proto`):**

Each `InputPart` sets exactly one of:

| Field | Type | Description |
|-------|------|-------------|
| `text` | string | Plain text content. Max 1 MiB per part (same cap as `message`) |
| `inline_data` | `InlineData` | Inline image: `mime_type` (string) + `data` (bytes; Connect-Web sends a `Uint8Array` with `useBinaryFormat: true`) |

Validation happens in the application layer; violations abort the stream with
`invalid_argument`:

- `mime_type` must be one of `image/jpeg`, `image/png`, `image/gif`, `image/webp`.
- A single image is capped at 10 MiB; a request carries at most 10 images.
- The combined payload of all parts (text + image bytes) is capped at 20 MiB.

Image-only requests (no text part) are accepted.

**Stream messages (`StreamAgentResponse.event` oneof):**

| Variant | Description |
|---------|-------------|
| `started` | First message. `invocation_id`, `session_id`, `agent_name`, `agent_id`. Use `invocation_id` with `CancelAgentInvocation`. |
| `text_delta` | Partial assistant text chunk (`text`). |
| `run_event` | Full ADK `session.Event` mirror: `event_id`, `author`, `branch`, `partial`, `final_response`, `content_json`, `timestamp`. |
| `final` | Terminal success. `response` text; server closes the stream after this. |

Every stream variant carries the resolved agent's `agent_id` alongside the
legacy `agent_name` (empty for agents without an assigned ID).

Terminal failures are **`connect.Error`** on the RPC (e.g. `failed_precondition`
when the runner is unavailable or workspace header is missing), not an in-stream
error payload.

Cancellation is request-scoped: aborting the request cancels the turn.

#### CancelAgentInvocation

```
POST /api/agents.v1.AgentService/CancelAgentInvocation
```

Explicitly cancels an in-flight invocation by id, in the selected Workspace.
A run that lives in its request (`StreamAgent`, `InvokeAgent`, an AG-UI run
without `butterRun`) is cancelled on the instance that runs it; a detached
AG-UI run is stopped as described below. An invocation is reachable exactly
when its session is ([Session access](#session-access)): one the caller may
not reach answers `not_found`, like a missing one, and its run keeps going.
An id the store holds no record of answers `not_found` too, except to a
global admin.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `invocation_id` | string | Required |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `cancelled` | bool | True if the invocation was found and signalled |

A [detached AG-UI run](#detached-runs)'s Invocation (`source`
`agui-detached`) is cancelled through the [AG-UI Stop](#stopping-a-run),
which reaches the run on whichever Pod runs it. `cancelled` is `true` once
the Stop is accepted; the run then ends `CANCELLED` shortly after, without
the RPC waiting for it. An Invocation whose run already ended stops nothing
(`cancelled: false`), and never a later run on its thread. When the Stop
cannot be reached the RPC answers `unavailable`; retry it.

#### GetAgentInvocation

```
POST /api/agents.v1.AgentService/GetAgentInvocation
```

Returns the authoritative state of one invocation, by id, in the selected
Workspace. An invocation is reachable exactly when its session is
([Session access](#session-access)); one the caller may not reach answers
`not_found`.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `invocation_id` | string | **Required** |

**Response:** `invocation`, the full [`Invocation`](#invocation-object)
record (`id`, `session_id`, `status`, `input`, `output`, `error`, timings,
`agent_id`, …).

#### Removed: SubmitAgentInvocation and WatchAgentInvocation

> **Breaking change (#410).** The asynchronous Invocation API of the
> dashboard's earlier chat is removed, with no deprecation window. The
> dashboard's Chat runs on the [AG-UI endpoint](#ag-ui-protocol) since #409.

- `SubmitAgentInvocation` and `WatchAgentInvocation` are gone from the
  schema. A client that still calls either one gets `unimplemented`.
- `GetAgentInvocation` looks an invocation up only by `invocation_id`. Its
  session lookups (`session_id`, `latest`) and `include_input_parts` are
  gone, and the response no longer carries `input_parts`. A request without
  an `invocation_id` answers `invalid_argument`.
- The `chat_async` server config is gone. A config that still sets it starts
  as before; the block is ignored.

For a turn that keeps going when its client leaves, use a
[detached AG-UI run](#detached-runs). Stop it with
[`CancelAgentInvocation`](#cancelagentinvocation) or the
[AG-UI Stop](#stopping-a-run). `CancelAgentInvocation`, `GetAgentInvocation`
by id, and [`ListAgentInvocations`](#listagentinvocations) are unchanged.

#### ReloadAgents

```
POST /api/agents.v1.AgentService/ReloadAgents
```

Triggers the runtime hot-reload of the agent registry. Same operation that runs implicitly after a config mutation; exposed for the dashboard "Hot-reload" button.

**Request:** `{}`

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `reloaded_at` | timestamp | Server wallclock when the reload returned |

#### GetAgentRuntimeStatus

```
POST /api/agents.v1.AgentService/GetAgentRuntimeStatus
```

Returns the latest invocation state for an agent.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | Immutable Agent ID. **Required** — a request without it fails with `invalid_argument` |
| `name` | string | Deprecated legacy field. Never selects an agent |

**Response:** `{ "status": AgentRuntimeStatus }` (see below).

#### ListAgentRuntimeStatuses

```
POST /api/agents.v1.AgentService/ListAgentRuntimeStatuses
```

Batched variant; if `agent_ids` is empty, returns statuses for all configured agents.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_ids` | string[] | Filter by immutable Agent IDs |
| `names` | string[] | Deprecated legacy filter. A non-empty value is rejected with `invalid_argument` |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `statuses` | AgentRuntimeStatus[] | Status for each requested agent |

#### ListAgentInvocations

```
POST /api/agents.v1.AgentService/ListAgentInvocations
```

Returns persisted invocation records, optionally filtered, in the selected
Workspace. It returns only the invocations whose sessions the caller may
reach ([Session access](#session-access)): a member sees their own and the
workspace's automation invocations; workspace owners and admins, API tokens
and global admins see the whole workspace. `next_page_token` and `total`
count only what the caller may see.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | Optional filter by immutable Agent ID (preferred over `agent_name`) |
| `agent_name` | string | Legacy name filter. Deprecated: use `agent_id`. Historical records written before the migration carry only `agent_name` |
| `session_id` | string | Optional filter |
| `page_size` | int32 | Defaults to 20 |
| `page_token` | string | Pagination token |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `invocations` | Invocation[] | Page of records (newest first) |
| `next_page_token` | string | Empty if last page |
| `total` | int32 | Total matching records |

#### VerifyAgentIDCutover

```
POST /api/agents.v1.AgentService/VerifyAgentIDCutover
```

Runs the read-only final Agent-ID cutover verifier (issue #241) across every
workspace. Global admins only; no workspace header required. Reports each
record that still violates the agent_id contract: missing/invalid/duplicate
Agent IDs, embedded `sub_agents`, legacy name-based workflow node refs,
unresolved `child_agent_ids`/workflow refs, `MIGRATION_REQUIRED` lifecycle,
consumer records (channels, automations) without
Agent IDs, and runtime-name conflicts.

**Request:** `{}`

**Response:** `{ "passed": bool, "findings": AgentIDCutoverFinding[] }` —
each finding carries `workspace_id`, a machine-readable `check`,
`entity_kind` (`agent`, `channel`, `automation`), the offending
`entity` identifier, and a human-readable
`detail`.

The migration-era RPCs `AssignAgentID`, `GetMigrationReadiness`, and
`MigrateAgentsV2` are retired and always return `unimplemented`.

#### Agent lifecycle operations

Agent lifecycle changes that span database configuration and Git-owned Agent
Content use durable, retryable operations. They require a workspace owner/admin
when they mutate state:

| RPC | Path | Notes |
|-----|------|-------|
| `UpdateAgentConfiguration` | `POST /api/agents.v1.AgentService/UpdateAgentConfiguration` | Composite operational/content save; requires `expected_agent_version` |
| `RestoreAgent` | `POST /api/agents.v1.AgentService/RestoreAgent` | Reactivates a deleted Agent. Like a creation, it needs a place among the agents the workspace may have: otherwise `resource_exhausted` with a [`QuotaExceeded`](#quotas) detail |
| `GetAgentOperation` | `POST /api/agents.v1.AgentService/GetAgentOperation` | Reads one durable operation |
| `ListAgentOperations` | `POST /api/agents.v1.AgentService/ListAgentOperations` | Lists operations in the current workspace |
| `RetryAgentOperation` | `POST /api/agents.v1.AgentService/RetryAgentOperation` | Resumes a failed operation from its first unfinished step. Limited like `RestoreAgent` where a deleted agent comes back. Has `agent_id_reused` like `CreateAgent`. `already_exists` if it would create an agent whose ID another one has by now |

The operation ID is the idempotency key. A failed operation is not silently
replayed; clients must call `RetryAgentOperation` explicitly.

#### Agent Object

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | Immutable, workspace-unique slug identifier — the logical primary key for persistence and the sole reference for every consumer. Required on `CreateAgent`; cannot be changed or reused once set |
| `name` | string | Legacy runtime name (required, cannot be "user"; must be unique within the workspace). Deprecated as a reference — use `agent_id` |
| `display_name` | string | Mutable human-readable UI label; never participates in lookup |
| `description` | string | Description for LLM delegation |
| `sub_agents` | Agent[] | Deprecated legacy nested sub-agents. Read-only: rejected on create, immutable on update, never used for construction |
| `child_agent_ids` | string[] | Ordered child Agent ID references for LLM/Loop/Sequential/Parallel composition (replaces embedded `sub_agents` for V2 agents) |
| `lifecycle_status` | enum | Whether the agent is runnable; new agents are created `ACTIVE` |
| `legacy_name` | string | Original name retained on historical records for display/audit; never used for lookup |
| `labels` | map\<string,string\> | Routing/indexing labels |
| `metadata` | map\<string,string\> | Custom annotations |
| `config` | AgentConfig | Execution settings (see below) |
| `type` | enum | `AGENT_TYPE_LLM`, `AGENT_TYPE_LOOP`, `AGENT_TYPE_SEQUENTIAL`, `AGENT_TYPE_PARALLEL`, `AGENT_TYPE_WORKFLOW` |
| `enable_a2a` | bool | Expose via A2A protocol |
| `enable_openai_api` | bool | Expose via the OpenAI-compatible API |
| `enable_agui` | bool | Programmatic AG-UI access: API tokens and the root token may run the agent on the [AG-UI endpoint](#ag-ui-protocol). Signed-in users reach every runnable agent without it |
| `workspace_id` | string | Owning workspace (server-enforced from `X-Workspace-ID` on writes; returned on reads) |

#### AgentConfig Object

| Field | Type | Description |
|-------|------|-------------|
| `model` | string | Model alias, actual model name, or `group:<group_id>` (LLM agents; validated on write) |
| `instruction` | string | Agent behavior instruction |
| `global_instruction` | string | Root-level instruction for entire agent tree |
| `mcp_servers` | MCPServer[] | Inline MCP server configs. They belong to the agent's workspace, whatever their `workspace_id` says |
| `mcp_server_ids` | string[] | References to shared MCP servers |
| `mcp_code_mode` | bool | MCP Code Mode: offer the agent's MCP tools through one `codemode` tool (a sandboxed JavaScript snippet that discovers and calls them) instead of one tool each. LLM agents only; rejected on PI and CURSOR agents. See `docs/app.md` §3 |
| `mcp_tool_search` | bool | MCP Tool Search (lazy loading), default `false`: declare only each MCP server's `eager_tools` plus ADK's `search_tools` on the first turn; discovered tools become native from the next model step. Mutually exclusive with `mcp_code_mode`; LLM agents only, rejected on PI and CURSOR agents. See `docs/app.md` §3 |
| `remote_agent_ids` | string[] | References to shared remote agents |
| `context_guard` | ContextGuardConfig | Context window management |
| `memory` | MemoryConfig | mem0-backed Workspace/Agent Memory; see [Agent memory configuration](#agent-memory-configuration) |
| `result_cards` | ResultCardConfig | Card Policy for result cards in A2UI runs; see [Agent Card Policy](#agent-card-policy) |
| `file_mounts` | AgentFileMount[] | Agent Files spaces mounted into the built-in `agent_files_*` tools |
| `include_contents` | enum | `LLM_INCLUDE_CONTENTS_DEFAULT`, `LLM_INCLUDE_CONTENTS_NONE` |
| `output_key` | string | Session state key for output |
| `input_schema_json` | string | Input JSON schema. Stored but not applied to the agent yet (#381) |
| `output_schema_json` | string | Output JSON schema. Stored but not applied to the agent yet; the agent still answers in free text (#381) |
| `max_iterations` | uint32 | Max loop iterations (LOOP type only) |
| `workflow` | WorkflowConfig | Workflow graph config (WORKFLOW type only) |

#### AgentFileMount Object

| Field | Type | Description |
|-------|------|-------------|
| `space_id` | string | Agent Files space to mount |
| `mount_path` | string | Virtual path exposed to the agent, such as `/docs` |
| `permission` | enum | `AGENT_FILE_MOUNT_PERMISSION_READ`, `AGENT_FILE_MOUNT_PERMISSION_READ_WRITE`, or `AGENT_FILE_MOUNT_PERMISSION_READ_WRITE_DELETE` |

#### WorkflowConfig Object

Declares a Workflow Agent's directed graph. See [ADR 0001](adr/0001-workflow-graph-as-nodes-and-edges-proto.md).

| Field | Type | Description |
|-------|------|-------------|
| `nodes` | WorkflowNode[] | Steps of the graph; names must be unique and not `"START"` |
| `edges` | WorkflowEdge[] | Directed connections; use `"START"` in `from` for entry edges |

#### WorkflowNode Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Unique node name within the graph |
| `kind` | enum | `WORKFLOW_NODE_KIND_AGENT`, `WORKFLOW_NODE_KIND_HUMAN_INPUT`, `WORKFLOW_NODE_KIND_ROUTER`, `WORKFLOW_NODE_KIND_JOIN` |
| `agent_id` | string | AGENT nodes: Agent ID of the independent agent to run. **Required** |
| `agent` | string | Deprecated legacy name reference. Never resolved; retained only so historical records decode |
| `question` | string | HUMAN_INPUT nodes: the question presented to the human |
| `form` | HumanInputForm | HUMAN_INPUT nodes only: optional form presentation of the question for A2UI clients (see [Human Input forms](#human-input-forms)); unset keeps the plain question |
| `parallel_worker` | bool | AGENT nodes only: fan-out concurrently over list-typed input |
| `retry` | WorkflowRetryConfig | Retry policy for failed activations |
| `timeout_seconds` | int32 | Per-activation timeout; 0 means no timeout |

#### HumanInputForm Object

The form a HUMAN_INPUT node presents to an A2UI-capable client. Validated when
the agent is saved and when the Workflow Agent is built; the definition is
frozen into its Interrupt, so edits never change a form already shown. It is a
presentation and submission format, not an ADK response schema: the successor
always receives a string.

| Field | Type | Description |
|-------|------|-------------|
| `title` | string | Heading shown above the fields (at most 200 characters); empty uses the node's question |
| `fields` | HumanInputFormField[] | 1–20 ordered fields |

An empty form (no title, no fields) keeps the plain question.

#### HumanInputFormField Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Key in the submitted JSON object; unique in the form; letters, digits and `_`, starting with a letter or `_`; at most 64 characters |
| `label` | string | Label shown for the input; required, at most 200 characters |
| `hint` | string | Optional helper text, at most 500 characters |
| `required` | bool | Whether a value is needed to submit |
| `type` | enum | `HUMAN_INPUT_FORM_FIELD_TYPE_TEXT` or `HUMAN_INPUT_FORM_FIELD_TYPE_SINGLE_CHOICE` |
| `max_length` | int32 | TEXT only: at most 2000 characters; 0 means 2000. Must be 0 for SINGLE_CHOICE |
| `options` | HumanInputFormOption[] | SINGLE_CHOICE only: 1–50 options with unique, non-empty values and labels. Must be empty for TEXT |

#### HumanInputFormOption Object

| Field | Type | Description |
|-------|------|-------------|
| `value` | string | Submitted value (at most 200 characters) |
| `label` | string | Text shown for the option (at most 200 characters) |

#### WorkflowEdge Object

| Field | Type | Description |
|-------|------|-------------|
| `from` | string | Source node name, or `"START"` for entry edges |
| `to` | string | Target node name (must reference a declared node) |
| `route` | string | Route label; empty means the edge always fires |
| `is_default` | bool | Catch-all edge for unmatched Router output; mutually exclusive with `route` |

#### WorkflowRetryConfig Object

| Field | Type | Description |
|-------|------|-------------|
| `max_attempts` | int32 | Max attempts including the first; 0 or 1 means no retries |
| `initial_delay_seconds` | int32 | Delay before the first retry |
| `max_delay_seconds` | int32 | Cap on delay between retries |
| `backoff_factor` | double | Multiplier applied to delay per attempt |

**Workflow Agent example (approval flow with Human Input):**

```json
{
  "agent": {
    "agent_id": "approval",
    "name": "approval",
    "type": "AGENT_TYPE_WORKFLOW",
    "config": {
      "workflow": {
        "nodes": [
          {"name": "draft", "kind": "WORKFLOW_NODE_KIND_AGENT", "agent_id": "draft"},
          {"name": "ask", "kind": "WORKFLOW_NODE_KIND_HUMAN_INPUT", "question": "Approve this draft?"},
          {"name": "publish", "kind": "WORKFLOW_NODE_KIND_AGENT", "agent_id": "publish"}
        ],
        "edges": [
          {"from": "START", "to": "draft"},
          {"from": "draft", "to": "ask"},
          {"from": "ask", "to": "publish"}
        ]
      }
    }
  }
}
```

Create the independent `draft` and `publish` Agents first, then create
`approval` with those `agent_id` references. Embedded `sub_agents` and the
legacy workflow `agent` name field are retained only for decoding historical
records and are never resolved.

**Workflow pause/resume:** when a workflow reaches a HUMAN_INPUT node, the turn ends with the question as the reply text. The next plain-text message on the same session is automatically taken as the answer (implicit FIFO resume, [ADR 0002](adr/0002-interrupt-state-derived-from-session-events.md)). This works identically via `StreamAgent`, `ReplySession`, or channel messages. Delete the session to abandon a paused workflow.

**Validation rules:** `CreateAgent`/`UpdateAgent` reject graphs with unknown node references, duplicate node names, AGENT nodes without an `agent_id` reference (the legacy `agent` name field is never resolved), HUMAN_INPUT nodes without a question, Router nodes without a default outgoing edge, routed/default edges targeting JOIN nodes, and graphs without a START entry edge.

---

### AgentFileService

Manages workspace-scoped Agent Files spaces and text files. Agents can only use
spaces mounted in `Agent.config.file_mounts`; direct service calls still require
the caller's workspace via `X-Workspace-ID`.

Endpoints:

| Method | Path |
|--------|------|
| `ListAgentFileSpaces` | `POST /api/agents.v1.AgentFileService/ListAgentFileSpaces` |
| `GetAgentFileSpace` | `POST /api/agents.v1.AgentFileService/GetAgentFileSpace` |
| `CreateAgentFileSpace` | `POST /api/agents.v1.AgentFileService/CreateAgentFileSpace` |
| `UpdateAgentFileSpace` | `POST /api/agents.v1.AgentFileService/UpdateAgentFileSpace` |
| `DeleteAgentFileSpace` | `POST /api/agents.v1.AgentFileService/DeleteAgentFileSpace` |
| `ListAgentFiles` | `POST /api/agents.v1.AgentFileService/ListAgentFiles` |
| `GetAgentFile` | `POST /api/agents.v1.AgentFileService/GetAgentFile` |
| `WriteAgentFile` | `POST /api/agents.v1.AgentFileService/WriteAgentFile` |
| `DeleteAgentFile` | `POST /api/agents.v1.AgentFileService/DeleteAgentFile` |
| `SearchAgentFiles` | `POST /api/agents.v1.AgentFileService/SearchAgentFiles` |

Each file keeps its last 20 versions. Saving one more drops the oldest for good; reading
that one answers `not_found`.

#### AgentRuntimeStatus Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Legacy runtime name that keys the invocation summaries |
| `agent_id` | string | Immutable Agent ID of the agent, when assigned |
| `state` | enum | `AGENT_RUNTIME_STATE_IDLE`, `AGENT_RUNTIME_STATE_RUNNING`, `AGENT_RUNTIME_STATE_FAILED` |
| `last_run_at` | timestamp | Most recent invocation finished_at (or started_at if still running) |
| `last_invocation_id` | string | Id of the most recent invocation |
| `in_flight` | int32 | Number of currently RUNNING invocations for this agent |

#### Invocation Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique id (matches `ContextInfo.uuid`) |
| `agent_id` | string | Immutable Agent ID snapshot of the invoked agent. Empty on historical records written before the migration |
| `agent_display_name` | string | Display-name snapshot taken at invocation time so historical rows stay readable after renames |
| `agent_name` | string | Legacy runtime name of the invoked agent |
| `app_name` | string | Channel / app the invocation was triggered from |
| `user_id` | string |  |
| `session_id` | string |  |
| `status` | enum | `INVOCATION_STATUS_QUEUED`, `INVOCATION_STATUS_RUNNING`, `INVOCATION_STATUS_SUCCEEDED`, `INVOCATION_STATUS_FAILED`, `INVOCATION_STATUS_CANCELLED` |
| `input` | string | Truncated to 4096 chars |
| `output` | string | Truncated to 4096 chars |
| `error` | string | Set when FAILED or CANCELLED |
| `started_at` | timestamp |  |
| `finished_at` | timestamp |  |
| `latency_ms` | int64 |  |
| `model_override` | string |  |
| `source` | string | Who owns the record: `agui-detached` for a [detached AG-UI run](#detached-runs), otherwise the `ContextSource` enum string of a run the runner recorded. Records of the retired dashboard async chat carry `dashboard-async` |
| `request_id` | string | Idempotency key of an owned record: a detached AG-UI run's thread-scoped `runId`. Records of the retired dashboard async chat carry its client-generated key |
| `workspace_id` | string | Workspace the invocation ran under |

**Records a stopped process leaves behind.** Every record carries the
instance ID of the process that runs it, and every process renews a liveness
key in Redis. Once that key lapses, a sweep (at startup and every minute, on
any Pod) marks the process's `QUEUED`/`RUNNING` records `FAILED` with a reason
that names the lost instance. Another Pod starting never fails a run that is
still going. Records written before owner stamps existed are failed only
after 24 hours. Without Redis, startup marks every `QUEUED`/`RUNNING` record
left by an earlier process. The sweep only marks records — it never
re-invokes the Agent or repeats tool side effects.

---

### SkillService

Manages workspace-scoped Skills — agentskills.io bundles (a `SKILL.md` plus
optional resource files) that agents attach by listing Skill names in
`Agent.config.skills`. All methods require the caller's workspace via
`X-Workspace-ID`. A Skill is addressed by its spec-validated `name` (unique per
workspace); there is no separate generated ID (ADR 0004).

Endpoints:

| Method | Path |
|--------|------|
| `ListSkills` | `POST /api/agents.v1.SkillService/ListSkills` |
| `GetSkill` | `POST /api/agents.v1.SkillService/GetSkill` |
| `CreateSkill` | `POST /api/agents.v1.SkillService/CreateSkill` |
| `UpdateSkill` | `POST /api/agents.v1.SkillService/UpdateSkill` |
| `DeleteSkill` | `POST /api/agents.v1.SkillService/DeleteSkill` |
| `ListSkillResources` | `POST /api/agents.v1.SkillService/ListSkillResources` |
| `GetSkillResource` | `POST /api/agents.v1.SkillService/GetSkillResource` |
| `PutSkillResource` | `POST /api/agents.v1.SkillService/PutSkillResource` |
| `DeleteSkillResource` | `POST /api/agents.v1.SkillService/DeleteSkillResource` |

**Limits (enforced by the application layer):**

- `SKILL.md` document ≤ 256 KiB by default (configurable via `skills.max_skill_md_bytes`).
- One resource ≤ 10 MiB — fixed, hard-aligned with ADK's per-resource read cap; not configurable.
- ≤ 100 resources per skill by default (configurable via `skills.max_resources_per_skill`). Overwriting an existing path does not count against the cap.

**Resource paths** must fall under `references/`, `assets/`, or `scripts/` after
`path.Clean`. Traversal attempts (`../`, embedded `..`), backslashes, and
absolute paths are rejected with `invalid_argument` on every resource method.

#### Skill Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Spec-validated name; the sole identifier. Must equal the frontmatter `name` |
| `description` | string | Parsed from frontmatter; drives model skill selection |
| `license` | string | Parsed from frontmatter |
| `compatibility` | string | Parsed from frontmatter |
| `metadata` | map<string,string> | Parsed from frontmatter |
| `allowed_tools` | string[] | Parsed from frontmatter; stored, not enforced |
| `size_bytes` | int64 | Size of the stored `SKILL.md` document |
| `created_at` | timestamp | |
| `updated_at` | timestamp | |
| `workspace_id` | string | Owning workspace |

#### SkillResource Object

| Field | Type | Description |
|-------|------|-------------|
| `path` | string | Resource path relative to the skill root, e.g. `references/api.md` |
| `size_bytes` | int64 | Content size |
| `content_type` | string | Optional MIME type stored as metadata; not validated |
| `created_at` | timestamp | Stamped once; preserved across overwrites |
| `updated_at` | timestamp | |

#### ListSkills

```
POST /api/agents.v1.SkillService/ListSkills
```

**Request:** `{}`

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `skills` | Skill[] | All skills in the workspace, sorted by name |

#### GetSkill

```
POST /api/agents.v1.SkillService/GetSkill
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Skill name |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `skill` | Skill | Parsed metadata |
| `skill_md` | string | Full `SKILL.md` document (frontmatter + instructions) |

#### CreateSkill

```
POST /api/agents.v1.SkillService/CreateSkill
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Must equal the frontmatter `name` |
| `skill_md` | string | Full `SKILL.md` document |

**Response:** `{ "skill": Skill }`

Errors: `invalid_argument` (missing/oversized `skill_md`, malformed frontmatter,
or a frontmatter name mismatch), `already_exists` (name taken in the workspace).

#### UpdateSkill

```
POST /api/agents.v1.SkillService/UpdateSkill
```

Overwrites in place; the name is immutable, so the frontmatter `name` must match.

**Request:** `{ "name": "<name>", "skill_md": "<full document>" }`

**Response:** `{ "skill": Skill }` — Errors: `invalid_argument`, `not_found`.

#### DeleteSkill

```
POST /api/agents.v1.SkillService/DeleteSkill
```

Cascades to all of the skill's resource content.

**Request:** `{ "name": "<name>" }`

**Response:** `{}` — Errors: `not_found`.

#### ListSkillResources

```
POST /api/agents.v1.SkillService/ListSkillResources
```

Served from the path index in the database (no content-store reads).

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `skill_name` | string | Skill the resources belong to |

**Response:** `{ "resources": SkillResource[] }` (sorted by path) — Errors: `not_found` (skill absent).

#### GetSkillResource

```
POST /api/agents.v1.SkillService/GetSkillResource
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `skill_name` | string | |
| `path` | string | Resource path, e.g. `references/api.md` |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `resource` | SkillResource | Metadata |
| `content` | bytes | Raw content. **Under the JSON codec this field is base64-encoded** |

Errors: `invalid_argument` (unsafe path), `not_found` (skill or resource absent).

#### PutSkillResource

```
POST /api/agents.v1.SkillService/PutSkillResource
```

Creates or overwrites a resource in place.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `skill_name` | string | |
| `path` | string | Must fall under `references/`, `assets/`, or `scripts/` |
| `content` | bytes | Raw content (base64 under the JSON codec); ≤ 10 MiB |
| `content_type` | string | Optional MIME type stored as metadata |

**Response:** `{ "resource": SkillResource }`

Errors: `invalid_argument` (unsafe path or oversized content), `not_found`
(skill absent), `resource_exhausted` (per-skill count cap reached).

#### DeleteSkillResource

```
POST /api/agents.v1.SkillService/DeleteSkillResource
```

Removes exactly one resource.

**Request:** `{ "skill_name": "<name>", "path": "<resource path>" }`

**Response:** `{}` — Errors: `invalid_argument` (unsafe path), `not_found`.

---

### MCPServerService

Manages MCP (Model Context Protocol) server configurations.

Credentials are written and never read back. Every response of this service shows the
values of `headers` and a `client_secret` that is set as `***`, to owners, admins and
API tokens too; the names of the headers stay. To change a server without entering
them again, use [`UpdateMCPServerKeepingCredentials`](#updatemcpserverkeepingcredentials).
The `url` is shown in full, so do not put a secret there.

#### ListMCPServers

```
POST /api/agents.v1.MCPServerService/ListMCPServers
```

**Request:** `{}`

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_servers` | MCPServer[] | All MCP servers |

#### GetMCPServer

```
POST /api/agents.v1.MCPServerService/GetMCPServer
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | MCP server ID |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_server` | MCPServer | MCP server configuration |

#### CreateMCPServer

```
POST /api/agents.v1.MCPServerService/CreateMCPServer
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_server` | MCPServer | MCP server to create. Its `id` must be 1 to 64 lower-case letters, digits and hyphens |

An `id` that was made under an older rule stays valid. If an earlier server had the same
`id`, [gateway keys](#mcpgatewayservice) that still name it lose that access: it was not
given for the new one. `gateway_log_retention_days` from somebody who is neither owner
nor admin is left out without an error.

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_server` | MCPServer | Created MCP server |

#### UpdateMCPServer

```
POST /api/agents.v1.MCPServerService/UpdateMCPServer
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_server` | MCPServer | MCP server to update (whole-object replacement) |

The request is whole-object replacement and carries only `mcp_server`: a header or client secret that the message omits is deleted. Since reads show both as `***`, a client cannot send a server back as it got it; it uses [`UpdateMCPServerKeepingCredentials`](#updatemcpserverkeepingcredentials) instead. A header or client secret of `***` is refused with `InvalidArgument`, by every call of `MCPServerService` and `GlobalMCPServerService` that stores a server. So are two header names that differ only in upper and lower case.

`gateway_log_retention_days` is the exception to the replacement: an update without it keeps what is stored, and so does one by somebody who is neither owner nor admin. Neither is an error.

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_server` | MCPServer | Updated MCP server |

#### UpdateMCPServerKeepingCredentials

```
POST /api/agents.v1.MCPServerService/UpdateMCPServerKeepingCredentials
```

Like `UpdateMCPServer`, but names the stored credentials the message does not carry and that must survive. It is a separate method on purpose: a server that predates it answers an unknown method with `404` (Connect `unimplemented`) and stores nothing, whereas an older `UpdateMCPServer` would silently ignore extra request fields and delete the credentials. A client that needs to keep credentials calls this method and, on `unimplemented`, stops with an upgrade message; it never falls back to `UpdateMCPServer`.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_server` | MCPServer | MCP server to update (whole-object replacement apart from the kept credentials) |
| `keep_header_keys` | string[] | Names of stored headers to keep when `mcp_server.headers` does not carry them. Each must be stored, and none may also be given a value in `headers`; otherwise the call is `InvalidArgument`. |
| `keep_oauth_client_secret` | bool | Keep the stored OAuth client secret. Requires OAuth 2.0, a `client_secret` in the message that is empty or `***`, and the same `client_id`, `token_url`, `authorization_url`, `authorization_server_url` and `resource_metadata_url` as the stored ones, otherwise `InvalidArgument`. |

Neither can be kept when the server's [address](#mcpserver-object) changes, other than from `http` to `https` on the same host: the call is `InvalidArgument`, and the credentials have to be given again. Keep is never inferred from a mask or an empty value, and a header of `***` is refused here too: name it in `keep_header_keys` and leave it out of `headers`. The preset marker (`metadata["butter.global_mcp_preset_id"]`) is taken from the stored record, so an edit can neither strip nor forge it. The response is always redacted like a read.

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `mcp_server` | MCPServer | Updated MCP server, credentials redacted |

#### DeleteMCPServer

```
POST /api/agents.v1.MCPServerService/DeleteMCPServer
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | MCP server ID to delete |

**Response:** `{}`

The server's OAuth connection is deleted with it. If the call fails, for example because an agent still uses the server, both stay. [Gateway keys](#mcpgatewayservice) go on naming the server, which is then answered like one that does not exist; a new server with the same `id` does not get their access.

#### GetMCPServerStatus

```
POST /api/agents.v1.MCPServerService/GetMCPServerStatus
```

Probes the configured MCP transport and reports liveness + tool count.

**Request:** `{ "id": "<server-id>" }`

**Response:** `{ "status": MCPServerStatus }`

| MCPServerStatus | Type | Description |
|-------|------|-------------|
| `id` | string |  |
| `name` | string |  |
| `state` | enum | `STATE_CONFIGURED`, `STATE_CONNECTED`, `STATE_DISCONNECTED`, `STATE_ERROR` |
| `tool_count` | int32 | Tools exposed after applying `tool_filter` |
| `detail` | string | Error / context |
| `checked_at` | timestamp |  |

#### ListMCPTools

```
POST /api/agents.v1.MCPServerService/ListMCPTools
```

Enumerates tools across configured MCP servers.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `server_id` | string | Optional. When empty, all servers are probed. |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `tools` | MCPTool[] | Tools with per-tool `allowed` verdict from `tool_filter` |
| `errors` | map\<string,string\> | server_id → probe error |

| MCPTool | Type | Description |
|-------|------|-------------|
| `name` | string |  |
| `description` | string |  |
| `server_id` | string |  |
| `server_name` | string |  |
| `allowed` | bool | True if not filtered out by the server's `tool_filter` |

#### StartMCPServerOAuth

```
POST /api/agents.v1.MCPServerService/StartMCPServerOAuth
```

Prepares a workspace-scoped OAuth2 authorization flow for an MCP server.
Returns the authorization URL to redirect the user to, plus a `flow_id` that
the frontend must hold until the user returns via the OAuth callback.

**Request:** `{ "server_id": "<server-id>", "return_url": string }`

**Response:** `{ "authorization_url": string, "flow_id": string }`

#### CompleteMCPServerOAuth

```
POST /api/agents.v1.MCPServerService/CompleteMCPServerOAuth
```

Exchanges an OAuth code+state (after the callback redirects) for a stored token
and persists the connection. The HTTP callback `GET /api/mcp/oauth/callback`
internally invokes this; clients may also call it directly.

**Request:** `{ "flow_id": string, "code": string, "state": string }`. A `state` is
good for one attempt within ten minutes; after a failed one, start again.

**Response:** `{ "status": MCPOAuthConnectionStatus }`

#### GetMCPServerOAuthStatus

```
POST /api/agents.v1.MCPServerService/GetMCPServerOAuthStatus
```

**Request:** `{ "server_id": "<server-id>" }`

**Response:** `{ "status": MCPOAuthConnectionStatus }`

| MCPOAuthConnectionStatus | Type | Description |
|-------|------|-------------|
| `server_id` | string | |
| `state` | enum | `MCPO_AUTH_CONNECTION_STATE_DISCONNECTED`, `_CONNECTED`, `_REAUTHORIZATION_REQUIRED`, `_ERROR` |
| `detail` | string | Error or status message |
| `scopes` | string[] | Scopes the token was asked for |
| `connected_at` | timestamp | When the user authorized the server |
| `expires_at` | timestamp | Token expiry if known |
| `checked_at` | timestamp | |

A connection is for the [address](#mcpserver-object) the server had when the user authorized it. At another one, other than the same host with `https` instead of `http`, the state is `MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED`, and no token is sent there until somebody authorizes again.

#### DisconnectMCPServerOAuth

```
POST /api/agents.v1.MCPServerService/DisconnectMCPServerOAuth
```

Revokes and deletes the stored OAuth token for the server.

**Request:** `{ "server_id": "<server-id>" }`

**Response:** `{}`

---

#### MCPServer Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique identifier within a workspace, and part of the server's [MCP Gateway](#mcp-gateway) address. It cannot be changed |
| `name` | string | Server name (required) |
| `transport` | enum | `MCP_SERVER_TRANSPORT_STREAMABLE_HTTP`, `MCP_SERVER_TRANSPORT_SSE` |
| `url` | string | URL for HTTP/SSE transports |
| `headers` | map\<string,string\> | HTTP headers. Values read as `***` |
| `auth` | MCPServerAuth | How Butter signs in to the server. `auth.oauth2.client_secret` reads as `***` when it is set |
| `timeout_seconds` | int32 | Time for a whole call to the server, by an agent or through the [MCP Gateway](#mcp-gateway). 0 = no such limit, except for the status check and the tool list, which then get 5 seconds |
| `tool_filter` | string[] | Allowlist of exposed tools. Empty allows every tool |
| `gateway_log_retention_days` | int32 (optional) | Days that the MCP Gateway keeps its records of calls to this server: 1 to 365, or 0 for the default of 30. A change applies to later calls. Only owners and admins may change it |
| `eager_tools` | string[] | Tools (by the name the server reports) an agent with `mcp_tool_search` declares on the first turn; the rest are found with `search_tools`. Ignored while `mcp_tool_search` is off; entries must not be empty |
| `metadata` | map\<string,string\> | Custom metadata |
| `workspace_id` | string | Owning workspace |

The **address** of a server is the scheme, host and port of its `url`. Headers and OAuth tokens are sent there and nowhere else: Butter does not follow a redirect, or the message endpoint of an SSE server, to another address, except from `http` to `https` on the same host. Enter the address where the server really is. Errors (`MCPServerStatus.detail`, `ListMCPToolsResponse.errors`, failed tool calls) show the address instead of the `url`, which can have a key in its path or query; what a tool itself answers is passed on as it is. Unless `auth.oauth2.resource` is set, the authorization server is told the `url` without user information and query as the resource, so a key belongs in the query or a header rather than in the path.

With the PostgreSQL backend, `url`, `headers`, `auth.oauth2.client_secret` and `auth.oauth2.resource` are stored encrypted. Those of the servers in an agent's own `mcp_servers` are not yet; refer to a server by `mcp_server_ids` instead. Should they become unreadable because the key is lost, the server is returned without them, its status says so, and they have to be entered again.

---

### MCPGatewayService

Manages the keys with which MCP clients use the [MCP Gateway](#mcp-gateway), and reads
the log of what they called. Requires `X-Workspace-ID`.

Everybody in the workspace may list keys. The other methods need an owner or admin of the
workspace, or a global admin: members get `permission_denied`, and API tokens
`unauthenticated`.

#### ListMCPGatewayKeys

```
POST /api/agents.v1.MCPGatewayService/ListMCPGatewayKeys
```

**Request:** `{}`

**Response:** `{ "keys": MCPGatewayKey[] }`, newest first, with revoked and expired ones.

#### CreateMCPGatewayKey

```
POST /api/agents.v1.MCPGatewayService/CreateMCPGatewayKey
```

Creates a key of the form `mgw_<48 hex chars>`. The hash is stored; the secret is
returned **once**.

```json
{
  "name": "claude-code on my laptop",
  "grants": [
    { "server_id": "notion", "tools": ["notion-search", "notion-fetch"] },
    { "server_id": "docs", "all_tools": true }
  ],
  "expires_at": "2027-06-30T00:00:00Z"
}
```

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | 1 to 100 characters, no control characters |
| `grants` | MCPGatewayGrant[] | What the key may use, at most 100 servers. Without grants it may use nothing |
| `expires_at` | timestamp | Optional, and in the future. Without it the key does not expire |

**Response:** `{ "key": MCPGatewayKey, "secret": string }`

#### UpdateMCPGatewayKey

```
POST /api/agents.v1.MCPGatewayService/UpdateMCPGatewayKey
```

Replaces all grants of a key; name and expiry cannot be changed. The next request with
the key is held to the new ones. A revoked key is `not_found`.

**Request:** `{ "id": "<key-id>", "grants": MCPGatewayGrant[] }`

**Response:** `{ "key": MCPGatewayKey }`

#### RevokeMCPGatewayKey

```
POST /api/agents.v1.MCPGatewayService/RevokeMCPGatewayKey
```

Revokes a key at once and for good. Revoking it again is no error.

**Request:** `{ "id": "<key-id>" }`

**Response:** `{ "key": MCPGatewayKey }` with `revoked: true`.

#### ListMCPGatewayCalls

```
POST /api/agents.v1.MCPGatewayService/ListMCPGatewayCalls
```

**Request:** every filter is optional, and all that are set apply.

| Field | Type | Description |
|-------|------|-------------|
| `key_id` | string | Calls with this key |
| `server_id` | string | Calls to this server |
| `tool` | string | Calls of this tool, by its exact name |
| `result` | enum | Calls with this result |
| `from` | timestamp | Calls that started at or after this time |
| `to` | timestamp | Calls that started before this time |
| `page_size` | int32 | 50 when not set, at most 200 |
| `page_token` | string | `next_page_token` of the page before. Keep the filters the same |

**Response:** `{ "calls": MCPGatewayCall[], "next_page_token": string }`, newest first.
Calls that are recorded while you read neither repeat nor hide others.

#### MCPGatewayKey Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Server-assigned identifier |
| `name` | string | Label |
| `prefix` | string | First 12 characters of the secret, to tell keys apart |
| `grants` | MCPGatewayGrant[] | What the key may use |
| `created_by` | string | User ID of who created it. Empty for the root token |
| `created_at` | timestamp | |
| `expires_at` | timestamp | Empty means the key does not expire |
| `last_used_at` | timestamp | When the key was last accepted. It can lag behind by a minute |
| `revoked` | bool | Revoked keys do not work any more |
| `workspace_id` | string | Owning workspace |

#### MCPGatewayGrant Object

| Field | Type | Description |
|-------|------|-------------|
| `server_id` | string | An MCP server of the workspace. Each may be named once |
| `all_tools` | bool | Every tool of the server, those it gets later included |
| `tools` | string[] | Tools by the names the server gives them, at most 500. Not together with `all_tools` |

A grant with neither `all_tools` nor `tools` grants nothing, unlike an empty
`tool_filter` of the server, which lets every tool through. Both apply. Names of tools
are not checked with the server, which may be down. A server that does not exist is
`invalid_argument`, also when the key named it before, so leave deleted ones out of an
update.

#### MCPGatewayCall Object

One `tools/call` or `tools/list` with a valid key, refused ones included. What the server
returned is not in it. It is written after the client has its answer, so it can take a
moment to appear. A call leaves no record if Butter is killed or cannot reach its
database, or if it did not come in one valid message, such as in a batch or with a name
that is repeated.

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | |
| `started_at` | timestamp | |
| `duration_ms` | int64 | |
| `key_id`, `key_name` | string | The key, and its name at the time. They outlive the key |
| `server_id` | string | The ID the client asked for, even if there is no such server |
| `method` | string | `tools/call` or `tools/list` |
| `tool` | string | Empty for `tools/list` |
| `result` | enum | See below |
| `error_code` | string | A short code for what went wrong, never the server's own words |
| `arguments` | string | The arguments as JSON without secrets, cut to 4096 bytes |
| `arguments_size` | int64 | Their length in bytes before |
| `arguments_truncated` | bool | Whether they were cut. They may then not be valid JSON |
| `expires_at` | timestamp | When the record is deleted, fixed when it was written |
| `workspace_id` | string | Owning workspace |

Secrets are found by name: the value of a field that is called something like
`password`, `token`, `secret` or `api_key` becomes `[REDACTED]` as a whole. Known shapes
of keys are also removed from other texts. **A secret in a field with another name, and
in no known shape, stays in the log.**

| `MCP_GATEWAY_CALL_RESULT_…` | Meaning | `error_code` |
|-------|------|-------------|
| `SUCCESS` | The server answered | |
| `TOOL_ERROR` | The server answered with `isError` or a JSON-RPC error | `tool_error`, `http_400`, `http_404` |
| `UPSTREAM_FAILURE` | There was no usable answer | `unreachable`, `timeout`, `needs_authorization`, `no_response`, `malformed_answer`, `too_large`, `redirect`, `http_<status>`, `unsupported_transport`, `internal` |
| `DENIED` | Butter refused the call | `unknown_server`, `tool_not_allowed`, `method_not_allowed`, `invalid_request` |
| `INPUT_REQUIRED` | The server asked for more input. The client's next attempt is a call of its own | |
| `INTERRUPTED` | The client went away, or Butter stopped, before the call ended | `interrupted` |

`needs_authorization` stands for every `401` and `403` of the server, and for an OAuth
connection that somebody has to authorize again. A server that redirects to another
address is `unreachable`: nothing is sent there.

---

### GlobalMCPServerService

Workspace-agnostic MCP server presets that admins curate and any
authenticated user can install into their workspace. List and install do
**not** require `X-Workspace-ID` (install resolves the target from the
header if present, or from the request body for admin cross-workspace
installs). Create / Update / Delete require role `admin`.

Callers who are not global admins see the values of `headers` and a
`client_secret` that is set as `***`. The credentials are still there, and are
copied when the preset is installed into a workspace. Global admins see them in
full, because an update replaces the whole preset.

#### ListGlobalMCPServers

```
POST /api/agents.v1.GlobalMCPServerService/ListGlobalMCPServers
```

**Request:** `{}`

**Response:** `{ "mcp_servers": MCPServer[] }`

#### CreateGlobalMCPServer  *(admin only)*

```
POST /api/agents.v1.GlobalMCPServerService/CreateGlobalMCPServer
```

**Request:** `{ "mcp_server": MCPServer }` — `workspace_id` on the body
is ignored (presets are workspace-agnostic). `mcp_server.id` must be 1 to 64
lower-case letters, digits and hyphens; presets with an older `id` can still be
updated and installed.

**Response:** `{ "mcp_server": MCPServer }`

#### UpdateGlobalMCPServer  *(admin only)*

```
POST /api/agents.v1.GlobalMCPServerService/UpdateGlobalMCPServer
```

**Request:** `{ "mcp_server": MCPServer }` — `mcp_server.id` is required.

**Response:** `{ "mcp_server": MCPServer }`

#### DeleteGlobalMCPServer  *(admin only)*

```
POST /api/agents.v1.GlobalMCPServerService/DeleteGlobalMCPServer
```

**Request:** `{ "id": "<preset-id>" }`

**Response:** `{}`

#### InstallGlobalMCPServer

```
POST /api/agents.v1.GlobalMCPServerService/InstallGlobalMCPServer
```

Clones the preset into a workspace and tags the resulting MCP server
with the source preset id (in `metadata`). Admins may install across
workspaces by passing `workspace_id`; the server audit-logs cross-tenant
installs.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Preset id (required) |
| `workspace_id` | string | Optional. Defaults to the `X-Workspace-ID` header. Admin only when it differs from the active workspace. |

Installing a preset again replaces the server it was installed as, credentials
included, but the workspace keeps its own `gateway_log_retention_days`. The first
installation takes that of the preset.

**Response:** `{ "mcp_server": MCPServer }` — workspace-scoped clone with header
values and `client_secret` shown as `***`.

---

### ModelProviderService

Manages LLM provider configurations. Requires `X-Workspace-ID` for user-session and root-token callers; API-token callers use the token's workspace.

#### ListModelProviders

```
POST /api/agents.v1.ModelProviderService/ListModelProviders
```

**Request:** `{}`

**Response:** `{ "model_providers": ModelProvider[] }`

#### GetModelProvider

```
POST /api/agents.v1.ModelProviderService/GetModelProvider
```

**Request:** `{ "name": "<provider-name>" }`

**Response:** `{ "model_provider": ModelProvider }`

#### CreateModelProvider

```
POST /api/agents.v1.ModelProviderService/CreateModelProvider
```

**Request:** `{ "model_provider": ModelProvider }`

**Response:** `{ "model_provider": ModelProvider }`

#### UpdateModelProvider

```
POST /api/agents.v1.ModelProviderService/UpdateModelProvider
```

**Request:** `{ "model_provider": ModelProvider }`

**Response:** `{ "model_provider": ModelProvider }`

#### DeleteModelProvider

```
POST /api/agents.v1.ModelProviderService/DeleteModelProvider
```

**Request:** `{ "name": "<provider-name>" }`

**Response:** `{}`

#### ModelProvider Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Human-readable provider name, e.g. `openai` |
| `type` | string | Provider backend, e.g. `gemini` or `openai` |
| `api_key` | string | API key or env-injected value |
| `base_url` | string | Base URL for OpenAI-compatible endpoints |
| `openai_api` | string | OpenAI providers only: `chat_completions` or `responses`; empty/unset preserves Chat Completions |
| `models` | ModelConfig[] | Models served by this provider |
| `workspace_id` | string | Owning workspace |

Both OpenAI protocols use ADK's native `model/openaimodel` adapter. The
selection applies to every model in this provider: `chat_completions` sends
`POST {base_url}/chat/completions`, while `responses` sends
`POST {base_url}/responses`. For OpenAI itself the base URL is normally
`https://api.openai.com/v1`. The endpoint and model must support the selected
API, including any images or tools being used; Butter does not automatically
probe or fall back to a different protocol after an error.

For example, an opt-in Responses provider can be created with:

```json
{
  "model_provider": {
    "name": "openai-responses",
    "type": "openai",
    "openai_api": "responses",
    "base_url": "https://api.openai.com/v1",
    "api_key": "<provider-key>",
    "models": [{ "name": "gpt-4o", "alias": "responses-model" }]
  }
}
```

Existing records without `openai_api` require no migration and keep Chat
Completions. Unknown values, and any non-empty `openai_api` on a non-OpenAI
provider (including `gemini`), return `invalid_argument` before persistence or
runtime reload. Create/Get/List/Update round-trip the field. A successful
update reloads future turns and invalidates model-override runner caches;
session history remains in place. A failed runtime reload rolls the provider
configuration back. If models on one endpoint need different APIs, configure
separate providers with distinct model aliases (especially when they share an
actual Model ID). Alias-based model overrides retain the selected provider's
endpoint, credentials and API. This setting changes outbound model requests, not Butter's
inbound OpenAI-compatible API; it does not add a `/responses` HTTP handler.

| ModelConfig | Type | Description |
|-------|------|-------------|
| `name` | string | Provider model identifier |
| `alias` | string | Short alias used by agents and channels |
| `context_window_tokens` | uint32 | Optional Model Context Capacity for input-context calculations; zero/unset delegates to embedded metadata and does not configure maximum output tokens |

`CreateModelProvider`, `GetModelProvider`, `ListModelProviders`, and
`UpdateModelProvider` all round-trip `context_window_tokens`. Existing records
without the field decode as zero and require no migration. Updating the value
rebuilds the configured registry for future turns through the normal runtime
reload path. Matching non-zero capacities for duplicate actual Model IDs are
accepted; conflicting values in one workspace fail reload and roll back the
mutation.

An agent runs only on the providers of its own workspace. An alias must be
unique within the workspace; other workspaces may use the same aliases and model
names. A model that no provider of the workspace has falls back to Gemini with
the server's own credentials, and is refused when there are none.

Model **alias** and actual **name** must not begin with the reserved prefix
`group:` (`invalid_argument` on create/update). Provider delete, provider rename,
or removing a model from a provider is refused with `failed_precondition` when a
Model Group member would no longer resolve; the error lists affected group
**display names**.

---

### ModelGroupService

Manages workspace-scoped Model Groups (ordered failover pools). Requires
`X-Workspace-ID` for user-session and root-token callers; API-token callers use
the token's workspace. List/Get are available to workspace members; create,
update, and delete follow the same write authorization as `ModelProviderService`.

#### ListModelGroups

```
POST /api/agents.v1.ModelGroupService/ListModelGroups
```

**Request:** `{}`

**Response:** `{ "model_groups": ModelGroup[] }`

#### GetModelGroup

```
POST /api/agents.v1.ModelGroupService/GetModelGroup
```

**Request:** `{ "group_id": "<uuid>" }`

**Response:** `{ "model_group": ModelGroup }`

#### CreateModelGroup

```
POST /api/agents.v1.ModelGroupService/CreateModelGroup
```

**Request:** `{ "model_group": ModelGroup }`

**Response:** `{ "model_group": ModelGroup }`

`group_id` in the request body is ignored; the server assigns a new UUID.

#### UpdateModelGroup

```
POST /api/agents.v1.ModelGroupService/UpdateModelGroup
```

**Request:** `{ "model_group": ModelGroup }`

**Response:** `{ "model_group": ModelGroup }`

`group_id` is required and immutable. The update replaces `name`, `members`
(order), and `first_output_timeout_seconds` wholesale.

#### DeleteModelGroup

```
POST /api/agents.v1.ModelGroupService/DeleteModelGroup
```

**Request:** `{ "group_id": "<uuid>" }`

**Response:** `{}`

Refused with `failed_precondition` while `group:<group_id>` is still referenced
from Agent `config.model`, Automation `invoke_agent.model_override`, or
Telegram Destination `config.model` / `selectable_models`. The message lists
referrers (up to 20, then `… and N more`).

Successful create/update/delete reloads the runner model-group snapshots; a failed
reload rolls the mutation back (same pattern as Model Provider).

#### ModelGroup Object

| Field | Type | Description |
|-------|------|-------------|
| `group_id` | string | Server-generated UUID; immutable; referenced as `group:<group_id>` |
| `name` | string | Display name; unique within the workspace (case-insensitive trim) |
| `members` | ModelGroupMember[] | Ordered failover members (at least one) |
| `first_output_timeout_seconds` | uint32 | Per-attempt first-output timeout; `0` = default 60s; max 3600 |
| `workspace_id` | string | Owning workspace |

#### ModelGroupMember Object

| Field | Type | Description |
|-------|------|-------------|
| `provider` | string | `ModelProvider.name` in the same workspace |
| `model` | string | Actual `ModelConfig.name` on that provider (not alias) |

#### Validation errors (representative)

| Condition | Code | Detail |
|-----------|------|--------|
| Missing `model_group.name` | `invalid_argument` | `model_group.name` required |
| Duplicate display name in workspace | `invalid_argument` | `model_group.name` already used |
| Empty `members` | `invalid_argument` | `model_group.members` must not be empty |
| Duplicate `(provider, model)` pair | `invalid_argument` | `model_group.members[i]` duplicates member *n* |
| Unknown provider | `invalid_argument` | `model_group.members[i].provider` unknown in this workspace |
| Unknown model on provider | `invalid_argument` | `model_group.members[i].model` unknown model on provider |
| Timeout &gt; 3600 | `invalid_argument` | `model_group.first_output_timeout_seconds` must be at most 3600 |
| Delete while referenced | `failed_precondition` | `model group "<id>" is still referenced: …` |

#### Selecting a group elsewhere

Any field that accepts a model reference also accepts `group:<group_id>`:

| Surface | Field |
|---------|-------|
| LLM Agent configuration | `config.model` on create/update/patch (validated on write) |
| AG-UI Chat | `forwardedProps.butterModel.override` |
| `InvokeAgent` / `StreamAgent` | `model_override` |
| `ReplySession` | `model_override` |
| Telegram Destination | `config.model`, `config.selectable_models` |
| Automation step | `invoke_agent.model_override` |

Pi and Cursor agents reject non-empty `config.model` on write (box-owned model).
Group refs do not fall through to single-model alias resolution. Session title LLM
settings are unchanged.

At runtime, each ADK model generation snapshots the group's members and applies
[Group Rotation and pre-output failover](adr/0019-workspace-model-groups.md).
Langfuse records attempts on the invocation trace (ADR-0018).

---

### NotifyGroupService

Manages outbound notification groups for automation delivery. Requires `X-Workspace-ID` for user-session and root-token callers; API-token callers use the token's workspace.

Endpoints:

| RPC | Path | Request | Response |
|-----|------|---------|----------|
| `ListNotifyGroups` | `POST /api/agents.v1.NotifyGroupService/ListNotifyGroups` | `{}` | `{ "notify_groups": NotifyGroup[] }` |
| `GetNotifyGroup` | `POST /api/agents.v1.NotifyGroupService/GetNotifyGroup` | `{ "name": "<group-name>" }` | `{ "notify_group": NotifyGroup }` |
| `CreateNotifyGroup` | `POST /api/agents.v1.NotifyGroupService/CreateNotifyGroup` | `{ "notify_group": NotifyGroup }` | `{ "notify_group": NotifyGroup }` |
| `UpdateNotifyGroup` | `POST /api/agents.v1.NotifyGroupService/UpdateNotifyGroup` | `{ "notify_group": NotifyGroup }` | `{ "notify_group": NotifyGroup }` |
| `DeleteNotifyGroup` | `POST /api/agents.v1.NotifyGroupService/DeleteNotifyGroup` | `{ "name": "<group-name>" }` | `{}` |

#### NotifyGroup Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Unique group name |
| `enabled` | bool | Disabled groups are skipped by automation delivery |
| `targets` | NotifyTarget[] | Telegram, Lark webhook, Discord webhook, or Bark targets |
| `metadata` | map<string,string> | Optional metadata |
| `workspace_id` | string | Owning workspace |

`NotifyTarget.type` is one of `NOTIFY_TARGET_TYPE_TELEGRAM`, `NOTIFY_TARGET_TYPE_LARK_WEBHOOK`, `NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK`, or `NOTIFY_TARGET_TYPE_BARK`. Target-specific config is stored under `telegram`, `lark`, `discord`, or `bark`.

`BarkNotifyTarget` (`NOTIFY_TARGET_TYPE_BARK`) binds a target to a workspace [Bark Destination](#barkdestinationservice) and may override its push defaults. The device key and server live on the Destination, never on the group:

| Field | Type | Description |
|-------|------|-------------|
| `destination_id` | string | Required. A `BarkDestination` in the same workspace that is `outbound_enabled` and has a device key. A group may not bind the same Destination twice |
| `group` | string | Optional override of the Destination's notification group |
| `level` | string | Optional override: `active`, `timeSensitive`, `passive`, or `critical` |
| `sound` | string | Optional override sound name, e.g. `minuet` |
| `icon` | string | Optional override `http`/`https` icon URL (iOS 15+) |
| `url` | string | Optional override URL or deep link opened on tap; any scheme is allowed |
| `server_url`, `device_key` | string | **Deprecated and rejected** on Create/Update (`InvalidArgument`). Legacy records are returned with both fields cleared; re-save them with a `destination_id` |

A non-empty target override replaces the Destination default for that field; an empty one inherits it. Create/Update fail with `InvalidArgument` when the Destination does not exist in the workspace, is outbound-disabled, or has no device key.

Delivery is `POST <server_url>/push` with a JSON body, where the server comes from the Destination (default `https://api.day.app`). The device key is decrypted per send and travels only in the body: never in the URL and never in an error. The message title maps to `title` and the text to `body` (the title fills `body` when the text is empty). A non-2xx status, or a JSON response whose `code` is not `200`, is a delivery failure. End-to-end encryption, batch `device_keys`, and other long-tail Bark parameters are not supported yet.

#### BarkDestinationService

Workspace-scoped Bark devices, modelled on the Telegram Destination (ADR-0008). Requires `X-Workspace-ID` for user-session and root-token callers; API-token callers use the token's workspace. The device key is encrypted at rest with the `cryptokey` keyring, is **write-only**, and appears in no response, log, or error; `credential_state` (`BARK_CREDENTIAL_STATE_SET` / `_MISSING`) and `credential_updated_at` report whether one is stored.

| RPC | Path | Notes |
|-----|------|-------|
| `ListBarkDestinations` | `POST /api/agents.v1.BarkDestinationService/ListBarkDestinations` | `{}` → `{ "destinations": BarkDestination[] }` |
| `GetBarkDestination` | `POST /api/agents.v1.BarkDestinationService/GetBarkDestination` | `{ "id" }` |
| `CreateBarkDestination` | `POST /api/agents.v1.BarkDestinationService/CreateBarkDestination` | `{ "destination", "device_key" }`; `key` is unique in the workspace and `device_key` is required. Sends no push |
| `UpdateBarkDestination` | `POST /api/agents.v1.BarkDestinationService/UpdateBarkDestination` | `{ "destination" }`; name, server, enablement and push defaults. `key` is immutable and the device key is untouched |
| `DeleteBarkDestination` | `POST /api/agents.v1.BarkDestinationService/DeleteBarkDestination` | `FailedPrecondition` (naming the groups) while any Notify Group in the workspace references it |
| `RotateBarkDestinationCredential` | `POST /api/agents.v1.BarkDestinationService/RotateBarkDestinationCredential` | `{ "id", "device_key" }` replaces the stored key |
| `SendBarkTestMessage` | `POST /api/agents.v1.BarkDestinationService/SendBarkTestMessage` | `{ "id", "text" }`; the explicit action that proves the device works. Send failures are `FailedPrecondition` |

`BarkDestination` fields: `id`, `key`, `name`, `server_url` (optional `http`/`https` base URL, path prefixes allowed; empty means `https://api.day.app`), `outbound_enabled`, push defaults `group` / `level` / `sound` / `icon` / `url` (same rules as the target overrides above), the read-only `credential_state`, `credential_updated_at`, `created_at`, `updated_at`, optional `metadata`, and `workspace_id`.

---

### RemoteAgentService

Manages remote agent configurations for A2A, Daemon, and OpenCode HTTP
protocols.

#### ListRemoteAgents

```
POST /api/agents.v1.RemoteAgentService/ListRemoteAgents
```

**Request:** `{}`

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `remote_agents` | RemoteAgent[] | All remote agents |

#### GetRemoteAgent

```
POST /api/agents.v1.RemoteAgentService/GetRemoteAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Remote agent ID |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `remote_agent` | RemoteAgent | Remote agent configuration |

#### CreateRemoteAgent

```
POST /api/agents.v1.RemoteAgentService/CreateRemoteAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `remote_agent` | RemoteAgent | Remote agent to create |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `remote_agent` | RemoteAgent | Created remote agent |

#### UpdateRemoteAgent

```
POST /api/agents.v1.RemoteAgentService/UpdateRemoteAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `remote_agent` | RemoteAgent | Remote agent to update |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `remote_agent` | RemoteAgent | Updated remote agent |

#### DeleteRemoteAgent

```
POST /api/agents.v1.RemoteAgentService/DeleteRemoteAgent
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Remote agent ID to delete |

**Response:** `{}`

#### GetRemoteAgentStatus

```
POST /api/agents.v1.RemoteAgentService/GetRemoteAgentStatus
```

Probes the endpoint and reports liveness.

* `REMOTE_AGENT_PROTOCOL_A2A`: HTTP GET `<url>/.well-known/agent.json` (5-second timeout).
* `REMOTE_AGENT_PROTOCOL_DAEMON`: resolves `daemon_runtime_id` against the daemon registry and dispatches with `acp_runtime`.
* `REMOTE_AGENT_PROTOCOL_OPENCODE_HTTP`: probes `GET /global/health` on the configured OpenCode server (5-second timeout).

**Request:** `{ "id": "<id>" }`

**Response:** `{ "status": RemoteAgentStatus }`

| RemoteAgentStatus | Type | Description |
|-------|------|-------------|
| `id` | string |  |
| `protocol` | enum | Echoed from config |
| `state` | enum | `STATE_CONFIGURED`, `STATE_ACTIVE`, `STATE_IDLE`, `STATE_UNREACHABLE`, `STATE_ERROR` |
| `detail` | string | Error message or extra context |
| `serving_daemon_runtime_id` | string | For DAEMON protocol: id of the runtime currently serving the agent |
| `checked_at` | timestamp |  |
| `latency_ms` | int64 | Probe latency (A2A only) |

#### RemoteAgent Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique identifier within a workspace (required) |
| `name` | string | Human-readable name (required) |
| `url` | string | Endpoint URL (required for A2A and OPENCODE_HTTP) |
| `protocol` | enum | `REMOTE_AGENT_PROTOCOL_A2A`, `REMOTE_AGENT_PROTOCOL_DAEMON`, or `REMOTE_AGENT_PROTOCOL_OPENCODE_HTTP` |
| `daemon_runtime_id` | string | Required for DAEMON protocol |
| `acp_runtime` | string | Required for DAEMON protocol; v1 supports `opencode` and `codex` |
| `opencode_agent` | string | Optional remote agent override for OPENCODE_HTTP |
| `opencode_model` | string | Optional remote model override for OPENCODE_HTTP |
| `username` / `password` | string | Optional HTTP Basic Auth for OPENCODE_HTTP |
| `workspace_id` | string | Owning workspace |

---

### Telegram services

Telegram is configured through four services (issue #264). A **Telegram
Channel** is one bot transport; a **Telegram Destination** is one exact
address under it — a `chat_id` plus an optional `message_thread_id`.

Every Telegram-native identifier is a **canonical decimal string**, not a
number: supergroup chat IDs exceed 2^53 and would lose precision as JSON
numbers. An absent `message_thread_id` means "not a forum topic" and is a
distinct address from any real topic — it is never `"0"`.

All four services require the `X-Workspace-ID` header except
`TelegramAdminService`, which is platform-level and global-admin only.

#### Credentials are write-only

`bot_token` is accepted on `CreateTelegramChannel` and
`RotateTelegramChannelCredential` and is **never returned** by any RPC. Reads
expose only `credential_state` (`MISSING` / `VALID` / `INVALID`) and
`credential_updated_at`. The per-channel webhook secret is generated by the
server and is never returned at all.

Rotation validates the new token with `getMe` first and accepts it only when
it resolves to the channel's existing `bot_id`. A token for a different bot is
rejected and the prior credential keeps working.

#### Optimistic revisions

`TelegramChannel` and `TelegramDestination` carry a `revision`. Updates must
send the revision they read; a stale one is rejected with `Aborted` and
nothing is written. Re-read and retry.

#### Immutable fields

| Resource | Immutable |
|---|---|
| `TelegramChannel` | `id`, `key`, `bot_id` |
| `TelegramDestination` | `id`, `key`, `channel_id`, `chat_id`, `message_thread_id` |

Sending a *different* value for an immutable field returns `InvalidArgument`
rather than being silently ignored. A Destination's address is immutable
because Automations and Notify Groups persist its ID: an editable address would
silently redirect every downstream reference.

#### References and deletion guards

These are strong references, enforced at write time and at delete time:

| Reference | Guard |
|---|---|
| Destination → Channel | Deleting a Channel is refused while a Destination references it |
| Notify Group / Automation → Destination | Deleting a Destination is refused; the error names the referencing resources |
| Destination → Agent | Deleting an Agent is refused while it is a Destination default or candidate |
| Destination → Model alias | Deleting a provider, or dropping a model from one, is refused |

#### TelegramChannelService

| RPC | Notes |
|---|---|
| `ListTelegramChannels` / `GetTelegramChannel` | Any workspace member |
| `CreateTelegramChannel` | Validates the token with `getMe` before committing; always created disabled |
| `UpdateTelegramChannel` | Name and receive mode only; requires `revision` |
| `RotateTelegramChannelCredential` | Same bot only |
| `SetTelegramChannelEnabled` | Strict preflight; inbound without outbound is rejected |
| `DeleteTelegramChannel` | Refused while a Destination references it |
| `GetTelegramChannelStatus` | Derived runtime status; nothing here is persisted |

Mutations require workspace `owner`/`admin`; global admins bypass.

`GetTelegramChannelStatus` reports desired state, credential state,
destination counts, `blockers` (why it cannot be enabled), `warnings`
(accepted but degraded — e.g. BotFather Group Privacy), webhook registration
state and the derived callback URL, long-polling leadership and offsets, and
`queue_ready`.

#### TelegramDestinationService

| RPC | Notes |
|---|---|
| `ListTelegramDestinations` | Optional `channel_id` filter |
| `GetTelegramDestination` | |
| `CreateTelegramDestination` | Sends no Telegram message |
| `UpdateTelegramDestination` | Policy and enablement only; requires `revision` |
| `DeleteTelegramDestination` | Refused while referenced |
| `SendTelegramTestMessage` | The explicit action that proves an address works |

`TelegramDestinationConfig` carries `agent_id` (required for inbound), an
optional `model`, `selectable_agent_ids` / `selectable_models` (empty locks
selection; values may be aliases, actual model names, or `group:<group_id>`),
`trigger_mode`, `session_policy`, `allowed_user_ids` (empty admits every real
user), `controller_user_ids` (must also be admitted), `reply_mode`, and
`debug_default`. The `/model` command lists Model Groups by display name but
persists `group:<group_id>` in preferences.

#### TelegramAdminService

`GetTelegramSettings` / `UpdateTelegramSettings` manage the webhook base URL of
Telegram alone. Global admin only; must be `https` with no path. Empty means the
public base URL of the deployment
([`DeploymentAdminService`](#deploymentadminservice)), if that is `https`.
Per-channel callback URLs are derived from the one in use and the immutable
channel ID.

#### TelegramProcessingService

| RPC | Notes |
|---|---|
| `ListTelegramProcessingRecords` | Filter by channel, destination, status |
| `GetTelegramProcessingRecord` | |
| `ResendTelegramReply` | Resends unsent/failed segments; owner/admin |

Statuses: `RECEIVED`, `PROCESSING`, `READY_TO_DELIVER`, `SUCCEEDED`,
`FAILED`, `FAILED_UNCERTAIN`. Records expire after 30 days.

**There is no Agent rerun action.** `FAILED_UNCERTAIN` means agent work may
have produced external side effects; repeating it is an operator decision the
API deliberately does not make (ADR-0009). `ResendTelegramReply` is refused
when no complete output exists, and continues from unsent segments rather than
restarting.

A message that a [limit](#quotas) keeps from running is answered in its topic with the
reason. Its record ends as `SUCCEEDED` with that answer as `output`: the Agent did not
run, so nothing is uncertain. The message does not run later by itself, and no Invocation
has the record's `invocation_id`.

#### Telegram webhook callback

```
POST /api/telegram/webhook/{channel_id}
X-Telegram-Bot-Api-Secret-Token: <per-channel secret>
```

Public (no workspace header, no session). Authenticates the secret in constant
time before parsing. `200` means the update was durably enqueued; `503` means
retry; `400` means the payload can never be processed.

### Linear services

Linear Agent Sessions are an entry point for any Agent type (ADR-0015). The
administrator runbook, verification measurements and troubleshooting live in
[linear-agent-onboarding.md](linear-agent-onboarding.md). A
**Linear App** is one Linear OAuth application registered in one workspace
and routed to exactly one Agent. Its app user is that Agent's identity in
Linear: people delegate an issue to it or mention it, and the routed Agent
answers in the resulting **Linear Agent Session**. A **Linear Installation**
is the App installed into one Linear organization.

`LinearAppService` and `LinearProcessingService` require `X-Workspace-ID`.
Members read; workspace owners and admins manage; global admins bypass.
`LinearAdminService` is platform-level and global-admin only.

#### Setting up a Linear App

1. A global admin sets the public base URL of the deployment
   ([`DeploymentAdminService`](#deploymentadminservice)), or one for Linear alone
   (`LinearAdminService.UpdateLinearSettings`), which comes first: `https` with
   no path, or plain `http` for `localhost`. `GetLinearSettings` returns the one
   in use as `effective_base_url`.
2. In Linear (Settings → API → OAuth applications), create an OAuth app and
   enable **Agent session events**.
3. `CreateLinearApp` with the app's `client_id`, the routed `agent_id`, and
   optionally the write-only `client_secret` and `webhook_secret`. The
   response carries the derived `callback_url` and `webhook_url`; paste them
   into the Linear app.
4. `BeginLinearInstall` returns Linear's authorize URL; open it in the
   browser and approve. Linear redirects to the public callback, which
   stores the Installation and redirects back to the dashboard.
5. Enable inbound (`UpdateLinearApp` with `inbound_enabled: true`). This
   requires both secrets and Redis configured as a durable queue.

**Security.** Anyone admitted to a Linear App can drive its Agent. For a Pi or
Cursor Agent that means running commands on its ButterBox, including anything
the box user can reach. Keep `allowed_user_ids` to people you would give that
access; an empty list admits every member of the installed organizations.

#### LinearAppService

| RPC | Notes |
|---|---|
| `ListLinearApps` / `GetLinearApp` | Any member; carry derived `callback_url` / `webhook_url` |
| `CreateLinearApp` | `client_id` is globally unique (`AlreadyExists`); `agent_id` must name an active Agent |
| `UpdateLinearApp` | Requires `revision` (`Aborted` when stale); `id` and `client_id` are immutable |
| `PutLinearAppCredentials` | Optional `client_secret` / `webhook_secret`: absent keeps, empty clears; clearing is refused while inbound is on |
| `DeleteLinearApp` | Removes the App and its Installations, revoking their tokens as a best effort |
| `BeginLinearInstall` | Owner/admin; needs the base URL and the client secret; `return_url` must be relative or on the base URL's or dashboard's origin |
| `ListLinearInstallations` | Any member |
| `DeleteLinearInstallation` | Owner/admin; revokes the token as a best effort |

`LinearApp` fields: `display_name`, `client_id`, `agent_id`,
`inbound_enabled`, `allowed_user_ids` (Linear user UUIDs; empty admits every
member of the installed organizations), optional `max_run_seconds` (absent =
1800, explicit `0` = unlimited, at most 86400), `revision`, and the
server-owned `credential_state` (`INCOMPLETE` / `COMPLETE`),
`client_secret_set`, `webhook_secret_set`.

`LinearInstallation` fields: `organization_id`, `organization_name`,
`app_user_id`, `scopes`, `credential_state` (`VALID` / `NEEDS_REINSTALL`),
`last_credential_error`, `installed_at`. Tokens are never returned. An
installation whose token Linear revoked or refused to refresh is
`NEEDS_REINSTALL`; installing again clears it.

Deleting an Agent a Linear App routes to is refused (`FailedPrecondition`,
naming the App IDs).

#### LinearProcessingService

| RPC | Notes |
|---|---|
| `ListLinearProcessingRecords` | Filter by `app_id` and `status`; newest first; `page_size` defaults to 50, capped at 200 |
| `GetLinearProcessingRecord` | |
| `ResendLinearReply` | Owner/admin; posts the persisted reply of a `FAILED` record; never invokes the Agent |

Statuses: `QUEUED` (a follow-up waiting behind the session's turn),
`RECEIVED`, `PROCESSING`, `READY_TO_DELIVER`, `SUCCEEDED`, `FAILED`,
`FAILED_UNCERTAIN`, `CANCELLED` (stopped by the user, or discarded by a stop
while queued). Records expire after 30 days and listings are capped at 200,
so they are evidence of a read window, not a health signal. The dashboard
labels a "last successful run" only for a record of the current App and
Installation and the current Agent that is `SUCCEEDED`, carries an
invocation ID, and has delivered its reply; anything else is reported as
"not observed in the current record range" or by its concrete failure. As
with Telegram there is **no rerun action**: `FAILED_UNCERTAIN` means the
Agent may have run tools (ADR-0009). `ResendLinearReply` posts a persisted
reply and never invokes the Agent.

A message that a [limit](#quotas) keeps from running is answered in its agent session
with an `error` activity. The record ends as `SUCCEEDED` with `output_type` `error` and
without an `invocation_id`, and the message does not run later by itself. Follow-ups that
are refused together share one answer.

#### Linear webhook

```
POST /api/linear/webhook/{app_id}
Linear-Signature: <hex HMAC-SHA256 of the raw body>
Linear-Delivery: <delivery id>
```

Public (no session, no workspace header); the workspace comes from the App.

| Condition | Status |
|---|---|
| Unknown App | `404` |
| Body over 1 MiB | `413` |
| Signature missing or wrong | `401` |
| Malformed JSON | `400` |
| `webhookTimestamp` more than ±60 s off | `401` |
| Not an `AgentSessionEvent`, an `AgentSessionEvent` whose `action` is neither `created` nor `prompted`, App not inbound-enabled, or organization not installed | `200` (ignored) |
| Accepted, or a duplicate delivery | `200` |
| Queue or credential failure | `503` (Linear redelivers) |

Deliveries are deduplicated by `Linear-Delivery`, or by the SHA-256 of the
raw body when the header is missing. An event without a top-level
`organizationId` resolves to the App's only installation. A rejected
signature or stale timestamp writes nothing, so a genuine retry of the same
delivery is still accepted afterwards.

`200` covers three different outcomes: accepted, duplicate, and deliberately
ignored. Use a processing record (or the debug log) to tell them apart; the
response body carries `decision`.

#### Linear OAuth callback

```
GET /api/linear/oauth/callback?state=…&code=…
```

Public and shared by every App; the single-use state (10-minute TTL) names
the App. It always redirects to the return URL (or the App page) with
`linear_install=success&installation_id=…`, or `linear_install=error` and a
`reason` of `denied`, `state_invalid`, `app_missing`, `exchange_failed`,
`identity_failed` or `storage_failed`. A failure writes nothing.

#### What the session shows

| Linear activity | When |
|---|---|
| `thought` "Picked up …" | First, within seconds of `created`, before any slow work |
| `thought` "Queued …" | A message arrived while a turn runs; it runs next |
| `action` | A tool call: verb or "Using <tool>", one-line redacted parameter (≤200 runes); at most one per 3 s |
| ephemeral `thought` | Context compaction |
| `response` | The Agent's reply, redacted, truncated at 8000 runes with a link to the full reply in Butter |
| `elicitation` | A Workflow paused on a Human Input node; `signal: "select"` with options when the form's only field is a single choice |
| `error` | A failure, timeout (`max_run_seconds`), disallowed user, disabled App, unloaded Agent, or a turn cut short by a crash |
| `response` "Stopped …" | After a stop, once the stopped turn can post nothing more |

Each session is linked to the Butter session (`agentSessionUpdate` external
URL) at `/sessions/detail?app=linear&user=…&sid=…`. Turns run in session
`linear:{app_id}:{agent_session_id}:{agent_id}` under app name `linear`, as
user `linear:{app_id}:{organization_id}`; Memory Capture records the
prompting Linear user as principal `linear:{user_id}`.

---

### ChannelService (deprecated)

The legacy generic `AgentChannel` API. After the Telegram cutover (#273)
nothing starts these records.

- `ListChannels`, `GetChannel`, `GetChannelStatus`, `DeleteChannel` still work,
  so an operator can find and remove legacy rows.
- `CreateChannel`, `UpdateChannel`, `RestartChannel`, `PauseChannel`, and
  `ResumeChannel` return `Unimplemented`.
- `GetChannelStatus` reports `STATE_ERROR` with a detail explaining that the
  record does not run.

Discord is unsupported in this release. Use `TelegramChannelService` and
`TelegramDestinationService`.


### SessionService

Manages agent sessions (conversation state).

#### Session access

A session belongs to one workspace. Who may read, reply into, or delete it:

| Caller | Sessions |
|--------|----------|
| Global admin | Every session |
| Signed-in person | Their own (`user_id` is theirs); with `X-Workspace-ID`, only those in that workspace |
| Workspace owner or admin | Every session in the `X-Workspace-ID` workspace |
| Any workspace member | The workspace's automation sessions (`app_name` `automation:<name>`; legacy `cron:<job>` sessions stay readable), so a paused run can be read and resumed |
| Workspace API token | Every session in the token's workspace |

Without `X-Workspace-ID`, a non-admin reaches only their own sessions. A
session the caller may not see answers `not_found`, exactly like a missing
one. `CreateSession`, and `ReplySession` on a session that does not exist
yet, may start a session only for the caller's own `user_id` — or for any
`user_id` as a global admin, a workspace owner/admin, or an API token — and
otherwise answer `permission_denied`. An owner, admin or API token may name the
workspace's members and any ID that is no Butter user's (the users of an app
built on Butter), but not a Butter user from outside the workspace: the session
would show up among that user's own. `InvokeAgent` and `StreamAgent` follow the
same rules.

`ListSessions` (without `workspace_scoped`) applies the same rules: with
`X-Workspace-ID` it returns only that workspace's sessions, to a global admin
too, who gets those of all workspaces without the header. A member who
leaves `user_id` empty gets their own sessions, and one who names another
person gets `permission_denied`. With `workspace_scoped: true` a person
always gets their own sessions; admins and API tokens may name any
`user_id` or leave it empty for everyone.

`AgentService.GetAgentInvocation`, `CancelAgentInvocation` and
`ListAgentInvocations` apply the same rules to an invocation's own `app_name`,
`user_id` and workspace: an invocation carries a turn's input and output, so
it is reachable exactly when its session is. A denied invocation answers
`not_found` to Get and Cancel (so another member's AG-UI run cannot be
stopped through `CancelAgentInvocation`; the run keeps going), and List leaves
it out. This replaces the earlier rule that kept only the retired `web-chat`
invocations private.

`AgentService.StreamAgent` and `InvokeAgent` run a turn with the session's
whole history, so they follow the `ReplySession` rules for the session their
`app_name`, `user_id` and `session_id` address: a denied session answers
`not_found`, and starting one for someone else `permission_denied`. A
signed-in person who leaves `user_id` empty acts as themselves.

`UpdateSessionTitle`, `GenerateSessionTitle`, and `MarkSessionRead` act only
on the caller's own sessions (global admins excepted).

Each workspace has session IDs of its own: the same `app_name`, `user_id` and
`session_id` in another workspace are another session. A request means the one in
its workspace.

- **Without `X-Workspace-ID`**, `GetSession`, `DeleteSession`,
  `UpdateSessionTitle`, `GenerateSessionTitle` and `MarkSessionRead` find the
  session in whichever workspace it is. So does `ReplySession`, and the turn then
  runs in that workspace. A session outside of any workspace comes first.
  Otherwise, if several workspaces have one, they answer `failed_precondition`:
  set the header.
- **With the header**, a global admin's `GetSession` still finds a session that
  is elsewhere, if the workspace has none. Requests that change a session answer
  `not_found` instead, so deleting twice never reaches another workspace's
  session.
- A global admin's `StreamAgent` or `InvokeAgent` without the header uses only
  sessions outside of any workspace. Answer a paused automation run with
  `ReplySession`.

Within one workspace and `app_name`, a `session_id` belongs to the user who created
it. Creating a session, or starting a turn (`ReplySession`, `StreamAgent`,
`InvokeAgent`), under an ID another user already holds answers
`already_exists`; pick another ID or leave it empty to have one generated.
The one exception is a Telegram Destination session, which Butter names
itself and every member of the Destination shares.

#### CreateSession

```
POST /api/agents.v1.SessionService/CreateSession
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `app_name` | string | Channel/app name |
| `user_id` | string | User ID |
| `session_id` | string | Custom session ID (auto-generated if empty) |
| `state` | object | Initial session state |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `session` | SessionInfo | Created session |

#### GetSession

```
POST /api/agents.v1.SessionService/GetSession
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `app_name` | string | Channel/app name |
| `user_id` | string | User ID |
| `session_id` | string | Session ID |
| `num_recent_events` | int32 | Max recent events (0 = all) |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `session_detail` | SessionDetail | Session with events |

#### ListSessions

```
POST /api/agents.v1.SessionService/ListSessions
```

Sessions returned newest-first by `last_update_time`. Date filtering is applied server-side.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `app_name` | string | Channel/app name (optional filter; applies with and without `workspace_scoped`) |
| `user_id` | string | User ID (optional filter) |
| `start_time` | timestamp | Only sessions with last_update_time ≥ this |
| `end_time` | timestamp | Only sessions with last_update_time ≤ this |
| `page_size` | int32 | Page size (default 20) |
| `page_token` | string | Opaque base64 cursor returned by previous response |
| `workspace_scoped` | bool | Only sessions owned by the `X-Workspace-ID` workspace (the header is required); who sees whose sessions follows the rules above |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `sessions` | SessionInfo[] | Matching sessions |
| `next_page_token` | string | Empty if last page |
| `total` | int32 | Total matching sessions across pages |

#### DeleteSession

```
POST /api/agents.v1.SessionService/DeleteSession
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `app_name` | string | Channel/app name |
| `user_id` | string | User ID |
| `session_id` | string | Session ID |

**Response:** `{}`

Deleting an AG-UI thread (`app_name` `agui`) first stops its
[detached run](#stopping-a-run), on whichever Pod runs it; the run ends
`CANCELLED`. The delete then takes the thread's lease itself and deletes
under it, so no run starts or writes on the thread in between, and drops
the thread's run state and its run's [log](#attaching-to-a-run), so a reused
`threadId` never reads as running nor replays the deleted conversation. If
the lease does not come free within 10 seconds — for instance while a run
started without `forwardedProps.butterRun` holds the thread, which a Stop
does not reach — the delete fails with `unavailable` and deletes nothing;
retry it once that run has ended.

#### ReplySession

```
POST /api/agents.v1.SessionService/ReplySession
```

Sends a user message to an existing session and returns the agent response.
Requires `X-Workspace-ID`, the workspace of the agent; without it the answer is
`failed_precondition`, except for a global admin.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_id` | string | **Required.** Immutable Agent ID of the agent to invoke. Missing → `invalid_argument`; unknown → `not_found` (never falls back to the name) |
| `agent_name` | string | Ignored. Retained on the wire for backward compatibility only |
| `app_name` | string | Channel/app name |
| `user_id` | string | User ID |
| `session_id` | string | Session ID |
| `message` | string | User message text. Ignored when `parts` is set; max 1 MiB (same cap as `StreamAgent.message`) |
| `model_override` | string | Optional model alias, actual model name, or `group:<group_id>` (same validation and runtime semantics as `InvokeAgent`) |
| `parts` | `InputPart[]` | Multimodal input (text + inline images). Same semantics and validation as `StreamAgent.parts` (see the `InputPart` table in the StreamAgent section); violations return `invalid_argument` |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `response` | string | Agent's response text |

#### UpdateSessionTitle

```
POST /api/agents.v1.SessionService/UpdateSessionTitle
```

Sets a first-class title on a session. Non-admin callers may only update sessions
whose `user_id` matches their authenticated identity; admins may update any
session. Renaming does not change `last_update_time` or conversation ordering.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `app_name` | string | Required |
| `user_id` | string | Required |
| `session_id` | string | Required |
| `title` | string | Required. Trimmed and normalized to one line; must be non-blank and at most 100 Unicode code points. Duplicate titles are allowed |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `session` | SessionInfo | Updated session info with the new title |

**Errors:**

- `invalid_argument` — blank title, title over 100 code points, or missing required field
- `unauthenticated` — no authenticated user on context
- `permission_denied` — non-admin caller tried to update another user's session
- `not_found` — session does not exist
- `failed_precondition` — title store not yet initialized

#### GenerateSessionTitle

```
POST /api/agents.v1.SessionService/GenerateSessionTitle
```

Derives a best-effort title from the first conversation turn and persists it
only while no **effective** title exists (first-class `title`, legacy
`state["title"]`, or a title set concurrently via `UpdateSessionTitle`).
Duplicate calls return the existing title with `generated: false`.

Butter titles some sessions itself, with the same generation and without this
call: an async chat invocation's session after it succeeds, and an AG-UI
thread after a successful run (see the AG-UI [Sessions](#sessions) section).
Call this for any other session.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `app_name` | string | Required |
| `user_id` | string | Required |
| `session_id` | string | Required |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `session` | SessionInfo | Effective session info after the call |
| `generated` | bool | `true` when this call derived and persisted a new title; `false` when an effective title already existed or was set concurrently |

**Authorization:** Same self-only policy as `UpdateSessionTitle` — non-admin
callers may only generate titles for sessions whose `user_id` matches their
authenticated identity; admins may generate for any session.

**Errors:** `invalid_argument` (missing field), `unauthenticated`,
`permission_denied`, `not_found`, `failed_precondition` (session or title store
unavailable).

#### LLM session title generation

When the runtime wires a model resolver and workspace-scoped provider lister
(production default), title generation attempts a **direct LLM call** before
deterministic text truncation. Optional YAML `chat_title_model` (model alias)
selects a dedicated title model; when unset, the agent's configured
`config.model` is used instead. If the LLM path cannot run or fails, the
handler falls back to truncation with no further provider calls.

**Model selection** (server-side, not client-controlled):

1. Derive the agent from loaded session events — first non-`user` author,
   skipping tool-only events.
2. Resolve the agent's owning workspace from the runtime agent registry
   (`runner.Service`).
3. List `ModelProvider` records for that workspace only; resolve the model
   alias via the same rules as agent execution.
4. Prefer `chat_title_model` when configured; otherwise use the agent's
   configured `config.model`.
5. Missing agent, empty workspace, unresolved model, or a non-LLM agent type
   (Loop / Sequential / Parallel / Workflow) skips the LLM path and uses
   deterministic fallback with no provider call.

**LLM call:** One non-streaming request with fixed instructions (never executes
agents, tools, MCP, or workflow nodes). The prompt includes the first user
message and the first **final** assistant response — partial chunks and
intermediate text emitted alongside tool calls are skipped (input bounded;
output capped at 64 tokens
server-side, normalized to a single line of at most 30 Unicode code points in
the user's language). Timeout is 10 seconds. Errors, timeouts, or empty model
output fall back to deterministic truncation.

**Cost and data flow:**

| Aspect | Behavior |
|--------|----------|
| When billed | At most one extra provider API call per title attempt: a `GenerateSessionTitle` call, or the server's own attempt after a successful async chat invocation or AG-UI run (only when the LLM path runs and the session still has no effective title) |
| What is sent | Truncated first user + assistant text and fixed title instructions — not the full session history |
| Workspace scope | Provider credentials and alias resolution use the **agent's workspace**, which is the session's unless the session is outside of any workspace |
| Side effects | Does **not** append session events, record an `Invocation`, mutate ADK memory, or change `last_update_time`; only CAS-writes `adk_sessions.title` when empty |
| Observability | Structured logs: `session_id`, `workspace_id`, `model_ref`, `outcome`, `fallback_reason`, `elapsed_ms`. The call is outside the normal agent invocation path and is not listed in `ListAgentInvocations` |
| Tracing | May appear in Langfuse as a direct model call when Langfuse is configured; it does not create a dashboard-visible invocation row |

Manual titles always win: `UpdateSessionTitle` and concurrent CAS updates prevent
auto-generation from overwriting user-chosen names.

#### SessionInfo Object

| Field | Type | Description |
|-------|------|-------------|
| `session_id` | string | Session identifier |
| `app_name` | string | Channel/app name |
| `user_id` | string | User ID |
| `state` | object | Session state data |
| `last_update_time` | timestamp | Last update time |
| `turn_count` | int32 | Number of recorded events (populated by `GetSession`) |
| `title` | string | First-class session title. Effective-title precedence: this field, then legacy `state["title"]`, then agent name (frontend), then shortened session ID (frontend). New writes never update the legacy state key |

#### SessionDetail Object

| Field | Type | Description |
|-------|------|-------------|
| `session` | SessionInfo | Session info |
| `events` | SessionEvent[] | Session events |
| `duration` | duration | Wallclock between first and last event |

#### SessionEvent Object

| Field | Type | Description |
|-------|------|-------------|
| `event_id` | string | Unique event ID |
| `invocation_id` | string | Invocation identifier |
| `author` | string | Event author/role |
| `branch` | string | Branch identifier |
| `content_json` | string | Content as JSON (genai.Content) |
| `timestamp` | timestamp | Event timestamp |
| `trace_id` | string | OTel trace id derived from `invocation_id` (32 hex chars); empty when the event has no invocation |
| `trace_url` | string | `<langfuse_host>/trace/<trace_id>` when Langfuse is configured |

---

### AutomationService

A step that invokes an agent needs a place among the workspace's
[runs at the same time](#quotas). When all are taken it waits for up to 10 minutes, and
the run stays `RUNNING`; if there is still none, it ends as `FAILED` and says so in
`error`. When the runs of 24 hours are used up it fails at once. Neither is retried under
`policy.retry`, and both are delivered according to `notify_on`. Waiting counts for no
`policy.timeout`. `attempt_count` of a step run has only the attempts that ran.
`RunAutomationNow` answers `resource_exhausted` with the detail, and creates no run, when
the runs of 24 hours are used up and the first step invokes an agent. It accepts every
other run; what a limit refuses later is in the run's record.

Manages workspace-scoped automation workflows and is the **only** scheduled-job
API (the former `CronJobService` and its `CronJob` / `CronExecution` messages
were removed; there is no migration, dual-write or compatibility RPC — old
`cron_jobs` / `cron_executions` collections are simply no longer read). An
automation has one trigger, optional conditions, ordered steps, an execution
policy and an optional result delivery. A scheduled job is a `SCHEDULE` trigger
plus one `INVOKE_AGENT` step. Manual and schedule triggers execute in the
current implementation; webhook/channel/daemon trigger shapes are reserved for
follow-up event routing.

Web, Flutter, the built-in system agent and the Butter MCP server all write
through the same `AutomationService` code path, so they share workspace
authorization, validation (cron expression and timezone are checked on save),
the definition `version` and the run history.

#### ListAutomations

```
POST /api/agents.v1.AutomationService/ListAutomations
```

**Request:** `{}`

**Response:** `{ "automations": Automation[] }`

#### GetAutomation

```
POST /api/agents.v1.AutomationService/GetAutomation
```

**Request:** `{ "name": "<automation-name>" }`

**Response:** `{ "automation": Automation }`

#### CreateAutomation / UpdateAutomation

```
POST /api/agents.v1.AutomationService/CreateAutomation
POST /api/agents.v1.AutomationService/UpdateAutomation
```

**Create request:** `{ "automation": Automation }`

**Update request:**

| Field | Type | Description |
|-------|------|-------------|
| `automation` | Automation | `name` selects the target. Fields outside `update_mask` are ignored |
| `expected_version` | string | Optional. The stored `version` the edit was based on. When it no longer matches, the call fails with `ABORTED` and nothing is written. When empty, `automation.version` is used if set; with neither, the patch is merged onto the freshest stored definition (retried on a concurrent write) |
| `update_mask` | FieldMask | Top-level fields to apply: `enabled`, `trigger`, `conditions`, `steps`, `policy`, `delivery`, `notify_on`, `metadata`. Every other stored field is preserved. Empty replaces the whole definition |

**Response:** `{ "automation": Automation }` (carries the new `version`).

The merge and version check happen in the service and again in the atomic
storage update (compare-and-swap on `version`), so a concurrent edit from any
Pod, client or MCP call can never be silently overwritten.

Schedule-triggered automations are persisted first; the leader Pod's scheduler
then reconciles its cron entries from the persisted definitions (on a short
interval and on each lease tick), so a change made on any Pod takes effect on
the leader, including after a leadership takeover. A scheduled tick runs once
across Pods (a Redis claim keyed by the tick). Disabled automations are
persisted but not scheduled.

**Step templating:** step inputs may embed `{{ selector }}` placeholders,
resolved at execution time against the same roots conditions read — `payload`
(the trigger payload), `context` (automation name, workspace, trigger type),
and `steps.<name>` (the parsed output of every earlier step; an invoke_agent
step exposes `steps.<name>.response`). Templated fields: `invoke_agent.input`,
`call_webhook.url` / `payload_json` / header values, `send_notify_group.title`
/ `message`. Inside `payload_json`, use the
`{{ selector | json }}` filter so string values stay valid JSON. A placeholder
whose selector resolves to nothing fails the step explicitly.

**Example:**

```json
{
  "automation": {
    "name": "daily-summary-workflow",
    "enabled": true,
    "trigger": {
      "type": "AUTOMATION_TRIGGER_TYPE_SCHEDULE",
      "schedule": {
        "schedule": "0 9 * * *",
        "timezone": "Asia/Shanghai"
      }
    },
    "steps": [
      {
        "name": "summarize",
        "type": "AUTOMATION_STEP_TYPE_INVOKE_AGENT",
        "invoke_agent": {
          "agent_id": "assistant",
          "input": "Generate today's workspace summary."
        }
      },
      {
        "name": "notify",
        "type": "AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP",
        "send_notify_group": {
          "notify_group_name": "ops",
          "title": "Daily summary",
          "message": "The daily summary automation completed."
        }
      }
    ],
    "policy": {
      "timeout": "300s",
      "retry": { "max_attempts": 1, "backoff": "5s" },
      "concurrency": "AUTOMATION_CONCURRENCY_POLICY_SKIP",
      "max_output_bytes": 4096
    }
  }
}
```

#### DeleteAutomation

```
POST /api/agents.v1.AutomationService/DeleteAutomation
```

**Request:** `{ "name": "<automation-name>" }`

**Response:** `{ "automation": Automation }`

#### RunAutomationNow

```
POST /api/agents.v1.AutomationService/RunAutomationNow
```

Accepts a manual run of an enabled automation and executes it **in the
background**: the response carries the accepted run in `RUNNING` state, and
clients follow progress through `GetAutomationRun` / `ListAutomationStepRuns`
until the run reaches a terminal status (or `WAITING_INPUT`). Disconnecting
after acceptance does not cancel the run. Conditions are evaluated before
steps; failed conditions produce a skipped run and no step runs. A run that
would begin with an agent is refused when the workspace has none of its
[runs in 24 hours](#quotas) left.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Automation name |
| `trigger_payload_json` | string | Optional JSON payload stored as a truncated preview, readable by conditions and step templates |

**Response:** `{ "run": AutomationRun }` — the accepted `RUNNING` record.

#### ListAutomationRuns

```
POST /api/agents.v1.AutomationService/ListAutomationRuns
```

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `automation_name` | string | Filter by automation name (empty = all) |
| `page_size` | int32 | Max records per page |
| `page_token` | string | Pagination token from previous response |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `runs` | AutomationRun[] | Run records (newest first) |
| `next_page_token` | string | Token for next page |

#### GetAutomationRun

```
POST /api/agents.v1.AutomationService/GetAutomationRun
```

**Request:** `{ "id": "<run-id>" }`

**Response:** `{ "run": AutomationRun }`

#### ListAutomationStepRuns

```
POST /api/agents.v1.AutomationService/ListAutomationStepRuns
```

**Request:** `{ "run_id": "<run-id>" }`

**Response:** `{ "step_runs": AutomationStepRun[] }` ordered by step order.

#### Automation Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Unique automation name within a workspace |
| `enabled` | bool | Disabled automations are persisted but not scheduled or manually runnable |
| `trigger` | AutomationTrigger | Manual, schedule, or reserved event trigger configuration |
| `conditions` | AutomationCondition[] | All conditions must pass before steps execute |
| `steps` | AutomationStep[] | Ordered linear workflow steps |
| `policy` | AutomationPolicy | Run-level timeout/retry/concurrency/output policy |
| `delivery` | AutomationDelivery | Where a finished run's result goes: `LOG`, `WEBHOOK` (`webhook_url`), `NOTIFY_GROUP` (`notify_group_name`) or `TELEGRAM_DESTINATION` (`telegram_destination_id`; the Destination owns chat, Forum Topic and credential) |
| `notify_on` | enum | `ALWAYS`, `FAILURE`, `SUCCESS`; unset uses the server default |
| `metadata` | map\<string,string\> | Custom metadata |
| `version` | string | Output-only optimistic-lock token, changed by every write; send it back as `expected_version` |
| `created_at` / `updated_at` | timestamp | Server-managed timestamps |
| `workspace_id` | string | Owning workspace |

#### AutomationTrigger Object

| Field | Type | Description |
|-------|------|-------------|
| `type` | enum | `MANUAL`, `SCHEDULE`, plus reserved `WEBHOOK`, `CHANNEL_EVENT`, `DAEMON_EVENT` |
| `schedule.schedule` | string | Cron expression or predefined schedule for schedule triggers |
| `schedule.timezone` | string | IANA timezone; defaults to UTC |
| `webhook.token` | string | Reserved stable token for webhook routing |
| `event.event_type` | string | Reserved event kind such as `daemon.task.failed` |
| `event.filters` | map\<string,string\> | Reserved event filters |

#### AutomationCondition Object

| Field | Type | Description |
|-------|------|-------------|
| `selector` | string | Dot selector such as `payload.kind` |
| `operator` | enum | `EQUALS`, `NOT_EQUALS`, `CONTAINS`, `REGEX_MATCH`, `EXISTS`, `NOT_EXISTS` |
| `value` | string | Comparison value when required by the operator |

#### AutomationStep Object

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Stable step name recorded in step-run history |
| `type` | enum | `INVOKE_AGENT`, `CALL_WEBHOOK`, `SEND_NOTIFY_GROUP` |
| `invoke_agent` | object | `agent_id` (**required**), `input`, optional `model_override` (alias, actual model name, or `group:<group_id>`, validated on automation write). `agent_id` is validated against the workspace on write and the resolved runtime name is stamped into `agent_name` for display; legacy `agent_name` is not accepted as an input, and an unknown `agent_id` fails validation |
| `call_webhook` | object | `url`, `method`, `payload_json`, `headers` |
| `send_notify_group` | object | `notify_group_name`, `title`, `message` |
| `policy` | AutomationPolicy | Optional step-level overrides |

#### AutomationPolicy Object

| Field | Type | Description |
|-------|------|-------------|
| `timeout` | duration | Run/step timeout; 0 uses server default behavior |
| `retry.max_attempts` | int32 | Retries after the initial attempt |
| `retry.backoff` | duration | Backoff between attempts |
| `concurrency` | enum | `SKIP`, `QUEUE`, `REPLACE`, `ALLOW`; `SKIP` preserves non-overlap defaults |
| `max_output_bytes` | int32 | Stored output preview cap; 0 uses server default |

#### AutomationRun Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique run ID |
| `automation_name` | string | Automation that ran |
| `trigger_type` | enum | Trigger that started the run |
| `status` | enum | `RUNNING`, `SUCCEEDED`, `FAILED`, `SKIPPED`, `CANCELLED`, `WAITING_INPUT` |
| `trigger_payload_json` | string | Truncated trigger payload preview |
| `error` | string | Failure reason |
| `started_at` / `finished_at` | timestamp | Run timing |
| `duration_ms` | int64 | Wallclock duration |
| `session_app_name` / `session_user_id` / `session_id` | string | Set when `WAITING_INPUT`: `ReplySession` coordinates of the paused workflow |
| `agent_id` | string | Set when `WAITING_INPUT`: immutable Agent ID of the paused agent — the agent a reply must address |
| `agent_name` | string | Display-only runtime name of the paused agent; historical records may carry only this |
| `workspace_id` | string | Owning workspace |

#### AutomationStepRun Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique step-run ID |
| `run_id` | string | Parent automation run |
| `automation_name` | string | Automation that owns the step |
| `step_name` | string | Step name from the definition |
| `step_type` | enum | Action type |
| `status` | enum | `RUNNING`, `SUCCEEDED`, `FAILED`, `SKIPPED`, `CANCELLED` |
| `attempt_count` | int32 | Attempts used for this step |
| `input_json` / `output_json` | string | Stored input/output previews |
| `error` | string | Failure reason |
| `invocation_id` | string | Agent invocation ID when the step invoked an agent |
| `started_at` / `finished_at` | timestamp | Step timing |
| `duration_ms` | int64 | Wallclock duration |
| `order` | int32 | Step order in the workflow |
| `truncated` | bool | Whether output was truncated by policy |
| `workspace_id` | string | Owning workspace |

---

### DashboardService

Read-only aggregated metrics for the operator dashboard.

#### GetOverview

```
POST /api/agents.v1.DashboardService/GetOverview
```

**Request:** `{ "environment": "production"? }` (echoed back, not yet filtered on)

**Response:** `{ "counts": OverviewCounts, "health": HealthSummary, "latest_daemon_handshake": DaemonHandshake }`

| OverviewCounts | Type | Description |
|-------|------|-------------|
| `active_agents` | int32 |  |
| `mcp_servers` | int32 |  |
| `connected_daemons` | int32 |  |
| `remote_agents` | int32 |  |
| `channels` | int32 |  |
| `automations` | int32 | Automation definitions (replaces the removed `cron_jobs`) |
| `active_sessions` | int32 | Stored sessions of all workspaces |

| HealthSummary | Type | Description |
|-------|------|-------------|
| `mongodb` | ComponentHealth | Real ping of the database (PostgreSQL) with latency. The field keeps its old name for compatibility |
| `redis` | ComponentHealth | Real Redis ping |
| `runner` | ComponentHealth | Runner readiness |

| ComponentHealth | Type | Description |
|-------|------|-------------|
| `status` | enum | `STATUS_HEALTHY`, `STATUS_DEGRADED`, `STATUS_DOWN`, `STATUS_UNSPECIFIED` |
| `detail` | string | Db name or error message |
| `checked_at` | timestamp |  |
| `latency_ms` | int64 | Probe latency |

| DaemonHandshake | Type | Description |
|-------|------|-------------|
| `daemon_runtime_id` | string |  |
| `name` | string |  |
| `acp_runtimes` | string[] | Supported ACP runtimes |
| `connected_at` | timestamp |  |
| `os` | string | e.g. `linux-amd64` |

#### GetActivityFeed

```
POST /api/agents.v1.DashboardService/GetActivityFeed
```

Recent invocations rendered as a feed.

**Request:** `{ "limit": 20?, "page_token": ""? }` (limit capped at 200, defaults to 20)

**Response:** `{ "events": ActivityEvent[], "next_page_token": string }`

| ActivityEvent | Type | Description |
|-------|------|-------------|
| `id` | string | Invocation id |
| `kind` | string | `invocation` / `execution_completed` / `error` |
| `actor` | string | Agent name |
| `message` | string | Input or error message |
| `timestamp` | timestamp | finished_at or started_at |

#### GetAutomationRunTimeseries

```
POST /api/agents.v1.DashboardService/GetAutomationRunTimeseries
```

Aggregates automation runs into time buckets for the Overview chart.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `range` | enum | `RANGE_1D` (1-hour buckets, default), `RANGE_7D` (1-day), `RANGE_30D` (1-day) |
| `automation_name` | string | Optional filter |

**Response:** `{ "buckets": AutomationRunBucket[] }` — oldest first.

| AutomationRunBucket | Type | Description |
|-------|------|-------------|
| `start` | timestamp | Bucket start (aligned to bucket size) |
| `success` | int32 |  |
| `error` | int32 |  |

#### GetActivityMetrics

```
POST /api/agents.v1.DashboardService/GetActivityMetrics
```

Run-volume counts over a rolling window, for the Overview "Activity" metric
cards. Aggregates across all workspaces (admin-only, like the rest of
`DashboardService`).

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `range` | enum | `RANGE_1D`, `RANGE_7D` (default when unspecified), `RANGE_30D` |

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `agent_runs` | int32 | Agent invocations started within the window |
| `agent_runs_failed` | int32 | Subset of `agent_runs` that ended in failure |
| `automation_runs` | int32 | Automation runs started within the window |
| `automation_runs_failed` | int32 | Subset of `automation_runs` that ended in error |
| `window_start` | timestamp | Half-open window start (inclusive) |
| `window_end` | timestamp | Half-open window end (exclusive) |

---

### DaemonService

Workspace-scoped daemon runtime configuration, token issuance, and control over
connected daemons. A daemon must have a stored `DaemonRuntime` in the active
workspace before a runtime token can be issued or a worker connection can be
accepted.

> `DaemonConnectorService` in `proto/agents/v1/daemon.proto` is the daemon worker's bidirectional streaming API (`Connect`) used for task dispatch and progress updates. It is mounted under the same `/api` ConnectRPC prefix as the dashboard APIs, and the local server exposes it on the dedicated `:8081` h2c listener. It authenticates daemon runtime tokens itself and is intended for `cmd/butter-daemon`, not dashboard / ops CRUD clients.

#### ListDaemonRuntimes

```
POST /api/agents.v1.DaemonService/ListDaemonRuntimes
```

**Response:** `{ "runtimes": DaemonRuntime[] }`

#### GetDaemonRuntime

```
POST /api/agents.v1.DaemonService/GetDaemonRuntime
```

**Request:** `{ "id": "<daemon-runtime-id>" }`

**Response:** `{ "runtime": DaemonRuntime }`

#### CreateDaemonRuntime / UpdateDaemonRuntime

```
POST /api/agents.v1.DaemonService/CreateDaemonRuntime
POST /api/agents.v1.DaemonService/UpdateDaemonRuntime
```

**Request:** `{ "runtime": DaemonRuntime }`

`id` and `name` are required. The server writes `workspace_id`, `created_at`,
and `created_by`.

#### DeleteDaemonRuntime

```
POST /api/agents.v1.DaemonService/DeleteDaemonRuntime
```

**Request:** `{ "id": "<daemon-runtime-id>" }`

#### CreateDaemonRuntimeToken

```
POST /api/agents.v1.DaemonService/CreateDaemonRuntimeToken
```

Issues a daemon runtime token for an existing runtime in the active workspace.
The returned secret should be passed to `cmd/butter-daemon --token`; the server
uses it to derive the authoritative workspace and daemon runtime id.

**Request:** `{ "daemon_runtime_id": "<id>", "name": "<label>"?, "ttl": "720h"? }`

**Response:** `{ "token": APIToken, "secret": "bt_<...>" }`

| DaemonRuntime | Type | Description |
|-------|------|-------------|
| `id` | string | Workspace-local runtime id |
| `name` | string | Display name |
| `description` | string |  |
| `labels` | map\<string,string\> | Operator metadata |
| `created_at` | timestamp |  |
| `created_by` | string | User id that created the config |
| `workspace_id` | string | Owning workspace |

#### ListDaemons

```
POST /api/agents.v1.DaemonService/ListDaemons
```

**Response:** `{ "daemons": DaemonStatus[] }`

#### GetDaemon

```
POST /api/agents.v1.DaemonService/GetDaemon
```

**Request:** `{ "daemon_runtime_id": "<id>" }`

**Response:** `{ "daemon": DaemonStatus }`

| DaemonStatus | Type | Description |
|-------|------|-------------|
| `daemon_runtime_id` | string |  |
| `name` | string |  |
| `acp_runtimes` | string[] | Supported ACP runtimes |
| `labels` | map\<string,string\> |  |
| `state` | enum | `STATE_ONLINE`, `STATE_IDLE`, `STATE_OFFLINE` |
| `connected_at` | timestamp |  |
| `uptime` | duration |  |
| `active_tasks` | int32 |  |
| `version` | string | Reported at handshake |
| `os` | string | e.g. `linux-amd64` |
| `executors` | string[] | Informational executor names |
| `remote_addr` | string | Peer address captured by the server |
| `workspace_id` | string | Owning workspace |

#### CancelDaemonTask

```
POST /api/agents.v1.DaemonService/CancelDaemonTask
```

Cancels a task on any connected daemon (or the supplied `daemon_runtime_id`). Returns `not_found` if no online daemon is tracking the task.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `task_id` | string | Required |
| `daemon_runtime_id` | string | Optional hint |

**Response:** `{ "daemon_runtime_id": "<id>" }` (the runtime that received the cancel)

#### ListDaemonTasks

```
POST /api/agents.v1.DaemonService/ListDaemonTasks
```

Tasks currently in flight across connected daemons.

**Request:** `{ "daemon_runtime_id": "<id>"? }`

**Response:** `{ "tasks": DaemonTaskInFlight[] }`

| DaemonTaskInFlight | Type | Description |
|-------|------|-------------|
| `task_id` | string |  |
| `daemon_runtime_id` | string |  |
| `daemon_name` | string |  |
| `acp_runtime` | string | ACP runtime used to dispatch the task |
| `started_at` | timestamp | When the task was dispatched |
| `elapsed` | duration | Wallclock since dispatch |
| `current_step` | string | Latest progress label reported by the daemon |
| `progress` | int32 | 0–100; 0 when unknown |
| `agent_id` | string | Immutable Agent ID of the agent that triggered the dispatch, when known |
| `agent_name` | string | Legacy name of the agent that triggered the dispatch |
| `workspace_id` | string | Owning workspace |

#### GetBridgeDiagnostics

```
POST /api/agents.v1.DaemonService/GetBridgeDiagnostics
```

Process-level diagnostics for the daemon bridge.

**Request:** `{ "window": "1h"? }` (reserved; currently ignored — server returns a rolling in-memory sample window)

**Response:** `{ "diagnostics": BridgeDiagnostics }`

| BridgeDiagnostics | Type | Description |
|-------|------|-------------|
| `cpu_percent` | double | Avg CPU% since process start (from `runtime/metrics`) |
| `memory_used_bytes` | int64 | `MemStats.Sys` |
| `memory_limit_bytes` | int64 | 0 unless cgroup probe is added |
| `goroutines` | int32 | `runtime.NumGoroutine()` |
| `checked_at` | timestamp |  |
| `latency` | LatencyPoint[] | Rolling 60-sample ring buffer (oldest first) |

| LatencyPoint | Type | Description |
|-------|------|-------------|
| `timestamp` | timestamp |  |
| `latency_ms` | int64 |  |

---

### DaemonConnectorService

Daemon client connection protocol. This is a bidirectional ConnectRPC streaming
service under `/api`; local cleartext workers should use
`http://localhost:8081/api`, while production workers can use an HTTPS/HTTP2
base URL such as `https://butter.example.com/api`.

Reverse proxies in front of this path must allow long-lived streaming requests:
disable request/response buffering for `/api/agents.v1.DaemonConnectorService/`
and set read/send timeouts high enough for an idle daemon connection.

#### Connect

```
POST /api/agents.v1.DaemonConnectorService/Connect
```

Establishes a long-lived stream. The daemon sends a `register` message first, then sends `task_update` messages. The server sends task assignments and cancellation requests on the response stream.

The client must include `authorization: Bearer <daemon-runtime-token>`. The server validates the hashed token before accepting the registration: the token must be `API_TOKEN_KIND_DAEMON`, carry `daemon:connect`, belong to a workspace, and reference an existing `DaemonRuntime`. The token's workspace and `daemon_runtime_id` are authoritative; if the daemon self-reports a different `workspace_id` or runtime id, the server overwrites/rejects accordingly. If the daemon does not report `acp_runtimes`, the server defaults it to `opencode` and `codex`.

**Client stream (`ConnectRequest`):**

| Field | Type | Description |
|-------|------|-------------|
| `register` | DaemonInfo | First message only; registers daemon runtime id, name, acp runtimes, labels, version, OS, executor names, and optional workspace id |
| `task_update` | DaemonTaskUpdate | Subsequent task lifecycle, output, error, current step, and progress updates |

**Server stream (`ConnectResponse`):**

| Field | Type | Description |
|-------|------|-------------|
| `task` | DaemonTask | Task assignment, including agent name, input, session/user ids, metadata, daemon runtime id, acp runtime, and work dir |
| `cancel` | CancelTask | Cancellation request by `task_id` |

The same service also exposes unary connector methods for clients that use the
long-poll transport instead of `Connect`:

| RPC | Path | Notes |
|-----|------|-------|
| `Register` | `POST /api/agents.v1.DaemonConnectorService/Register` | Registers a daemon runtime |
| `Poll` | `POST /api/agents.v1.DaemonConnectorService/Poll` | Waits for queued task/cancel messages |
| `ReportTaskUpdate` | `POST /api/agents.v1.DaemonConnectorService/ReportTaskUpdate` | Reports task progress or completion |
| `Unregister` | `POST /api/agents.v1.DaemonConnectorService/Unregister` | Marks a runtime offline |

---

### WorkspaceService

Manages workspaces and their memberships. No `X-Workspace-ID` header required — the service is the workspace selector itself.

#### ListWorkspaces

```
POST /api/agents.v1.WorkspaceService/ListWorkspaces
```

Returns the workspaces the caller can access. Global `admin` users get every workspace; other users only see their memberships.

**Request:** `{}`

**Response:** `{ "workspaces": Workspace[] }`

#### GetWorkspace

```
POST /api/agents.v1.WorkspaceService/GetWorkspace
```

**Request:** `{ "id": "<workspace-id>" }`

**Response:** `{ "workspace": Workspace }`

#### CreateWorkspace

```
POST /api/agents.v1.WorkspaceService/CreateWorkspace
```

Creates a new workspace; the caller is added as the initial `owner`. Only signed-in
users and global admins can call it: with an API token it answers `permission_denied`.
A user who has created as many as allowed gets `resource_exhausted` with a
[`QuotaExceeded`](#quotas) detail. Global admins are not limited.

**Request:**

| Field | Type | Description |
|-------|------|-------------|
| `workspace.name` | string | Required display name |
| `workspace.slug` | string | Required URL-safe slug (must be unique) |
| `workspace.description` | string | Optional |

**Response:** `{ "workspace": Workspace }` — `id`, `created_at`, `updated_at` filled by server.

#### UpdateWorkspace

```
POST /api/agents.v1.WorkspaceService/UpdateWorkspace
```

Updates workspace metadata. The workspace is matched by `workspace.id`.

**Request:** `{ "workspace": Workspace }`

**Response:** `{ "workspace": Workspace }`

#### DeleteWorkspace

```
POST /api/agents.v1.WorkspaceService/DeleteWorkspace
```

Permanently deletes a workspace with everything in it: members, agents,
sessions and their messages, skills, files, automations and their runs,
channels, connections with their credentials, model providers, invocations, API and
daemon tokens, and MCP Gateway keys and their log, including what of it is in S3. Only an owner or a global
admin may. There is no way back.

The workspace and its tokens are gone when the RPC returns, and usually all its
data: it waits up to 30 seconds for that. On PostgreSQL the cleanup, which runs
every minute, goes on where this ends, and for a day also deletes what a turn
that still ran has written since. Linear access tokens are revoked.

What is kept elsewhere stays: memories on a mem0 server, agent content in a Git
repository, data on a ButterBox, webhooks registered at other services, and
uploaded avatars.

**Request:** `{ "id": "<workspace-id>" }`

**Response:** `{}`

#### ListWorkspaceMembers

```
POST /api/agents.v1.WorkspaceService/ListWorkspaceMembers
```

Any member may call it.

**Request:** `{ "workspace_id": "<workspace-id>" }`

**Response:** `{ "members": WorkspaceMember[] }`, with `username`,
`display_name` and `avatar_url` filled in.

#### AddWorkspaceMember / UpdateWorkspaceMember / RemoveWorkspaceMember

```
POST /api/agents.v1.WorkspaceService/AddWorkspaceMember
POST /api/agents.v1.WorkspaceService/UpdateWorkspaceMember
POST /api/agents.v1.WorkspaceService/RemoveWorkspaceMember
```

Only an `owner` of the workspace or a global admin may call these.

**Add / Update request:**

| Field | Type | Description |
|-------|------|-------------|
| `workspace_id` | string | Required |
| `user_id` | string | Required; Add takes `username` instead |
| `username` | string | Add only: the exact username, for an owner, who cannot call `ListUsers`. Not together with `user_id` |
| `role` | string | `owner` / `admin` / `member`; Add defaults to `member`, Update requires non-empty |

Add answers `not_found` for an unknown `username` and `already_exists` for
someone who is a member already.

**Remove request:** `{ "workspace_id": "...", "user_id": "..." }`

**Response:** `{ "member": WorkspaceMember }` for Add/Update; `{}` for Remove.

#### Workspace Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Server-assigned UUID |
| `name` | string | Display name |
| `slug` | string | URL-safe unique identifier |
| `description` | string | Free-form |
| `created_at` | timestamp |  |
| `updated_at` | timestamp |  |

#### WorkspaceMember Object

| Field | Type | Description |
|-------|------|-------------|
| `workspace_id` | string |  |
| `user_id` | string |  |
| `role` | string | `owner` / `admin` / `member` |
| `created_at` | timestamp |  |
| `username` | string | Output only, set by `ListWorkspaceMembers`; empty when the account no longer exists |
| `display_name` | string | As `username` |
| `avatar_url` | string | As `username` |

---

### APITokenService

Manages API bearer tokens. The plaintext secret is only returned at create time; subsequent reads expose the prefix only. Each token is scoped to one workspace (taken from `X-Workspace-ID` at create time); authentication automatically scopes the request to that workspace. A token is not tied to the person who made it and acts for the whole workspace — general API tokens reach every session there ([Session access](#session-access)) — so `CreateAPIToken` and `RevokeAPIToken` require a workspace owner or admin (or a global admin) and answer `permission_denied` to members; any member may list tokens. A request authenticated by a token cannot mint or revoke tokens.

#### ListAPITokens

```
POST /api/agents.v1.APITokenService/ListAPITokens
```

**Response:** `{ "tokens": APIToken[] }`

#### CreateAPIToken

```
POST /api/agents.v1.APITokenService/CreateAPIToken
```

Creates a new token of the form `bt_<48 hex chars>`. The hash is stored; the secret is returned **once**.

**Request:** `{ "name": "<label>" }`. A signed-in workspace owner or global
admin can also set `"mcp_automation_editor": true`, `"mcp_agent_editor": true` or
both to issue a token that works only at the
[Workspace MCP endpoint](#workspace-mcp-endpoint) and may edit automations or agents
there. An older server ignores an option it does not know, so check the `scopes` of
the returned token.

**Response:**

| Field | Type | Description |
|-------|------|-------------|
| `token` | APIToken | Persisted token metadata (no secret) |
| `secret` | string | Plaintext secret. **Only returned at create time.** |

#### RevokeAPIToken

```
POST /api/agents.v1.APITokenService/RevokeAPIToken
```

**Request:** `{ "id": "<token-id>" }`

**Response:** `{ "token": APIToken }` — `revoked: true`.

#### APIToken Object

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Server-assigned identifier |
| `name` | string | Label |
| `prefix` | string | First 12 chars of the secret, for display only |
| `workspace_id` | string | Workspace the token authenticates into |
| `kind` | enum | `API_TOKEN_KIND_USER` or `API_TOKEN_KIND_DAEMON` |
| `scopes` | string[] | `api:*` for general API tokens, `mcp:automations:write` and/or `mcp:agents:write` for Workspace MCP editor tokens, or `daemon:connect` for daemon credentials |
| `expires_at` | timestamp | Optional expiry; empty means no expiry |
| `daemon_runtime_id` | string | Set for daemon runtime tokens |
| `created_at` | timestamp |  |
| `last_used_at` | timestamp | Updated async after successful auth |
| `revoked` | bool | Revoked tokens cannot authenticate |

---

### ButterBoxService

Workspace-registered [ButterBoxes](https://github.com/orvice/butter-box) — agent VMs whose PiService hosts pi coding-agent sessions (ADR-0011) and whose CursorService hosts Cursor agent sessions (ADR-0012). `DeleteButterBox` is refused while any PI or CURSOR agent (including tombstones) references the box. Requires `X-Workspace-ID`. The access token is write-only: it is encrypted at rest and never read back; `credential_set` / `credential_updated_at` report whether and when one was stored.

| RPC | Path | Notes |
| --- | --- | --- |
| `ListButterBoxes` | `POST /api/agents.v1.ButterBoxService/ListButterBoxes` | `{ "butter_boxes": ButterBox[] }`, sorted by name |
| `GetButterBox` | `POST /api/agents.v1.ButterBoxService/GetButterBox` | `{ "id": "..." }` |
| `CreateButterBox` | `POST /api/agents.v1.ButterBoxService/CreateButterBox` | `{ "name", "base_url", "enabled", "token"? }`; `id` server-assigned; name unique per workspace; `base_url` must be absolute http(s) |
| `UpdateButterBox` | `POST /api/agents.v1.ButterBoxService/UpdateButterBox` | Replaces name/base_url/enabled; never touches the stored token |
| `DeleteButterBox` | `POST /api/agents.v1.ButterBoxService/DeleteButterBox` | |
| `SetButterBoxToken` | `POST /api/agents.v1.ButterBoxService/SetButterBoxToken` | Sets/rotates the token; empty `token` clears it |
| `GetButterBoxStatus` | `POST /api/agents.v1.ButterBoxService/GetButterBoxStatus` | Probes the box: `{ "reachable", "active_sessions", "error" }`; unreachability is data, not an RPC error |
| `ListButterBoxModels` | `POST /api/agents.v1.ButterBoxService/ListButterBoxModels` | The box's pi model catalog; `Unavailable` when the box cannot answer |
| `ListButterBoxCursorModels` | `POST /api/agents.v1.ButterBoxService/ListButterBoxCursorModels` | The box's Cursor model catalog `{ "models": [{ "id", "name" }] }` (feeds `config.cursor.model`); `FailedPrecondition` when the box token or the box's `CURSOR_API_KEY` is rejected or the box has no CursorService, `Unavailable` when the box cannot answer |

### GitHostService

Platform-level allowlist of Git hosts that workspaces may bind repositories from (GitHub.com, GitHub Enterprise, GitLab.com, self-hosted GitLab). No `X-Workspace-ID` required. Reads are open to any authenticated user; mutations require the global `admin` role — workspace input can never introduce an arbitrary API base URL.

| RPC | Path | Notes |
|-----|------|-------|
| `ListGitHosts` | `POST /api/agents.v1.GitHostService/ListGitHosts` | `{ "hosts": GitHost[] }`, sorted by name |
| `GetGitHost` | `POST /api/agents.v1.GitHostService/GetGitHost` | `{ "id": "..." }` |
| `CreateGitHost` | `POST /api/agents.v1.GitHostService/CreateGitHost` | Admin only; `id` is server-assigned |
| `UpdateGitHost` | `POST /api/agents.v1.GitHostService/UpdateGitHost` | Admin only |
| `DeleteGitHost` | `POST /api/agents.v1.GitHostService/DeleteGitHost` | Admin only |

`GitHost` fields:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Server-assigned UUID |
| `name` | string | Display name, e.g. `"GitHub.com"` |
| `kind` | enum | `GIT_HOST_KIND_GITHUB` or `GIT_HOST_KIND_GITLAB` |
| `api_base_url` | string | Full API root, e.g. `https://api.github.com`, `https://ghe.example.com/api/v3`, `https://gitlab.com/api/v4` |
| `web_base_url` | string | Optional web UI base for dashboard links |

---

### WorkspaceRepoBindingService

Manages the current workspace's repository binding (zero or one per workspace). Requires `X-Workspace-ID`. `GetWorkspaceRepoBinding` is available to every workspace member; the mutating RPCs require the workspace `owner` or `admin` role (global admins bypass, audited). The PAT is write-only: it is encrypted at rest (`git.encryption_key` server config) and never returned by any RPC.

| RPC | Path | Notes |
|-----|------|-------|
| `GetWorkspaceRepoBinding` | `POST /api/agents.v1.WorkspaceRepoBindingService/GetWorkspaceRepoBinding` | `{ "binding": WorkspaceRepoBinding?, "overlaps": RepoBindingOverlap[] }`; `binding` is unset when none exists |
| `PutWorkspaceRepoBinding` | `POST /api/agents.v1.WorkspaceRepoBindingService/PutWorkspaceRepoBinding` | Creates or replaces the binding; server-owned fields on input are ignored and the status resets to `UNVALIDATED` |
| `DeleteWorkspaceRepoBinding` | `POST /api/agents.v1.WorkspaceRepoBindingService/DeleteWorkspaceRepoBinding` | Removes the binding and its stored credential |
| `OnboardWorkspaceRepository` | `POST /api/agents.v1.WorkspaceRepoBindingService/OnboardWorkspaceRepository` | `EXPORT_CURRENT` or `IMPORT_REPOSITORY`; publishes only after validation |
| `SetWorkspaceRepoBindingCredential` | `POST /api/agents.v1.WorkspaceRepoBindingService/SetWorkspaceRepoBindingCredential` | `{ "pat": "..." }` — write-only; resets status to `UNVALIDATED` |
| `ValidateWorkspaceRepoBinding` | `POST /api/agents.v1.WorkspaceRepoBindingService/ValidateWorkspaceRepoBinding` | Probes the repository with the stored credential and persists the outcome |
| `SyncWorkspaceRepository` | `POST /api/agents.v1.WorkspaceRepoBindingService/SyncWorkspaceRepository` | Reads the managed tree into the workspace cache |
| `GetRepositorySyncStatus` | `POST /api/agents.v1.WorkspaceRepoBindingService/GetRepositorySyncStatus` | Reads sync state without triggering sync |
| `ListRepositoryEntries` | `POST /api/agents.v1.WorkspaceRepoBindingService/ListRepositoryEntries` | Lists cached managed-tree entries |
| `GetRepositoryFile` | `POST /api/agents.v1.WorkspaceRepoBindingService/GetRepositoryFile` | Reads one cached Markdown file |
| `PublishWorkspaceRepository` | `POST /api/agents.v1.WorkspaceRepoBindingService/PublishWorkspaceRepository` | Validates and advances the Active Revision |
| `ConfigureWebhookSecret` | `POST /api/agents.v1.WorkspaceRepoBindingService/ConfigureWebhookSecret` | Generates a repository webhook secret, shown once, and returns the `callback_url` for the Git host. The previous secret stops working at once |
| `AcceptRepositoryBaseline` | `POST /api/agents.v1.WorkspaceRepoBindingService/AcceptRepositoryBaseline` | Accepts a force-pushed HEAD as the new baseline |
| `CommitAgentContent` | `POST /api/agents.v1.WorkspaceRepoBindingService/CommitAgentContent` | Commits a validated Agent Content changeset |
| `RollbackAgentContent` | `POST /api/agents.v1.WorkspaceRepoBindingService/RollbackAgentContent` | Restores content from a published revision |
| `PurgeAgentContent` | `POST /api/agents.v1.WorkspaceRepoBindingService/PurgeAgentContent` | Permanently removes an Agent's managed files |

**Repository webhook:** `POST /api/webhooks/repository/:workspace_id` takes push events, so that a push is synced at once rather than at the next reconciliation (every 5 minutes by default). It needs no Butter login. The Git host authenticates with the secret of `ConfigureWebhookSecret`: GitHub signs the body with it (`X-Hub-Signature-256`), GitLab sends it as `X-Gitlab-Token`. Without a public base URL ([`DeploymentAdminService`](#deploymentadminservice), or `git.webhook_base_url` in the server configuration), `callback_url` is only a path.

| Status | Meaning |
|--------|---------|
| `200` | Accepted; the sync runs in the background. Pushes that arrive during a sync lead to one more sync after it |
| `400` | The body could not be read |
| `403` | Signature or token missing or wrong, or no webhook secret for this workspace |
| `413` | Larger than 25 MiB |

`WorkspaceRepoBinding` fields:

| Field | Type | Description |
|-------|------|-------------|
| `git_host_id` | string | References a configured GitHost |
| `repository` | string | `owner/repo` (GitHub) or `group[/subgroup]/project` (GitLab) |
| `branch` | string | Bound branch |
| `root_path` | string | Repository-relative directory holding the managed `agents/` subtree; empty = repo root |
| `write_mode` | enum | `REPO_BINDING_WRITE_MODE_DIRECT_COMMIT` (default) or `REPO_BINDING_WRITE_MODE_CHANGE_REQUEST` (PR/MR) |
| `content_schema_version` | int | Repository layout version; `1` |
| `credential_set` | bool | Whether an encrypted PAT is stored (server-owned) |
| `credential_updated_at` | timestamp | When the PAT was last set/replaced (server-owned) |
| `status` | RepoBindingStatus | Last validation outcome (server-owned) |

`RepoBindingStatus.state` is `UNVALIDATED` / `OK` / `FAILED`; `checks[]` reports the individual probes (`repository_read`, `branch_exists`, `write_capability`, `change_request_capability`) with `ok`, `required`, and a credential-free `detail`. Validation requirements follow the write mode: read, branch, and write capability always gate; change-request capability gates only in `CHANGE_REQUEST` mode.

`DeleteWorkspaceRepoBinding` is a safe detach, not a raw delete: it first
materializes the Active Revision into database-managed Agent fields and reloads
the runtime. Without a valid snapshot it refuses by default; callers may choose
`KEEP_DATABASE` explicitly. Remote Git history is never changed by detaching.

`overlaps[]` lists other workspaces bound to the same effective location (same host, repository, branch, and root path). Overlap is allowed and means those workspaces intentionally share Agent Content: a commit is also validated against their agents, and `PurgeAgentContent` refuses while one of their agents still claims the content. Only bindings in the `OK` state count, on either side. Anybody can name a repository, so until `ValidateWorkspaceRepoBinding` found write access, a workspace neither sees the others nor is seen or considered by them.

### WorkspaceMemoryConfigService

Manages the current workspace's connection to a self-hosted
[mem0 OSS](https://github.com/mem0ai/mem0) REST server. This backs Workspace
Memory and Agent Memory (ADR-0013). A workspace has zero or one config.

- **Headers:** requires `X-Workspace-ID`.
- **Access:** every workspace member can call `Get` and
  `TestWorkspaceMemoryConnection`. `Put` and `Delete` require the workspace
  `owner` or `admin` role. Global admins bypass the role check, and the
  bypass is audited.
- **API key:** write-only. It is encrypted at rest under the database-backed
  master key and never returned. `credential_set` / `credential_updated_at`
  report whether and when a key was stored.

| RPC | Path | Notes |
| --- | --- | --- |
| `GetWorkspaceMemoryConfig` | `POST /api/agents.v1.WorkspaceMemoryConfigService/GetWorkspaceMemoryConfig` | `{ "config": WorkspaceMemoryConfig? }`; `config` is unset when the workspace has none |
| `PutWorkspaceMemoryConfig` | `POST /api/agents.v1.WorkspaceMemoryConfigService/PutWorkspaceMemoryConfig` | Creates or replaces the config; see the request and probe rules below. Returns `{ "config", "warning" }` |
| `DeleteWorkspaceMemoryConfig` | `POST /api/agents.v1.WorkspaceMemoryConfigService/DeleteWorkspaceMemoryConfig` | Removes the config and key; `not_found` without one. There is no reference check: memory-enabled Agents keep running, without memory. Memories on the mem0 server are not deleted |
| `TestWorkspaceMemoryConnection` | `POST /api/agents.v1.WorkspaceMemoryConfigService/TestWorkspaceMemoryConnection` | Probes the stored config with the stored key: `{ "ok", "error" }`. A failed probe is data, not an RPC error; `not_found` without a config |

**`PutWorkspaceMemoryConfig` request:** `{ "base_url", "enabled", "api_key"? }`.

- `base_url` must be an absolute http(s) URL.
- `api_key` is optional and write-only: leave it out to keep the stored key,
  send `""` to clear it, or send a value to set or rotate it.

**Probe on save:** when the result is enabled, `Put` first runs one read-only
search against the server.

- If the server rejects the key (401/403), the save is refused with
  `failed_precondition`.
- If the server is unreachable, the config is saved and `warning` explains why.

`WorkspaceMemoryConfig` fields:

| Field | Type | Description |
|-------|------|-------------|
| `workspace_id` | string | Owning workspace (server-stamped) |
| `base_url` | string | mem0 OSS server URL |
| `enabled` | bool | When false, memory-enabled Agents in the workspace run without memory |
| `credential_set` | bool | Whether an API key is stored (derived) |
| `credential_updated_at` | Timestamp | When the key was last set or rotated |
| `created_at` / `updated_at` | Timestamp | |

**Deployment:** butter speaks only the mem0 OSS REST API, with `X-API-Key`
auth and unversioned `/memories` and `/search` paths. It does not speak the
hosted mem0 platform API. Run the mem0 server with authentication enabled,
and configure its extraction LLM and embedder on the mem0 side; butter never
calls `/configure` or `/reset`.

Memories are stored under these identities:

- Workspace Memory: `user_id = "ws:<workspace_id>"`.
- Agent Memory: `agent_id = "ws:<workspace_id>:agent:<agent_id>"`.

Provenance is stored in `butter_*` metadata keys. mem0 OSS v3 extraction is
ADD-only, so superseded facts and near-duplicates accumulate. People prune
them with [WorkspaceMemoryService](#workspacememoryservice).

### WorkspaceMemoryService

Lets people list, search, and delete the memories the workspace's mem0
server holds (#339).

- **Headers:** requires `X-Workspace-ID`.
- **Access:** any workspace member may list and search. Deleting requires the
  workspace `owner` or `admin` role; global admins bypass the check, and the
  bypass is audited.
- **Configuration:** without an enabled `WorkspaceMemoryConfig`, every RPC
  returns `failed_precondition`. When the mem0 server fails or does not
  answer, the RPC returns `unavailable`.

| RPC | Path | Notes |
| --- | --- | --- |
| `ListWorkspaceMemories` | `POST /api/agents.v1.WorkspaceMemoryService/ListWorkspaceMemories` | `{ "scope", "agent_id"? }` → `{ "memories", "truncated", "limit" }`, newest first |
| `SearchWorkspaceMemories` | `POST /api/agents.v1.WorkspaceMemoryService/SearchWorkspaceMemories` | `{ "query", "scope", "agent_id"?, "top_k"? }` → `{ "memories" }`, most relevant first |
| `DeleteWorkspaceMemory` | `POST /api/agents.v1.WorkspaceMemoryService/DeleteWorkspaceMemory` | `{ "memory_id" }` |

- **Scope:** `scope` is `WORKSPACE_MEMORY_SCOPE_WORKSPACE`, which is also the
  default, or `WORKSPACE_MEMORY_SCOPE_AGENT`, which requires `agent_id`.
- **Listing limit:** the mem0 OSS listing has no pagination, so
  `ListWorkspaceMemories` returns at most `limit` (200) memories. `truncated`
  says more exist; search reaches the rest.
- **Search:** `top_k` defaults to 20 and is capped at 100. The search uses no
  relevance threshold, so weak matches show up for pruning.
- **Delete safety:** mem0's own delete does not check ownership. butter
  therefore reads the memory first, and deletes it only if it carries this
  workspace's Workspace Memory or Agent Memory identity. A missing memory and
  one owned by another workspace both return `not_found`.

`WorkspaceMemory` fields:

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | mem0 memory ID |
| `memory` | string | Stored text |
| `scope` | WorkspaceMemoryScope | Which scope holds it |
| `agent_id` | string | For Agent Memory, the owning Agent ID. For Workspace Memory, the Agent whose turn produced it, when known |
| `channel` | string | Entry point it came from (provenance) |
| `principal` | string | Who sent the turn (provenance). **Only returned to owners/admins and global admins** |
| `session_id` | string | Session it came from, when known |
| `created_at` / `updated_at` | Timestamp | |
| `score` | double | Relevance, on search results only |

---

### WorkStationService / WorkStationHostService (four-provider preview)

The authenticated workspace-scoped `/api/agents.v1.WorkStationService/` exposes connection create/update/delete/get/test/discovery/selection, durable Refresh, local ListItems/GetItem and searchable paginated ListFilterOptions. Connections select github/gitlab/linear/plane; GitLab MERGE_REQUEST is distinct from GitHub PULL_REQUEST. Plane adds an explicit external workspace slug. Only workspace owners and global admins manage connections; workspace admins and members read and refresh. Readable messages never contain credentials. Updates use `expected_revision`; optional `api_key` means absent=keep, nonempty=replace, empty=clear and hide. Responses use `Cache-Control: no-store`. WorkStationHostService List/Get exposes approved Plane hosts to authenticated callers; mutations require global admin and revision CAS. Existing GitHostService remains the registry for GitHub/GitLab. Scope health includes scan progress, last full reconciliation and stale/partial status; existing protobuf field numbers remain compatible. `ListItems` also takes:

- `kind`: `ISSUE` (default), `PULL_REQUEST`, `MERGE_REQUEST`, or `CHANGE_REQUEST` for both of these in one list. `ListFilterOptions` takes the same, and `ALL`. The `kind` of an item is never `CHANGE_REQUEST`.
- `sort`: `UPDATED_DESC` (default), `UPDATED_ASC`, `CREATED_DESC` or `CREATED_ASC`. A `next_page_token` is good only for the same filters and the same order.
- `include_total`: adds `total`, the number of matching items on all pages. It costs more than a page, so ask for it only where it is shown.
- `assigned_to_me`: only what is assigned to the caller's accounts.

`ListMyAccounts` returns who the caller is at each source (`source_id`: a provider, its instance and the tenant there) that the workspace reads. `SetMyAccount {source_id, external_id, name}` chooses an account: an assignee is `"<external_id>:<name>"`, and `ListFilterOptions {kind: "ALL", dimension: "assignee", source_id}` lists those of one source. An empty `external_id` forgets the choice. `automatic` marks the GitHub.com account that the caller signs in to Butter with, which counts until another one is chosen. Accounts are private to the caller and give no access. Both RPCs, and `assigned_to_me`, answer `unauthenticated` to a root token, which is nobody.

See [the preview RPC/storage and acceptance contract](work-station.md). Real source-platform and deployed two-Pod acceptance is still BLOCKED.

### Plane App webhook acknowledgements

`POST /api/plane/webhook/{app_id}` is a public App-scoped callback, authenticated
by `X-Plane-Signature` (raw-body HMAC-SHA256), not a Butter bearer token. Bodies
are capped at 1 MiB. Agent execution is asynchronous through the durable Redis
Stream; the request never waits for the model or for the worker's record in the database.

HTTP 200 has four distinct outcomes:

- `{"ok":true,"decision":"accepted"}`: authorized work was durably admitted.
- `{"ok":true,"decision":"duplicate"}`: business deduplication already owns it.
- `{"ok":true,"decision":"ignored"}`: known ignored input; no execution promised.
- `{"ok":true,"decision":"rejected","receipt_id":"webhook:…"}`: a signed
  permanent validation rejection was durably recorded, **not** queued/executed.

**Changed status semantics:** authenticated malformed/identity/policy failures
are acknowledged as `rejected` only after diagnostic persistence, instead of
returning 400/401. Their strict execution checks remain unchanged. Wrong or
missing signatures still return 401, unknown Apps 404 and oversized bodies 413.
Queue, credential/lookup or diagnostic-store failures remain 503; no successful
ACK is sent for unstored work/failure decisions. A 200 is not an Invocation
success, Stop confirmation or proof of a Plane Run's completed state.

A rejection receipt stores scoped safe metadata, not the raw body or replayable
work. New receipts expire after 30 days; diagnostic lists are bounded to the
newest 200 records. See [the acknowledgement/recovery contract](plane-webhook-ack.md)
and [identity/rejected Run recovery](plane-webhook-recovery.md). Re-enabling a
Plane-disabled webhook is an explicit operator action after deployment; old
failed requests are not automatically replayed.

### Plane reply deliveries

When a [limit](#quotas) keeps prompts from running, the discussion gets a `response`
activity with the reason. The processing records are `FAILED` with the limit in
`failure_reason`, and the answer is delivered, recovered and retried like any other.
Other failures of a run are not posted to the discussion.

Every reply to Plane is stored before it is sent, as a delivery with a status
of its own. `PlaneAppService` shows the deliveries of the workspace in
`X-Workspace-ID` to its owners and admins and to global admins:

| Method | Request → response |
| --- | --- |
| `ListPlaneDeliveries` | `{}` → `{ "deliveries" }`, the 200 that changed last, latest first |
| `GetPlaneDelivery` | `{ "key" }` → `{ "delivery" }` |
| `RetryPlaneDelivery` | `{ "key", "owner" }` → `{ "delivery" }`; sends the stored reply once more and never invokes the Agent |

`PlaneDelivery` has `key` (`{installation_id}:{run_id}:{activity_id}:reply`, the
IDs of the `PlaneProcessingRecord`; a queue confirmation has `:queued` after the
activity ID), `status`, `attempts`, `last_error`, `updated_at` and
`owner_confirmed`. The reply itself is not in it. Prompts answered together have
one reply, stored under the first of them: the key of a record's reply has the
first of its `batch_activity_ids`, and its own `activity_id` if there are none.

| `status` | Meaning |
| --- | --- |
| `pending` | Being sent |
| `delivered` | Plane confirmed it |
| `retryable` | Butter sends it again by itself, up to three attempts in all |
| `permanent_failure` | Plane refused it, or the App is no longer installed as it was |
| `unknown` | Plane may or may not have received it |

Butter never sends the last two again by itself. `RetryPlaneDelivery` does, and
if an earlier attempt did arrive, **Plane shows the reply twice**. `owner`
confirms that: it has to be the ID of the bot user that posts the reply
(`bot_user_id` of the processing record). A retry waits up to 30 seconds for
Plane, and goes on when its caller disconnects. The dashboard offers it as
**Retry reply** on the records of the Plane processing card. Its errors:

- `invalid_argument`: `owner` is not that bot user
- `not_found`: the workspace has no such delivery
- `failed_precondition`: Plane already confirmed it
- `aborted`: it is being sent right now
- `unavailable`: Plane did not confirm it this time either. The delivery is
  `unknown`, `last_error` says why, and it can be retried again.

### Quotas

How much a workspace, or a user, may have of something (ADR-0024). Nothing is limited
until a global admin sets a limit. A limit refuses what is new and never touches what
is there: with more in use than it allows, everything goes on working.

| `QuotaResource` | Counts |
|------|------|
| `QUOTA_RESOURCE_WORKSPACES_PER_USER` | Workspaces the user created, also for 24 hours after their deletion. One stops counting when another owner removes the creator or takes the role of owner from them, but not when the creator steps down or leaves. Workspaces from before this feature do not count. The only one that is per user |
| `QUOTA_RESOURCE_AGENTS` | Agents of the workspace, without the deleted ones |
| `QUOTA_RESOURCE_AUTOMATIONS` | Automations of the workspace, enabled or not |
| `QUOTA_RESOURCE_SKILLS` | Skills of the workspace |
| `QUOTA_RESOURCE_CONCURRENT_RUNS` | Agent runs at the same time, over all entry points and Pods. Messages that wait for the same session take one place |
| `QUOTA_RESOURCE_RUNS_PER_DAY` | Agent runs that began in the last 24 hours. Each message, each answer to a paused workflow, each result of a frontend tool and each attempt of an automation's step is one; sub-agents and refused runs are not. An answer to a paused workflow counts but is never refused. Requests at the same time can pass this limit by as many as there are |
| `QUOTA_RESOURCE_STORAGE_BYTES` | Bytes of the kept versions of agent files, of the files of Skills, and of session images over 16 KiB. Not text, avatars, or what waits for deletion |

`QuotaLimit` is a `resource` with exactly one of `max` (0 or more; an int64, so a string
in JSON) and `unlimited: true`. A change holds from the next request on.

**When a limit refuses a request**, the code is `resource_exhausted` (HTTP 429) with a
`QuotaExceeded` detail. Trying again does not help. Other refusals have the same code,
such as that of a ButterBox that is full, so look for the detail:

```ts
import { QuotaExceededSchema } from "./gen/agents/v1/quota_pb";

const [exceeded] = ConnectError.from(err).findDetails(QuotaExceededSchema);
if (exceeded) {
  show(`${exceeded.used} of ${exceeded.max} in use`, exceeded.resource);
}
```

It holds for `CreateWorkspace`, `CreateAgent`, `RestoreAgent`, `RetryAgentOperation`,
`CreateAutomation` and `CreateSkill`; for runs, `InvokeAgent`, `StreamAgent`,
`ReplySession` and `RunAutomationNow`; for storage, `WriteAgentFile`, `CreateSkill`, `UpdateSkill` and
`PutSkillResource`, and a message with images. Over the workspace MCP server,
`create_automation` and `run_automation` fail with the message. The OpenAI-compatible API answers HTTP 429
with `x-should-retry: false` and type and code `insufficient_quota`, also to a request
with `stream: true`.

For storage, `requested` in the detail is how many more bytes the request needs, so `used`
can be less than `max`. What needs no more than before is never refused: a file that has
20 versions drops the oldest when it is saved, so it can still be made smaller when the
storage is full. Images of a user are checked before the run and stored during it, so runs
at the same time can pass the limit together, by at most 20 MiB each. Images that a model
or a tool makes never pass it: without room the history has a note in their place, and the
run goes on.

#### QuotaService

| RPC | Who | Returns |
|------|------|------|
| `GetWorkspaceUsage` | Members of the workspace in `X-Workspace-ID`, and its API tokens | `usage[]`, one for every resource that is limited per workspace |
| `GetWorkspaceStorage` | As `GetWorkspaceUsage` | `breakdown` (`agent_files`, `agent_file_versions`, `skills`, `session_images`; together they are the usage), the 20 largest `sessions` by image bytes, the 20 largest `file_spaces`, and all `skills`. Members see only sessions that they can read |
| `GetMyUsage` | Any signed-in user, without a workspace; `permission_denied` for tokens | `usage[]` for what is limited per user. Global admins see `unlimited` |

`QuotaUsage` has the `limit` that holds, its `source` (`QUOTA_LIMIT_SOURCE_GLOBAL`, or
`QUOTA_LIMIT_SOURCE_WORKSPACE` for one of the workspace's own) and `used`, which can be
more than the limit. `used_unknown` says that it cannot be found out at the moment, which
happens to the runs at the same time while Redis is out of reach:

```json
{"usage": [{"limit": {"resource": "QUOTA_RESOURCE_AGENTS", "max": "50"}, "source": "QUOTA_LIMIT_SOURCE_GLOBAL", "used": "12"}]}
```

#### QuotaAdminService

Only for global admins; everybody else gets `permission_denied`. It needs no workspace.

| RPC | Request | Notes |
|------|------|------|
| `GetQuotaLimits` | `{}` | The global `limits`, one for every resource, `unlimited` where none was set |
| `UpdateQuotaLimits` | `limits[]` | Changes these and leaves the rest. Returns all |
| `UpdateWorkspaceQuotaLimits` | `workspace_id`, `limits[]`, `follow_global[]` | Gives the workspace limits of its own, which come before the global ones, and removes those of the resources in `follow_global`. The rest stays. Returns the workspace's usage. `QUOTA_RESOURCE_WORKSPACES_PER_USER` has only a global limit |
| `ListWorkspaceUsage` | `page_size` (at most 200, 0 = 50), `page_token`, `proposed_limits[]` | The usage of all workspaces, by slug |

With `proposed_limits`, `ListWorkspaceUsage` answers as if these were the global limits
already, and only with the workspaces that use more than one of them allows. Use it to
warn before a limit is lowered. Nothing is saved. `QUOTA_RESOURCE_WORKSPACES_PER_USER`
says nothing about a workspace and lists none.

Each change of a limit is written to the log of the program with the user (empty for the
root token), the workspace, the resource, and the old and the new value.

## Error Handling

RPC endpoints return errors in the standard Connect envelope:

```json
{
  "code": "not_found",
  "message": "agent \"foo\" not found"
}
```

The HTTP status code mirrors the gRPC mapping (Connect / gRPC-Web also
encode the code via response headers / trailers). Common codes:

- `invalid_argument` (HTTP 400) — request validation failed
- `unauthenticated` (HTTP 401) — missing or invalid bearer token
- `permission_denied` (HTTP 403) — insufficient role
- `not_found` (HTTP 404) — resource missing
- `already_exists` (HTTP 409) — name/id collision
- `resource_exhausted` (HTTP 429) — something is full. With a `QuotaExceeded`
  detail it is a [limit](#quotas), and trying again does not help
- `failed_precondition` (HTTP 400) — service not yet initialized or
  X-Workspace-ID header missing on a scoped RPC
- `internal` (HTTP 500) — unexpected server error

REST endpoints (`/ping`, `/status`, `/a2a/*`, `/api/uploads/*`)
return errors as `{"error": "..."}` with a conventional HTTP status code.

TypeScript client handling:

```ts
import { Code, ConnectError } from "@connectrpc/connect";

try {
  await agentClient.listAgents({});
} catch (err) {
  if (err instanceof ConnectError) {
    switch (err.code) {
      case Code.Unauthenticated:
        redirectToLogin();
        break;
      case Code.PermissionDenied:
        showToast("You do not have access to this action.");
        break;
      case Code.FailedPrecondition:
        showToast(err.message); // often missing X-Workspace-ID
        break;
      default:
        showToast(err.message);
    }
  }
}
```

For app developers, the most common integration mistakes are:

- Missing `Authorization` after login.
- Missing `X-Workspace-ID` on workspace-scoped calls.
- Sending JSON field names from generated TypeScript types (`agentName`) while
  expecting snake_case JSON responses (`agent_name`).
- Trying to upload files through ConnectRPC instead of the REST multipart
  endpoints under `/api/uploads/*`.
