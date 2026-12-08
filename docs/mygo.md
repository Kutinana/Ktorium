# MyGo 补丁与联调

Ktorium 保留 `github.com/egoist/mygo` 的包路径，通过 `go.mod` 的 `replace` 和 `go.sum` 固定 fork 的源代码。普通构建和 CI 从 Go 模块代理下载固定版本。当前基线是上游 `v0.11.1`（`a6b1443931c10`），九组补丁在 `Kutinana/mygo` 的 `ktorium` 分支。 [上游基线](https://github.com/egoist/mygo/tree/v0.11.1) · [补丁分支](https://github.com/Kutinana/mygo/commits/ktorium/)

## 本地联调

将两个仓库放在同一父目录。在 Ktorium 根目录运行以下命令。已有 `go.work` 时，用 `go work use . ../mygo` 加入两个模块。

```sh
git clone --branch ktorium https://github.com/Kutinana/mygo.git ../mygo
go work init . ../mygo
go list -m -f '{{.Dir}}' github.com/egoist/mygo
```

最后一行应显示相邻的 MyGo checkout。之后 `go build ./cmd/ktorium` 和 `go test ./...` 会读取该 checkout 的源码。两台设备各自建立 `go.work`，通过 fork 分支同步 MyGo 的提交。仓库忽略 `go.work` 和 `go.work.sum`。要复现 CI 的固定依赖，在 macOS 上运行 `GOWORK=off go test -mod=readonly ./...`，在 PowerShell 中先设置 `$env:GOWORK = 'off'` 再运行 Go 命令。

## 在用补丁

| 提交 | 行为和上游验收点 |
| --- | --- |
| [`d0ab1424`](https://github.com/Kutinana/mygo/commit/d0ab1424) | **输入范围和候选窗。** 半角英数栏在 AppKit 和 Win32 提示输入范围，回正文时恢复默认。Windows 候选窗跟随组字光标，处理负坐标、DPI 和 IMM 返回的负错误码。向上游提案可拆成跨平台输入范围和 Windows 候选窗两个 PR，附微软拼音和日语输入法复现。 |
| [`418d7f07`](https://github.com/Kutinana/mygo/commit/418d7f07) | **Windows 精确触控板。** 利用消息来源识别整刻度触控板增量，旧驱动继续走增量推断。 |
| [`67c929d3`](https://github.com/Kutinana/mygo/commit/67c929d3) | **字形墨迹范围。** `TextLayout.InkBounds` 按 UTF-16 范围找可见字形，覆盖空白和非 ASCII 字形。 |
| [`1451eb36`](https://github.com/Kutinana/mygo/commit/1451eb36) | **富文本视觉间距。** `ShapeRichTextWithGaps` 让绘制、光标、选择和折行共享额外进位，Ktorium 自己决定在哪些字符之间加间距。 |
| [`8958079d`](https://github.com/Kutinana/mygo/commit/8958079d) | **渐变裁剪。** `Painter.ClipLinearGradient` 用渐变透明度裁剪一组绘制，可与现有路径裁剪组合。 |
| [`88d33fa0`](https://github.com/Kutinana/mygo/commit/88d33fa0) | **原生文本事件观察。** 自定义客户端的上屏、组字和取消组字也触发 `ObserveInput`。同一事件只上报一次。 |
| [`879b68d8`](https://github.com/Kutinana/mygo/commit/879b68d8) | **滚动透传。** `Element.ScrollThrough` 让浮层保留点击响应，同时将滚动交给背后的界面。 |
| [`316a1e46`](https://github.com/Kutinana/mygo/commit/316a1e46) | **布局像素比例。** `Context.PixelScale` 允许布局阶段选择适合设备像素密度的图片和缓存。 |
| `fbd53c62` | **Windows Restart Manager 退出。** 安装程序升级前关闭运行中的 Ktorium 时，主进程随之正常退出而不在关窗后残留后台进程（见 Ktorium `cf2479a`）。 |

## 提上游 PR 与升级基线

在 MyGo 仓库配置 `upstream` 指向 `https://github.com/egoist/mygo.git`。提 PR 时，从当时的 `upstream/main` 新建小分支，只挑该 PR 需要的提交。例如触控板修正可以这样取出。

```sh
git fetch upstream
git switch -c pr/precise-touchpad upstream/main
git cherry-pick 418d7f07
```

八笔提交都能独立应用到 `v0.11.1`。在上游 `d4a58e365915` 上，触控板补丁可以单独 cherry-pick，并通过 Windows x64 后端交叉编译。渐变裁剪可以无冲突地应用，但新版 `Painter` 的内部接口已变，编译前还需迁移。其余六笔有合并冲突。整组 rebase 在第一笔输入法变更就遇到冲突，原因之一是上游已移除独立的 `ui/text_input_client.go`。 [试验时使用的上游提交](https://github.com/egoist/mygo/commit/d4a58e365915)

升级时，从 `origin/ktorium` 开一个升级分支，例如 `ktorium-next`，再用 `git rebase --onto upstream/main v0.11.1` 重放当前这组补丁。对已经合入上游的补丁，验证对应行为后可在重放时跳过。保留已被 Ktorium 固定的旧提交的远端分支引用，以便旧版本仍能下载和构建。新分支验证通过并推送后，用 `go list -m github.com/Kutinana/mygo@新提交哈希` 解析伪版本，再用 `go mod edit -replace=github.com/egoist/mygo=github.com/Kutinana/mygo@伪版本` 更新引用。关闭 workspace 后运行 `go mod tidy` 和测试，把 `go.mod`、`go.sum` 一起提交。
