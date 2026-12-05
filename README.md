# Ktory 剧本编辑器样机 · MyGo 第四版

左侧是最大宽度 680 px 的自绘稿纸，右侧是跟随光标的原生试读区。窗口保留系统的关闭、最小化和最大化按钮。文件、导航、显示和设置在左上角的四个圆按钮里。可拖动编辑区顶部空白或试读区第一行移动窗口，双击最大化或还原。

- **写作**收起译文和标签，保留说话人、正文、选项、节和只读节奏标记。节末或分支末尾的空草稿拍可以退回上一层。
- **演出**可编辑完整原文。跳转、调用和控制流各有符号，光标进入时露出可编辑的原文。
- **翻译**可逐拍补对白、旁白、选项和说话人名。源语言只读，目标语言实时写回对应的 `@xx:`、选项文字或 `@speaker` 项。清空译文并离开栏位会删掉空译文。多行文字可点提示到演出修改。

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

省略文件路径时，优先打开上次的剧本，其次打开 `samples/lab.ktr`。打开对话框支持 `.ktr` 筛选，也可把剧本拖进窗口。文件必须是 UTF-8，可带 BOM。保存保留既有换行、行尾空白和末尾换行；发生编辑时只替换该操作涉及的原文。新文件首次保存会打开另存为对话框。关闭或切换文件前会提醒保存。重新激活窗口时会检查磁盘上的内容，有冲突时可重新载入或保留本地修改。

最近文件及光标行、窗口位置和大小、分隔比例、外观、显示偏好和翻译语言对保存在 `state-mygo.json`。Windows 路径为 `%APPDATA%\KtoryLab\`，macOS 路径为 `~/Library/Application Support/KtoryLab/`。复核可直接运行可执行文件并传入 `--theme=light` 或 `--theme=dark`，配合 `--snapshot` 启动时跳过状态读写。启动选项可以放在剧本路径前面或后面，例如 `ktory-lab.exe .\samples\lab.ktr --theme=light --snapshot`。窗口小于 980 px 时自动收起试读区。

### 按键

macOS 用 `Cmd` 代替 `Ctrl`，用 `Option` 代替 `Alt`。输入法组字时，候选相关按键交给输入法。

| 按键 | 作用 |
| --- | --- |
| `Ctrl+N` / `Ctrl+O` | 新建 / 打开 |
| `Ctrl+S` / `Ctrl+Shift+S` | 保存 / 另存为 |
| `Ctrl+F` | 查找。查找框里用 `Enter` / `Shift+Enter` 循环，`Esc` 回到当前匹配处 |
| `Ctrl+1` / `Ctrl+2` / `Ctrl+3` | 写作 / 演出 / 翻译 |
| `Ctrl+\` / `Ctrl+J` | 收起或展开试读区 / 跳到试读当前拍 |
| `Ctrl+T` / `Ctrl+Shift+F` | 打字机滚动 / 专注模式 |
| `Ctrl+=`、`Ctrl++` / `Ctrl+-` / `Ctrl+0` | 放大 / 缩小 / 回到 100%，稿纸和试读内容一起缩放，范围 80%～150% |
| `Alt+1`～`Alt+4` / `Ctrl+,` | 文件、导航、显示、设置菜单 / 设置菜单 |
| 菜单里的方向键、`Enter`、空格、`Esc` | 选择，切换圆按钮菜单，执行或关闭 |
| 翻译里的 `Enter`、`Tab`（可加 `Shift`） | 下一栏 / 上一栏 |
| 翻译里的 `F8` / `Shift+F8` | 下一处 / 上一处未译项 |
| 写作分支或节末尾空拍的 `Enter`、`Shift+Tab` | 退出一层 |
| 试读里的空格、`Enter`、数字键、`Esc` | 继续、选择或回到稿纸 |

在说话人栏打字或删字时，可按任一语言的显示名或 id 联想。前缀匹配不区分大小写，候选依次按 id、显示名（平假名和片假名互通）、拼音全拼或罗马音、拼音首字母排序，同一级按声明顺序。`Alt+↓` 显示全部已声明的说话人，`↑`／`↓` 选择，`Tab` 或 `Enter` 采用，`Esc` 关闭。输入 `:` 或 `：` 时，只有完整 id、原样显示名、完整拼音或罗马音会写成对应 id，其余输入按字面写入。两种情况都进入正文。

汉字名用无声调、无分隔的拼音，包括日文汉字名（`月島` 可用 `yuedao` 或 `yd`），`ü` 可打 `v` 或 `u`（`吕` 可用 `lv` 或 `lu`）。假名支持平文式和训令式，例如 `しろ` 可用 `shiro` 或 `siro`。`ん` 可打 `n` 或 `nn`，促音双写下一个辅音，`ー` 省略。要用日文训读查找汉字名，可声明假名显示名或使用罗马音 id。

拼音表 `data/pinyin.txt` 由 `data/gen_pinyin.py` 从 Unicode Unihan 的 `kMandarin` 生成，取 CJK 基本区及扩展 A 中每字的第一个读音。表随程序嵌入，联想可离线使用。 [Unihan 数据来源](https://www.unicode.org/reports/tr38/#kMandarin) · [Unicode License v3](data/UNICODE-LICENSE.txt)

## 试读核心

MyGo 版通过标准输入输出与 `ktory-core-host` 子进程按行交换 JSON，Avalonia 版在本进程调用同一份 C# 试读逻辑。MyGo 版先在本程序同目录找 `ktory-core-host`，再找 `<本程序目录>/../../core-host/dist/ktory-core-host`。Windows 上两个路径都使用 `.exe` 后缀。缺少核心时，试读区底部显示说明，稿纸仍可编辑。 [试读协议](PROTOCOL.md)

有两种或更多语言时，试读顶部第二行用分段按钮或下拉菜单选择主语言，右侧可打开「对照」。主语言默认是剧本默认语言。切到当前对照语言时，主语言与对照互换。没有对照译文的台词或选项会省去对照行。主语言回退到默认语言时，台词和选项末尾按 Core 回复的 `actualLocale` 显示「未译」。

进入翻译时，试读暂用「译成」语言为主语言、「从」语言为对照。切换翻译语言对时试读同步改变，离开翻译后恢复原来的试读设置。说话人卡片里的编辑会保留试读目标。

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
- 翻译回归覆盖说话人名、拍和选项译文的增改删，检查动到的原文范围、Core 语法、空译文清理、随机按键保护和撤销后的逐字节复原。
- 无窗口 `ui.Tester` 走实际窗口事件入口，覆盖文件确认、菜单、三种查找范围、翻译联动、跳转装饰、缩放锚点、剪贴板、组字和长行布局。文件测试使用临时目录和可替换的文件对话框。纯 Go 单元测试覆盖弹簧、滚轮、视口滑动和光标呼吸。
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
- 演出查找扫描完整原文。匹配到对白的缩进或冒号等分隔符时，光标回到相邻可编辑栏的边界。稿纸缩窄时给左侧按钮及章节线、试读指示留出空间。
- 同一行写有 `->` 或 `=>` 的简写选项使用内联译文，保留原分支写法。Core 会把内联的第一个 `]` 当作标签结束，因此这类译文不能输入 `]`。独立译文行允许 `]` 和引号。
- 第四版通过假核心验证行协议、试读语言联动和回退标记，并用无窗口渲染检查了浅色及深色界面。真实 Core 对两份样例的执行和写回语法，由作者用配套的 `ktory-core-host.exe` 复核。
- Windows x64 产物在 macOS 交叉编译。系统窗口按钮、文件对话框、系统级拖放和 Windows 输入法候选窗仍需 Windows 实机复核。

以下是第三版在 macOS 原生窗口的历史截图，展示基础稿纸排版。第四版的顶部控件、菜单和翻译栏见上文。

| 看法 | 浅色 | 深色 |
| --- | --- | --- |
| 写作 | [截图](docs/screenshots/writing-light.png) | [截图](docs/screenshots/writing-dark.png) |
