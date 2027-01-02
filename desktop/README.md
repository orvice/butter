# Butter Desktop

Butter 的原生 macOS 客户端，用 [MyGo](https://github.com/egoist/mygo) 的原生 UI 绘制，不使用 WebView。范围与验收见 [`docs/desktop-macos-phase1.md`](../docs/desktop-macos-phase1.md)，调研见 [`docs/research/mygo-butter-desktop.md`](../docs/research/mygo-butter-desktop.md)，进度在 Plane 的 BUTTER-49。

当前状态：**M0（骨架、构建、密码登录）**。聊天从 M1 开始。

## 现在能做什么

- **登录**：服务器地址、用户名和密码。密码只用于这一次请求；token 和到期时间存进钥匙串（服务名 `go.orx.me/apps/butter/desktop`）。
- **地址**：只接受 `https`，`http` 只用于本机的服务器。服务器要求跳转时不跟随，提示直接填写最终地址。
- **工作区**：只有一个时自动选中；有多个时选择，之后可以切换。重启后回到上次的工作区。
- **恢复登录**：启动时用钥匙串里的 token 恢复。连不上服务器时保留 token，可以重试；登录成功但读不到工作区时也一样；服务器拒绝 token 时才删除它并要求重新登录。
- **退出登录**：先删除本机的 token，再通知服务器。删除失败时仍是登录状态，并给出提示。
- **更换服务器**：先删除旧服务器的 token，并在后台结束那边的会话。切换期间才返回的结果会被丢弃。
- **出错提示**按原因区分：密码错误、账号禁用、登录过期、超时、连不上、证书不受信任、地址不是 Butter 等。不自动重试。

服务器地址、用户名和工作区存在 `~/Library/Application Support/butter/desktop.json`（权限 0600），里面没有 token 和密码。

## 还不做

- 聊天、AG-UI、A2UI（M1、M2），设置页（M1）。
- 窗口开着时登录到期：M0 登录后没有其他请求，要到重启时才会发现；M1 收到 401 就回到登录页。
- Developer ID 签名、公证、DMG（M3）。
- OAuth 登录、自动更新、Windows、Linux。只用 GitHub 或 Google 登录的账号没有密码，要先由管理员设置。

## 运行和打包

需要 macOS 13 或更高版本，以及 Go 1.27.3 或更高版本（根 module 仍是 1.27.1，两者互不影响）。

```bash
cd desktop
make run    # 直接运行
make app    # 打包成 build/darwin-<架构>/Butter Desktop.app
```

`make app` 用 `go.mod` 里锁定的 MyGo CLI 打包，配置在 `mygo.json`。打出的应用是本机签名（ad hoc），只能在构建它的 Mac 上打开；Apple 芯片的版本约 28.5 MB。

## 测试

```bash
cd desktop
go test ./...
go vet ./...
GOOS=darwin CGO_ENABLED=0 go vet ./...   # 在 Linux 上检查只有 macOS 才构建的窗口代码
```

- `internal/app` 和 `cmd/butter-desktop` 只在 macOS 上构建。窗口的测试用 `ui.NewTester`，不打开窗口。
- 测试不使用真实的钥匙串。
- CI：`desktop.yml` 在 Linux 上检查和测试；`desktop-macos.yml` 在 macOS 上运行窗口测试并打包，只能手动触发，因为 macOS runner 经常不可用。
- 连真实接口试用时，可以在仓库根目录运行 `go run ./mobile/tool/contractserver -addr 127.0.0.1:8765`。它用生产版的登录代码，数据只在内存里；账号见它的 `main.go`。

根 module 升级依赖后，这里可能要运行 `go mod tidy`，CI 会检查。

## 代码结构

```text
cmd/butter-desktop   main：读偏好、装配钥匙串、开窗口（macOS）
internal/app         窗口：登录、恢复、选择工作区、已登录（macOS）
internal/account     服务器、账号、工作区和 token 的唯一持有者
internal/authapi     AuthService / WorkspaceService 客户端与错误分类
internal/endpoint    服务器地址的规则，以及按服务器区分的凭证 key
internal/credentials 凭证存储接口、内存实现、钥匙串实现（macOS）
internal/prefs       非敏感偏好
internal/version     版本（mygo.json）与 VCS 修订
```

约定：

- 界面不直接发 HTTP。带密码或 token 的请求都用 `authapi.NewHTTPClient`，它不跟随重定向。
- token 只由 `account.Manager` 持有。改动已存的 token 和切换上下文，要在同一把锁（`storeMu`）里完成。
- 后台 goroutine 只通过 `App.update` 改界面状态。
