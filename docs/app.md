# Butter 功能总览

更新时间：2026-09-26

Butter 是基于 Butterfly 框架的 Agent 服务，核心使命是把多种入口（HTTP / ConnectRPC / gRPC / 即时消息 / 定时任务）统一编排为 Google ADK Agent 执行流，并提供配置化、热更新、多执行面、多租户与持久化运行时。

## 0. Workspace 多租户

- **Workspace 实体**：所有 Agent / Channel / MCP Server / Remote Agent / Model Provider / Notify Group / Agent File / Automation / API Token / Invocation / Automation Run / Workspace Memory Config 必须归属一个 workspace。`WorkspaceService` 暴露 workspace 与成员（`owner` / `admin` / `member`）的 CRUD。删除 workspace 会立即删掉其中的全部数据（包括 S3 里的内容）和凭证，无法恢复；只有 owner 和全局管理员可以删除，Dashboard 要求输入名称确认。mem0 里的记忆、Git 仓库里的内容等外部数据不受影响。
- **加入 workspace**：任何登录用户都可以创建 workspace，API Token 不行（没有 workspace 时的引导页，或侧边栏切换菜单里的 New workspace），创建者为 `owner`。`owner` 按准确的用户名添加成员，对方的用户名显示在其 Profile 页；用户列表仍只对全局管理员开放。
- **配额**（ADR-0024）：全局管理员可以限制每个用户创建的 workspace 数，以及每个 workspace 的 Agent、自动化和 Skill 数、同时运行数、24 小时内的运行次数和存储空间；默认都不限。分全局上限和单个 workspace 的上限，后者优先，改了马上生效。达到上限后只拒绝新的操作（恢复已删除的 Agent 也算新建），已有内容不受影响，正在运行的不会中断。workspace 算在创建者头上，删除后还占名额 24 小时；别的 owner 把创建者移出或降级后不再占他的名额，自己退出或降级则仍占；全局管理员不受这一项限制。
  - **运行**：每条消息、每次回答暂停的流程、自动化步骤的每次尝试各算一次运行。次数用完后仍可以回答已经暂停的流程。同一个会话里排队的消息只占一个名额。Redis 连不上时不限制。
  - **各入口**：Chat 在对话里说明原因并可以恢复输入；Telegram、Linear 和 Plane 在原对话里回复原因，消息不会排队也不会自动重跑；自动化在并发满时最多等 10 分钟，再记为失败。
  - **存储空间**：计入 Agent 文件保留的版本（每个文件最近 20 个，更早的自动删除）、Skill 的文件和会话里超过 16 KiB 的图片，不计文字和头像。满了以后不能再保存文件和发送图片；模型和工具新生成的图片不再保存，历史里改为一句说明，对话照常进行。
  - **Dashboard**：Manage → Usage（所有成员）看每一项的已用量、上限和存储明细，并可以在这里删除 Skill；Manage → Administration → Quotas（全局管理员）改全局上限和单个 workspace 的上限，调低前会列出已经超过的 workspace。手机 App 没有这两页，但被拒绝时会说明哪一项满了。
- **请求级别 workspace 选择**：客户端通过 `X-Workspace-ID` HTTP 头选择活跃 workspace；`AuthMiddleware` 校验该用户是 workspace 成员（全局 `admin` 角色旁路）。workspace-scoped RPC 缺失 header 时返回 `failed_precondition`；`AuthService` / `WorkspaceService` / `DashboardService` 不需要该 header，`DaemonService` 的配置、credential 签发、在线 daemon / task 查询需要 workspace，daemon 原生 gRPC `Connect` 由 daemon credential 自带 workspace。`SessionService.ReplySession` 建议带 header 以便 runner 在正确 workspace 解析 agent。
- **登录返回 workspace 列表**：`AuthService.Login` 在响应中带 `workspaces`，dashboard 登录后弹 workspace 选择器，把选中的 workspace 写入后续请求头。
- **API token 自带 workspace**：`CreateAPIToken` 时记录创建上下文的 workspace；用 API token 鉴权时直接绑定到 token 的 workspace，忽略 header。
- **DaemonRuntime 自带 workspace**：daemon 执行面是配置仓库中的 `DaemonRuntime` 资源，runtime token 绑定 workspace + daemon_runtime_id；daemon-backed RemoteAgent 在 runtime 上选择 `opencode` / `codex` 这类 ACP runtime。
- **默认 workspace 自举**：进程启动时若 `workspaces` 集合为空，会自动创建 slug 为 `default` 的 workspace，并把现有所有 user 加为 `owner`。
- **运行时行为**：runner / channel manager / automation scheduler 跨 workspace 拉平所有配置作为全局视图运行（runner 按 workspace 和名字区分 agent，不同 workspace 可以使用同名 agent；引用统一以 `agent_id` 解析，agent_id-only）；`ContextInfo.workspace_id` 把所属 workspace 沿调用链透传，写 invocation / automation run 时回填 workspace 与 `agent_id`。启动时运行只读的 Agent-ID cutover 校验器（`application.RunAgentIDCutoverVerifier`，替代已退役的 #213 启动回填）：仍按 legacy name 引用 agent 的 channel / automation 旧记录会被逐条 warning 日志报告（不再自动修补，也不阻断启动），并可通过 `VerifyAgentIDCutover` RPC 按需诊断。
- **System agent**：仍为全局注册，其 `list_agents` / `list_automations` / `list_automation_runs` 等读工具跨 workspace，写工具（`create_automation` / `update_automation` / `delete_automation` / `run_automation` 等）要求显式传入 `workspace_id` 参数，并与 Dashboard、Flutter、Workspace MCP 走同一套 `AutomationService` 校验与乐观锁。

## 1. Agent 编排

- **Agent ID 身份**：每个 Agent 由不可变、workspace 内唯一的 **Agent ID**（`agent_id`，slug 形如 `assistant`；规则 `^[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?$`，保留字 `user`/`system`/`admin`/`start`/`default`/`api`/`new`）标识，是所有引用（interactive 调用、channel/automation 绑定、A2A、OpenAI 兼容 API）的**唯一键**（agent_id-only）：调用/绑定时 `agent_id` 必填，缺失 → `InvalidArgument`，未知 → `NotFound`，绝不回退 name。`display_name` 是可变的 UI 显示名，不参与解析。旧的 `agent_name`（运行时名字）不再作为输入，仅保留为服务端回写的显示名与历史记录字段。`CreateAgent` 要求 `agent_id`；`(workspace_id, agent_id)` 也是持久层的逻辑主键（Get/Update/Delete/CAS 一律按 ID 定位，ADR-0010）。迁移期 RPC `AssignAgentID` / `GetMigrationReadiness` / `MigrateAgentsV2` 已退役（恒返回 `Unimplemented`）；`VerifyAgentIDCutover`（全局管理员）提供只读的 cutover 校验诊断。
- **多类型 Agent 构建**：通过 `agents.v1.Agent` 配置统一生成 ADK Agent，支持七种类型：
  - `AGENT_TYPE_LLM`：LLM Agent，支持 instruction、global instruction、input/output JSON schema、`output_key`、`context_guard`、`include_contents` 等参数。
  - `AGENT_TYPE_LOOP`：Loop workflow，支持 `max_iterations`。
  - `AGENT_TYPE_SEQUENTIAL`：顺序 workflow。
  - `AGENT_TYPE_PARALLEL`：并行 workflow。
  - `AGENT_TYPE_WORKFLOW`：图 workflow（见下方 §1.1）。
  - `AGENT_TYPE_PI`：由 workspace 内注册的 ButterBox 承载的 pi coding agent（见下方 §1.2）。
  - `AGENT_TYPE_CURSOR`：由同一类 ButterBox 通过 CursorService 承载的 Cursor agent（见下方 §1.3）。
- **LLM ContextGuard**：ContextGuard 是 LLM Agent 的可选输入上下文管理策略，不会因为模型配置了上下文容量而自动启用。界面提供 Off、Token Threshold 和 Sliding Window 三种模式。Threshold 可设置 Agent Context Override（`config.context_guard.max_tokens`），它表示输入上下文窗口覆盖值，不是 maximum output tokens；留空或 0 时继承本次实际选中 Model 的元数据。Sliding Window 用 `max_turns` 表示内容条目上限，留空或 0 保持已有的 20 条默认值，并使用本次实际选中 Model 的容量做压缩后安全检查。两种策略的专属字段不能混用，策略必须明确；负值和不支持的 Agent 类型会在保存时拒绝。ContextGuard 只适用于 LLM 或 legacy unspecified（按 LLM 构建）Agent，Loop、Sequential、Parallel、Workflow、Pi 与 Cursor 的上下文策略由实际执行模型的子 Agent 或 Box 管理。Effective Context Window 依次取 Agent Context Override、实际 Model ID 的配置容量、内置元数据、未知模型 128,000 回退值；有效窗口使用现有 ContextGuard 安全缓冲：小于 200,000 tokens 时保留 20%，达到或超过该值时保留固定 20,000 tokens，因此配置值不是 provider 的硬限制。
- **子 Agent 与委派（V2 ID 组合）**：新 Agent 通过 `child_agent_ids` 按 Agent ID 引用独立的子 Agent 记录，结合 `description` 用于 LLM 子 Agent 委派；`CreateAgent` 拒绝内联 `sub_agents`，`UpdateAgent` 也拒绝修改内联 `sub_agents`（未变更的历史记录可原样往返，但构建时从不消费内联树——子 Agent 只来自 `child_agent_ids`）。
- **Labels / Metadata**：每个 Agent 可携带 `labels`、`metadata`，用于路由与索引。
- **内置系统 Agent**：进程启动时注册 built-in system agent，便于诊断和管理类操作。

### 1.1 Workflow Agent（图工作流）

Workflow Agent 是第五种 agent 类型，将有向图（节点 + 边）声明在配置中，由 ADK v2 workflow engine 执行（ADR 0001）。区别于 Loop/Sequential/Parallel 的线性/树形模型，Workflow Agent 支持分支、扇出/汇入和人工审批暂停。

**节点类型（Phase 1）：**

| Kind | 行为 |
|------|------|
| `AGENT` | 运行一个 agent，必须用 `agent_id` 引用独立 Agent；legacy `agent` 名字字段不再解析 |
| `HUMAN_INPUT` | 暂停 workflow（Interrupt），向人类提出 `question`，收到回复后恢复 |
| `ROUTER` | 按 input text 与 outgoing edge route label 的修剪、大小写不敏感精确匹配选择分支 |
| `JOIN` | 扇入屏障，等待所有前驱完成后聚合输出 |

**边与路由：**
- `from` 为 `"START"` 表示图的入口边。
- `route` 非空时，边仅在来源节点输出匹配时触发；`is_default: true` 的边接收未匹配输出。
- Router 节点必须有一条 default outgoing edge，否则保存时校验失败。

**Parallel Worker：** AGENT 节点可标记 `parallel_worker: true`，对 list 类型输入并发扇出执行，支持 retry 和 timeout。

**人工审批暂停/恢复（ADR 0002）：**
- HUMAN_INPUT 节点暂停 workflow，question 作为回复文本通过当前入口（chat channel / dashboard StreamAgent / automation 的 delivery 目标，包括 Telegram Destination）投递给人类。
- 同一 session 上的下一条纯文本消息自动作为最老 pending Interrupt 的回复（隐式 FIFO 恢复）。
- 删除 session 可放弃暂停中的 workflow。
- 暂停状态存储在 session events 中（ADK 把 workflow run state 写在 session state），进程重启后可恢复。

**Human Input 表单（A2UI，issue #350，ADR-0014）：**
- HUMAN_INPUT 节点可选配置 `form`：标题与最多 20 个有序字段（文本字段最长 2000 字符；单选字段最多 50 个固定选项）。保存 Agent 和构建 Workflow Agent 时都会校验（重复/非法字段名、空标签、非法选项、类型与长度），dashboard 的 Agent 编辑页可直接增删、排序字段和选项。空配置保持原有纯文本问题。
- 节点暂停时，表单定义、surface、提交 token 与 Interrupt ID 的绑定随 request-input 事件一起持久化；之后修改配置不影响已展示表单的规则。
- 支持 A2UI 的 AG-UI 客户端（dashboard 的 Chat）看到服务端生成的表单；提交经服务端校验后，按配置字段顺序编码为 JSON 对象文本，作为该 Interrupt 的普通字符串回复——下游节点收到的仍是文本（ADK 恢复时会解析 JSON：AGENT 后继收到按字母序重新编码的 JSON 文本，ROUTER 后继按该 JSON 文本匹配 route label，通常走 default edge）。
- 其他入口（Telegram、automation 投递、不支持 A2UI 的客户端）收到问题文本 + 字段填写说明，可直接用文字或 JSON 文本回答；表单规则只约束表单提交，纯文本与 FIFO 语义不变。

**配置校验：** `CreateAgent` / `UpdateAgent` 在保存时校验图结构——未声明的节点引用、重复名称、Router 缺少 default edge、routed edge 指向 JOIN、非法 Human Input 表单等均被拒绝。

### 1.2 Pi Agent（ButterBox 执行）

Pi Agent 是绑定一个 ButterBox 与工作目录的叶子 Agent（ADR-0011）。Dashboard 的 Agent
表单可以选择 ButterBox、填写工作目录、从该 box 的 catalog 选择或手填 model，并配置
thinking level 与单轮最长运行时间（未填默认 1800 秒，`0` 表示不限时）。同一 Butter
session × Agent 会复用同一个 pi session，因此多轮对话保留上下文；更换 box 或工作目录
会创建新的 pi session，不迁移旧状态。

职责边界是 **Butter 决定在哪里运行，pi 决定如何工作**：Butter 负责 workspace 隔离、
Agent/Destination 路由、会话身份、取消与超时、图片传递以及 ButterBox credential；pi 在
box 上决定 provider/model/thinking 行为，并从工作目录的 `AGENTS.md`、`.pi/`、extensions
和 skills 获得指令与工具。因此 Pi Agent 不接受 Butter 侧 instruction、MCP、Skill、文件
挂载、context guard 或 remote-agent 配置。

Telegram Destination 可以把 Pi Agent 作为默认或可切换 Agent。消息与照片仍在原 Forum
Topic 内投递；切换到别的 Agent 再切回时，会恢复该 Pi Agent 自己的 topic 会话。Pi 的
model 不属于 Butter ModelProvider，Pi 生效期间 `/model` 固定为锁定状态，不会把
Destination 的 model override 传给 pi。

### 1.3 Cursor Agent（ButterBox 执行）

Cursor Agent 与 Pi Agent 同构（ADR-0012）：绑定一个 ButterBox 与工作目录的叶子 Agent，
由 box 上的 CursorService（封装 `cursor-sdk-bridge`）运行 Cursor 的 agent loop。表单可以
选择 ButterBox、填写工作目录、从该 box 的 Cursor model catalog 选择或手填 model（留空用
Cursor 默认）、选择模式（`agent` 默认 / `plan`），以及单轮最长运行时间（未填默认 1800
秒，`0` 表示不限时）。同一 Butter session × Agent 复用同一个 Cursor session；更换 box 或
工作目录会创建新 session。

Cursor 的规则与工具在 box 上配置（工作目录的 `.cursor/rules`、`mcp.json`），Cursor API
key 由 box 的 `CURSOR_API_KEY` 环境变量提供，Butter 不保存。因此 Cursor Agent 同样拒绝
Butter 侧 instruction、MCP、Skill、文件挂载、context guard 与 remote-agent 配置。key 缺失
或无效时会返回提示去 box 上设置 `CURSOR_API_KEY` 的错误。Telegram 中 Cursor Agent 生效
期间 `/model` 同样锁定；Automation 与 Workflow 节点可以直接引用 Cursor Agent，节点超时与
`max_run_seconds` 取较早者。一个 ButterBox 被 Pi 或 Cursor Agent 引用时不可删除。

## 2. 模型管理

- **模型别名与 Provider 解析**：通过 `model_providers` 配置把别名（如 `flash`）映射到具体模型。别名只用于选择；OpenAI-compatible 与 Gemini adapter 都把解析后的实际 `ModelConfig.name` 写入 ADK 请求，容量 lookup 和日志不会为 alias 建第二套命名空间。
- **OpenAI API 协议**：Provider 新建／编辑页可选 Chat Completions 或 Responses API，列表显示生效协议。两者均使用 ADK v2.8 原生适配器，协议应用于该 Provider 下全部模型；旧记录 `openai_api` 未设置时保持 Chat Completions，无需迁移。Gemini 不显示此选项，切换类型后不携带 OpenAI 专属配置；后端拒绝未知协议及非 OpenAI Provider 的非空协议。更新沿现有 reload 路径生效，保留会话历史。endpoint 必须支持所选协议，失败时不会自动切换协议重试；不同模型如需不同协议可拆分 Provider。
- **Model Context Capacity**：每个 Provider Model 行可选填输入上下文容量 `context_window_tokens`；0 或留空表示继续使用内置 Crush/catwalk 元数据，未知模型最终回退到 128,000 tokens。该值只描述模型元数据，不是 maximum output tokens，也不会提高 provider 实际接受的上限。
- **ContextGuard 继承**：只有显式启用 ContextGuard 的 LLM Agent 才使用模型容量。Threshold 未设置 Agent Context Override 时继承本次实际选中 Model 的容量；Sliding Window 仍由 `max_turns` 触发，但使用该容量执行压缩后的安全与重试计算。容量进入现有安全缓冲，因此名义值不是精确压缩触发点或 provider 端硬限制。
- **冲突与热更新**：扁平运行时中相同实际 Model ID 的非零容量必须一致，0 不参与冲突；冲突会以包含 Model ID 和排序后数值的确定性错误拒绝 runner 构建或 reload。Model Provider 更新沿现有 reload 路径重建 registry 与 plugin，推进 runtime generation 并清空 runner / model override cache；与 reload 并发的旧 generation cache build 会被丢弃并重试。reload 失败时回滚数据库配置并重新加载旧运行时，无需迁移或重启，session 历史、ContextGuard state key 与 compaction 通知契约均不变。
- **运行时 Model Override**：渠道/调用方可在调用时指定 `model_override`；Runner 会解析 alias、clone 配置、替换为实际 Model ID 并缓存 override 后的 Agent 实例。未配置 Agent Context Override 时，本轮容量跟随 override Model；已配置时 Agent 值继续生效，不会被 Model 容量 clamp。
- **选择示例**：默认实际模型 `custom-large` 配置 64,000 且 Agent 未覆盖时取 64,000；默认引用 alias `fast` 时先解析到 `vendor-fast-v3` 再查它的容量；Threshold Agent 配置 48,000 时始终取 48,000；无 Agent 覆盖但本轮 `model_override=small` 时改取 `small` 对应实际模型的容量，而不是默认模型容量。
- **安全日志**：每次受管 model callback 在 ContextGuard 前记录 Agent、strategy、实际 Model ID、`agent|model|embedded|fallback` 来源、两个配置值与 Effective Context Window；不记录 prompt、summary、state、tool 或消息 payload。
- **OpenAI 兼容性**：运行时使用 ADK Go v2.8 原生 `openaimodel`，Provider 可选择 Chat Completions 或 Responses API。v2.1.0 时的迁移评估和历史限制见 `docs/research/adk-go-v2.1-openai.md`。
- **Langfuse Tracing**：运行时初始化 Langfuse plugin 支持模型调用追踪。
- **Model Group（模型组）**：在同一 Workspace 内把多个 Provider 上的**实际模型名**组成有序 failover 池，对外用一个固定引用 `group:<group_id>` 选择（`group_id` 为服务端生成的 UUID，显示名称可改且不参与引用）。Dashboard 在 `/model-groups` 提供列表、创建与编辑页（成员顺序、`first_output_timeout_seconds`，0 表示默认 60 秒，上限 3600）。产品侧每个模型选择器都会列出 Model Group（与 alias 并列）；具体选择器 UI 由并行中的前端票完善。运行时按 **Group Rotation** 在每次 `GenerateContent` 开始时轮换起始成员（含 tool 结果后的新一轮）；仅在尚未向下游输出 text 或 function-call 之前，才在成员之间做 **Pre-output Failover**（连接错误、首包超时、429/5xx、鉴权失败、不可用模型，以及上下文/图片/工具相关的明确 4xx 等，见 ADR-0019）。一旦已有输出，错误原样中断，不会换成员重放。全部成员在输出前失败时返回 `group <name> exhausted: [provider/model: reason, …]`。**Group Context Capacity** 取各成员已知容量的最小值（未知成员不参与；全无已知值时与单模型相同回退 128,000）；Agent Context Override 仍优先。成员 LLM 关闭 SDK 自动重试；直接选中的单模型保持原有重试策略。删除组或改动 Provider/模型若会破坏引用或成员解析，会被拒绝并列出关联资源或组名。

## 3. MCP 工具集

- **共享 MCP Server 配置**：通过 `MCPServerService` CRUD 管理共享 MCP Server。
- **多种 Transport**：
  - `MCP_SERVER_TRANSPORT_STREAMABLE_HTTP`
  - `MCP_SERVER_TRANSPORT_SSE`
- **工具白名单**：`tool_filter` 控制对外暴露的 MCP 工具。
- **凭据只发给 Server 自己的地址**：地址指 `url` 的协议、主机和端口。Header 和 OAuth token 不会随重定向（或 SSE Server 给出的消息端点）发到别的地址，唯一的例外是同一主机从 `http` 升级到 `https`；Server 换了域名时，要把 `url` 改成新地址。OAuth 授权绑定授权时的地址，`url` 改到别的地址后需要重新授权。改到别的地址时不能沿用已保存的凭据，要重新填写。连接错误里只显示地址，不显示完整的 `url`，因为路径和参数里可能有密钥；工具自己返回的错误原样保留。早期版本的 Web 可能已经把预设的 Header 覆盖成 `***`，重新安装预设或重新填写即可恢复。
- **凭据只写不读**：保存后，Header 的值和 OAuth `client_secret` 在任何接口里都只显示 `***`，owner、admin 和 API token 也一样，Header 的名称照常显示。编辑时不填就保留原值（`UpdateMCPServerKeepingCredentials`）；把 `***` 当成值提交会被拒绝。需要在别处使用的 token 请自己另外保存。`url` 因为要编辑，仍会完整显示，所以不要把密钥写在 URL 里。例外是全局预设：全局管理员仍能看到里面的凭据。直接写在 Agent 配置里的 Server（`mcp_servers`）也不在此列，其中的凭据仍会显示。
- **OAuth token 的加密**：token 和 client secret 加密后存在数据库里。不用配置密钥：默认用数据库的主密钥，和 Telegram、Linear 的凭据一样。这把密钥和密文在同一个库里，挡不住整个数据库或备份泄露；在意这一点就在配置文件里设 `mcp_oauth.encryption_key`（32 字节，例如 `openssl rand -hex 32`）。
  - 后来才设：已有的授权照常使用，下一次刷新 token 时换成这把密钥。
  - 去掉：用它加密的 Server 显示需要重新授权，把原来的值加回去就恢复。换成别的值：要重新授权。
  - 密钥不能在 Dashboard 里查看或修改。
- **Server ID**：新建时只能用 1–64 个小写字母、数字和连字符，因为它会出现在 MCP Gateway 的地址里。已有的其他 ID 仍然有效。
- **单点故障降级**：某个 MCP Server 连不上（连接被拒、握手失败、OAuth 令牌需重新授权等）时不会让整轮 Agent 运行失败：该 Server 的工具被跳过并记一条 warning，其余 Server 的工具照常提供给模型；Server 恢复后其工具在下次列取时重新出现。ADK 在每次模型调用前都会重新列取工具集，列取报错会导致整轮失败，因此降级发生在列取阶段。
- **同名工具去重**：ADK 不允许两个工具同名，多个 MCP Server 暴露同名工具时运行时会确定性重命名冲突项：冲突的工具改为 `<server>__<tool>`（server 名按提供商要求清洗），仍重复时再追加 `__2`、`__3`…；未冲突的工具保持原名。命名只取决于 Agent 的 server 顺序与各 server 的工具列表，同一配置每次结果一致。
- **Agent 关联方式**：Agent 可通过 `mcp_servers`（内联）或 `mcp_server_ids`（引用共享配置）挂载 MCP 工具集。
- **Code Mode**：`config.mcp_code_mode = true` 时，Agent 不再把每个 MCP 工具逐个交给模型，而是只提供一个 `codemode` 工具（`internal/mcpcodemode`）。模型写一段 JavaScript 函数体，在沙箱里发现并调用 MCP 工具，只有脚本 `return` 的值回到对话，所以大结果可以在脚本里过滤、聚合后再返回，多个工具调用也不必逐轮往返。这与 Pi 内置的 Code Mode 思路一致，但作用于 Butter 自己管理的 MCP 工具；Pi Agent 的 MCP 仍在 ButterBox 一侧配置（ADR-0011），`mcp_code_mode` 在 PI / CURSOR Agent 上写入即被拒绝。
  - **沙箱 API**（全部同步）：`tools.<name>(args)` 调用工具并返回其 output（失败时抛异常）；`callTool(name, args)`；`callTools([{name, args}])` 并发执行并返回 `[{ok, result|error}]`；`searchTools(query)`、`describeTool(name)`、`ALL_TOOLS` 用于发现；`console.log` 的输出随结果返回。名字沿用上面去重后的工具名。
  - **工具描述**：`codemode` 的描述里按当前可用工具列出 `名称(参数): 首行说明`（最多 60 个，其余通过 `searchTools` 查找），所以某个 MCP Server 不可达时它的工具会自然从列表里消失。没有任何可用工具时不提供 `codemode`。
  - **限制**：单次脚本 60 秒（含工具调用，随 turn 取消）、至多 100 次工具调用、脚本 32 KiB、返回 JSON 32 KiB（超出截断并标记 `truncated`）、日志 8 KiB、`callTools` 并发 8、调用栈 256。脚本失败（含空脚本、非字符串、超长）不是工具错误：结果里带 `error` 与已产生的 `logs`，模型可以据此修正。
  - **安全边界**：沙箱是 goja（纯 Go ECMAScript），没有 `require`、`fetch`、`process`、文件或网络；脚本只能通过 `tools` 调用该 Agent 已挂载（并经 `tool_filter` 过滤）的 MCP 工具，凭证、OAuth 与超时仍由原来的 MCP 工具集处理。工具调用在独立 goroutine 里执行，脚本截止时间到了即返回，即使某个工具无视 context 也不会拖住 turn（它的迟到结果被丢弃）。goja 本身没有内存上限，所以另有一个堆增长看门狗（每 25ms 检查进程 live heap，自脚本开始增长超过 512 MiB 即中断脚本）：它能拦住循环里持续堆数据的脚本，但不能拦住单次就超过上限的分配（例如超大字符串），且按进程统计、不区分脚本。这弱于 Pi 的 QuickJS 沙箱（有硬内存上限）；要在不可信共享 workspace 上开启，需要换成带内存限制的引擎或把执行放进子进程。`mcp_code_mode` 只能用于 LLM Agent，Loop / Sequential / Parallel / Workflow 在创建与更新时会被拒绝。
- **按需加载（MCP Tool Search）**：`config.mcp_tool_search = true` 时，Agent 首轮不再把所有 MCP 工具的 schema 都交给模型，而是只声明各 Server 的 Eager 工具（`MCPServer.eager_tools`）加上 ADK 自带的 `search_tools`（`google.golang.org/adk/v2/tool/toolsearch`）。模型用 `search_tools` 按自然语言、`select:名称1,名称2` 或名称正则发现其余工具，被发现的工具从**下一个模型步骤**起作为原生工具声明并直接调用（不自建 `call_mcp_tool`，调用仍走原来的 MCP 工具集，所以重命名、`tool_filter`、OAuth、超时都不变）。
  - **Dashboard**：Agent 创建/编辑页的 MCP Servers 卡片里有 **Tool Search** 开关（与 **Code Mode** 互斥，打开一个会自动关闭另一个，仅 LLM Agent 可用）；MCP Server 编辑页的 **Tool Search → Eager tools** 文本框每行一个工具名（取 server 自己报告的原始名，空行和重复项会被去掉，留空即全部按需加载）。保存 MCP Server 时表单里没有的 `tool_filter` 保持不变。
  - **默认与回退**：默认 `false`，行为与之前完全一致（全部 MCP 工具原生、首轮即可用）。把开关改回 `false`（或清空）即可回退，已存会话里残留的发现记录无害，会被忽略。`mcp_tool_search` 与 `mcp_code_mode` 互斥（两个都为 `true` 在创建/更新/patch 时被拒绝，已存在的此类配置在构建 Agent 时报错）；它同样只能用于 LLM Agent，Loop / Sequential / Parallel / Workflow 写入即被拒绝，PI / CURSOR 的 MCP 在 ButterBox 一侧，也会被拒绝。没有任何 MCP Server 的 Agent 不受影响。
  - **Eager 名单**：`MCPServer.eager_tools` 列的是 Server 自己报告的**原始工具名**，按 Server 解析，所以多个 Server 暴露同名工具、被运行时改名为 `<server>__<tool>` 后，仍只匹配到名单所属 Server 的那一个。名单里没有被该 Server 列出的名字、或被 `tool_filter` 排除的名字会被忽略；名单覆盖全部可用工具时不提供 `search_tools`。名单只在开关打开时生效。名字为空的条目在写入时被拒绝。
  - **权限**：`search_tools` 只在已经过 `tool_filter` 过滤的列表里搜索，被过滤的工具既不会被发现，也不会被声明；即使它的名字被写进会话的发现状态，或模型直接按名字调用，也只会得到“没有该工具”。一个 MCP 工具若恰好叫 `search_tools`，会被改名为 `<server>__search_tools`，不会与搜索工具冲突。
  - **发现状态与下线**：发现记录保存在会话 state（键为 `tool_search:discovered:<agent>:<tool>`，按 Agent 区分）。某个 Server 不再列出的工具（下线、Server 不可达）即使曾被发现也不再声明，恢复列出后重新出现。已发现的工具按发现顺序追加在固定的 Eager 工具之后，列表只在尾部增长，尽量保住提供商的 prompt cache。
- **连接生命周期**：MCP 工具的 streamable HTTP / SSE 会话由构建该 Agent 树时返回的 `agent.Resources` 持有，一棵树的 resources 只有一个 owner。registry reload、`RegisterAgent` / `RegisterAgentWithBuilder` 覆盖同名 Agent、model override 缓存被替换、以及服务关闭都会关闭旧连接；正在运行的一轮持有引用，连接等该轮结束后才真正关闭，因此 reload 不会掐断进行中的 turn。构建中途失败时，已建立的 MCP toolset 也会回滚关闭。

### 3.1 MCP Gateway（客户端用专用 key 访问，ADR-0023）

Claude Code、Cursor 等客户端不必再各自保存每个 MCP 的真实 token：它们用一个专用 key 连接 Butter，由 Butter 带上真实凭据转发到 workspace 的 MCP Server，并记录每次工具调用。需要 OAuth 的 Server（例如 Notion）只要在 Dashboard 授权一次，所有客户端都能用，token 到期由 Butter 刷新。

**设置步骤**

1. 在 MCP Servers 里添加 Server，传输方式选 Streamable HTTP；需要 OAuth 的先完成授权。全局预设要先安装到 workspace。
2. 由 owner 或 admin 在 Manage 的 **MCP Gateway keys** 创建 key，选择它能用的 Server 和工具。建议每个客户端一个 key，方便单独吊销和在日志里区分。
3. 把 key 填进客户端。key 只在创建时显示一次，页面会同时给出 Claude Code 的命令和 Cursor 的配置，复制即可。手动配置见 [api.md](api.md#mcp-gateway)。

每个 Server 一个地址：`/api/workspaces/<workspace_id>/mcp-gateway/<server_id>`，工具名保持不变。key 放在 `Authorization: Bearer <key>` 或 `X-MCP-Key: <key>` 里，两个都有时只认后者。

**key 能做什么**

- 逐个 Server 指定工具，或明确选择“全部工具”（以后新增的工具也包含在内）。什么都不选就什么都不能用，这和 `tool_filter` 相反：后者留空表示全部允许。两者同时生效，只有都允许的工具才能用。
- 未授权的工具不会出现在列表里，直接调用会被拒绝，和不存在的工具得到同样的回答。
- key 只能访问 gateway；登录会话、root token 和 API token 也不能用在 gateway 上。
- 可以设置过期时间，也可以随时吊销，吊销后不能恢复。吊销、修改范围和修改 `tool_filter` 都从下一个请求起生效，在所有 Pod 上都一样。
- 任何成员都能查看 key 的列表（只有前 12 个字符），创建、修改和吊销需要 owner 或 admin。
- 删除 Server 后，用过这个 ID 的 key 就连不上它了；以后再建同一个 ID 的 Server，旧 key 也不会自动获得权限，需要重新授权。

**记录什么，不记录什么**

- 每次 `tools/call` 和 `tools/list` 一条：时间、耗时、key、Server、工具、结果和脱敏后的参数。被拒绝的调用也会记录，格式本身无效的消息（批量请求、重复的字段名等）除外。owner 和 admin 可以在 **MCP Gateway log** 里按 key、Server、工具、结果和时间筛选。
- 结果有六种：成功、工具报错、上游失败（连不上、超时、凭据失效等）、被拒绝、等待补充输入、已中断。
- **不记录**：工具返回的内容、上游的错误原文（只有简短的错误码），以及用无效 key 发来的请求（最多在进程日志里留一行）。
- **参数脱敏有限**：名称像 `password`、`token`、`secret` 的字段会整个去掉，其他文本里能认出的密钥格式也会去掉，然后截断到 4096 字节。写在普通字段里、又认不出格式的敏感内容仍会留下。
- 保留天数在每个 MCP Server 上单独设置（`gateway_log_retention_days`，1–365 天，默认 30），在它的编辑页填写，那里也显示 gateway 地址。修改只影响之后的记录，只有 owner 和 admin 能改。
- 记录在回答发出之后才写入，写入失败不影响调用，只在进程日志里警告；进程被强行终止时，进行中的调用没有记录。所以它适合排查和了解用量，不能当作完整的审计证据。

**限制**

- 只支持 Streamable HTTP 的 Server，不支持 SSE 和 stdio；只转发工具相关的方法，`resources`、`prompts` 和工具列表变化的通知都不转发。多个 Server 不会合并成一个地址。
- 请求最大 4 MiB。Server 设置了 `timeout_seconds` 时，它限制一次调用的总时长；没有设置时，连续 5 分钟没有数据才断开。
- 同一个 Server 的所有 key 在上游共用一个身份，上游分不出是哪个客户端，只能看 Butter 的日志。
- 普通成员仍然可以修改 MCP Server，因此能影响已有 key 连到哪里、能用哪些工具。需要严格限制的 key 请逐个列出工具，不要选“全部工具”。
- Butter 自己的 Agent 不经过 gateway，它们的 MCP 调用不在这份日志里。
- Flutter App 没有 key 管理和日志页面。

### 3.2 Workspace MCP（让外部客户端读写 Butter）

`/api/workspaces/<workspace_id>/mcp` 把 workspace 本身作为一个 MCP Server 提供给 Claude Code 等客户端：可以查看 Agent、MCP Server、Automation 及其运行记录和 Agent 文件。写入需要专用 token，由 workspace owner 或全局管理员在 Dashboard 的 **API Tokens** 里勾选后生成，两项可以同时勾选：

- **Allow editing automations through MCP**（`mcp:automations:write`）：创建、运行、修改 Automation。
- **Allow editing agents through MCP**（`mcp:agents:write`）：用 `update_agent` 修改已有 Agent 的指令、模型、工具引用等配置，从下一轮对话起生效。校验与 Dashboard 相同；如果在读取之后有人保存过，会拒绝写入并要求重新读取；Agent 无法用新配置重建时自动回滚。

`update_agent` 不能创建或删除 Agent，也不能修改内联 `mcp_servers`、`metadata` 和对外协议开关（A2A / OpenAI / AG-UI），这些请在 Dashboard 里改。Agent Content 由 Git 仓库管理的 workspace 里，描述和指令要在仓库里改。能改 Agent 的 token 可以让 Agent 使用 workspace 里的任何 MCP Server 和 Skill，请像 owner 权限一样保管。

## 4. Skills（技能）

- **什么是 Skill**：workspace 级共享的能力包，遵循 agentskills.io 规范——一个 `SKILL.md`（frontmatter + 指令正文）加可选的资源文件（`references/`、`assets/`、`scripts/` 三类目录）。通过 `SkillService` CRUD 管理，内容存储遵循 ADR 0004（元数据入数据库、正文与资源入 ContentStore/S3）。
- **名字即标识**：Skill 以规范校验过的 `name`（每 workspace 内唯一）为唯一标识，没有单独生成的 ID；写入时 frontmatter 里的 `name` 必须与请求一致，改名等于删除重建。
- **Agent 关联方式**：Agent 在配置里通过 `skills`（名字列表）挂载；空列表表示不附加技能工具集。引用了不存在的技能会在运行时静默忽略（与 `mcp_server_ids` 一致的宽松语义）。
- **三个运行时工具**：技能工具集向模型暴露 `list_skills`（列出可用技能目录）、`load_skill`（载入某技能的指令正文）、`load_skill_resource`（读取某技能 `references/`、`assets/`、`scripts/` 下的资源文件）。
- **编辑即时生效**：Source adapter 每次请求实时查库，技能改动无需重建 Agent，下一轮 LLM 调用即生效。
- **限额**：`SKILL.md` 默认 ≤ 256 KiB（`skills.max_skill_md_bytes` 可配）；单个资源 ≤ 10 MiB（与 ADK 读取上限对齐，固定不可配）；每技能默认 ≤ 100 个资源（`skills.max_resources_per_skill` 可配，覆写同一路径不计入）。资源路径必须落在三个规范目录内，`..` 穿越、反斜杠、绝对路径一律拒绝。
- **技能编写要点**：`SKILL.md` frontmatter 至少需要 `name`（须与技能名一致）与 `description`；**`description` 直接决定模型是否选用该技能**——它会被注入每轮 LLM 请求的系统指令中作为技能目录，因此应写清「这个技能在什么场景下用来做什么」。`license`、`compatibility`、`metadata`、`allowed-tools` 会被解析存储（`allowed-tools` 仅记录、不强制）。

## 5. 远程 Agent

- **A2A 协议**：`REMOTE_AGENT_PROTOCOL_A2A`，通过 `url` 调用远程 ADK Agent。
- **Daemon 协议**：`REMOTE_AGENT_PROTOCOL_DAEMON`，在当前 workspace 内通过 `daemon_runtime_id` 找到在线 runtime，并用 `acp_runtime` 选择 `opencode` / `codex` adapter；`daemon.Bridge` 把 ADK invocation 转成带 `workspace_id` 的 `DaemonTask`，等 daemon 回传 terminal update 后生成 ADK final event。
- **OpenCode HTTP 协议**：`REMOTE_AGENT_PROTOCOL_OPENCODE_HTTP`，直接调用一个长期运行的 `opencode serve` HTTP server。`url` 指向 server 地址，可选 `username` / `password` 走 HTTP Basic Auth，可选 `opencode_agent` / `opencode_model` 在请求中指定远端 agent 与 model。`opencode.Bridge` 每次调用建一个一次性 opencode session（`POST /session`），把 user input 转成 `POST /session/:id/message`，拼接返回 message 的 text parts 作为 final event；context 取消时调用 `POST /session/:id/abort`。
- **断连/取消**：连接断开时活跃任务会收到失败更新；context 取消时 daemon 协议下发 `CancelTask`，opencode HTTP 协议下发 `/abort`。

## 6. Daemon 执行面

- **反向连接架构**：daemon client（`cmd/butter-daemon --url http://localhost:8081/api --token <runtime-token>`）主动连接服务端 `DaemonConnectorService.Connect`，用 workspace-scoped runtime token 鉴权，注册 `DaemonInfo` 与支持的 `acp_runtimes`。
- **DB 配置优先**：daemon 必须先通过 `DaemonService.CreateDaemonRuntime` 写入 workspace runtime，再通过 `CreateDaemonRuntimeToken` 生成 worker token。服务端用 token 决定 authoritative workspace + daemon_runtime_id；同一 workspace/runtime 同时只允许一个 daemon 连接。
- **任务下发与执行**：服务端通过 `daemon.GRPCHandler` / `Registry` / `Connection` / `Bridge` 把任务下发到 daemon，daemon 根据 `DaemonTask.acp_runtime` 选择本地 ACP executor 后回传 `DaemonTaskUpdate`。opencode/codex 分别通过 `opencode acp` / `codex-acp` 这类 ACP stdio 入口接入。
- **h2c 入口**：daemon worker 连接使用独立 `:8081` h2c 端口，路径为 `/api/agents.v1.DaemonConnectorService/Connect`。

## 7. 多入口接入

### HTTP（Gin）

- `GET /ping`：健康检查，免鉴权。
- `GET /a2a/:agent_ref/.well-known/agent.json`：A2A agent card（仅有 agent_id 且 `enable_a2a: true` 的 Agent）；`:agent_ref` **即** agent_id（legacy name 匹配已移除），card 广告 agent_id URL。解析严格限定在**调用方所属 Workspace** 内（`X-Workspace-ID` 经成员校验，或 API token 绑定的 workspace）：缺少 workspace 返回 400，不同 Workspace 下相同的 `agent_id` 各自路由到本 Workspace 的 Agent，其他 Workspace 的 Agent 与不存在/未开启的 Agent 无法区分（404 / JSON-RPC `-32001`）。
- `POST /a2a/:agent_ref`：A2A JSON-RPC `tasks/send`。
- `GET /api/v1/models` / `POST /api/v1/chat/completions`：OpenAI 兼容 API（仅 `enable_openai_api: true` 的 Agent）；`model` 字段**即** agent_id（legacy name 查找已移除），`/v1/models` 只列出有 agent_id 的 agent。
- `POST /api/uploads/*`：头像/静态资源 multipart 上传（REST，非 Connect）。没有在用的头像和图标只保留最新 10 个；见 `docs/storage.md`。
- `POST /api/agui/:agent_id`：AG-UI 协议入口，SSE 流式返回 AG-UI 事件；同一 thread 跨 Pod 串行。
  - **谁能访问哪个 Agent**：登录的 dashboard 用户可以访问 Workspace 内任何 runner 能运行的 Agent，不需要 `enable_agui`，所以 dashboard 的 Chat 能打开任何 Agent。API token 和 root token 只能访问 `enable_agui: true` 的 Agent：这个开关表示程序化 AG-UI 访问，与 `enable_a2a`、`enable_openai_api` 一样。其余情况，以及 runner 无法运行的 Agent（创建中、删除中、已删除或尚未加载），都在打开流之前返回 404。
  - **thread 跟随它的 Agent**：thread 首次运行时绑定该 Agent，之后通过其他 Agent 的路由运行它，会在打开流之前返回 403（“threadId belongs to another agent; start a new thread”），不运行，也不追加任何事件。A2UI 之前创建、没有绑定的 thread 不记录 Agent，仍可用任何 Agent 运行。
- `GET /api/agui/:agent_id/threads/:thread_id/ui`：A2UI UI 快照，返回该 thread 当前的只读结果卡片与未回答的表单，不运行 Agent。
- `GET /api/agui/:agent_id/threads/:thread_id/messages`：thread 历史，把会话还原成 AG-UI 消息，并返回仍待回答的 Interrupt，以及每个卡片/表单出自哪条回答。不运行 Agent，鉴权与绑定规则同 UI 快照。
- 两个读取都不加锁，也不等运行结束：运行中立即返回 `running`，只给出运行开始前的对话和启动它的那一轮（快照里的卡片与表单也是这一刻的样子），运行的其余内容由运行本身送达。最近一次运行失败或被停止时，历史附带 `lastRun`（状态、原因与用户发送的文字），刷新后仍能看到结果并重新填入输入；之后的运行成功即消失。
- `GET /api/agui/:agent_id/threads/:thread_id/run`：重新跟随一次 detached run（刷新之后，或在另一台设备、另一个 Pod 上打开 thread 时）。detached run 的事件写进一条有上限、短期保留的 Run Log（有 Redis 时是 Redis Stream），POST 响应和这个端点都从 `RUN_STARTED` 重放它并跟到运行结束，所以实时观看与重放看到的是同一串事件。没有可跟随的日志时返回 204（thread 空闲、运行结束已超过 5 分钟、运行未 opt-in，或 thread 已删除）；跟不到运行结束时（日志超出上限或已过期、运行所在的服务挂掉）以 `CUSTOM butter.fallback` 结束，客户端改为读取 thread。鉴权与绑定规则同 thread 历史；dashboard 打开运行中的 thread 时用它实时重新接入这次运行（#407），接入返回 204 或失败、流以 fallback 标记结束或中途断开时，改为轮询 thread 读取、等运行结束（#406）。

### Chat 的结果卡片与表单（A2UI v0.9.1，ADR-0014）

- **定位**：AG-UI 仍是事件与状态传输协议，A2UI 只是 UI 内容格式。客户端在 `forwardedProps.butterA2UI` 声明 `v0.9.1` 与 catalog `butter-basic-v1` 才启用；没有声明时协议行为与之前完全一致。每条 A2UI 消息作为一个 `CUSTOM` 事件 `butter.a2ui` 下发（Butter 自有扩展），携带服务端分配的 revision、消息关联信息、完整 envelope 和可读 fallback。
- **结果卡片**：协商成功的运行中，LLM Agent 获得 `render_ui` 工具（卡片策略关闭时除外），可生成、更新、删除只读卡片（标题、正文、键值结果、状态）。整批先校验再写入：未知组件、原始 HTML、任何 URL（包括正文与数据里的链接）、模型自定义 action、悬空引用、超过 100 个组件 / 64 KiB 每批 / 每个会话 20 张卡片都会被拒绝并返回可读工具错误，不部分写入。同一次运行里连续失败 3 次后，`render_ui` 会拒绝这次运行剩下的调用，让模型改用文字回答。Pi Agent 也可通过新版 ButterBox（PR #30）的 per-turn host-tool 中继使用同一套结果卡片：Butter 先检查 extension 就绪及协议 hash，再在本轮提交时启用，卡片和工具结果持久化成功后才回执 Pi；旧 Box、不兼容 extension、无界或超过 Box 授权上限的运行保留文字模式。Cursor、远程 Agent 和非 AG-UI 入口没有这个工具。
- **卡片策略（Card Policy）**：Agent 的 `config.result_cards` 决定它和它下面的 Agent 的模型能否生成结果卡片，以及多积极地使用卡片。`generation` 不设置时继承上级，一次运行的根 Agent 默认允许；设为 `RESULT_CARD_GENERATION_DISABLED` 时，这个 Agent 和这次运行里它下面的所有 Agent 都拿不到 `render_ui`，下层无法重新打开（所以没有 `ENABLED`）。同一个 Agent 在不同运行里可能不同：单独运行时只看它自己的策略，作为子 Agent 或 Workflow 节点运行时看从根到它的路径上的每个 Agent。`presentation` 是提示：沿这条路径取最近一个明确设置的值，一次运行的根 Agent 默认 `RESULT_CARD_PRESENTATION_AUTO`（由模型自己判断）；`RESULT_CARD_PRESENTATION_PREFERRED` 在 `render_ui` 的工具描述里加一句话，请模型把结构化结果在文字之外也放进卡片。这句话只随工具发给能画卡片的模型调用，不进入 instruction，也从不强制生成卡片；生成被关闭或这次运行没有协商 A2UI 时不起作用。策略在 runner 构建 Agent 树时确定，一次运行从头到尾用同一份，修改从下一次运行生效。关闭后，thread 里已有的卡片仍在对话和 UI 快照里，Human Input 表单不受影响；模型照抄历史里的 `render_ui` 调用只会拿到“工具不存在”的错误，然后用文字回答。Pi/Cursor Agent 保存时仍拒绝这个字段，组合 Agent 可以设置它来收窄整棵子树；Pi 中继遵循上级的 generation 限制，但 Box v1 的工具描述是固定的，不支持上级的 PREFERRED 提示，不通过修改 instruction 模拟。它是运行配置，存在数据库里，不进入 Git 的 Agent Content。dashboard 的 Agent 创建页和编辑页在 Memory 旁边有 Result cards 卡片，可选 Allowed（默认，不写字段）或 Off for this agent and its sub-agents，另有 Presentation 下拉框（Inherit、Auto、Prefer cards；卡片关闭时不可修改，已选的值照常保存）；Pi/Cursor Agent 不显示这张卡片。
- **持久化**：卡片存在 session state 的隐藏命名空间里（不进入 AG-UI 共享 state，客户端 `state` 无法读写）；表单绑定随暂停事件保存。先持久化、后发送；刷新、断线或重启后通过 UI 快照恢复，不再次运行 Agent，也没有新的数据库集合或第二份 pending 状态（ADR-0002）。
- **隔离**：新 AG-UI 会话创建时记录 UI 绑定（调用用户、Workspace、Agent ID、thread）。只有完全匹配的请求才能看到或提交 UI；A2UI 之前创建、没有绑定的历史会话只保留文字聊天；在其他 Agent 下复用已绑定的 threadId 会在运行前被拒绝（403）；在其他 Workspace 下它是另一个 thread。
- **表单提交**：沿用 AG-UI `resume` 的 resolved 分支。服务端在 session lease 内校验绑定、token、revision、Interrupt 仍待回答以及字段规则，失败时在运行前拒绝（400 未知、伪造或属于其他 Workspace，409 已提交或过期，422 字段错误；其他用户或 Agent 的 thread 更早就以 403 拒绝），不追加回复、不运行 Agent、也不会转去回答另一个 Interrupt。重复提交返回“已提交”提示，不承诺跨系统 exactly-once；`cancelled` 仍被拒绝。

### RPC（`/api`，ConnectRPC，同时支持 Connect / gRPC-Web / gRPC）

给外部 App / Dashboard 开发者的可复制接入说明集中在 `docs/api.md`，包括 URL 形状、`Authorization` / `X-Workspace-ID` header、JSON snake_case 字段、TypeScript Connect-Web 示例、chat streaming 和错误处理。

配置类：

- `AgentService`：Agent 配置 CRUD（含 `page_size`/`page_token` 分页）+ `InvokeAgent` / `StreamAgent`（同步兼容）/ `GetAgentInvocation` / `CancelAgentInvocation` / `ReloadAgents` / `GetAgentRuntimeStatus` / `ListAgentRuntimeStatuses` / `ListAgentInvocations`，以及 Agent lifecycle 的 `UpdateAgentConfiguration` / `RestoreAgent` / `GetAgentOperation` / `ListAgentOperations` / `RetryAgentOperation` 和只读 cutover 校验 RPC `VerifyAgentIDCutover`（迁移期 RPC `AssignAgentID` / `GetMigrationReadiness` / `MigrateAgentsV2` 已退役，恒返回 `Unimplemented`）。旧 Chat 的异步 Invocation API（`SubmitAgentInvocation` / `WatchAgentInvocation` 与 `asyncrun`）已在 #410 移除，属破坏性变更、没有弃用期，仍调用它们的客户端得到 `unimplemented`；`GetAgentInvocation` 只按 ID 查询。Get/Cancel 校验 Workspace 与 private Session owner。interactive 调用以 `agent_id` 为**唯一引用**（必填，缺失 InvalidArgument，未知直接 NotFound，不回退 name）。
- `MCPServerService`：共享 MCP Server CRUD + `GetMCPServerStatus`（live 探活）+ `ListMCPTools`（聚合工具列表）+ `StartMCPServerOAuth` / `CompleteMCPServerOAuth` / `GetMCPServerOAuthStatus` / `DisconnectMCPServerOAuth`（MCP OAuth2 授权流程）。已保存的凭据只显示 `***`。
- `QuotaService` / `QuotaAdminService`：用量查询；上限的查看和修改、各 workspace 的用量（仅全局管理员），见第 0 节。
- `MCPGatewayService`：MCP Gateway 的 key（查询、创建、修改范围、吊销）和调用日志 `ListMCPGatewayCalls`，见 3.1。
- `RemoteAgentService`：远程 Agent CRUD + `GetRemoteAgentStatus`（A2A `/.well-known/agent.json` 探测 / Daemon 注册表查找 / OpenCode HTTP `/global/health` 探测）。
- `TelegramChannelService` / `TelegramDestinationService` / `TelegramAdminService` / `TelegramProcessingService`：Telegram 的配置、状态、投递与恢复。
- `ChannelService`：**已废弃**的通用渠道 API，仅保留读取与删除；创建/更新/重启/暂停/恢复返回 `Unimplemented`。
- `AutomationService`：自动化工作流 CRUD + `RunAutomationNow` + `ListAutomationRuns` / `GetAutomationRun` / `ListAutomationStepRuns`。
- `SessionService`：`Create` / `Get`（含 duration / event trace_url）/ `List`（channel/user/date 过滤 + 分页 + total）/ `Delete` / `Reply` / `UpdateSessionTitle` / `GenerateSessionTitle`（first-class title，有效标题优先级：first-class title → legacy state["title"] → agent name → 缩短 session ID；首轮后可 LLM 自动生成，见 §8）。
- `ModelProviderService`：LLM Provider 配置 CRUD（workspace 范围）。
- `NotifyGroupService`：通知组 CRUD，供 automation 投递。
- `AgentFileService`：workspace 范围的文件空间与文件 CRUD（含 `SearchAgentFiles`）。

运维类：

- `DashboardService`：`GetOverview`（counts + health + 最新 daemon 握手）/ `GetActivityFeed`（最近 invocation）/ `GetAutomationRunTimeseries`（1D/7D/30D 桶）。
- `DaemonService`：`ListDaemonRuntimes` / `GetDaemonRuntime` / `CreateDaemonRuntime` / `UpdateDaemonRuntime` / `DeleteDaemonRuntime` / `CreateDaemonRuntimeToken` / `ListDaemons` / `GetDaemon` / `ListDaemonTasks`（含 step+progress+elapsed）/ `CancelDaemonTask` / `GetBridgeDiagnostics`（CPU / 内存 / 延迟样本）。
- `APITokenService`：`ListAPITokens` / `CreateAPIToken` / `RevokeAPIToken`。
- `GlobalMCPServerService`：workspace-agnostic MCP server 预设 CRUD（创建/更新/删除限 admin）+ `InstallGlobalMCPServer`（克隆到 workspace；admin 可跨 workspace 安装）。
- `WorkspaceService`：workspace 与成员 CRUD。
- `AuthService`：登录、OAuth 登录（网页直接登录；原生 App 经 PKCE 绑定的一次性 handoff：`BeginOAuthFlow(native)` → 系统浏览器 → `CompleteOAuthFlow` 返回 `native_handoff.return_url` → App 调 `RedeemOAuthHandoff`，会话令牌从不出现在 URL；回跳地址须精确匹配 `auth.native_return_uris`，默认空即关闭；首次登录会新建账号，仅限已验证邮箱在注册名单中的人，默认空即不允许新建，已有账号不受影响）、当前用户、用户管理、资料更新与 `ChangePassword`。
- `AuthAdminService`（限全局管理员）：注册名单、登录有效时长、OAuth 登录方式，见 §11。

除 `/ping`、`OPTIONS` 预检、MCP OAuth 回调、自己校验 key 的 MCP Gateway（见 3.1）以及 `AuthService.Login` / `ListOAuthProviders` / `BeginOAuthFlow` / `CompleteOAuthFlow` / `RedeemOAuthHandoff` 外，所有 HTTP/RPC 请求统一经过 `AuthMiddleware`：先查 Redis auth session（key `butter:auth:session:<sha256(token)>`），再 root token（`cfg.apiToken`，constant-time），再 `api_tokens` 集合中的 sha256 哈希；命中均会异步更新 `last_used_at`。鉴权通过后再解析 `X-Workspace-ID`：user session 走成员校验，API token 用其绑定的 workspace，root token 接受 header 原值。

### gRPC

- `DaemonConnectorService.Connect`：daemon 双向流接入。

### Telegram（issue #264）

Telegram 由 **Telegram Channel**（一个 Bot 传输通道）和 **Telegram Destination**
（一个精确地址：chat + 可选 Forum Topic）两级描述。全部在 Dashboard 配置，YAML
不再承载任何 Telegram 业务配置或 Bot Token。

**建立流程**

1. 全局管理员在「Manage → Workspace → Administration → Public endpoints」填写
   Public base URL（见 §11；Telegram 必须 https，也可以在 Telegram 卡片单独填一个）。每个 Channel 的回调地址由它和不可变的 Channel ID 派生。
2. Workspace owner 提交 Bot Token 创建 Channel。Token 先经 `getMe` 校验才落库，
   Bot 身份从此**钉死**；轮换只接受同一个 Bot 的新 Token。Token 加密存储、只写不
   读，Dashboard 与 API 都不会再返回它。
3. 在目标 chat / Topic 里发 `/where`，Bot 回复 `channel_id` / `chat_id` /
   `message_thread_id` / `user_id`，据此创建 Destination。`/where` 不受权限限制、
   不调用 Agent、不创建任何东西，是唯一允许回复未配置地址的路径。
4. 发一条**测试消息**验证地址可达。创建 Destination 本身不会发任何消息。
5. 打开 Channel 的收发开关。启用前会做严格预检；未通过的原因以 blockers 列出。

**每个 Destination 独立配置**：默认 Agent、可选 Model、可切换的 Agent/Model 候选
列表（留空即锁定）、触发方式（ALL / MENTION / COMMAND / MENTION_OR_COMMAND）、
准入用户（留空即放行该地址上所有真实用户）、controller 用户（必须同时在准入列表
内）、会话策略（DESTINATION 共享 / USER 每人独立）、回复方式（引用 / 新消息）、
debug 默认值。

**Forum Topic 是独立地址**：群的普通会话与每个 Topic 是不同的 Destination，各自
有独立会话与策略；所有响应都留在消息来源的 Topic 内。

**运行期命令**：`/status`（任何被准入的用户可用）、`/agent`、`/model`、`/debug`、
`/clear`（仅 controller）。`/agent <agent_id>` 与 `/agent reset` 切换或复位；切换 Agent
会切到该 Agent 自己的历史（切回可恢复），切换 Model 则保留当前对话。选择存在
Redis，重启后仍然有效；候选列表被改动后失效的选择会自动回落到默认值。
`/clear` 删除当前会话的全部消息和每位成员的会话状态，下一条消息从空会话开始；长期记忆、
Agent / Model 选择和其他 Agent 的历史不受影响。

**已知降级**：BotFather 的 Group Privacy 打开时，Bot 在群里只能收到命令和回复，
`ALL` 触发模式看不到普通消息。Butter 只能诊断并提示，无法代为关闭——请在 BotFather
中用 `/setprivacy` 关闭。

**Discord 入站 Channel**：本次发布不支持，等待重新设计。遗留的 `AgentChannel`
记录不会启动，也不会被自动迁移；Notify Group 的 Discord webhook 出站 target
仍是独立能力。

### Linear（ADR-0015）

Linear 是和 Telegram 并列的入口：有人把 Linear issue 委派给某个 app，或在评论里
@ 它，Butter 就让这个 app 路由到的 Agent 在对应的 **Linear Agent Session** 里干活
并回复。LLM、Workflow、Pi、Cursor 各类 Agent 都可以；Pi / Cursor 仍经 pibox /
cursorbox 在 ButterBox 上执行。

它由两个 workspace 资源描述：**Linear App** 是 workspace 注册的一个 Linear OAuth
app，固定路由到一个 Agent——它在 Linear 里的 app 用户就是这个 Agent 的身份；
**Linear Installation** 是这个 App 装进某个 Linear 组织的一次安装。

**建立流程**

1. 全局管理员在「Manage → Workspace → Administration → Public endpoints」填写
   Public base URL（见 §11；也可以在 Linear 卡片单独填一个；本地开发可用 http://localhost）。每个 App 的 callback / webhook 地址由它和不可变的 App ID 派生。
2. 在 Linear（Settings → API → OAuth applications）建 OAuth app，勾选 Agent session
   events。
3. Workspace owner 在 Dashboard「Linear Apps」登记：client ID、路由的 Agent、准入
   白名单、最长运行时间，以及只写的 client secret / webhook 签名 secret。页面给出要
   贴回 Linear 的 callback URL 与 webhook URL。
4. 点「Install to Linear」，在 Linear 授权后跳回，页面列出该 Installation。一个 App
   可以装进多个 Linear 组织。
5. 打开 inbound。前提：两个 secret 都已设置，且 Redis 配成持久化、无驱逐的队列。

**一次 session 如何运行**

- **确认**：新 session 在几秒内先回一条 thought（"Picked up …"），满足 Linear
  「10 秒内无活动即标记 unresponsive」的要求，再开始跑 Agent；session 还会挂上回到
  Butter 会话的外链。
- **进度**：工具调用显示为 action（动词 + 一行打码后的参数），每 3 秒最多一条，
  重复的丢弃；上下文压缩显示为临时 thought。模型推理和流式文本不会发到 Linear。
- **回复**：最终文本作为 response，打码后超过 8000 字符截断并附 Butter 链接；失败、
  超时（`max_run_seconds`，默认 1800 秒，0 为不限）作为 error。
- **追加消息**：Agent 运行中收到的消息立即回一条「已排队」，本轮结束后合并进下一轮，
  不丢、不与当前轮并发。
- **停止**：Linear 的 stop 按钮无论 turn 在哪个 Pod 上都能停下它，并丢弃已排队的
  消息；turn 真正结束后才回「Stopped」确认。之后发消息可在同一会话继续。
- **Human Input**：Workflow 停在 Human Input 节点时，问题作为 elicitation 出现在
  Linear；只有一个单选字段的表单显示为可选项。用户回复（选项或自由文本）后 Workflow
  继续（ADR-0002 的 FIFO resume）。
- **会话**：一个 Linear Agent Session 对应一个 Butter 会话
  （`linear:{app}:{agent session}:{agent}`）；App 改路由到别的 Agent 会开新历史。
  Memory Capture 把发消息的 Linear 用户记为 principal。

**可靠性**：每次投递都有处理记录（ADR-0009 的重试边界），可能已跑过工具的失败进入
死信、绝不自动重跑；回复先持久化再发送，发送失败可在 Linear Apps 页面的「Deliveries」里补发，
不重跑 Agent。Pod 崩溃中断的 turn 会在 session 里报「cut short」。

**配置与历史**：Agent 的 Linear 引导页和 Linear App 页展示配置事实、每个 Installation
的凭证事实，以及最近 200 条、保留 30 天的 processing records 里的历史证据，不是
connected / health 状态。每个 Installation 分开显示：最近一次「Agent 真的跑通并回复」
（created 或非 Stop 的 prompted、SUCCEEDED、有 invocation ID、回复已投递，且属于当前
App、Installation 和当前绑定的 Agent）只是该读取窗口内的历史证据；没有时显示「当前记录
范围内未发现」，并区分「未观察到事件」与「观察到但被拒绝 / 失败 / 停止 / 不确定」。旧
Agent 记录、改配置前的记录、已移除 Installation 的记录、缺少 Installation 标记的记录
和需重装凭证都单独标注，且不泄露凭证。失败给出具体原因与下一步：可安全重试的失败、绝不
自动重跑的不确定结果、可在 Deliveries 补发的投递失败。验证页可见时每 5 秒只读刷新，离开
即停；关闭 inbound 只停止接收新投递，不承诺中断正在执行的 turn。

**安全**：被准入的 Linear 用户可以驱动这个 Agent。对 Pi / Cursor Agent 而言，这等于
能在其 ButterBox 上执行命令，包括该 box 用户能访问的一切。请用白名单限制到你愿意给
这种权限的人；留空白名单即放行已安装组织的所有成员。

**未验证的边界**：以上是当前实现与本地 fixture 的行为，还没有在真实 Linear 组织里做过
端到端验证。真实 payload 字段、Stop 形状、Linear 的回复长度上限，以及“5 秒响应 / 10 秒
确认”的真实测量结果都还属于剩余限制。管理员操作步骤、验证清单、证据格式和排错见
[linear-agent-onboarding.md](linear-agent-onboarding.md)。

### 定时任务（Automation 调度）

- 定时任务就是 `SCHEDULE` trigger 加一个 `INVOKE_AGENT` step 的 Automation，由唯一的 Automation scheduler 执行（原 `CronJobService` 与 `internal/runtime/cron` 已删除，见 §10）。
- 支持标准 5 字段表达式和 `@every` / `@daily` / `@hourly` / `@weekly` / `@monthly` 等预定义 schedule；保存时校验 cron 表达式与 IANA 时区，时区默认 UTC。
- 支持 timeout、retry/backoff、并发策略（skip / queue / replace / allow）、通知策略（always / failure / success）和输出截断。

## 8. 会话与记忆

- **ADK Session**：session service 持久化会话事件，支持按 channel/user/session 查询、列表、删除、回复。
- **ADK Memory**：由各 workspace 配置的 mem0 OSS 服务端保存长期记忆（Workspace Memory / Agent Memory，ADR-0013）。
- **ContextInfo**：runner 调用统一携带 channel、session、user、source、uuid，作为执行上下文。
- **会话维度的 Agent Runner 缓存**：按 `channel:agent:model` 维度缓存 ADK runner 实例。
- **LLM 自动标题（Chat）**：一轮成功后，由服务端为还没有标题的会话生成标题：AG-UI 在 run 成功后进行（后台进行，失败的 run 不生成）。Chat 不自己调用 `GenerateSessionTitle`：run 结束后刷新 thread 列表，未命名的 thread 稍后再读一次列表以显示标题。服务端可选 YAML `chat_title_model`（模型别名）触发 LLM 标题；从 session events 推导 agent，按 agent 所属 workspace 过滤 model provider 并解析别名（优先 `chat_title_model`，否则 agent 配置的 model）。直接非流式 LLM 请求，固定指令，不跑 agent/工具/workflow；用首条用户消息与首条 assistant 回复，输出归一化为单行、最多 30 个 Unicode 码点。缺 agent、非 LLM agent、模型不可解析、超时或空输出时回退确定性文本截断。手动重命名与 legacy title 优先；不写 invocation、不追加 session 事件、不改 memory 与 `last_update_time`。

### 8.1 长期记忆（mem0 OSS，ADR-0013）

Agent 可以跨会话记住事实、偏好和决定。行为参照 mem0 官方 Claude Code / Codex / pi 插件的 hook 模型：每轮开始前自动召回，每轮结束后自动写入，也可以让模型自己调用记忆工具。butter 只对接**自托管的 mem0 OSS REST API**，不支持 mem0 云平台。

**配置分两层：**

- **Workspace Memory Config**：每个 workspace 最多一份，在 dashboard 的 **Manage → Workspace → Memory**（`/memory`）配置。
  - 内容包括 mem0 服务端地址、启用开关和一个只写的 API key。API key 用数据库主密钥加密，任何接口都读不回来。
  - 成员可读；owner、admin 和全局管理员可以修改。
  - 保存一份启用的配置时会先探测一次：key 被拒绝就不保存；连不上时照样保存，同时给出警告。页面上也可以随时点"测试连接"。
  - 删除配置时不检查引用，开了记忆的 agent 会自动降级成不带记忆运行。mem0 上已经存下的记忆不会被删除。
- **记忆管理**（`/memory` 页面的 Memories 区域，#339）：
  - 分 Workspace 和 Agent 两个 tab，可以列表查看、语义搜索、删除单条。
  - 所有成员都能查看和搜索；只有 owner、admin 和全局管理员能删除。
  - 每条显示内容、日期、来源 agent 和来源入口；发言人只对 owner/admin 显示。
  - mem0 OSS 的列表接口不支持分页，所以列表最多显示最新的 200 条，更早的记忆用搜索找。
  - mem0 自己的删除接口不校验归属，所以 butter 删除前会先核对这条记忆属于当前 workspace，不属于的一律当作不存在。
- **Agent 配置 `config.memory`**：在 agent 编辑页的 Memory 卡片里配置。
  - 选项有：启用、自动召回、自动写入、记忆工具、允许写 agent scope、每轮召回条数（默认 5）、相关度阈值（默认 0.3）。
  - 只看本次调用的**根 agent**：同一个 agent 被别人当子 agent 调用时，按根 agent 的设置来。组合型或 Workflow 根 agent 负责整棵树的记忆。
  - PI / Cursor agent 不支持这个配置，因为它们的行为在 ButterBox 上配置。

**两个 scope：**

- **Workspace Memory**：v1 不区分人，整个 workspace 共用一个记忆池（mem0 `user_id = ws:<workspace_id>`）。自动写入只写到这里。
- **Agent Memory**：单个 agent 私有（`agent_id = ws:<workspace_id>:agent:<agent_id>`），只能通过 `add_memory` 工具显式写入，而且 agent 要开启"允许写 agent scope"。

**运行时行为：**

- **自动召回**
  - 每轮用用户消息搜两个 scope 各一次；消息少于 20 个字符时，会拼上上一条用户消息。
  - 取前 `top_k` 条，整理成带日期的 `<memories>` 块，最多 4000 字符，临时追加到本轮**每一次模型调用**的 system instruction。
  - 这个块**不写进 session**。块里注明"和当前对话冲突时以当前对话为准"。
- **自动写入**
  - 每轮成功后在后台把本轮内容发给 mem0 提取，`infer=true`。
  - 发送的内容是用户原话和 agent 的最终回复；工具调用和思考过程不发，图片用 `[image]` 占位，常见密钥会先用正则脱敏。
  - workflow 暂停后恢复的那一轮，只写恢复这一轮的内容。
- **记忆工具**
  - 只有根 agent 本身是 LLM agent、开了 `enable_tools`，并且 workspace 配置已启用时，模型才能看到 `search_memory` / `add_memory`。
  - 读写哪个人、哪个 agent 的记忆由服务端决定，模型只能选 `workspace` 或 `agent` scope。
  - `add_memory` 会等 mem0 提取完，并告诉模型实际存下了什么。
- **降级**：mem0 出任何问题都不会让这一轮失败，只会退化成没有记忆。召回和写入的结果写入日志和 OTel span；开了 Langfuse 时 span 会进 Langfuse。

**需要知道的后果：**

- **workspace 内共享**：任何成员、任何入口（dashboard、API、OpenAI 兼容 API、AG-UI、A2A、Telegram、automation）、任何开了记忆的 agent，读写的都是同一个池子。A 在 Telegram 里告诉 agent X 的事，B 用 agent Y 时也可能被召回。
- **投毒风险**：能和开了记忆的 agent 对话的人，都能影响其他 agent 召回到什么。如果一个 Telegram Destination 的 `allowed_user_ids` 为空，任何能找到这个 bot 的人都能往 workspace 记忆里写东西。给开放的 bot 开启记忆要谨慎。
- **automation 也会写入**：定时任务重复的提示词和输出也会进入记忆池。不需要的话，在对应 agent 上关闭自动写入。
- **记忆只增不改**：mem0 OSS v3 的提取只会新增，旧事实、换个说法的近似重复会一直累积。可以在 `/memory` 页面的 Memories 区域查看、搜索、删除记忆（#339）。

**部署前提：** 需要一个可以访问的 mem0 OSS 服务端，并开启鉴权（用 `X-API-Key`）。提取用的 LLM 和 embedder 在 mem0 那边配置，butter 不会调用 `/configure` 或 `/reset`。

## 9. 自动化工作流

- **Automation 配置**：workspace-scoped，包含 name、enabled、trigger、conditions、ordered steps、policy、delivery、notify_on、metadata，以及服务端维护的只读 `version`。v1 运行 manual 和 schedule trigger，同时在模型中保留 webhook / channel / daemon event trigger 形状，便于后续事件触发接入。
- **条件模型**：每个 condition 用 selector + operator + value 表达，支持 equals / not equals / contains / regex match / exists / not exists。所有条件都通过后才执行 steps；任一失败则 run 标记为 skipped 且不创建 step-run。
- **线性 steps**：按定义顺序串行执行，默认首个失败 step 会停止整个 run。支持 `INVOKE_AGENT`、`CALL_WEBHOOK`、`SEND_NOTIFY_GROUP`。
- **Step 模板插值**：step 输入支持 `{{ selector }}` 占位符，执行时按 conditions 相同的数据根解析——`payload`（触发 payload）、`context`（automation 名、workspace、trigger type）、`steps.<name>`（前序 step 的解析输出，invoke_agent 暴露 `steps.<name>.response`）。可插值字段：`invoke_agent.input`、`call_webhook.url` / `payload_json` / header 值、`send_notify_group.title` / `message`；`payload_json` 内用 `{{ selector | json }}` 保证字符串值仍是合法 JSON。selector 解析不到时该 step 显式失败，不会静默渲染为空。
- **执行策略**：Automation 级 policy 支持 timeout、retry/backoff、concurrency、max_output_bytes；step 可覆盖自身 policy。concurrency 通过每个 automation 的 Redis lease 跨 Pod 生效：SKIP 在另一实例持锁时直接记 skipped，QUEUE 轮询等待锁释放；REPLACE 无法取消另一实例上的 run，跨实例退化为 QUEUE（本实例内仍会取消并接替）。
- **手动执行为异步**：`RunAutomationNow` 同步接受并返回 `RUNNING` 状态的 run，实际执行在后台进行（客户端断开不会取消 run）；通过 `GetAutomationRun` / `ListAutomationStepRuns` 跟进结果。
- **运行记录**：每次执行写 `automation_runs`，包含 trigger type、status、trigger payload preview、error、起止时间和 duration；每个实际执行的 step 写 `automation_step_runs`，包含 step type、attempt_count、input/output preview、invocation_id、truncated、duration 等。已完成的 run 与 step-run 依 `finished_at` 上的 TTL 索引保留 30 天（RUNNING / WAITING_INPUT 不设 `finished_at`，不受 TTL 影响）；run 列表使用 `(started_at, id)` 游标分页。启动时会把超过 24 小时仍处于 RUNNING 的 run 标记为 FAILED（进程崩溃遗留），WAITING_INPUT 不受影响。
- **调度**：定义先持久化，再由 scheduler 从**持久化的定义**对账 cron 条目（leader 每 5 秒及每次 lease tick 对账一次），因此任意 Pod 上的 create/update/delete（Web、Flutter、system agent、MCP）都会在 leader 上生效，leader 切换后新 leader 同样从存储重建。disabled automation 只持久化，不进入调度器。多 Pod 部署时只有 Redis lease 选出的 leader 触发，且每个 tick 还会用 Redis claim 去重，保证一次调度只执行一次；leader 优雅退出时立即释放 lease。
- **更新与冲突**：`UpdateAutomation` 支持 `update_mask`（`enabled` / `trigger` / `conditions` / `steps` / `policy` / `delivery` / `notify_on` / `metadata`）做部分更新，并用 `expected_version`（或 `automation.version`）做冲突检测：版本过期返回 `ABORTED`，不写入任何字段；未带版本的部分更新在最新定义上合并重试。合并与版本校验在 RPC 层和存储层的原子更新（对 `version` 做 compare-and-swap）里各做一次。
- **多入口一致**：Web（简单“单 Agent 定时任务”表单 + 手动/多步 automation 的列表与详情）、Flutter、system agent 与 Workspace MCP（`list/get/update/create/run_automation`、`list/get_automation_run`）读写同一份 `Automation` / `AutomationRun`；`RunAutomationNow` 返回的 run id 可直接在各端查看 run 与 step 状态。简单表单与启停开关只写它展示的字段，conditions、metadata、step 名称/policy 等其余字段原样保留。

## 10. 定时任务与结果投递（Automation）

原 CronJob 已并入 Automation：定时任务 = `SCHEDULE` trigger + 一个 `INVOKE_AGENT` step。不做数据迁移、不双写、不保留旧 RPC；旧的 `cron_jobs` / `cron_executions` 集合不再被读取，可手动清理。

- **配置**：name、trigger（schedule + timezone）、`INVOKE_AGENT` step（`agent_id` **必填**；服务层校验后把解析出的运行时名字 stamp 进 `agent_name` 仅供显示；运行时**仅按 `agent_id`** 解析）、input、enabled、delivery、policy（timeout、retry、concurrency、max_output_bytes）、notify_on、metadata。
- **结果投递（AutomationDelivery）**：
  - `AUTOMATION_DELIVERY_TYPE_LOG`：写日志。
  - `AUTOMATION_DELIVERY_TYPE_WEBHOOK`：HTTP webhook 推送。
  - `AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION`：投递到一个 Telegram Destination（只引用 Destination ID）。
  - `AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP`：按名称加载 `NotifyGroup`，向其中启用的 Telegram Destination、Lark webhook、Discord webhook 目标发送通知。
  - 投递沿用既有 sender；`notify_on` 决定成功/失败/总是通知。`WAITING_INPUT` 的 run 始终投递问题。
- **Workflow 审批暂停（ADR 0003）**：当 automation 执行的 Workflow Agent 在 HUMAN_INPUT 节点暂停时，run 状态变为 `WAITING_INPUT`，question 通过 delivery 目标投递，并附带 session 坐标（`session_app_name` / `session_user_id` / `session_id`）与暂停 agent 的 `agent_id`（渲染为 `agent_id=<id>`；webhook 同时带 `agent_id` 与显示用 `agent_name`）。人类通过 `SessionService.ReplySession` 用该 `agent_id` 加 session 坐标回答；确认的回复结束 run（`Engine.HandleTurn`）。删除 session 则 run 变为 `CANCELLED`。每次 run 使用独立 session（`automation:<run-id>`），避免重跑覆盖待回答的 Interrupt。
- **运行记录**：见 §9；Dashboard 的计数、活动与趋势图读取 automation 定义与 run（`OverviewCounts.automations`、`GetAutomationRunTimeseries`、`GetActivityMetrics.automation_runs`）。

## 11. 配置与热更新

- **两层配置**：
  - `AppConfig`：Butterfly 从 `BUTTERFLY_CONFIG_FILE_PATH` 指向的 YAML 文件加载启动配置；仓库中的示例文件是根目录 `config.yaml`，部署时可复制为 `config/butter.yaml` 等路径。
  - `ConfigStore`：运行时配置仓库，支持 `postgres`（默认）或 `memory` 后端。
- **对外访问限制**（ADR-0022）：用户填写的地址（模型、MCP、远程 Agent、ButterBox、mem0、webhook、Bark/Lark/Discord）默认只能是公网地址，连接内网会报错 `is not a public address; an administrator can allow it in outbound.allow`。需要连内网服务时，由管理员在 YAML 里放行，对整个部署的所有用户生效：
  ```yaml
  outbound:
    allow: ["10.1.0.0/16", "192.168.1.5", "mem0.internal", "*.svc.cluster.local"]
  ```
  检查发生在每次建立连接时，所以域名解析变化、重定向、Agent Card 或 OAuth 元数据里给出的地址同样受限。部署在使用 fake-IP 的透明代理（如 Clash）之后时，所有域名都会解析成内网段，需要放行该网段（通常是 `198.18.0.0/15`）。
- **登录设置**（ADR-0025）：全局管理员在「Manage → Workspace → Administration → Sign-in」（`/admin/sign-in`）设置谁可以通过 OAuth 注册、一次登录的有效时长，以及 GitHub / Google 登录。
  - 每一项都是先看这里设置的值，没有设置才用 YAML 的 `auth.oauth_signup_emails` / `auth.session_ttl` / `auth.oauth_providers`；页面会显示 YAML 里的值，并可随时退回。名单设为空表示谁都不能注册，与“没有设置”不同。
  - 修改从下一次登录起在所有 Pod 生效，不用重启。已登录的人保留原来的有效期。
  - 一个登录方式一旦在这里保存，就整体替代 YAML 里的同名配置，关闭时也不会退回 YAML。client secret 加密保存，只写不读；只改其他字段时可以留空，换 client ID 时必须重新填写。
- **公网地址**（ADR-0025）：全局管理员在「Manage → Workspace → Administration → Public endpoints」（`/admin/endpoints`）设置 Public base URL 和 Dashboard base URL（https、不带路径；本地开发可用 http://localhost）。
  - Telegram、Linear、Plane 的回调，MCP Server 的 OAuth 回调和 Git webhook 都用 Public base URL；跳回 Dashboard 的链接用 Dashboard base URL。
  - 每个用途依次看：平台自己单独填的地址（只有 Telegram、Linear、Plane 有）、这里的统一地址、YAML（`mcp_oauth.callback_base_url`、`git.webhook_base_url`、`mcp_oauth.dashboard_base_url`）。页面列出每个用途现在用的地址和来源。
  - 升级后不设置就和原来一样。设置后不用重启，所有 Pod 从下一次使用起生效。
  - Linear、Plane、Git 平台和手工建的 OAuth client 上登记的旧地址要自己去改；Telegram 由 Butter 在一分钟内更新。
  - 清空 Telegram 自己的地址不再停掉所有 Bot 的 webhook，而是改用统一地址；要停用某个 Bot，请关闭该 Channel 的接收。
- **Seed 行为**：启动时，`ConfigStore.InitFromConfig`（即 `SyncToConfig`）从数据库读取配置并同步到 `AppConfig`；**不会**把 YAML 中的 `agents` / `mcp_servers` 等字段写入数据库。如需初始化，请通过 RPC（带 `X-Workspace-ID`）写入。
- **运行时热更新**：
  - Agent / MCP / RemoteAgent 变更触发 `ReloadRunner`，重建 agent registry，清空 runner 与 model override 缓存，并 reload channels。
  - Channel 变更触发 `ReloadChannels`。
- **持久化对象**：agents、mcp_servers、remote_agents、daemon_runtimes、legacy channels、Telegram Channels/Destinations/processing records、automations、automation_runs、automation_step_runs、skills、Agent Files、Git bindings、Agent Content snapshots、Agent lifecycle operations。

## 12. 持久化

- **PostgreSQL**（`storage_backend: postgres`，默认；配置与运维见 [postgres.md](postgres.md)）：
  - `adk_sessions` / `adk_events`：ADK session 与事件；`adk_blobs` 记录会话图片在 S3 里的对象
  - `users`、`workspaces`、`workspace_members`：dashboard 用户、workspace 和成员关系
  - 运行时配置：`agents`，以及 `config_resources`（MCP Server、Remote Agent、Daemon Runtime、模型、模型组、通知组等）
  - Telegram、Linear、Plane：各自的 App / Channel、安装和处理记录，平台设置（`platform_settings`）和数据库主密钥（`crypto_master_keys`）
  - Skill 与 Agent File 的元数据和路径；正文在 S3
  - `automations` / `automation_runs` / `automation_step_runs`，分别保存 workflow 定义、run 历史和 step-run 历史；definition `name` 在 workspace 内唯一
  - `invocations`：runner 持久化的每次调用记录（`agent_id` + `agent_display_name` 快照 / legacy `agent_name` / app / user / session / status / input / output / latency / workspace_id）
  - `api_tokens`：DB-stored API tokens（哈希 + prefix + workspace_id + kind + scopes + optional expires_at / daemon_runtime_id）
  - `mcp_gateway_keys` / `mcp_gateway_calls`：MCP Gateway 的 key（哈希 + prefix + 可用范围）和调用记录
- **S3**：会话中超过 16 KiB 的图片、Skill 文件、Agent File 正文
- **内存**（`storage_backend: memory`）：不需要数据库和 S3，停止后数据全部丢失，只用于试用和测试
- **Redis**（默认 `localhost:6379`）：dashboard auth sessions（key `butter:auth:session:<hash>`）、Telegram Destination/session subject 维度的 Agent/Model/Debug 选择、Telegram Streams、租约和 Long Polling offsets。

## 13. 鉴权与多 Token

- **Dashboard user session**：`AuthService.Login` 用用户名+密码换取一个 opaque session token；token hash 存储在 **Redis**（key `butter:auth:session:<sha256(token)>`），登录响应同时返回该用户可访问的 workspace。后续请求带 `Authorization: Bearer <token>` + `X-Workspace-ID`。
- **Root token**：`config.yaml` 中的 `apiToken`，单值，constant-time 比对，配合 CLI / 应急。Root token 默认接受 `X-Workspace-ID` 头原值。
- **DB-stored tokens**：通过 `APITokenService` 在运行时创建，每个 token 在创建时绑定到当前 `X-Workspace-ID`：
  - 格式 `bt_<48 hex>`；plaintext 仅在 `CreateAPIToken` 返回一次。
  - 存 `sha256(secret)` 哈希，列出时只返回前 12 字符 prefix。
  - 普通 API token 为 `API_TOKEN_KIND_USER` + `api:*` scope。
  - Daemon runtime token 为 `API_TOKEN_KIND_DAEMON` + `daemon:connect` scope，只能由 `DaemonService.CreateDaemonRuntimeToken` 为已有 runtime 签发。
  - 命中后异步更新 `last_used_at`。`RevokeAPIToken` 直接失效。
  - 用 API token 鉴权时自动覆盖请求 workspace，忽略客户端 header。
- **MCP Gateway key**：格式 `mgw_<48 hex>`，单独存表，只能访问 MCP Gateway，见 3.1。
- **作用范围**：普通 API token 只能进入 HTTP/RPC API，不能访问 MCP Gateway；daemon runtime token 只能进入 `DaemonConnectorService.Connect`，且必须匹配 daemon_runtime_id 与 workspace。

## 14. Invocation 追踪与活动流

- `runner.Service` 接口注入 `InvocationRecorder`：
  - Run 开始时记 `INVOCATION_STATUS_RUNNING` + `started_at`。
  - 命名返回 + defer 在结束时回写 `SUCCEEDED` / `FAILED` + `output` / `error` + `latency_ms`（input/output/error 截到 4096 字符）。
  - 记录失败只 warn 日志，不阻塞 Run。
- `runner.Service.CancelInvocation(id)` 提供同步调用的 request-scoped 取消；`AgentService.CancelAgentInvocation` 在权限校验后把 `agui-detached` 记录交给 AG-UI Stop（任一 Pod 都能停下，终态 `CANCELLED`），其余交给 runner。
- **遗留清理**：运行它的进程退出后（其存活键过期，另一个 Pod 启动不算），遗留清理把它的 `QUEUED`/`RUNNING` 记录标为 `FAILED` 并写明丢失的 instance；只标记，绝不自动重放 Agent 或重复工具副作用。
- `AgentService.ListAgentInvocations`：按 agent（`agent_id` 优先，legacy `agent_name` 兼容）/ session 过滤 + 分页；invocation 记录携带 `agent_id` 与 `agent_display_name` 快照。
- `DashboardService.GetActivityFeed`：把最近 invocation 映射成 `ActivityEvent`（kind 派生自 status）。
- `AgentRuntimeStatus`（`GetAgentRuntimeStatus` / `ListAgentRuntimeStatuses`）从最近 100 条 invocation 派生 state / last_run_at / in_flight，驱动前端 Agents 表的 Status 列。

## 15. 在线探活与状态

- `MCPServerService.GetMCPServerStatus`：实跑 MCP handshake（streamable HTTP / SSE）+ `ListTools`，应用 `tool_filter`，返回 `STATE_CONNECTED` + tool_count 或 `STATE_DISCONNECTED` + 错误 detail。
- `MCPServerService.ListMCPTools`：聚合所有 MCP 工具到一个视图，per-tool `allowed` 反映白名单；server 探测失败放进 `errors` map。
- `RemoteAgentService.GetRemoteAgentStatus`：A2A 拉 `/.well-known/agent.json`；DAEMON 协议在当前 workspace 查注册表，返回 ACTIVE / IDLE / UNREACHABLE + `serving_daemon_runtime_id`。
- `ChannelService.GetChannelStatus`：仅报告 legacy `AgentChannel` 记录为 `ERROR`；当前 Telegram 使用 `TelegramChannelService.GetTelegramChannelStatus`，返回 desired state、preflight blockers、Webhook/Long Polling 和 queue readiness。
- `DaemonService.ListDaemonRuntimes` / `CreateDaemonRuntimeToken`：管理 workspace daemon runtime 与 worker token。
- `DaemonService.ListDaemons` / `GetDaemon`：暴露当前 workspace daemon 注册表中 version / os / executors / remote_addr / uptime / active task 数。
- `DaemonService.ListDaemonTasks`：每个在飞任务带 `current_step` / `progress` / `elapsed`（progress 从 daemon 的 `DaemonTaskUpdate` 上报）。

## 16. Bridge 诊断

- `internal/runtime/daemon/metrics.go` 维护一个共享 `Metrics` collector：
  - 每次 bridge invocation 调 `RecordLatency(d)` 入 60 条 ring buffer。
  - `Snapshot()` 返回 `MemStats.Sys` 内存、`runtime.NumGoroutine()`、以及自启动以来的平均 CPU%（`runtime/metrics` 的 `/cpu/classes/total:cpu-seconds`）。
- `DaemonService.GetBridgeDiagnostics` 把 snapshot 转 proto，前端 Daemon 监控屏直接消费。

## 17. 可观测性

- **OpenTelemetry Tracing**：`BUTTERFLY_TRACING_PROVIDER`、`BUTTERFLY_TRACING_ENDPOINT` 控制。
- **Langfuse Plugin**：模型调用层 LLM 追踪。`SessionEvent.trace_id` 是 `invocation_id` 派生的 OTel trace id，当 `cfg.Langfuse.Host` 设置时 `trace_url = <host>/trace/<trace_id>` 自动填充。一个 invocation 一条 trace：workflow 暂停后在后续请求恢复也留在同一条 trace 里（插件按 `internal/runtime/tracing` 的 ID generator 决定 trace id）。
- **Automation Run / Invocation 历史**：作为业务级运行记录，分别支撑 Automation 时序图与详情页、Activity Feed。
- **Bridge Metrics**：见第 16 节，给运维屏提供 CPU / 内存 / latency 折线。

## 18. 前端 Dashboard

- `front/` 是 Vite + React 19 + shadcn/ui 应用，TanStack Query 做数据层。
- Proto TS 绑定通过 `buf.build/bufbuild/es`（`include_imports: true`）输出到 `front/src/gen/`，service 定义和 message 类型都包含在内（connect-es v2 直接消费 `GenService`）。每个 service 一个 `front/src/api/*.ts`，用 `makeClient(XxxService)` 拿到类型化 client；共享 `transport.ts` 注入 `Authorization` / `X-Workspace-ID`，默认 **binary protobuf**（`useBinaryFormat: true`），并处理 401 跳登录。手写 `front/src/types/api.ts` 仍保留 snake_case 形状作为 route/feature 层 boundary。Chat 走 AG-UI 端点（`POST /api/agui/:agent_id`，见下文）；同步兼容入口仍可使用 `AgentService.StreamAgent`。头像上传走 REST multipart（`uploads.ts`），上传后再调 `AuthService.UpdateProfile` 写 `avatar_url`。
- 一级路由（`front/src/routes/`）和资源实现（`front/src/features/`）包含 Login / Chat / Dashboard / Agents / MCP Servers / MCP Gateway keys / MCP Gateway log / Remote Agents / Daemons / Telegram Channels/Destinations / Sessions / Automations / API Tokens / Model Providers / Notify Groups / Agent Files / Workspaces / Memory / Users / Profile / Integrations / Admin。
- Chat 的消息渲染在 `front/src/components/chat`：同一个 Markdown 渲染器（GFM，链接在新标签页打开，行内代码、代码块和表格有样式），用户消息也按 Markdown 显示并保留输入的换行；每条回答带 Agent 的头像和名称；工具调用默认折叠成名称和状态，展开后显示参数和结果。`render_ui` 调用不单独显示，回答里显示它画出的卡片，调用失败时才显示这次调用；`adk_request_input` 显示为 Human Input 问题卡。这两个工具通过 assistant-ui toolkit 的 `backend` 条目注册，只负责渲染，不会作为前端工具发给 agent。AG-UI 不会把 `adk_request_input` 作为工具调用发出（问题以 Interrupt 到达），所以这张问题卡已不会出现：只有 AG-UI 之前的 Chat 收到过这个调用。加载历史时显示骨架，没有消息的 thread 显示 Agent 介绍，composer 下方提示 “Butter can make mistakes”。某条消息渲染失败时，只有这条换成一行提示，其余对话照常；整段对话渲染失败时显示 “Try again”，composer 仍可用。
- Chat 消息里的图片不会自动加载（Agent 回复和用户消息都一样）：只显示替代文字和完整地址，点 “Load image” 才去请求，并且不带 Referer，刷新页面后要重新点。原因是 Agent 读到恶意文字后，可能把看到的数据拼进图片地址，自动加载等于替它发出去。移动端只显示文字，不提供加载。
- 全部页面消费上面 12-16 节描述的 RPC；细节见 `docs/api.md`。
- 仓库绑定页（`/repo-binding`）的 Webhook 卡片生成或替换仓库 webhook 的密钥，只有 workspace 的 owner、admin 和全局管理员可以操作。密钥只在生成后的对话框里显示一次，旁边是要填到 GitHub 或 GitLab 的地址；没有设置公网地址时用当前页面的地址，并提示核对。替换前需要确认，因为旧密钥立即失效。
- Chat（`/chat`，`front/src/features/agui-chat`）是 dashboard 唯一的聊天（#409），基于 `@ag-ui/client` HttpAgent + assistant-ui，并用 `@a2ui/react` / `@a2ui/web_core` 0.12.0 按 dashboard 设计系统渲染 `butter-basic-v1`。卡片出现在产生它的回答里，同一卡片的更新原地刷新；无法渲染的 surface 只显示其可读 fallback，不影响文字和工具调用。表单提交中禁用按钮、失败保留草稿并显示字段错误、成功后以一条可读回复出现在对话里并变为不可再提交。打开哪个 thread 由 URL 决定：`?thread=<id>` 打开该 thread，Agent 取自 thread 的 binding（thread 一旦存在，Agent 就固定）；没有 `thread` 时是新对话草稿，显示 Agent 头像和可搜索的 Agent 选择器（`?agent=<agent_id>` 预选，否则预选本 Workspace 上次选过的 Agent），第一条消息创建 thread，并以 replace 方式把 `?thread=` 写进 URL。旧地址 `/agui-chat` 带着原查询参数（如 `?thread=`、`?agent=`）重定向到 `/chat`；AG-UI 之前的 Chat 的参数（`session`、`new`、`pending_message`、`invocation`）进入新对话草稿：那时的 `web-chat` 会话不迁移，也没有只读视图（由 #411 清理）。打开 thread 时依次可能显示加载中、加载失败（可 Retry）或找不到：会话不存在、binding 属于其他 Workspace、或指向本 Workspace 无法运行的 Agent，都显示“Thread not found”和“Start a new chat”；发送时服务端以 403 拒绝该 thread（`threadId is not available` / `threadId belongs to another agent`）也显示同一状态。thread 顶栏显示标题（无标题时用 Agent 名）、Agent 头像和名称，可就地重命名，菜单里可删除；删除当前 thread 后回到新对话草稿。打开 thread（包括刷新、切换到旧 thread）时，同时读取历史和 UI 快照：对话文字按顺序还原，工具调用带结果；卡片和未答表单回到产生它的那条回答里；未回答的问题仍是可直接作答的提示。问题一次回答一个：某个问题的文字提示只回答它自己（请求只带这一条 `resume`），其余问题保持待回答，run 结束时服务端会再次列出；有问题待回答时，composer 发出的消息不带 `resume`，服务端把它当作最早那个问题的回答（ADR-0002），composer 上方会提示这一点。找不到所属回答的卡片单独显示在“Restored from earlier in this conversation”下。之后再接收增量；打开另一个 thread 或点 “New thread” 会清掉上一个 thread 的 UI，切换 Workspace 会离开当前 thread，回到新对话草稿。thread 列表在全局侧边栏的 “Threads” 区，它就是 Chat 的历史，页面本身没有 thread 列表；窄屏时从侧边栏抽屉进入，点开 thread 后抽屉收起。它列出当前用户在本 Workspace 的全部 thread，不分 Agent：读完所有分页的 `agui` 会话，只保留 A2UI binding 属于本 Workspace 的（A2UI 之前创建、没有 binding 的 thread 无法归属，不列出）。按 Today / Previous 7 days / Older 分组，可按标题搜索；每行显示 binding 所指 Agent 的头像和标题（无标题时用 Agent 名），链接到 `?thread=`，当前打开的 thread 高亮，可重命名、删除。“New thread” 打开新对话草稿，沿用当前 thread 或草稿的 Agent。侧边栏和 thread 顶栏的删除是同一流程：删除当前 thread 时，页面只是不再跟随进行中的 run，停止它由服务端的删除完成，之后回到该 Agent 的新对话草稿。未提交的草稿不跨刷新保存。
- Chat 可以附加图片：thread 的 composer 里点回形针选择文件、粘贴，或把图片拖到对话上；新对话草稿的第一条消息也可以带图片。发送前显示缩略图，可逐个移除。限制与服务端一致（JPEG / PNG / GIF / WebP，单张 10 MiB，最多 10 张，合计 20 MiB，见 `front/src/lib/image-attachments.ts`）：超限或类型不对的文件在加入时就被拒绝并提示原因，不会发送。图片作为 AG-UI `image` 内容片段（`data` source）随用户消息发送，可以只发图片；有问题待回答时，composer 发出的回答带上所附图片，但回答必须有文字。每次请求只带服务端会读取的消息：最后一条用户消息，或末尾的工具结果（`ButterAGUIAgent`），所以之前的图片不会重发，请求体不会因历史图片超过 32 MiB 上限。用户消息的图片显示在文字上方，刷新后从 thread 历史还原。
- Chat 的 run 不随页面结束（ADR-0016）：每次 run 都请求 detach（`forwardedProps.butterRun`），离开页面、刷新、切换 thread 或点 “New thread” 都只是不再跟随，run 在服务端继续直到结束。Stop 按钮先调用 stop 端点，服务端接受（或回答没有进行中的 run）后再在本地结束这次流；服务端拒绝时提示原因，run 仍显示为进行中，可以再点一次。被停止的 run 以 `code: "stopped"` 的 `RUN_ERROR` 结束，不作为失败提示。打开仍有 run 在进行的 thread 时（run 进行中刷新、回到这个 thread、在另一个标签页打开），页面显示到触发这次 run 的那一轮为止的对话，在回复的位置显示运行中，并实时重新接入这次 run（#407）：先从 Run Log 重放它已产生的部分，再随 run 继续流式显示，和本页发起的 run 一样，文字不会重复出现。工具调用带结果，卡片出现在产生它的回复里、更新时原地刷新，共享状态随 run 变化，run 停在问题上时显示问题的输入框或表单。run 失败或被停止时显示下面的提示，引用触发这次 run 的那一轮，失败时同时弹出错误 toast。重新接入期间 composer 可以输入；Stop 先调用 stop 端点，服务端接受后在本地结束这条流。接入返回 204 或失败、流以 `butter.fallback` 标记结束或中途断开、流重放的不是历史报告的那次 run，或者只有 UI 快照报告 `running`（这次 run 在读取历史之后才开始，历史里没有它的那一轮）时，改为等待 run 结束（#406）：composer 禁用，带退避（1 秒起，每次翻倍，最长 5 秒）重新读取 thread 历史，直到历史不再报告 `running`，再连同 UI 快照显示 run 留下的回复、卡片和表单，取代已流式显示的部分。等到的 run 失败或被停止时，结束等待的那次读取所带的 `lastRun` 会直接显示下面的提示，不必刷新。等待期间 Stop 照常可用：stop 端点接受后立即重新读取，直到历史显示 run 已结束。等待中的读取遇到 502、503、504 或没有响应时下次重试，遇到 409 和其他失败则结束等待，显示加载失败（可 Retry）；打开 thread 时的那次读取失败也不自动重试，任何读取都不会因 409 重试。本页发起的 run，如果它自己的 POST 流以 `butter.fallback` 标记结束（Run Log 被截断、过期或丢失，run 仍在继续），也这样等待（#409）：回复保留已流式显示的部分并显示为运行中，不再接入 Run Log（它会以同样方式结束），等 run 结束后由读取到的回复取代；等待期间 Stop 照常可用。
- Chat 里失败或被停止的 run 留在对话下方（#408），以内联提示显示：失败时显示 “This run failed” 和错误原因，被停止时显示 “Stopped”；提示引用触发这次 run 的那一轮输入，附带的图片显示为张数。run 结束时的 `RUN_ERROR`、本页的 Stop 都会显示它，刷新后由 thread 历史的 `lastRun` 恢复；之后有新的 run 开始就消失。失败仍会弹出错误 toast，被停止不会。“Restore input” 把那一轮的文字和图片放回 composer，并提示重新发送会开始新的 run，可能重复外部工具操作。刷新后，只有历史里最后一条用户消息正是这一轮时，才能连图片一起恢复；否则只恢复 Invocation 记录里的文字（最多 4096 字节）。回答问题或表单的 run 没有自己的输入，不提供恢复。

## 18.5 Telegram 运维前提

- **Redis 是基础设施，不是缓存**。启用 Telegram 入站要求 Redis 配置持久化
  （AOF/RDB）、足够存储、**不设驱逐策略**。Stream 里是尚未处理的用户消息，被驱逐
  即等于丢失。预检会拦住未配置 Redis 的启用。
- **Webhook 需要负载均衡器**：`POST /api/telegram/webhook/{channel_id}` 必须在所有
  Pod 上公网可达并终结 TLS（Telegram 只投递到 https）。该路径绕过 workspace 鉴权，
  改用 Telegram 回传的 per-Channel secret 做常量时间校验。
- **Long Polling 供本地开发**：由 Redis 租约选出单一消费者。切换接收模式是显式运维
  动作，本版本**不保证**切换过程无丢失、无重复；`(channel_id, update_id)` 幂等仍然
  生效。
- **加密密钥的威胁模型**：Bot Token 与 Webhook secret 用数据库内的主密钥加密。该
  密钥与密文同库，因此**不能抵御数据库被完整攻破**。这是过渡方案，待 Secret
  Manager / KMS 支持替换；密文已记录 `key_id` 以便迁移。
- **保留期**：处理记录、Agent 输出与分段状态 30 天后由清理任务删除。

### 刻意的破坏性变更

- YAML 不再配置 Telegram/Discord 渠道；`channels:` 条目被忽略。
- 遗留 `AgentChannel`（含 Discord）不启动、不迁移，仅在启动日志中被报告。
- Notify Group 的 Telegram target 只接受 `destination_id`；原始 bot_token /
  chat_id / parse_mode / message_thread_id 在写入时被拒绝。

### 已知延后项

- **Telegram 直接回复无法恢复 automation `WAITING_INPUT`**：仍须通过 Dashboard 或
  `SessionService.ReplySession`（ADR-0003）。把 Topic 内的回复映射到某一条待答执行
  需要解决授权、超时、多条待答记录的选择与问题歧义，留待后续设计。
- **相册（`media_group_id`）不做聚合**：每条 update 都是独立的一次交互。跨 Pod 的
  聚合需要一个有界收集窗口，并对图片数量与合计 20 MiB 上限做约束，留待后续设计。

## 19. 部署形态

- **后端镜像**：`ghcr.io/<owner>/<repo>`（根 `Dockerfile`，distroless static Go 二进制 + cosign 签名）。
- **前端镜像**：`ghcr.io/<owner>/<repo>-front`（`front/Dockerfile`，node:22-alpine 编译 + nginx:1.27-alpine 运行；带 SPA fallback + `/healthz`）。
- 两个工作流分别为 `.github/workflows/docker-publish.yml` 和 `front-publish.yml`，PR 阶段只 build，main / tag 阶段 push + sign。

## 20. 进程拓扑

```text
cmd/butter (服务端)
  ├── HTTP / ConnectRPC / A2A     (:8080)
  ├── h2c ConnectRPC              (:8081 /api)
  ├── DaemonConnectorService      (:8081 /api)
  ├── MCP Gateway                 (:8080, :8081)
  ├── Telegram receiver / poller / worker
  ├── Automation scheduler
  └── Runner + Invocation recorder

cmd/butter-daemon (客户端)
  └── 反连服务端 -> 本地 executor (ACP: opencode / claude-code / gemini, shell)
```

## 21. 当前限制

- `runner.Service.Run` 仍以同步返回最终文本为主，长耗时 daemon 任务会占用调用链。
- MCP toolset 当前支持 streamable HTTP 与 SSE transport；MCP Gateway 只支持 streamable HTTP（见 3.1）。
- A2A remote agent 需要 `url`；daemon remote agent 需要 `daemon_runtime_id`、`acp_runtime` 与在线 daemon runtime。
- `BridgeDiagnostics.memory_limit_bytes` 当前总是 0（未读 cgroup）。
- 当前普通 API token 在所属 workspace 内拥有 `api:*` 权限；daemon token 只有 `daemon:connect`，并可设置 `expires_at`。
- runner、channel manager、automation scheduler 共享同一个进程，按 workspace 区分 agent，不同 workspace 可以使用同名 agent。`agent_id` 只保证 workspace 内唯一，运行时通过 `ResolveAgentRef` 在 workspace scope 内**仅按 `agent_id`** 解析（无 legacy name 解析路径；跨 workspace 隔离在 ConnectRPC 边界与 runner 强制）。
- Automation v1 是线性有序 step，不支持 DAG、人工审批 gate 或持久化 worker queue；webhook/channel/daemon event trigger 字段已建模但尚未接入事件路由。
- 内置 system agent 仍为全局注册；daemon connector 是 `/api` 下的长连接入口，但连接、registry、任务路由和配置均按 workspace 隔离。
- `pkg/proto/agents/v1` 为生成代码，改动需在 `proto/agents/v1` 中完成后重新生成。
- 长期记忆 v1：Workspace Memory 在 workspace 内共享，不区分人（按人区分的 scope 见 #347）；记忆管理只支持查看、搜索、删除单条，不支持修改和一键清空，列表最多显示 200 条，更早的记忆靠搜索找到；PI / Cursor agent 不支持；只对接 mem0 OSS，不支持 mem0 云平台。

## Work Station（四平台只读预览）

认证路由 `/work-station` 提供 Workspace 共享的 Linear/Plane Issues、GitHub Issues/PR 和 GitLab Issues/MR 列表、详情、本地筛选候选与刷新；筛选条件、排序和打开的事项写在 URL 里，可以分享。可以按更新或创建时间排序，并显示符合条件的总数。“Assigned to me” 只看分配给自己的事项：每个人在每个来源选一次自己的账号（只有本人可见），用 GitHub 登录 Butter 的人会自动匹配 GitHub.com 账号。在事项侧边栏点 “Ask an agent” 会打开一个带上该事项的新对话：选 Agent、写明要做什么再发送，不会自动运行；事项内容由外部人员撰写，随消息注明是资料而非指令，但不能完全排除提示注入，敏感工具较多的 Agent 请谨慎使用。owner/全局管理员在 `/work-station/connections` 管理独立连接和明确选中的 Team/Project/Repository，清空 Key、删除连接、移除范围都要先确认；Workspace admin 和 member 只能浏览、刷新。连接暂停或范围不可读时，列表上方会说明哪些来源的事项没有显示。Plane Host 在 Admin 的 Git Hosts 区管理，只有全局管理员能变更；Plane Key 继承创建者权限的风险在连接表单明示。

Key 通过数据库 Keyring 加密；清空/轮换、移除范围和删除连接立即撤销旧来源可见性。四平台完整扫描可按已注册游标跨重启继续，未完成 staging 不可见；数据库中共享的预算与 fencing 在运行时生效。GitHub 支持重叠增量与隔离的 ETag；其余平台仍做可恢复完整核对。真实平台版本/凭证/受控数据集和实际两 Pod 门禁尚未通过，详见 [实现范围与限制](work-station.md)。
