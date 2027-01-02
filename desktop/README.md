# Butter Desktop

Butter 的原生 macOS 客户端，用 [MyGo](https://github.com/egoist/mygo) 的原生 UI 绘制，不使用 WebView。范围与验收见 [`docs/desktop-macos-phase1.md`](../docs/desktop-macos-phase1.md)，调研见 [`docs/research/mygo-butter-desktop.md`](../docs/research/mygo-butter-desktop.md)，进度在 Plane 的 BUTTER-49。

当前状态：**M1（只读查看已有的对话）**。发消息从 M2 开始。

## 现在能做什么

- **登录**：服务器地址、用户名和密码。密码只用于这一次请求；token 和到期时间存进钥匙串（服务名 `go.orx.me/apps/butter/desktop`）。
- **地址**：只接受 `https`，`http` 只用于本机的服务器。服务器要求跳转时不跟随，提示直接填写最终地址。
- **工作区**：只有一个时自动选中；有多个时选择，之后可以切换。重启后回到上次的工作区。
- **恢复登录**：启动时用钥匙串里的 token 恢复。连不上服务器时保留 token，可以重试；登录成功但读不到工作区时也一样；服务器拒绝 token 时才删除它并要求重新登录。
- **退出登录**：先删除本机的 token，再通知服务器。删除失败时仍是登录状态，并给出提示。
- **更换服务器**：先删除旧服务器的 token，并在后台结束那边的会话。切换期间才返回的结果会被丢弃。
- **登录到期**：任何请求收到 401，或者到了到期时间后向服务器确认，就回到登录页。服务器地址、用户名和工作区都保留，重新登录后回到刚才的对话。
- **对话列表**：当前工作区里自己的对话，最近用过的在前，可以搜索。没有绑定 Agent 的旧对话打不开，不显示；Agent 已删除的会标明。
- **查看对话**：文字、图片、工具调用的参数和结果、结果卡片、等待填写的表单，以及上一次回复失败或被停止的原因。正在回复时会等它结束，再自动显示。
- **外部图片不加载**：回复里的图片只显示完整地址，可以在浏览器中打开，因为地址可能带着 Agent 知道的内容（BUTTER-46）。直接内嵌在回复里的图片（`data:` 地址）只标出格式和大小。用户自己发送的图片是服务器返回的数据，直接显示。
- **设置**（⌘,）：外观、服务器、账号和退出登录、版本。⌘R 刷新；离开窗口一分钟以上再回来时也会刷新。
- **出错提示**按原因区分：密码错误、账号禁用、登录过期、超时、连不上、证书不受信任、地址不是 Butter 等。不自动重试。

读取失败和空对话分开显示，已经显示的内容不会因为刷新失败而消失。

服务器地址、用户名、工作区和外观存在 `~/Library/Application Support/butter/desktop.json`（权限 0600），里面没有 token 和密码。

## 还不做

- 发消息、停止、边回复边显示、填写表单（M2）。
- 图表卡片只列出数值，示意图只有文字（M2 再决定是否绘制）。
- ⌘A 只能选中显示过的行，这是 MyGo 的限制；要全部内容请用"复制全文"。
- Developer ID 签名、公证、DMG（M3）。
- OAuth 登录、自动更新、Windows、Linux。只用 GitHub 或 Google 登录的账号没有密码，要先由管理员设置。

## 运行和打包

需要 macOS 13 或更高版本，以及 Go 1.27.3 或更高版本（根 module 仍是 1.27.1，两者互不影响）。

```bash
cd desktop
make run    # 直接运行
make app    # 打包成 build/darwin-<架构>/Butter Desktop.app
```

`make app` 用 `go.mod` 里锁定的 MyGo CLI 打包，配置在 `mygo.json`。打出的应用是本机签名（ad hoc），只能在构建它的 Mac 上打开。

## 测试

```bash
cd desktop
go test ./...
make contract   # 用桌面端的代码读取生产版 handler 的数据，约 10 秒
go vet ./...
GOOS=darwin CGO_ENABLED=0 go vet ./...   # 在 Linux 上检查只有 macOS 才构建的窗口代码
```

- `internal/app` 和 `cmd/butter-desktop` 只在 macOS 上构建。窗口的测试用 `ui.NewTester`，不打开窗口。
- 测试不使用真实的钥匙串。
- `make contract` 会构建并启动 `mobile/tool/contractserver`，不需要 Redis 和 PostgreSQL。没有设置 `BUTTER_CONTRACT` 时，`go test ./...` 跳过它。
- CI：`desktop.yml` 在 Linux 上检查和测试；`desktop-contract.yml` 运行 `make contract`，只改后端的提交在合并到 main 后才检查；`desktop-macos.yml` 在 macOS 上运行窗口测试并打包，只能手动触发，因为 macOS runner 经常不可用。
- 连真实接口试用时，可以在仓库根目录运行 `go run ./mobile/tool/contractserver -addr 127.0.0.1:8765`。它用生产版的代码，数据只在内存里；账号见它的 `main.go`。再运行 `BUTTER_TEST_SERVER=http://127.0.0.1:8765 go test -count=1 ./internal/contract`，就会在工作区 `chat` 里写入各种对话。

根 module 升级依赖后，这里可能要运行 `go mod tidy`，CI 会检查。

## 代码结构

```text
cmd/butter-desktop   main：读偏好、装配钥匙串、开窗口（macOS）
internal/app         窗口：登录、对话列表、对话、设置（macOS）
internal/account     服务器、账号、工作区和 token 的唯一持有者；Access 是读取工作区数据的唯一出口
internal/authapi     AuthService / WorkspaceService 客户端与错误分类
internal/chat        读取对话：列表、历史、卡片、跟随正在进行的 run
internal/a2ui        把 A2UI 消息变成可以直接绘制的卡片
internal/transcript  把对话排成列表的行，长回复按 Markdown 块拆开
internal/sse         SSE 读取器
internal/contract    用真实 handler 测试以上各层（只有测试）
internal/endpoint    服务器地址的规则，以及按服务器区分的凭证 key
internal/credentials 凭证存储接口、内存实现、钥匙串实现（macOS）
internal/prefs       非敏感偏好
internal/version     版本（mygo.json）与 VCS 修订
```

约定：

- 界面不直接发 HTTP。登录用 `authapi.NewHTTPClient`，工作区里的数据都经过 `account.Access` 请求：它加上 token 和工作区，只发往这台服务器的 API，不跟随重定向，收到 401 就清除登录。
- 服务器、账号或工作区一变，旧的 `Access` 就失效，进行中的请求会中断。结果回到主线程后先检查 `Access.Current()` 再使用。
- token 只由 `account.Manager` 持有。改动已存的 token 和切换上下文，要在同一把锁（`storeMu`）里完成。
- 后台 goroutine 只通过 `App.update` 改界面状态。
- 每条消息行和每张卡片都包在 `ui.Errored` 里，一处显示失败不影响其他内容。
