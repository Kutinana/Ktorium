# 任务：把 MyGo 样机重做成自绘稿纸（第二版）

完整规格在本目录的 `spec.md`（第二版），必须逐条照做；测试剧本在 `samples/`。这是两版对照样机中的一版（另一版用 Avalonia 做，规格完全相同）。作者会在 Windows 上亲手比较两版，并拿 Incipit 当手感参照，所以 §7 的动效数值和规格里的其他数值同样重要。

第一版已提交在本仓库历史里（`Prototype v1: code-editor widget based`），基于 `ui/editor` 和替换。这一版**不再用 `ui/editor`**，改为在 MyGo 的底层 `ui` 包上自己做一个稿纸元素：自己排版每一拍的两栏、自己画光标和选区、自己处理键盘和输入法、自己管滚动。

## 技术要求
- 框架：github.com/egoist/mygo，固定 `v0.11.1`，只用它的底层 `ui` 包（自定义元素、绘制、`TextLayout` 一类的文字排版与命中测试、`HandleTextInput` / `TextInputClient` 输入法接口、帧时钟、偏好里的减少动态效果）。不用 `ui/editor`，不用网页前端，不用 caelyreth/evil-mygo。
- 参考：Incipit（https://github.com/caelyreth/incipit ，基于 MyGo 的写作软件）就是这么做的，可以 clone 下来读，重点看 `internal/ui/page`（自绘稿纸元素、`client.go` 的输入法接入、`paint.go`、`scroll.go`、`springs.go`、`flows.go`）和 `internal/ui/motion`（弹簧、光标、选区、滚轮、边缘回弹、视口滑动）。**Incipit 是 AGPL 协议：只读来理解它怎么用 MyGo 的接口和怎么组织动效，不能复制任何代码，所有实现自己写。** 注意 Incipit 用的是 MyGo 的一个分支，个别接口（如 `ui.WheelSpring`、`Services.Now`）上游没有，需要自己实现。
- 第一版对 `third_party/mygo` 的补丁是为 `ui/editor` 打的，不再需要的就撤掉；如果上游 `v0.11.1` 的底层接口确实做不到某件事（例如输入法候选框定位、拿到触控板精确滚动与滚轮格的区分），可以保留 `third_party/mygo` 并做最小改动，在 README 逐条列出（文件、原因），方便以后向上游提交。能不改就不改。
- 沿用第一版的行分类器和逐字节保存的代码与测试；在它上面按 spec §3 建“拍”的结构。
- 目标平台：Windows 10/11 x64 为主（纯 Go、`CGO_ENABLED=0`），macOS 也应能运行。
- 动效（spec §7）放在单独的包里，写单元测试：弹簧收敛与停止阈值、换目标保留速度、视口滑动的最长时间与承接速度、滚轮的累加与反向、光标呼吸曲线。
- 键盘规则（spec §6）逐条写测试，验证编辑后的原文；能用 MyGo 的无窗口测试工具（`ui.Tester` 等）驱动真实按键就用。

## 最要紧的一条
第一版在写作看法下能把光标移进收起的指令拍并用退格删掉它，作者全程看不见。spec §6“隐藏内容保护”和“看法来回切换”是硬性规则，§9 第 5 条的随机按键测试必须做、必须通过；编辑逻辑的设计要让“改到隐藏内容”在结构上做不到（例如编辑只能作用于可见栏的范围），而不是事后补判断。

## 交付
- 入口 `cmd/ktory-lab`，`run.ps1`、`run.sh` 照旧。
- 交叉编译出 Windows 可执行文件放到 `dist/ktory-lab.exe`（`GOOS=windows GOARCH=amd64 CGO_ENABLED=0`，与第一版同一路径，作者的启动脚本指向它）。
- `README.md` 重写：构建运行方法、框架版本、对 MyGo 的改动、已知问题、与规格的偏离及原因、你在 macOS 上的运行情况（截图放 `docs/screenshots/`：写作看法、演出看法，浅色和深色；第一版的旧截图删掉）。
- `go test ./...` 全部通过。
- 不要提交 Git。

可以使用你的 subagent 并行处理：稿纸排版与绘制、编辑与键盘规则、动效包、输入法接入、测试。
