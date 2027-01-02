# 项目目录结构文档

更新时间：2027-01-02

```text
butter/
├── cmd/
│   ├── butter/
│   │   └── main.go
│   └── butter-daemon/
│       ├── main.go
│       ├── connector.go
│       └── executor/
├── config/
├── desktop/                     # macOS client (MyGo), a Go module of its own
│   ├── cmd/butter-desktop/
│   ├── internal/                # app, account, authapi, credentials, endpoint, prefs, version
│   ├── resources/icon.png
│   └── mygo.json                # name, identifier, version, packaging
├── docs/
│   ├── agents/              # issue tracker, triage labels, domain-doc notes for agent skills
│   ├── api.md
│   ├── app.md
│   ├── architecture.md
│   ├── daemon.md
│   ├── dashboard-api-gap.md
│   ├── design-daemon-agent.md
│   ├── desktop-macos-phase1.md
│   ├── design-dashboard-chat-async.md
│   ├── postgres.md
│   ├── prd-workspace-agent-git-content.md
│   ├── project-structure.md
│   ├── repo-binding-migration.md
│   ├── research/
│   ├── storage.md
│   └── adr/
├── front/
│   ├── Dockerfile
│   ├── nginx.conf
│   ├── .dockerignore
│   ├── package.json
│   ├── vite.config.ts
│   └── src/
│       ├── api/                 # Typed ConnectRPC clients (one file per service)
│       │                        # + transport.ts (shared interceptors)
│       │                        # + _proto-bridge.ts (Timestamp/Duration helpers)
│       ├── gen/                 # protoc-gen-es output (@bufbuild/protobuf)
│       │   ├── agents/v1/
│       │   └── validate/
│       ├── routes/                # TanStack Router file-based routes
│       ├── features/              # Resource and page implementations
│       ├── components/
│       ├── context/
│       ├── stores/
│       ├── lib/
│       ├── styles/
│       └── types/
├── internal/
│   ├── a2ui/                    # A2UI v0.9.1 layer: butter-basic-v1 catalog, result cards, Human Input forms
│   ├── a2uitool/                # render_ui tool for A2UI-capable AG-UI runs
│   ├── agent/
│   │   ├── agent.go             # NewFromProto + ProbeMCPServer
│   │   ├── model.go
│   │   ├── model_test.go
│   │   └── system/
│   ├── agentcontent/            # Agent Content parsed and validated from the repository cache
│   ├── agentfiletool/           # agent_files_* tools over mounted Agent File spaces
│   ├── aguitool/                # AG-UI client-declared frontend tools, per run
│   ├── app/
│   │   ├── channels.go          # bootstrap (storage, redis, runner, channels, repos)
│   │   ├── config_runtime.go
│   │   ├── config_store.go
│   │   ├── h2c.go
│   │   ├── invocations.go       # process liveness + stale invocation sweep (#390)
│   │   ├── reconciler.go
│   │   ├── routes.go            # ConnectRPC + HTTP + auth wiring
│   │   ├── runtime.go
│   │   └── system_agent.go
│   ├── application/             # RPC service implementations. Each
│   │   │                        # `<svc>_service.go` uses native ConnectRPC
│   │   │                        # signatures and is handed straight to
│   │   │                        # agentsv1connect.NewXxxServiceHandler.
│   │   ├── agent_service.go
│   │   ├── agent_stream.go        # AgentService.StreamAgent server-stream
│   │   ├── agentfile_service.go
│   │   ├── apitoken_service.go
│   │   ├── auth_service.go
│   │   ├── auth_oauth.go
│   │   ├── automation_service.go
│   │   ├── butterbox_service.go       # ButterBoxes (ADR-0011)
│   │   ├── channel_service.go
│   │   ├── daemon_service.go
│   │   ├── dashboard_service.go
│   │   ├── githost_service.go         # platform Git host allowlist
│   │   ├── globalmcp_service.go
│   │   ├── linear_app_service.go       # Linear Apps (ADR-0015)
│   │   ├── linear_install.go           # install flow, OAuth callback, installations
│   │   ├── linear_references.go        # Agent reference guard
│   │   ├── linear_admin_service.go     # platform Linear base URL
│   │   ├── linear_processing_service.go
│   │   ├── mcpgateway_service.go       # MCP Gateway keys and call log (ADR-0023)
│   │   ├── mcpserver_service.go
│   │   ├── modelprovider_service.go
│   │   ├── notifygroup_service.go
│   │   ├── remoteagent_service.go
│   │   ├── repobinding_service.go     # workspace repository binding, sync, publish (ADR-0005, ADR-0007)
│   │   ├── runtime_mutation.go
│   │   ├── session_service.go
│   │   ├── skill_service.go
│   │   ├── telegram_admin_service.go
│   │   ├── telegram_channel_service.go
│   │   ├── telegram_destination_service.go
│   │   ├── telegram_processing_service.go
│   │   ├── workspace_service.go
│   │   ├── workspace_memory_service.go   # WorkspaceMemoryConfig (ADR-0013)
│   │   └── workspace_memories_service.go # list, search, delete memories
│   ├── auth/
│   │   └── provider/            # dashboard sign-in OAuth providers (GitHub, Google)
│   ├── eventqueue/              # protocol-neutral Redis Streams hand-off (Telegram + Linear)
│   ├── linearapi/               # Linear OAuth + GraphQL client; lineartest/ fake
│   ├── redact/                  # best-effort credential redaction for outgoing text and logged tool arguments
│   ├── gitprovider/             # provider-neutral Git hosting API seam (GitHub, GitLab REST)
│   ├── mcpgateway/              # MCP Gateway: passes requests of MCP clients on to a workspace's servers (ADR-0023)
│   ├── mcphttp/                 # The HTTP client for MCP servers: credentials go to the server's address only
│   ├── mcpoauth/                # OAuth2 for MCP servers: discovery, authorization flow, tokens
│   ├── mcpserver/               # Workspace MCP: read tools, and automation/agent edits with editor tokens
│   ├── mem0/                    # minimal mem0 OSS REST client (ADR-0013)
│   ├── mcpcodemode/             # MCP Code Mode: one sandboxed `codemode` tool over an agent's MCP tools
│   ├── memorytool/              # search_memory / add_memory tools (ADR-0013)
│   ├── notify/                  # Notify Group delivery
│   ├── redislease/              # Redis-backed renewable lease electing one holder
│   ├── secretbox/               # AES-GCM encryption for persisted credentials
│   ├── skilltool/               # workspace skills as an ADK skill source (ADR 0004)
│   ├── telegramapi/             # Telegram Bot API seam, one client per decrypted token
│   ├── telegramqueue/           # Redis Streams hand-off from Telegram receive to workers
│   ├── telegramsend/            # the single outbound path to Telegram
│   ├── testsupport/
│   │   ├── openaifake/          # scripted OpenAI-compatible backend for tests
│   │   └── tooltest/            # checks tool declarations, e.g. parameter descriptions
│   ├── transport/
│   │   └── connectx/            # connect.Error helpers (RequiredArgument
│   │                            # /NotFound/InternalWith/…) + snake_case
│   │                            # JSON codec (HandlerOptions)
│   ├── channel/
│   │   └── manager.go           # Legacy AgentChannel reporter; starts no transport
│   ├── config/
│   │   └── config.go
│   ├── handler/
│   │   └── http/                # /ping, /status, /a2a, /api/uploads/*, auth middleware,
│   │                            # AG-UI (agui*.go: run, detached runs + Run Log + attach,
│   │                            # stop, A2UI, UI snapshot, thread history),
│   │                            # OpenAI-compatible API, repository webhook, workspace MCP, MCP Gateway,
│   │                            # Telegram + Linear webhooks, Linear OAuth callback
│   ├── repo/
│   │   ├── agentcontent/        # validated Agent Content snapshots by repository revision
│   │   ├── agentfile/           # agent file spaces + files (workspace-scoped)
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   └── repository.go
│   │   ├── agentop/             # durable Agent lifecycle operation (Saga) records
│   │   ├── apitoken/            # interface + memory + postgres (workspace-scoped)
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   └── repository.go
│   │   ├── auth/                # users (storage backend) + sign-in sessions (always Redis)
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   ├── redis/           # sign-in sessions over a UserRepository
│   │   │   ├── repotest/        # UserRepository conformance suite
│   │   │   └── repository.go
│   │   ├── butterbox/           # workspace ButterBoxes; access token behind the credential seam
│   │   ├── config/              # workspace-scoped CRUD + AcrossWorkspaces listings
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   └── repository.go
│   │   ├── cryptokey/           # database-backed master key for credential encryption
│   │   ├── githost/             # platform allowlist of Git hosts
│   │   ├── invocation/          # interface + memory + postgres; owner stamp + stale sweep
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   ├── repotest/        # Repository conformance suite (memory + postgres)
│   │   │   ├── repository.go
│   │   │   └── stale.go         # StaleSweeper: fail runs whose owning process is gone
│   │   ├── linear/              # Linear Apps + Installations, credential seam (repotest/)
│   │   ├── linearprocessing/    # Linear processing records, ADR-0009 claim (repotest/)
│   │   ├── linearsetting/       # platform Linear settings
│   │   ├── linearstate/         # single-use Linear install states (hashed, TTL)
│   │   ├── mcpgateway/          # MCP Gateway keys + call records (repotest/)
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   └── repository.go
│   │   ├── mcpoauth/            # MCP OAuth2 token store
│   │   │   └── repository.go
│   │   ├── memoryconfig/        # per-workspace mem0 connection (WorkspaceMemoryConfig)
│   │   ├── oauthstate/          # OAuth state nonce store (used by auth + MCP OAuth)
│   │   │   └── repository.go
│   │   ├── redisonce/           # single-use Redis entries behind the OAuth/install state stores
│   │   ├── repobinding/         # zero-or-one workspace repository binding; PAT via credential seam
│   │   ├── repocache/           # workspace repository cache snapshots from sync
│   │   ├── skill/               # skills: metadata in the database + ContentStore for SKILL.md (ADR 0004)
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   ├── repotest/        # Repository conformance suite (memory + postgres)
│   │   │   └── repository.go
│   │   ├── telegram/            # Telegram Channels + Destinations, credential seam
│   │   ├── telegramprocessing/  # Telegram processing records (ADR-0009)
│   │   ├── deploymentsetting/   # public and dashboard base URL of the deployment
│   │   ├── telegramsetting/     # platform Telegram settings (Webhook base URL)
│   │   ├── workspace/           # workspaces + workspace_members
│   │   │   ├── memory/
│   │   │   ├── postgres/
│   │   │   └── repository.go
│   │   └── health.go
│   ├── runtime/
│   │   ├── automation/            # Automation engine, scheduler and repositories
│   │   ├── butterboxconn/         # ButterBox connection resolution for pibox + cursorbox
│   │   ├── cursorbox/             # AGENT_TYPE_CURSOR bridge to a ButterBox (ADR-0012)
│   │   ├── daemon/              # registry, connection (snapshots/cancel),
│   │   │                        # bridge, grpc_handler, metrics
│   │   ├── interrupt/            # Pending/Resume workflow interrupt seam
│   │   ├── linear/               # Linear receiver, worker, orchestrator, session coordination
│   │   ├── linearconn/           # Linear installation token source (refresh under a lease)
│   │   ├── liveness/             # per-process liveness keys (Redis) + in-process registry
│   │   ├── mem0memory/            # mem0-backed ADK memory.Service (ADR-0013)
│   │   ├── memoryconn/            # WorkspaceMemoryConfig → mem0 client, per call
│   │   ├── memoryhook/            # Memory Recall + Capture around each turn
│   │   ├── opencode/             # OpenCode HTTP RemoteAgent bridge
│   │   ├── pibox/                 # AGENT_TYPE_PI bridge to a ButterBox (ADR-0011)
│   │   ├── runlog/               # AG-UI Run Log of a Detached Run (Redis Stream + in-process)
│   │   ├── runner/              # Service.Run, InvocationRecorder, CancelInvocation
│   │   ├── runstate/             # AG-UI run state next to the thread lease (Redis + in-process)
│   │   ├── session/              # session backends: memory/ and postgres/
│   │   ├── sessionguard/          # serializes turns within one session across Pods
│   │   ├── sessionstore/          # contract of the session backends + storetest/ suite
│   │   ├── streamorch/            # Shared streaming orchestration
│   │   └── telegram/             # Telegram receiver, poller, worker and router
│   ├── service/
│   │   ├── health.go
│   │   └── status.go
│   └── workspace/               # ctx propagation: WithID / FromContext / HeaderName
├── openspec/
│   ├── changes/
│   └── specs/
├── pkg/
│   ├── agent/
│   └── proto/
│       └── agents/
├── proto/
│   └── agents/v1/
│       ├── agent.proto
│       ├── agent_operation.proto
│       ├── agent_file.proto
│       ├── agent_service.proto
│       ├── agentchannel.proto
│       ├── api_token.proto
│       ├── auth.proto
│       ├── context.proto
│       ├── daemon.proto
│       ├── dashboard.proto
│       ├── automation.proto
│       ├── content.proto
│       ├── butterbox.proto
│       ├── githost.proto
│       ├── linear.proto
│       ├── mcp_gateway.proto
│       ├── repobinding.proto
│       ├── skill.proto
│       ├── telegram.proto
│       ├── workspace_memory.proto
│       └── workspace.proto
├── .github/
│   └── workflows/
│       ├── buf.yml
│       ├── docker-publish.yml   # backend image → ghcr.io/<owner>/<repo>
│       ├── daemon-publish.yml   # daemon image → ghcr.io/<owner>/<repo>-daemon
│       ├── front-publish.yml    # frontend image → ghcr.io/<owner>/<repo>-front
│       ├── desktop.yml          # macOS client: vet + tests on Linux
│       ├── desktop-contract.yml # macOS client against the production handlers, on Linux
│       ├── desktop-macos.yml    # macOS client: window tests + .app, by hand only
│       ├── mobile.yml           # Flutter app checks + Android debug build
│       ├── mobile-contract.yml  # Flutter client against the Go handlers
│       ├── mobile-ios.yml       # iOS simulator build, by hand only
│       └── go.yml
├── .claude/
├── .codex/
├── .kilocode/
├── .env.example
├── AGENTS.md
├── CLAUDE.md
├── buf.gen.yaml                 # go + connect + grpc-gateway + validate + bufbuild/es
├── buf.lock
├── buf.yaml
├── config.yaml
├── Dockerfile                   # Go backend (distroless static)
├── go.mod
├── go.sum
├── LICENSE
├── Makefile
└── README.md
```

## 目录说明

- `cmd/`：进程入口。`butter` 是服务端；`butter-daemon` 是通过 `/api` ConnectRPC 反连服务端的 daemon client（自报 version / os / executors）。
- `desktop/`：macOS 原生客户端（BUTTER-49）。独立的 Go module，通过 `replace` 引用根 module 的 `pkg/proto`；根 module 的依赖升级后要在这里运行 `go mod tidy`。详见 `desktop/README.md`。
- `internal/app/`：应用装配与初始化（路由、运行时、配置仓库、渠道、系统 Agent、token / workspace 仓库选择、初始 admin 与 default workspace bootstrap、Langfuse host 透传）。
- `internal/application/`：RPC 服务实现（Agent/lifecycle、AgentFile、Skill、MCPServer、GlobalMCPServer、MCPGateway、ModelProvider、NotifyGroup、RemoteAgent、legacy Channel、Telegram、Linear、Session、Automation、Dashboard、Daemon、APIToken、Auth、Workspace、GitHost、ButterBox、WorkspaceRepoBinding）。每个服务一个 `*_service.go`，方法签名是原生 ConnectRPC 形式 `(ctx, *connect.Request[Req]) (*connect.Response[Res], error)`，直接满足 `agentsv1connect.XxxServiceHandler` 接口，由 `routes.go` 通过 `agentsv1connect.NewXxxServiceHandler(svc, ...)` 挂载。错误用 `connect.NewError` 或 `connectx` helper 构造。
- `internal/transport/connectx/`：ConnectRPC 共享 plumbing。`RequiredArgument` / `InvalidArgument` / `NotFound` / `Internal` / `InternalWith` 是 `connect.Error` 的常用构造短手；`HandlerOptions()` 含 snake_case JSON codec（`UseProtoNames=true`）供 curl/非浏览器调用；dashboard 浏览器默认 binary protobuf（`front/src/api/transport.ts`）。
- `internal/workspace/`：workspace context 包，提供 `WithID` / `FromContext` / `HeaderName="X-Workspace-ID"` / `DefaultSlug="default"`。
- `internal/repo/workspace/`：`workspaces` + `workspace_members` 仓库（memory + postgres），支撑 `WorkspaceService` 和 auth middleware 的成员校验。
- `internal/channel/`：只保留 legacy `AgentChannel` 报告器；Telegram 适配与运行时位于 `internal/runtime/telegram/`。
- `internal/runtime/`：运行时能力 —— `runner`（含 invocation 记录与 cancel 注册）、`daemon`（registry / connection / bridge / grpc_handler / metrics）、`session`、`interrupt`、`streamorch`、`automation`、`telegram`、`linear` / `linearconn`、`sessionguard`、`liveness`（进程存活键，供 invocation 遗留清理判断 owner 是否已退出）、`runstate`（AG-UI 运行在 thread 租约旁记录的 run state，只在持有租约期间续期；结束的 Detached Run 标记为 ended，与其 Run Log 保留同样久）、`runlog`（Detached Run 的 Run Log：每次运行一条有上限的 Redis Stream，观察者从 `RUN_STARTED` 重放；每个进程用一条 `XREAD` 复用等待），Workspace Memory 的 `memoryhook` / `mem0memory` / `memoryconn`，`tracing`（由 invocation id 派生 OTel trace id，见 ADR-0018），以及 ButterBox 的 `pibox` / `cursorbox` / `butterboxconn`。
- Agent 工具：`a2uitool`（`render_ui`）、`aguitool`（AG-UI 客户端工具）、`agentfiletool`、`mcpcodemode`（MCP Code Mode 的 `codemode`）、`memorytool`、`skilltool`；A2UI 的 catalog、卡片与表单逻辑在 `internal/a2ui/`。
- `internal/repo/`：仓库层。除 `config/`、`apitoken/`、`invocation/` 外，还包含 Agent Content/lifecycle operation、Agent Files、Skills、Telegram resources/processing/settings、Linear Apps/installations/processing/settings/install states、ButterBoxes、MCP Gateway 的 key 与调用记录、Git hosts/repo bindings/cache、OAuth、workspace、auth、cryptokey 等 memory/postgres 实现。
- `front/`：Vite + React 19 dashboard。TanStack Router 路由在 `src/routes/`，资源实现位于 `src/features/`；`src/api/` 是类型化的 ConnectRPC 客户端，`uploads.ts` 是唯一仍用裸 `fetch` + multipart 的 API 模块。`src/gen/` 是 buf 生成的 TS proto 类型。
- `proto/`：Proto 定义源文件，包含 Agent/lifecycle、MCP Gateway、Telegram、Linear、Automation、Skills、Git binding、Daemon、Dashboard、Workspace、Content 等服务和消息。
- `pkg/proto/`：Proto 生成代码（Go + Connect + grpc + grpc-gateway + validate）；不要手改。Twirp 生成产物已在 ConnectRPC Phase 3 移除。
- `.github/workflows/`：CI。后端走 `docker-publish.yml`，前端独立 `front-publish.yml`（`paths: front/**` 过滤），均推 ghcr 并 cosign 签名。
- `docs/`：项目文档。系统架构见 `architecture.md`；API 契约与外部 App 开发接入说明见 `api.md`；功能总览见 `app.md`。

## 维护建议

- 新增模块优先放在现有分层下，避免在 `internal/` 根目录继续平铺。
- `pkg/proto/` 与 `front/src/gen/` 均为生成代码目录，手动变更应在 `proto/` 中进行后 `make buf` 重新生成。
- 新增 RPC service：在 `proto/agents/v1/*.proto` 定义 service + messages → `make buf` 生成代码 → 在 `internal/application/` 加 `<svc>_service.go`，每个 RPC 方法签名为 `func (s *XxxServiceServer) Method(ctx context.Context, req *connect.Request[agentsv1.YyyRequest]) (*connect.Response[agentsv1.YyyResponse], error)`，方法体访问 `req.Msg.GetX()`，返回 `connect.NewResponse(&agentsv1.YyyResponse{...})` → 在 `internal/app/routes.go` 用 `agentsv1connect.NewXxxServiceHandler(svc, connectOpts...)` 创建 handler，并挂到 `/api/agents.v1.XxxService/*`（`http.StripPrefix("/api", handler)`）→ 前端在 `front/src/api/` 加文件，`makeClient(XxxService)` 拿到类型化 client。
- 新增表：在 `internal/ent/schema` 声明（约定见 `common.go`），执行 `make migration NAME=...`；在 `internal/repo/` 下加同名子包，提供 interface + memory + postgres 两实现和一套共用的契约测试（`repotest/`），在 `internal/app/storage.go` 与 `storage_postgres.go` 接入，再由 `channels.go` 注入 BootstrapResult。带 `workspace_id` 的表还要加进 `erasedTables`（`internal/repo/workspace/postgres/erase.go`）。
- 结构变更后同步更新本文件，保证文档与仓库一致。

## Work Station four-provider preview

- `proto/agents/v1/workstation.proto`: workspace ConnectRPC contract and generated Go/TypeScript bindings.
- `internal/app/workstation.go`: runtime wiring and bounded graceful shutdown.
- `internal/application/workstation_service.go`: membership, owner-only management and sanitized RPC errors.
- `internal/workstation/`: projection, credential/config CAS, durable claims and fenced snapshot publication.
- `internal/workstation/postgres/`: the PostgreSQL store. Scopes are rows of their connection; observations belong to a snapshot, and a scope names the snapshot readers see.
- `internal/workstation/{github,linear,gitlab,plane}/`: read-only fixed profiles, full-scan page resume and HTTP fixtures; GitHub adds incremental/ETag.
- `internal/workstation/outbound/`: approved HTTPS origin and public DNS-at-dial confinement.
- `internal/application/workstation_providers.go`: perconnection approved registry resolution and shared budget transport.
- `internal/application/workstation_host_service.go`: authenticated approved Plane choices and global-admin Host mutations.
- `internal/workstation/{memory,postgres,repotest}/`: storage implementations and shared behavioral contract.
- `front/src/features/work-station/`: the shared list and item sheet at `/work-station`, and connection/scope management for owners at `/work-station/connections`; `labels.ts` holds the wording and sync-state rules, with unit tests.
- `front/src/features/admin/git-hosts.tsx`: global Plane Host administration alongside approved Git hosts.
- `front/e2e/work-station.spec.ts`: browser fixture journeys; `.github/workflows/work-station-ui.yml` defines their CI job.
- `internal/workstation/acceptance/` and `docs/work-station-acceptance.md`: opt-in real read runner, B01–B16 evidence map and external acceptance blockers.
- `docs/work-station.md`: preview scope, operations and pending release acceptance.
