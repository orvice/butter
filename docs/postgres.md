# PostgreSQL 存储

Butter 把所有需要持久化的数据放进 PostgreSQL（`storage_backend: postgres`，默认值）。本文说明
如何配置和日常运维。设计决策见 [ADR-0021](adr/0021-postgresql-storage-backend.md)。

**从使用 MongoDB 的旧版本升级时，会从一个空库开始**，见 [3. 从 MongoDB 版本升级](#3-从-mongodb-版本升级)。

## 1. 依赖

| 依赖 | 存放内容 | 缺失时 |
| --- | --- | --- |
| PostgreSQL | 用户、工作区、Agent、会话、运行记录、自动化、各类渠道配置与凭证 | 拒绝启动 |
| S3 | 会话中超过 16 KiB 的图片等二进制内容、Skill 文件、Agent 文件正文 | 拒绝启动 |
| Redis | 登录会话、一次性登录与安装状态、消息队列、租约、Run Log | 启动失败 |

- PostgreSQL 版本：CI 使用 17，其他版本未测试。
- 不需要扩展，也不需要超级用户。账号须能在 `public` schema 建表，数据库的所有者默认可以：

  ```sql
  CREATE ROLE butter LOGIN PASSWORD '...';
  CREATE DATABASE butter OWNER butter;
  ```

- 直连 PostgreSQL，或使用**会话模式**的连接池。迁移和清理任务使用会话级 advisory lock，
  PgBouncer 的事务模式不支持。
- S3 账号必须有删除权限，否则删除 Skill、Agent 文件或 workspace 会失败，过期会话的图片和不再使用的头像也清理不掉。

## 2. 配置

```yaml
storage_backend: "postgres"

store:
  db:
    butter:                     # 与 postgres.store 一致
      driver: "postgres"
      host: "..."
      port: 5432
      user: "butter"
      password: "..."
      db_name: "butter"
      ssl_mode: "require"       # 留空等于 disable，即不加密
  s3:
    content:
      endpoint: "..."
      access_key_id: "..."
      secret_access_key: "..."
      region: "..."
      bucket: "..."             # 私有桶
      use_ssl: true

postgres:
  store: "butter"
  max_open_conns: 20            # 每个 Pod
sessions:
  s3_bucket: "content"
  key_prefix: "sessions"
  retention_days: 90
skills:
  s3_bucket: "content"
  key_prefix: "skills"
agent_files:
  s3_bucket: "content"
  key_prefix: "agent-files"
invocations:
  retention_days: 90

auth:
  initial_admin_username: "admin"   # 空库首次启动时必填
  initial_admin_password: "..."
  oauth_signup_emails: ["@example.com"]  # 配置了 OAuth 登录时：谁可以新建账号；也可在 /admin/sign-in 设置
```

- 三类内容可以共用一个桶，`key_prefix` 必须不同。
- 每个 Pod 有自己的连接池。Pod 数 × `max_open_conns` 要低于 PostgreSQL 的
  `max_connections`，并为滚动更新时多出来的 Pod 留余量。`max_open_conns` 最小为 2，填 1 也按 2 处理。

## 3. 从 MongoDB 版本升级

MongoDB 的实现已经删除，也没有迁移工具：Butter 不读取、也不修改原来的 MongoDB。`storage_backend`
仍为 `mongo` 时会拒绝启动，`mongo_uri` 和 `mongo_db` 不再起作用。

所有 ID 都会重新生成，因此除了重建配置，还有外部的地方要跟着改：

| 内容 | 要做的事 |
| --- | --- |
| 用户、工作区、成员 | 重建；所有人重新登录。OAuth 用户首次登录时自动建账号，邮箱须在 `auth.oauth_signup_emails` 或 `/admin/sign-in` 的名单中 |
| 模型、模型组、MCP、Agent、Skill、Agent 文件、自动化、通知组 | 重建；密钥重新填写 |
| API token、daemon token | 重新签发，并更新使用它们的客户端 |
| 使用 `X-Workspace-ID` 的客户端 | 换成新的工作区 ID |
| Telegram | 重建 Channel 和 Destination；Webhook 由 Butter 重新注册 |
| Linear、Plane | 重建 App 并重新安装；Webhook 地址包含 App ID，要在对方后台更新 |
| 长期记忆（mem0） | mem0 中的数据还在，但按旧的工作区 ID 保存，新工作区查不到 |
| 会话和运行历史 | 不保留 |

升级后确认 `GET /status`（需要登录或 API token）返回 `"active_backend": "postgres"` 和
`"persistent": true`，Dashboard 首页的 Database 为正常。

## 4. 运维

### 多套环境

每套环境必须使用**自己的 Redis**。Redis 中的键不区分环境，测试与生产共用时：

- 测试环境可能抢到自动化调度的租约，生产的定时任务就不再执行；
- 测试环境会取走生产的 Telegram、Linear、Plane 消息，因为不认识对应的渠道而丢弃。

同样，不要在测试环境登记生产正在使用的 Telegram Bot：一个 Bot 只能有一个 Webhook 地址，
后注册的会覆盖先注册的。

### 升级

- 迁移随程序发布，启动时自动执行，只前进不后退。
- 旧版本程序可以在已经迁移过的库上启动，但不保证能用：回退版本前，先看两个版本之间的迁移
  有没有删除或改名旧版本需要的列，有没有新增没有默认值的必填列（旧版本不会填写，写入会失败）。
  滚动升级时，还在运行的旧 Pod 也一样。例如 `20261229155858_session_workspaces` 之后，旧版本
  无法保存会话消息。
- 从 `20270101143500_sealed_config_credentials` 起，MCP Server（包括全局预设）的 `url`、`headers`、
  OAuth `client_secret` 和 `resource` 加密后存在 `config_resources` 的 `credential` 列，`spec` 里不再有。启动时以及
  每分钟的清理任务会把还是明文的记录加密，不用重新填写。
  - 旧版本读不到已加密的内容：滚动升级期间，旧 Pod 上用到这些 MCP 的 Agent 会暂时缺少工具；回退到
    旧版本也一样。出了问题请修复后再发布，不要回退。
  - 升级期间不要在 Dashboard 里修改 MCP Server。请求如果落到旧 Pod，表单里看不到地址和凭证，保存后
    以新填写的为准，缺少的要重新填。
  - 直接写在 Agent 配置 `mcp_servers` 里的 MCP Server 还没有加密，仍以明文存在 `agents` 表里。需要加密的请单独
    登记成 MCP Server，再用 `mcp_server_ids` 引用。
  - 升级前的备份里仍有明文。重要的上游 token 建议升级后更换。

- `20270102013000_quotas` 给 `agents` 加了 `deleted_at`，启动时和每分钟的清理任务会补上旧数据。滚动升级期间，
  旧 Pod 不检查配额，也不会填这一列，最多一分钟后补上。升级前已有的 workspace 没有创建者，不占任何人的名额。
- `20270102013100_storage_quota` 给 `skills` 和 `skill_resources` 加了 `size_bytes`，给 `agent_file_versions` 加了 `dropped`，
  并重建了两个索引。滚动升级期间，旧 Pod 不检查存储上限，也不写 `size_bytes`，每分钟的清理任务会补上。
  - **升级后每个 Agent 文件只保留最近 20 个版本**，更早的由清理任务分批永久删除，和有没有设置上限无关。
- `20270102081500` 去掉了 Agent 内容的 Git 同步（[ADR-0026](adr/0026-agent-content-lives-only-in-the-database.md)）：先把每个已绑定
  workspace 正在生效的描述和指令写回 `agents`（包括已删除的 Agent），再删除 `workspace_repo_bindings`、
  `agent_content_snapshots`、`repo_cache_snapshots` 和 `repo_cache_files`。没有绑定仓库的 workspace 内容不变。
  - **升级后不能回退到旧版本**，需要回退时只能恢复升级前的备份。滚动升级期间，旧 Pod 上读取和修改 Agent 会失败，
    已经加载的 Agent 仍能运行。
  - 如果启动时报 `takes the texts of its agents from commit ...`，说明那个 workspace 正在生效的内容不在数据库里，迁移
    没有改动任何数据。请启动旧版本，在那里重新同步或解除绑定，然后再升级。
  - 通过 Git 创建和保存 Agent 的操作记录会一起删除。创建到一半的 Agent 会补上当时填写的内容并变为可用。
  - 配置文件里的 `git` 一节不再起作用，可以删掉。Git 仓库本身不受影响；仓库里的 webhook 和 PAT 请自行删除。

### 数据保留

一个 Pod 每分钟清理一次过期数据：

| 数据 | 保留时间 | 配置 |
| --- | --- | --- |
| 会话及其图片 | 最后一条消息后 90 天 | `sessions.retention_days`，负数为永久 |
| Agent 运行记录、Plane 的处理与回复记录 | 90 天 | `invocations.retention_days`，负数为永久 |
| 自动化运行及步骤 | 结束后 30 天 | 固定 |
| Telegram、Linear 处理记录 | 30 天 | 固定 |
| MCP Gateway 的调用记录（`mcp_gateway_calls`） | 30 天 | 每个 MCP Server 的 `gateway_log_retention_days`，1–365 天 |
| 已删除的 Agent | 每个 workspace 最近删除的 50 个，更早的永久删除 | 固定 |
| Agent 文件的版本 | 每个文件最近 20 个，更早的永久删除 | 固定 |

已删除的 Agent 在下一次删除时就会清掉多出来的，每分钟的清理只处理升级前积累的，每次最多 500 个。永久删除后
只在 `purged_agent_ids` 里留下 ID，用来在重新使用这个 ID 时提示；它的操作记录（`agent_operations`）一起删除。

配额的上限在 `quota_limits` 表里，`workspace_id` 为空的是全局上限，`max` 为 NULL 表示不限。存储用量没有累计值，每次
从索引里求和：实测一个有 10 万个文件版本和 6.5 万张图片的 workspace 约 40 ms。设置了存储上限后，每次保存都要求一次和。

保存第 21 个版本时，最早的版本标记为 `dropped`，它的 S3 内容和这一行由每分钟的清理任务删除。

MCP Gateway 有两张表。`mcp_gateway_calls` 每次工具调用一条，脱敏后的参数最多占 4 KiB；过期时间在写入时就
算好，修改保留天数只影响之后的记录。`mcp_gateway_keys` 保存 key 的哈希和可用范围，吊销或过期后也不会自动删除。

用户头像和 Agent 图标在 `static.s3_bucket` 里，`avatars` 表为每个对象记一行。每次上传时，同一个 workspace（或用户）
没有在用的只留最新 10 个，更早的由每分钟的清理任务删除；规则见 [storage.md](storage.md) §7。升级前的头像没有记录，不会被删除。

不要给桶里的会话图片设置自动过期规则：仍在使用的会话可以比任何固定期限都老。

删除 workspace 时会立即删掉它的全部数据和 S3 文件，不等保留时间到期。`workspace_deletions` 表
记录最近一天删除的 workspace（这期间仍占创建者的名额）：没删完的（例如 S3 暂时不可用），以及删除时还在运行的任务事后写入的，
由每分钟的清理补删。

### 备份

- 数据库和 S3 桶要一起备份。数据库里只有图片和文件的引用；先备份数据库，再备份桶。
- 各类凭证的主密钥也在数据库里（`crypto_master_keys`），拿到备份就能解密它们，请按密钥的标准保管备份。
- MCP 的 OAuth token 默认也用这把主密钥。想把密钥和数据库分开，就在配置里设 `mcp_oauth.encryption_key`，并另外备份它：丢了之后，用它加密的 MCP 要重新授权。
- Redis 不需要备份。丢失后所有人要重新登录，尚未处理的消息会丢失。

### 排错

| 现象 | 原因 |
| --- | --- |
| `storage_backend "mongo" no longer exists` | 配置还是 MongoDB 版本的，见第 3 节 |
| `no database configured under store.db.butter` | 缺少 `store.db` 配置，或名字与 `postgres.store` 不一致 |
| `connect to store.db.butter: ...` | 地址、账号、密码或 `ssl_mode` 不对 |
| `storage backend "postgres" needs sessions.s3_bucket` | 三个桶的配置缺一不可 |
| `no S3 client is configured under store.s3...` | `s3_bucket` 填的是 `store.s3` 下的名字，不是桶名 |
| `auth initial admin is required` | 空库首次启动缺少初始管理员 |
| `create plane consumer group: ...` | 连不上 Redis |
| `permission denied for schema public` | 账号不是数据库所有者，也没有建表权限 |
| `credentials cannot be read and have to be entered again` | 主密钥丢失，或密文损坏。只影响日志里写明的 MCP Server，重新填写它的地址和凭证即可 |
| `it was sealed with mcp_oauth.encryption_key, which is not set any more` | 配置里的 `mcp_oauth.encryption_key` 被去掉了。加回原来的值即可恢复；不想再用它，就在 Dashboard 重新授权 |
| `credentials of MCP servers could not be sealed` | 启动时有记录没能加密，日志里有它的 ID 和原因。不影响使用，清理任务每分钟重试；一直出现时请修正或删除那条记录 |
| `the deletions of agents could not be recorded` | 启动时没能补上 `agents.deleted_at`。已删除的 Agent 会暂时占名额，清理任务每分钟重试 |
| `postgres janitor pass failed` | 清理失败，过期数据会留到下一次；常见原因是 S3 没有删除权限 |

## 5. 开发

- 本地开发可以用 `storage_backend: memory`，不需要 PostgreSQL 和 S3。
- 表结构在 `internal/ent/schema`，约定写在 `common.go`。修改后执行
  `make migration NAME=...`，`BUTTER_DEV_PG_URI` 须指向一个空库。
- 每个存储与内存实现共用一套契约测试。设置 `BUTTER_TEST_PG_URI` 后会在
  PostgreSQL 上运行。
- `cmd/butter` 的 `TestEndToEnd` 启动真正的程序，另外需要 `REDIS_ADDR`。
