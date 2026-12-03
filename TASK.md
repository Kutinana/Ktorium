# 任务：用 MyGo 原版做 Ktory 剧本编辑器手感样机

完整规格在本目录的 `spec.md`，必须逐条照做；测试剧本在 `samples/`。这是两版对照样机中的一版（另一版用 Avalonia 做，规格完全相同），作者会在 Windows 上亲手比较两版的打字、滚动和动画手感，所以手感细节（平滑滚动、动画曲线、光标、输入法）和规格里的数值同样重要。

## 技术要求
- 框架：github.com/egoist/mygo，固定 `v0.11.1`，用它的原生 UI（`ui` 包、`ui/editor` 代码编辑器），不用网页前端。不要用 caelyreth/evil-mygo。
- 文档：https://mygo.run/docs ，重点看 `ui/editor` 的 Replacements（把原文范围显示成别的文字、控件或空白）、外部高亮、行样式、wrap 相关源码 `ui/editor/view.go`（里面有 `wrapIndent`，续行缩进目前取自前导空白宽度）。
- 两栏版面：左栏右对齐的说话人显示名用固定宽度的替换控件，续行要对齐右栏。如果 `v0.11.1` 做不到固定续行缩进，可以把 MyGo 复制进本目录 `third_party/mygo`，用 `go.mod` 的 `replace` 指向它并做最小改动；所有改动在 README 里逐条列出（文件、原因），方便以后向上游提交。
- 目标平台：Windows 10/11 x64 为主（纯 Go、`CGO_ENABLED=0`），macOS 也应能运行。
- Go 版本按 MyGo `v0.11.1` 的要求（go.mod 写明）。
- 行分类器放在单独的文件里，按 spec §2 实现，并写单元测试覆盖 `samples/` 两份剧本的每种行类型、行尾标签的切分和说话人显示名。
- 必须实现“不编辑直接保存逐字节不变”，写测试验证两份样例。
- 键盘规则（spec §5）写测试，能用 MyGo 的无窗口测试工具（`ui.Tester` 等）就用。

## 交付
- 可运行的程序，入口 `cmd/ktory-lab`。
- `run.ps1`（Windows：构建并用 `samples/lab.ktr` 启动）和 `run.sh`（macOS）。
- `README.md`：构建运行方法、框架版本、对 MyGo 的改动、已知问题、与规格的偏离及原因、你自己在 macOS 上的运行情况（截图放 `docs/screenshots/`：写作看法、演出看法，浅色和深色）。
- `go test ./...` 全部通过；同时交叉编译出 Windows 可执行文件确认能编过（`GOOS=windows GOARCH=amd64`）。
- 不要提交 Git。

可以使用你的 subagent 并行处理分类器、编辑行为和测试。
