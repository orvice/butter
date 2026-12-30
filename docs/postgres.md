# PostgreSQL 存储后端

`storage_backend: postgres` 把所有需要持久化的数据放进 PostgreSQL。本文说明如何配置、
如何从 MongoDB 切换，以及日常运维。设计决策见
[ADR-0021](adr/0021-postgresql-storage-backend.md)。

**切换后是一个空库**：Butter 不会从 MongoDB 复制任何数据。默认后端仍是 `mongo`。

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
- S3 账号必须有删除权限，否则删除 Skill、Agent 文件或 workspace 会失败，过期会话的图片也清理不掉。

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
  oauth_signup_emails: ["@example.com"]  # 配置了 OAuth 登录时：谁可以新建账号
```

- 三类内容可以共用一个桶，`key_prefix` 必须不同。
- 每个 Pod 有自己的连接池。Pod 数 × `max_open_conns` 要低于 PostgreSQL 的
  `max_connections`，并为滚动更新时多出来的 Pod 留余量。
- 使用 `postgres` 后端时不会连接 MongoDB，`mongo_uri` 不起作用。

## 3. 从 MongoDB 切换

### 3.1 哪些东西要重建

所有 ID 都会重新生成，因此除了重建配置，还有外部的地方要跟着改：

| 内容 | 要做的事 |
| --- | --- |
| 用户、工作区、成员 | 重建；所有人重新登录。OAuth 用户首次登录时自动建账号，邮箱须在 `auth.oauth_signup_emails` 中 |
| 模型、模型组、MCP、Agent、Skill、Agent 文件、自动化、通知组 | 重建；密钥重新填写 |
| API token、daemon token | 重新签发，并更新使用它们的客户端 |
| 使用 `X-Workspace-ID` 的客户端 | 换成新的工作区 ID |
| Telegram | 重建 Channel 和 Destination；Webhook 由 Butter 重新注册 |
| Linear、Plane | 重建 App 并重新安装；Webhook 地址包含 App ID，要在对方后台更新 |
| 仓库绑定 | 重新绑定并填写 PAT |
| 长期记忆（mem0） | mem0 中的数据还在，但按旧的工作区 ID 保存，新工作区查不到 |
| 会话和运行历史 | 不保留 |

### 3.2 先在测试环境验证

测试环境必须使用**自己的 Redis**，不能与生产共用。Redis 中的键不区分环境，共用时：

- 测试环境可能抢到自动化调度的租约，生产的定时任务就不再执行；
- 测试环境会取走生产的 Telegram、Linear、Plane 消息，因为不认识对应的渠道而丢弃。

同样，不要在测试环境登记生产正在使用的 Telegram Bot：一个 Bot 只能有一个 Webhook 地址，
后注册的会覆盖先注册的。

### 3.3 切换生产

1. 建好空的数据库和 S3 桶，准备一个**空的 Redis**。沿用原来的 Redis 时，其中残留的消息会
   因为找不到渠道而被丢弃。
2. 停掉所有旧 Pod，等它们退出。**不要滚动更新**：新旧 Pod 会各写各的库，并争抢同一批
   租约和消息。
3. 用新配置启动。第一个 Pod 执行迁移，其他 Pod 最多等待 5 分钟；迁移完成后才开始监听端口。
4. 确认 `GET /status`（需要登录或 API token）返回 `"active_backend": "postgres"` 和
   `"persistent": true`，Dashboard 首页的 Database 为正常。
5. 用初始管理员登录，按 3.1 重建配置，然后发一条带图片的消息，重启 Pod，确认会话和图片还在。

### 3.4 回退

停掉所有 Pod，把 `storage_backend` 改回 `mongo`，换回原来的 Redis，再启动。PostgreSQL
后端不接触 MongoDB，原来的数据保持切换时的样子。切换之后产生的数据不会带回去；Linear 和
Plane 后台的 Webhook 地址要改回，Telegram 的 Webhook 会自动改回。

确认不再回退之前，不要删除 MongoDB 的数据和原来 S3 前缀下的文件。

## 4. 运维

### 升级

- 迁移随程序发布，启动时自动执行，只前进不后退。
- 旧版本程序可以在已经迁移过的库上启动，但不保证能用：回退版本前，先看两个版本之间的迁移
  有没有删除或改名旧版本需要的列，有没有新增没有默认值的必填列（旧版本不会填写，写入会失败）。
  滚动升级时，还在运行的旧 Pod 也一样。例如 `20261229155858_session_workspaces` 之后，旧版本
  无法保存会话消息。

### 数据保留

一个 Pod 每分钟清理一次过期数据：

| 数据 | 保留时间 | 配置 |
| --- | --- | --- |
| 会话及其图片 | 最后一条消息后 90 天 | `sessions.retention_days`，负数为永久 |
| Agent 运行记录、Plane 的处理与回复记录 | 90 天 | `invocations.retention_days`，负数为永久 |
| 自动化运行及步骤 | 结束后 30 天 | 固定 |
| Telegram、Linear 处理记录 | 30 天 | 固定 |

不要给桶里的会话图片设置自动过期规则：仍在使用的会话可以比任何固定期限都老。

删除 workspace 时会立即删掉它的全部数据和 S3 文件，不等保留时间到期。`workspace_deletions` 表
记录最近一天删除的 workspace：没删完的（例如 S3 暂时不可用），以及删除时还在运行的任务事后写入的，
由每分钟的清理补删。

### 备份

- 数据库和 S3 桶要一起备份。数据库里只有图片和文件的引用；先备份数据库，再备份桶。
- 各类凭证的主密钥也在数据库里，拿到备份就能解密它们，请按密钥的标准保管备份。
- Redis 不需要备份。丢失后所有人要重新登录，尚未处理的消息会丢失。

### 排错

| 现象 | 原因 |
| --- | --- |
| `no database configured under store.db.butter` | 缺少 `store.db` 配置，或名字与 `postgres.store` 不一致 |
| `connect to store.db.butter: ...` | 地址、账号、密码或 `ssl_mode` 不对 |
| `storage backend "postgres" needs sessions.s3_bucket` | 三个桶的配置缺一不可 |
| `no S3 client is configured under store.s3...` | `s3_bucket` 填的是 `store.s3` 下的名字，不是桶名 |
| `auth initial admin is required` | 空库首次启动缺少初始管理员 |
| `create plane consumer group: ...` | 连不上 Redis |
| `permission denied for schema public` | 账号不是数据库所有者，也没有建表权限 |
| `postgres janitor pass failed` | 清理失败，过期数据会留到下一次；常见原因是 S3 没有删除权限 |

## 5. 开发

- 本地开发可以用 `storage_backend: memory`，不需要 PostgreSQL 和 S3。
- 表结构在 `internal/ent/schema`，约定写在 `common.go`。修改后执行
  `make migration NAME=...`，`BUTTER_DEV_PG_URI` 须指向一个空库。
- 每个存储与内存、MongoDB 实现共用一套契约测试。设置 `BUTTER_TEST_PG_URI` 后会在
  PostgreSQL 上运行。
- `cmd/butter` 的 `TestEndToEnd` 启动真正的程序，另外需要 `REDIS_ADDR`。
