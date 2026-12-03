# Ktory 剧本编辑器手感样机 · MyGo 第二版

原生自绘稿纸。MyGo 固定为 `github.com/egoist/mygo v0.11.1`，通过 `go.mod` 的 `replace` 使用本地副本。稿纸用底层 `ui` 的元素、绘制、文字排版、帧时钟和输入法接口。构建用 Go 1.27.3，Windows x64 和 macOS 均使用 `CGO_ENABLED=0`。 [MyGo v0.11.1](https://github.com/egoist/mygo/releases/tag/v0.11.1)

## 构建和启动

在 Windows 10/11 x64 上从项目目录打开 PowerShell。

```powershell
.\run.ps1
.\run.ps1 -Path .\samples\scarborough.ktr
.\dist\ktory-lab.exe .\samples\lab.ktr
```

在 macOS 上从项目目录运行。

```sh
sh ./run.sh
sh ./run.sh samples/scarborough.ktr
```

省略文件路径时打开 `samples/lab.ktr`。`Ctrl+1` 切到写作，`Ctrl+2` 切到演出，`Ctrl+S` 保存，`Ctrl+T` 开关打字机滚动，`Ctrl+Shift+F` 开关专注淡化。已有说话人整栏显示，写作看法里可编辑说话人和正文，并可在只读标记前后插入新拍。

在 macOS 交叉编译 Windows 发布产物，或从仓库根目录运行检查。

```sh
go test ./...
mkdir -p dist
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/ktory-lab.exe ./cmd/ktory-lab
```

## 验证

- 两份原样保存测试对比文件的 SHA-256。混合换行、BOM、行尾空白和无末尾换行另有编辑后保存测试。
- 写作看法下，编辑、剪切和删除只接收当前投影的可编辑栏和可删除拍。随机回归每个样例运行 2,500 段，逐次比较保护内容，段末撤销到底并逐字节比对原文。
- 无窗口 `ui.Tester` 走实际稿纸事件入口，覆盖快捷键、剪贴板、组字和长行布局。纯 Go 单元测试覆盖弹簧、滚轮、视口滑动和光标呼吸。

## MyGo 本地改动

以下路径相对于 `third_party/mygo/`。上游基线为 v0.11.1（提交 `a6b1443931c10e6308c5fec726ec9544ee54bba5`）。

| 文件 | 改动与原因 |
| --- | --- |
| `internal/platform/surface.go`、`ui/text_input_client.go`、`ui/input.go` | 自定义文本客户端可声明当前输入范围，焦点和栏位更新时把它传到平台。 |
| `ui/text_input_client_test.go` | 验证说话人范围、正文恢复及组字时的输入状态。 |
| `internal/darwin/surface.go` | 说话人栏向 AppKit 提示罗马字输入源，切回正文时恢复系统默认。 |
| `internal/windows/surface_input.go`、`internal/windows/surface.go` | 设置半角英数 `InputScope`，并用 `ImmSetConversionStatus` 在半角英数栏里关掉输入法的中文／假名模式、离开时恢复（只设输入范围时微软拼音仍会组字）；回应 IMM 字符位置查询，将稿纸组字坐标换算到屏幕。 |
| `internal/windows/surface.go` | 候选框打开和光标移动时更新位置。保留第一版独立组字光标通知和负偏移处理。 |
| `internal/windows/pointer.go` | 使用系统报告的触控板来源，旧系统和未报告来源的驱动仍按滚动增量推断。 |
| `ui/editor/` | 恢复 `build.go`、`commands.go`、`display.go`、`edit.go`、`editor.go`、`input.go`、`line_styles.go`、`lineends.go`、`paint.go`、`replace.go`、`state.go`、`syntax.go`、`view.go`，删除第一版新增的 `interaction.go`、`interaction_test.go`、`presentation.go`。目录与 v0.11.1 一致。 |

## 平台验证与偏离

- Windows 说话人栏：在 Windows 10 实测，只设输入范围时微软拼音仍会组字（2026-12-03），所以同时关掉输入法的中文／假名模式，离开时恢复；实测说话人栏直接打出英文、回到正文恢复中文。若作者手动切回中文继续组字，说话人候选按组字串实时过滤，组字期间的按键归输入法。macOS 使用 AppKit 的输入源提示。
- MyGo 的滚动事件提供精确增量和惯性标志，触控板松手以 60 ms 无新精确增量判定，随后按规格的 550 ms 弹簧周期回弹。看法切换时逐帧按展开和收起的实际高度补偿滚动位置，以保持拍的屏幕锚点。打字机滚动与回到视野使用视口滑动公式。
- 长组字在当前栏临时覆盖画面，跟随候选位置滚动。后续拍的排版与原文在提交前保持稳定。
- 选项文字显示引号内的原文拼写，反斜杠转义可见，光标与删除把一个转义序列作为整体。这样可保留原始引号边界。
- Windows x64 产物在 macOS 上交叉编译。微软拼音和微软日语输入法的候选窗、原生标题栏和触控板仍需在 Windows 实机验收。

在 macOS 26.7.3 arm64 原生窗口打开了两份样例。下图由 MyGo 窗口内容捕获接口导出，拍摄时分别指定浅色和深色。常规启动跟随系统外观。

| 看法 | 浅色 | 深色 |
| --- | --- | --- |
| 写作 | [截图](docs/screenshots/writing-light.png) | [截图](docs/screenshots/writing-dark.png) |
| 演出 | [截图](docs/screenshots/performance-light.png) | [截图](docs/screenshots/performance-dark.png) |
