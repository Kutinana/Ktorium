# Ktory 剧本编辑器手感样机 · MyGo

样机使用 MyGo v0.11.1 的原生 `ui` 和 `ui/editor`。构建需要 Go 1.27.3，Windows x64 和 macOS 构建均关闭 CGO。[MyGo v0.11.1 发布页](https://github.com/egoist/mygo/releases/tag/v0.11.1)

## 构建和启动

在 Windows 10/11 x64 上，从项目目录的 PowerShell 启动。

```powershell
.\run.ps1
.\run.ps1 -Path .\samples\scarborough.ktr
```

在 macOS 上，从项目目录的终端启动。

```sh
./run.sh
./run.sh samples/scarborough.ktr
```

启动脚本将产物放在 `dist/`，省略路径时打开 `samples/lab.ktr`。也可以从项目目录直接运行 `go run ./cmd/ktory-lab samples/scarborough.ktr`。

## 验证

```sh
go test ./...
mkdir -p dist
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/ktory-lab.exe ./cmd/ktory-lab
```

文件测试把两份样例复制到临时目录，分别比较原文件、编辑器缓冲区序列化和保存结果的 SHA-256。另一个用例验证编辑后仍保留未改动的混合换行、BOM、行尾空白和无末尾换行的状态。

## MyGo 本地改动

`go.mod` 固定 `github.com/egoist/mygo v0.11.1`，并通过 `replace` 使用从该标签复制的 `third_party/mygo`（上游提交 `a6b1443931c10e6308c5fec726ec9544ee54bba5`）。以下路径相对于该目录。说话人、标签和模式投影使用 MyGo 原有的范围替换、外部高亮与行样式接口。 [MyGo 编辑器文档](https://mygo.run/docs/ui/code-editor)

| 文件 | 改动与原因 |
| --- | --- |
| `ui/editor/line_styles.go` | 为每个行样式增加首行和续行缩进，缓存按缩进区分。 |
| `ui/editor/view.go` | 换行测量和绘制使用指定缩进，让续行与右栏起点一致。预编辑时允许复用未变更行的缓存。 |
| `ui/editor/presentation.go` | 提供行间距、收起比例、淡化、正文区内边距、光标纵向锚定及应用编辑命令的单步撤销入口。 |
| `ui/editor/display.go` | 将间距和收起比例计入行高度及滚动定位。 |
| `ui/editor/replace.go` | 让说话人替换块内的点击落在正文起点。将行的裁切和淡化也应用到内嵌控件。 |
| `ui/editor/commands.go` | 让行首键跳到说话人替换块之后。 |
| `ui/editor/editor.go` | 整合收起行的命中、键盘纵向定位与滚动锚点。允许短暂留出顶部空间，以保持首拍的打字机位置。 |
| `ui/editor/build.go` | 在定位替换控件前更新滚动动画和光标锚点。 |
| `ui/editor/paint.go` | 应用行裁切、文本淡化、正文区边距和光标透明度。 |
| `ui/editor/state.go` | 暴露打字机滚动、滚轮缓动、柔和光标、组字状态和应用编辑后通知入口。 |
| `ui/editor/interaction.go` | 实现 45% 打字机滚动、滚轮接管、光标渐变和 IME 预编辑缓存复用。 |
| `ui/editor/interaction_test.go` | 测试滚动接管、光标渐变、组字跨行及布局复用。 |
| `ui/editor/input.go` | 组字期间拦住交给编辑器的 Enter、Tab、Backspace 和 Esc。挂接滚动输入和 IME 提交。 |
| `ui/editor/edit.go` | 将普通输入接入打字机滚动。剪贴板写入原文和物理换行，粘贴延用目标缓冲区的换行策略。 |
| `ui/editor/lineends.go` | 按缓冲区字节范围重建剪贴板的物理换行符。 |
| `ui/editor/syntax.go` | 允许外部高亮器声明单行组字期间其余行的着色稳定。 |
| `internal/windows/surface.go` | 正确处理 IMM 游标位置标志和有符号偏移，包括只移动组字游标的通知。 |

## macOS 运行与规格说明

在 macOS 26.7.3 arm64 上启动原生窗口，打开两份样例。下面四张图由实际窗口的内容捕获接口导出，包含编辑器和状态栏。启动时跟随系统外观，截图时临时指定浅色和深色。

| 看法 | 浅色 | 深色 |
| --- | --- | --- |
| 写作 | [截图](docs/screenshots/writing-light.png) | [截图](docs/screenshots/writing-dark.png) |
| 演出 | [截图](docs/screenshots/performance-light.png) | [截图](docs/screenshots/performance-dark.png) |

- `go test ./...` 覆盖分类、原样保存、原文剪贴、光标跳过隐藏范围、换行对齐、自动说话人、撤销重做、组字按键、两种看法和专注淡化。另在 `third_party/mygo` 运行了 `go test ./ui/editor`。
- Windows x64 构建用 `CGO_ENABLED=0` 交叉编译，产物为 `dist/ktory-lab.exe`。Windows 原生窗口、PowerShell 启动脚本、微软拼音和微软日语输入法的候选框，以及最终打字与触控板手感，仍需在目标机上实测。
- 几何尺寸采用 MyGo 的逻辑像素，行高在绘制时对齐设备像素。字体按系统已安装的字体回退，固定宽度栏中的超长说话人名用省略号显示。
- 跨行组字会给当前拍腾出显示空间，后续行的纵坐标因此移动。这些行保留已有的断行与排版缓存。演出看法下，标签块是原文范围的整体替换控件。修改参数时可选中标签块并粘贴修改后的原始标签文本。
