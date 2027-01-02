# 发布 Butter Desktop

发布物是一个 DMG，里面是同时支持 Apple 芯片和 Intel 的应用，用 Developer ID 签名并经过 Apple 公证。

**tag 是 `desktop-v<版本>`**，例如 `desktop-v0.1.0`。不要用 `v0.1.0`：那会发布服务器、daemon 和网页的镜像。

## 一次性的准备

需要 Apple Developer Program 账号，以及一张 **Developer ID Application** 证书（连同私钥）。公证用 App Store Connect 的 API key。

在自己的 Mac 上发布：把证书装进钥匙串，然后保存公证凭据（名字要和 `mygo.json` 里的一致）：

```bash
xcrun notarytool store-credentials butter-notary
```

用 GitHub Actions 发布：新建一个名为 `desktop-release` 的 environment，建议设为需要审批，并只允许 `desktop-v*` 的 tag。在里面添加这些 secret：

| Secret | 内容 |
| --- | --- |
| `MACOS_CERTIFICATE` | 证书和私钥导出的 `.p12`，base64 编码 |
| `MACOS_CERTIFICATE_PASSWORD` | 导出时设的密码 |
| `NOTARY_KEY` | App Store Connect API key（`.p8` 文件的内容） |
| `NOTARY_KEY_ID` | 这个 key 的 ID |
| `NOTARY_ISSUER_ID` | Issuer ID |

## 每次发布

1. 改 `mygo.json` 的 `version` 和 `RELEASE_NOTES.md`（测试会检查两者一致），合并到 main。
2. 打 tag 并推送，`desktop-release.yml` 会测试、打包、签名、公证、检查，然后建一个 GitHub Release **草稿**。也可以在本机运行 `make release`，结果在 `build/darwin-universal/`。
3. 用草稿里的 DMG 完成下面的手工验收，并从 release notes 的"还没有验证"里去掉已经验证的。
4. 在 GitHub 上发布草稿。

`scripts/release.sh` 会检查：两种架构都在、最低系统版本、许可证文件、是从已提交的源码构建的、签名和 hardened runtime 有效、不允许调试器附加、Gatekeeper 接受、公证票据已经附上。任何一项不对就失败。`make dmg` 是同样的流程，只是不签名，用来试打包。

## 手工验收

自动测试覆盖不到的部分。在一台**没有构建过这个应用的** Mac 上做，用浏览器下载 DMG，这样它才带有隔离标记。

- [ ] 双击 DMG，窗口里是应用和"应用程序"文件夹；拖进去后双击打开，没有安全警告。
- [ ] 在 macOS 13 上，以及在一台 Intel 的 Mac 上，各打开一次。
- [ ] 登录、退出再打开：还是登录状态，钥匙串没有多余的询问。在询问时选"拒绝"，应用给出说明。
- [ ] 连接局域网里的服务器：系统询问本地网络权限时，说明是中文。
- [ ] 菜单栏每一项都有效，⌘N、⌘R、⌘.、⌘,、⌘+、⌘-、⌘0 都有效；"关于"里的版本正确；"帮助"能打开许可证。
- [ ] 中文输入法：在输入框、表单和搜索框里，候选窗跟着光标；组合时按 Return 不发送；放大到 200% 时也一样。
- [ ] VoiceOver：登录、选对话、听回复、填表单（含一次错误）、发送、停止。长消息不会念两遍。
- [ ] 只用键盘完成同样的流程，系统设置里的"键盘导航"开和关各一次。
- [ ] 触控板滚动一条长回复，手感流畅；拖选并滚动后复制，内容完整。
- [ ] 回复进行中合上盖子，几分钟后打开：回复接着显示，没有重复。
- [ ] 系统设置里打开"增强对比度""减弱动态效果"，换一种强调色，检查界面。
- [ ] 在 Retina 和普通显示器之间拖动窗口；全屏和分屏。
- [ ] 有没发送的文字时按 ⌘Q：先询问；没有时直接退出。
- [ ] 应用开着时，从 DMG 里再打开一个：回到已经开着的窗口。
- [ ] 覆盖安装下一个版本：仍是登录状态，钥匙串不询问。
