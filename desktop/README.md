# Butter Desktop

Butter 的原生 macOS 客户端，用 [MyGo](https://github.com/egoist/mygo) 的原生 UI 绘制，不使用 WebView。范围与验收见 [`docs/desktop-macos-phase1.md`](../docs/desktop-macos-phase1.md)，调研见 [`docs/research/mygo-butter-desktop.md`](../docs/research/mygo-butter-desktop.md)，进度在 Plane 的 BUTTER-49。

当前状态：**M3（发布验收）**。应用和打包流程已经完成；Developer ID 签名、公证和在另一台 Mac 上的验收还没有做，需要证书。发布步骤和手工验收清单见 [`RELEASING.md`](RELEASING.md)。

## 现在能做什么

- **登录**：服务器地址、用户名和密码。密码只用于这一次请求；token 和到期时间存进钥匙串（服务名 `go.orx.me/apps/butter/desktop`）。
- **地址**：只接受 `https`，`http` 只用于本机的服务器。服务器要求跳转时不跟随，提示直接填写最终地址。
- **工作区**：只有一个时自动选中；有多个时选择，之后可以切换。重启后回到上次的工作区。
- **恢复登录**：启动时用钥匙串里的 token 恢复。连不上服务器时保留 token，可以重试；登录成功但读不到工作区时也一样；服务器拒绝 token 时才删除它并要求重新登录。
- **退出登录**：先删除本机的 token，再通知服务器。删除失败时仍是登录状态，并给出提示。
- **更换服务器**：先删除旧服务器的 token，并在后台结束那边的会话。切换期间才返回的结果会被丢弃。
- **登录到期**：任何请求收到 401，或者到了到期时间后向服务器确认，就回到登录页。服务器地址、用户名和工作区都保留，重新登录后回到刚才的对话。
- **对话列表**：当前工作区里自己的对话，最近用过的在前，可以搜索。没有绑定 Agent 的旧对话打不开，不显示；Agent 已删除的会标明。
- **新对话**（⌘N）：选一个 Agent，写下第一条消息。默认选最近用过的 Agent；标题在第一次回复成功后由服务器生成。
- **发消息**：文字和图片（PNG、JPEG、GIF、WebP；最多 10 张，单张 10 MB，合计 20 MB），图片可以选择、粘贴或拖进窗口。Return 发送，Shift+Return 换行；输入法组合时的 Return 不会发送。
- **实时显示**：文字、工具调用和卡片按出现的顺序显示，结束后和服务器上的内容核对。回复属于服务器：离开对话、断网或退出应用都不会停止它，回来后自动接上；接不上时隔 1 到 5 秒读取一次，直到它结束。
- **没有发出的新对话**：第一条消息没有送达，或不知道有没有送达时，这个对话留在侧栏里，标着"没有发出"或"没有确认"，写过的内容都在。送达后变成普通对话；内容清空后离开，它就消失。
- **停止**（⌘.）：服务器确认后才显示"被停止了"。没写完的部分服务器不保存，只在离开这个对话之前看得到。几个 Agent 同时输出时，分不清哪部分没有保存，就不再显示。
- **没有发出的消息**会回到输入框，并说明原因（例如超过配额、对话正忙、连不上）。如果不知道服务器有没有收到，应用不会自己重发，而是让用户选择"再发一次"：它沿用同一个 `runId`，服务器保证不会重复执行。
- **失败或停止后**可以恢复当时的输入（包括图片），再次发送是新的运行。
- **回答提问**：表单直接填写，错误标在对应的字段下；没有表单的提问用文字回答。有多个提问时可以逐个回答；直接发消息则回答最早的一个，输入框上方会注明是哪个。无法显示的表单改用文字回答。
- **草稿**：没发送的文字、图片和表单内容跟着各自的对话，切换对话或登录到期都不会丢；退出登录时清除，不写入磁盘。
- **查看对话**：文字、图片、工具调用的参数和结果、结果卡片、提问和表单，以及上一次回复失败或被停止的原因。
- **外部图片不加载**：回复里的图片只显示完整地址，可以在浏览器中打开，因为地址可能带着 Agent 知道的内容（BUTTER-46）。直接内嵌在回复里的图片（`data:` 地址）只标出格式和大小。用户自己发送的图片是服务器返回的数据，直接显示。
- **设置**（⌘,）：外观、文字和界面大小（90% 到 200%，也可以用 ⌘+、⌘-、⌘0）、服务器、账号和退出登录、版本。⌘R 刷新；离开窗口一分钟以上或电脑睡眠后再回来时，也会刷新。
- **退出**：关闭窗口就是退出。有消息正在发送时，窗口先隐藏，等服务器应答后再退出，最多 30 秒；有没发送的内容时先询问。同一时间只运行一个。
- **键盘和 VoiceOver**：所有操作都能用键盘完成；回复的开始和结束、出错提示会念出来。
- **出错提示**按原因区分：密码错误、账号禁用、登录过期、超时、连不上、证书不受信任、地址不是 Butter 等。不自动重试。

读取失败和空对话分开显示，已经显示的内容不会因为刷新失败而消失。

服务器地址、用户名、工作区和外观存在 `~/Library/Application Support/butter/desktop.json`（权限 0600），里面没有 token 和密码。窗口的位置和大小存在 `~/Library/Application Support/Butter Desktop/window-state.json`。应用不写日志；崩溃时的调用栈写在 `~/Library/Logs/Butter Desktop/crash.log`。

## 还不做

- 选择模型：使用 Agent 自己的模型。重命名和删除对话：请用网页版。
- 示意图卡片（`FluidAIWorkloads`）只有文字；图表卡片画成横条并标出数值。
- 共享状态（`STATE_SNAPSHOT` / `STATE_DELTA`）不显示也不保存：桌面端没有用到它的地方，请求里总是 `state: null`。
- 切换工作区会中断还没得到应答的发送，消息会回到那个工作区的草稿里。退出登录时，还没得到应答的消息和草稿一起丢弃。
- 超过 50 KB 的单行文字不能粘贴：MyGo 排版一行的时间随长度平方增长，窗口会停住。
- ⌘A 只能选中显示过的行，这是 MyGo 的限制；要全部内容请用"复制全文"。
- OAuth 登录、自动更新、Windows、Linux。只用 GitHub 或 Google 登录的账号没有密码，要先由管理员设置。

## 运行和打包

需要 macOS 13 或更高版本，以及 Go 1.27.3 或更高版本（根 module 仍是 1.27.1，两者互不影响；`toolchain` 一行固定了打包用的版本）。

```bash
cd desktop
make run    # 直接运行
make app    # 打包成 build/darwin-<架构>/Butter Desktop.app
make dmg    # 两种架构和 DMG，按发布的标准检查，但不签名；只接受已提交的源码
make release   # 签名并公证，见 RELEASING.md
```

`make app` 用 `go.mod` 里锁定的 MyGo CLI 打包，配置在 `mygo.json`。`make app` 和 `make dmg` 打出的应用是本机签名（ad hoc），只能在构建它的 Mac 上打开。

## 测试

```bash
cd desktop
go test ./...
make contract   # 用桌面端的代码连接生产版 handler：读取、发送、断线、停止、表单，约 15 秒
go vet ./...
GOOS=darwin CGO_ENABLED=0 go vet ./...   # 在 Linux 上检查只有 macOS 才构建的窗口代码
```

- `internal/app` 和 `cmd/butter-desktop` 只在 macOS 上构建。窗口的测试用 `ui.NewTester`，不打开窗口。
- 测试不使用真实的钥匙串。
- `make contract` 会构建并启动 `mobile/tool/contractserver`，不需要 Redis 和 PostgreSQL。没有设置 `BUTTER_CONTRACT` 时，`go test ./...` 跳过它。
- CI：`desktop.yml` 在 Linux 上检查和测试；`desktop-contract.yml` 运行 `make contract`，只改后端的提交在合并到 main 后才检查；`desktop-macos.yml` 在 macOS 上运行窗口测试并打出不签名的 DMG，只能手动触发，因为 macOS runner 经常不可用；`desktop-release.yml` 由 `desktop-v*` 的 tag 触发，签名、公证并建立 Release 草稿。
- 连真实接口试用时，可以在仓库根目录运行 `go run ./mobile/tool/contractserver -addr 127.0.0.1:8765`。它用生产版的代码，数据只在内存里；账号见它的 `main.go`。再运行 `BUTTER_TEST_SERVER=http://127.0.0.1:8765 go test -count=1 -run TestRead ./internal/contract`，就会在工作区 `chat` 里写入各种对话。

根 module 升级依赖后，这里可能要运行 `go mod tidy`；依赖有变化时还要运行 `make licenses`，更新随应用发布的第三方许可证。CI 会检查这两项。

## 代码结构

```text
cmd/butter-desktop   main：读偏好、装配钥匙串、开窗口（macOS）
internal/app         窗口：登录、对话列表、对话、输入框、表单、草稿、设置（macOS）
internal/account     服务器、账号、工作区和 token 的唯一持有者；Access 是读取工作区数据的唯一出口
internal/authapi     AuthService / WorkspaceService 客户端与错误分类
internal/live        一个打开的对话：发送、跟随 run、重新接上、轮询、停止
internal/chat        对话的请求（每个只发一次），以及把 run 的事件折叠成回复
internal/a2ui        保存卡片和表单的状态，变成可以直接绘制的内容；表单的校验规则
internal/transcript  把对话排成列表的行，长回复按 Markdown 块拆开
internal/sse         SSE 读取器
internal/contract    用真实 handler 测试以上各层（只有测试）
internal/endpoint    服务器地址的规则，以及按服务器区分的凭证 key
internal/credentials 凭证存储接口、内存实现、钥匙串实现（macOS）
internal/prefs       非敏感偏好
internal/version     版本（mygo.json）与 VCS 修订
internal/licenses    检查 resources/ 里的许可证和 mygo.json（只有测试）
scripts/release.sh   打包、签名、公证和检查
```

约定：

- 界面不直接发 HTTP。登录用 `authapi.NewHTTPClient`，工作区里的数据都经过 `account.Access` 请求：它加上 token 和工作区，只发往这台服务器的 API，不跟随重定向，收到 401 就清除登录。
- 服务器、账号或工作区一变，旧的 `Access` 就失效，进行中的请求会中断。结果回到主线程后先检查 `Access.Current()` 再使用。
- token 只由 `account.Manager` 持有。改动已存的 token 和切换上下文，要在同一把锁（`storeMu`）里完成。
- 后台 goroutine 只通过 `App.update` 改界面状态。
- 发送、重试和等待只由 `live.Session` 决定。除非服务器明确说没有接受，一条消息绝不自动再发；需要再发时沿用同一个 `runId`。
- `chat.Conversation` 不会被修改：每一步得到一个新的，所以后台可以继续折叠，窗口可以放心读取。
- 实时回复的文字通过信号更新，行的 key 和内容不变，这样选中的文字和滚动位置才能保留。和服务器核对后，同一条消息沿用原来的 key。
- 表单和回答的内容放在草稿里，不放在行里：行滚出屏幕后会重建。
- 服务器拒绝运行时只给出英文原因，配额的数字由 `internal/app/draft.go` 从中读出；`mobile/tool/contractserver/quota_test.go` 固定了这些文字。
- 快捷键只写在 `internal/app/menu.go`：菜单栏先于窗口收到按键，MyGo 的默认菜单会占用 ⌘R。窗口测试没有菜单栏，用同一张表注册快捷键。
- 焦点所在的控件消失之前，要先把焦点交给别的控件。暂时不可用的按钮用 `AccessDisabled`，它仍能得到焦点。
- 每条消息行和每张卡片都包在 `ui.Errored` 里，一处显示失败不影响其他内容。
