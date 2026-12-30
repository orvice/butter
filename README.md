# Butter

Butter is a workspace-aware AI agent orchestration service built on the
[Butterfly](https://butterfly.orx.me) framework and powered by
[Google ADK](https://google.golang.org/adk). It runs configurable agent
workflows, exposes them through ConnectRPC/HTTP and Telegram destinations, and
provides a dashboard-oriented backend for operating agents across workspaces.

## What It Does

- Orchestrates LLM, sequential, parallel, loop, and graph Workflow agents
  (including human-input pauses).
- Scopes agents, model providers, Telegram channels/destinations, cron jobs,
  tokens, sessions, skills, and execution history by workspace.
- Connects agents to MCP servers, remote agents, Telegram destinations, and
  daemon workers.
- Supports agentskills.io skill bundles and optional Git-backed workspace
  content via repository bindings.
- Persists sessions, memory, auth, workspace data, cron jobs, and invocation
  history in PostgreSQL.
- Uses Redis for dashboard auth sessions, Telegram inbound queues/leases, and
  runtime preference state.
- Supports streaming chat, scheduled runs, object storage, tracing, and optional
  Langfuse integration.

## Getting Started

### Prerequisites

- Go 1.26.5+
- PostgreSQL and an S3 bucket ([guide](docs/postgres.md)). To try Butter without
  them, set `storage_backend: "memory"`: everything is gone when it stops.
- Redis
- [buf CLI](https://buf.build/) when regenerating protobuf code
- Optional S3 buckets for uploaded assets and ADK artifacts

### Configure

Copy the environment template and point it at the YAML config you want to run:

```bash
cp .env.example .env
```

The sample `.env.example` uses `BUTTERFLY_CONFIG_FILE_PATH=./config/butter.yaml`.
You can either place your runtime config there or change the variable to an
existing file such as `./config.yaml`.

Most service settings live in the YAML config, including auth bootstrap,
storage, tracing, and the optional root `apiToken`. Workspace-scoped agent,
MCP, remote agent, Telegram, model provider, cron, API token, and daemon
configuration is stored through the runtime config repository.

### Run

```bash
go mod tidy
export $(grep -v '^#' .env | xargs)
go run ./cmd/butter
```

Verify the service is up:

```bash
curl http://127.0.0.1:8080/ping
```

Expected response:

```json
{"service":"butter","message":"pong"}
```

When auth or API tokens are enabled, application endpoints require an
`Authorization: Bearer <token>` header. Workspace-scoped requests should also
send `X-Workspace-ID: <workspace-id>`.

## Daemon Worker

Butter can delegate work to daemon-backed remote agents. Start a daemon client
with:

```bash
go run ./cmd/butter-daemon --url http://localhost:8081/api --token bt_daemon_runtime_secret
```

The main HTTP/dashboard API continues to listen on `:8080`. The daemon worker
uses the h2c listener on `:8081` so bidirectional ConnectRPC streams can run over
cleartext HTTP/2.

For container deployments, `--url` and `--token` can also be supplied through
environment variables:

```bash
docker run -d \
  --name butter-daemon \
  --restart unless-stopped \
  -e BUTTER_DAEMON_URL=http://host.docker.internal:8081/api \
  -e BUTTER_DAEMON_TOKEN=bt_daemon_runtime_secret \
  -v /tmp/butter-daemon-workdirs:/tmp/butter-daemon-workdirs \
  ghcr.io/orvice/butter-daemon:main
```

See [docs/daemon.md](docs/daemon.md) for the full daemon setup and deployment
guide.

Before starting a worker, create a workspace-scoped `DaemonRuntime`, then issue
a runtime token for it. The token is a dedicated `API_TOKEN_KIND_DAEMON` token
with `daemon:connect` scope; it is accepted only by the daemon gRPC endpoint and
cannot call the HTTP API. The token determines the authoritative workspace and
daemon runtime id during registration.

Daemon-backed remote agents choose a runtime plus an ACP runtime (`opencode` or
`codex`). The server sends that choice in each task. The daemon has built-in ACP
profiles for `opencode acp` and `codex-acp`; custom local config can override or
extend those profiles:

```yaml
executors:
  acp:
    - runtime: opencode
      command: opencode
      args: ["acp"]
      permission_policy: deny
      fs:
        read: true
        write: true
      terminal: true
  shell:
    work_dir: /path/to/repo
```

`work_dir` is currently created by the server per session under `/tmp` and sent
as an absolute path for ACP tasks. In this interim model, the daemon must run on
the same host/container filesystem as the server, or both processes must mount a
shared volume at the same absolute path, otherwise the local ACP process will not
be able to `chdir` into the server-created directory. Legacy
`executors.opencode` config and `capability` in ACP profiles are still accepted,
but new configs should use `executors.acp[].runtime`.

## Development

### Frontend local development

The dashboard frontend lives in [front](front/). For local development, the
recommended setup is to keep `VITE_API_BASE_URL` empty and let the Vite dev
server proxy `/api` and `/ping` to the backend using `VITE_DEV_PROXY_TARGET`:

```env
VITE_API_BASE_URL=
VITE_DEV_PROXY_TARGET=http://localhost:8080
```

Then run:

```bash
cd front
cp .env.example .env.local
npm install
npm run dev
```

See [front/README.md](front/README.md) for the full local proxy behavior and
direct API call alternative.

### Backend development

Run tests:

```bash
go test ./...
```

Regenerate protobuf code when proto definitions change:

```bash
buf generate
```

The `Makefile` also provides:

```bash
make build
make buf
```

## Documentation

- [docs/app.md](docs/app.md) - product and capability overview
- [docs/architecture.md](docs/architecture.md) - system architecture
- [docs/api.md](docs/api.md) - API reference
- [docs/linear-agent-onboarding.md](docs/linear-agent-onboarding.md) - Linear Agent setup, verification and troubleshooting
- [docs/daemon.md](docs/daemon.md) - daemon worker setup and deployment
- [docs/storage.md](docs/storage.md) - object storage, static assets, and artifacts
- [docs/repo-binding-migration.md](docs/repo-binding-migration.md) - Git-backed workspace content
- [docs/project-structure.md](docs/project-structure.md) - repository layout
- [docs/adr/](docs/adr/) - architecture decision records

## License

See [LICENSE](LICENSE) for details.
