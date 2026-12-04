# Ktory 剧本编辑器手感样机 · MyGo 第三版

左侧是最大宽度 680 px 的自绘稿纸，右侧是跟随光标的原生试读区。选项组使用整块圆角浅色背景，上下各有 16 px 内边距，与前后文各额外留出 18 px，分支拍使用小字号。节的范围线按原文缩进标出归属，节末的空草稿拍可以退回根层级。

MyGo 固定为 `github.com/egoist/mygo v0.11.1`，通过 `go.mod` 的 `replace` 使用本地副本。稿纸和试读区共享底层 `ui` 的绘制、文字排版和帧时钟。构建用 Go 1.27.3，Windows x64 和 macOS 均使用 `CGO_ENABLED=0`。 [MyGo v0.11.1](https://github.com/egoist/mygo/releases/tag/v0.11.1)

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

- `Ctrl+\` 收起或展开试读区，也可以拖动分隔线调整宽度。窗口宽度低于 980 px 时自动收起试读区。
- `Ctrl+J` 或点击稿纸左侧的小三角，把光标移到试读当前拍的正文或选项开头。试读收起时也可用，光标按最后一次结果定位。
- 在分支末尾或节末尾的空草稿拍按 `Enter` 或 `Shift+Tab` 退出一层。
- 点击试读区取得焦点并继续读，也可用 `Space` 或 `Enter` 继续。待选选项悬停时亮起，可点击或按对应数字键。`Esc` 把焦点交回稿纸。保存、切换看法、跳到当前试读位置和试读区开关在两个区域都生效。

## 试读核心

MyGo 版通过标准输入输出与 `ktory-core-host` 子进程按行交换 JSON，Avalonia 版在本进程调用同一份 C# 试读逻辑。MyGo 版先在本程序同目录找 `ktory-core-host`，再找 `<本程序目录>/../../core-host/dist/ktory-core-host`。Windows 上两个路径都使用 `.exe` 后缀。缺少核心时，试读区底部显示说明，稿纸仍可编辑。 [试读协议](PROTOCOL.md)

试读顶部可切换主语言和副语言。主语言默认使用剧本语言，副语言默认为「无」。选定的副语言译文显示在台词或选项下方，缺少译文时省去这一行。副语言组禁用当前主语言，切换主语言发生重合时，副语言自动恢复为「无」。

剧本报错时，试读历史保留并淡化，底部错误栏显示行号和摘要。点击可展开或收起，长消息可在错误栏内滚动。点击「复制」可将行号、列号和完整消息复制到剪贴板，按钮显示「已复制」1.5 秒。错误修复后，错误栏自动收起，历史恢复原来的高度。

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
- Go 假核心子进程覆盖试读协议、请求去重、旧回复丢弃和退出重启。目标位置计算测试使用原样例验证选项路径、节起点和退出节后回到根。试读区保留共同历史前缀的排版和动画状态，核心报错时保留上次成功的历史。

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
- 跟随稿纸时，试读区按核心返回的 `currentIndex` 定位。继续读时定位到本次播放的最后一项，让越过稿纸目标后的新拍和待选项进入视野。
- 本次用 Go 假核心验证子进程交互，并在 macOS 原生窗口验证缺少核心时的界面。真实核心对两份样例的执行及语言切换仍需使用作者构建的 `ktory-core-host` 验收。
- Windows x64 产物在 macOS 上交叉编译。微软拼音和微软日语输入法的候选窗、原生标题栏和触控板仍需在 Windows 实机验收。

下图是在 macOS 原生窗口打开 `samples/lab.ktr` 后由 MyGo 窗口内容捕获接口导出的写作看法。拍摄时分别指定浅色和深色，右侧显示缺少核心的提示。常规启动跟随系统外观。

| 看法 | 浅色 | 深色 |
| --- | --- | --- |
| 写作 | [截图](docs/screenshots/writing-light.png) | [截图](docs/screenshots/writing-dark.png) |
