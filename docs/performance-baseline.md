# 长剧本性能基线

## 《磷光》三栏分界线拖动

在 Apple M4 Pro、macOS 26.7.3（arm64）、Go 1.27.3 和仓库锁定的 MyGo 版本上，用项目文件列表、编辑区和中日双语文字试读模拟一次 60 帧的来回拖动。窗口宽 1534 DIP。改动前使用 `d0e3aef` 加同一份基准，前后各跑五轮。帧耗时包括指针事件处理、界面布局和绘制指令生成。原生窗口的 GPU 合成与呈现耗时未测量。

| 视图 | 各轮平均帧耗时的中位数（ms） | 300 帧中的最慢一帧（ms） |
| --- | ---: | ---: |
| 脚本 | 13.20 → 4.64 | 22.51 → 7.35 |
| 写作 | 4.97 → 4.73 | 9.64 → 7.26 |

拖动帧只重排可见脚本行及光标、试读标记所在的行。试读历史中仍能单行放下的文字复用排版。松手时补齐屏外布局，保持视口锚定同一行。`TestScriptDividerKeepsVisibleLayoutOnRelease` 将拖动中的可见行与完整排版比较，并核对松手前后的行位置。

```sh
CGO_ENABLED=0 go test ./cmd/ktorium -run '^$' -bench '^BenchmarkPhosphorescenceDividerDrag$' -benchtime=1x -benchmem -count=5
```

## 初始基线

下表记录 `v0.1.0-alpha.1` 的一次全量测试与基准运行。测试机为 Apple M4 Pro，运行 macOS 26.7.3（arm64）和 Go 1.27.3，使用 `CGO_ENABLED=0`。

| 基准 | 行数 | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkEditorType` | 5,000 | 9,349,345 | 19,213,602 | 22,125 |
| `BenchmarkEditorType` | 10,000 | 19,638,950 | 40,106,782 | 43,975 |
| `BenchmarkParse` | 5,000 | 2,173,340 | 4,527,032 | 1,067 |
| `BenchmarkParse` | 10,000 | 4,345,176 | 10,652,264 | 2,097 |
| `BenchmarkPaperReconcile` | 5,000 | 4,184,698 | 13,076,084 | 13,770 |
| `BenchmarkPaperReconcile` | 10,000 | 8,879,623 | 26,225,430 | 27,495 |

`BenchmarkEditorType` 在已打开、宽 960 DIP 的写作视图提交一个字符，统计无界面 UI 测试器处理输入、更新稿件和渲染该事件所请求帧的时间。舞台预览关闭，启用减少动态效果。`BenchmarkParse` 单独运行 Go 解析器。`BenchmarkPaperReconcile` 交替使用只相差一个字符的两份已投影稿件，统计已有排版缓存的 reconcile。基准文件位于 `testdata/benchmarks/`，包含中日英文本、标签、选项组和节跳转。

初始版本的万行键入耗时 19.64 ms，高于 60 Hz 下 16.67 ms 的单帧预算。一次 reconcile 占约 8.88 ms、27,495 次分配，Go 解析另测为 4.35 ms、2,097 次分配。

## 单行写作排版

写作视图中，编辑已有对白或旁白的正文、且源文本在正文之外完全相同时，检查现有行的投影后，只重算这一行的排版。行高变化交给原有定位逻辑处理。增删行、修改结构、切换编辑字段、视图或排版设置时执行全量重排。

在同一台机器、同一工作树上各跑三轮，表中取中位数。对照组通过 `go test -overlay` 将 `paper.updateLayout` 改为始终执行全量重排，其余代码和基准参数一致。

| 基准 | 行数 | 全量 ns/op | 单行 ns/op | 全量 B/op | 单行 B/op | 全量 allocs/op | 单行 allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkEditorType` | 5,000 | 8,587,106 | 4,522,627 | 19,215,004 | 6,136,708 | 22,081 | 8,377 |
| `BenchmarkEditorType` | 10,000 | 19,778,886 | 10,258,101 | 40,096,627 | 13,842,530 | 43,897 | 16,457 |
| `BenchmarkPaperReconcile` | 5,000 | 4,316,402 | 45,888 | 13,075,822 | 3,372 | 13,767 | 39 |
| `BenchmarkPaperReconcile` | 10,000 | 8,909,890 | 91,837 | 26,226,735 | 3,372 | 27,492 | 39 |

万行剧本的单次键入从 19.78 ms 降到 10.26 ms，三轮实测均低于 16.67 ms。这个基准测的是关闭舞台预览时的单字符输入。

```sh
go test -run '^$' -bench '^Benchmark(EditorType|PaperReconcile)$/^(5000Lines|10000Lines)$' -benchmem -count=3 ./cmd/ktorium
```

运行测试和全部基准。

```sh
go test -bench=Benchmark -benchmem ./...
```

只复测表中的三项。

```sh
go test -run '^$' -bench '^Benchmark(EditorType|Parse|PaperReconcile)$' -benchmem -count=3 ./...
```

`TestLongManuscriptReusesLayoutsWhileTypingAndScrolling` 在 5,000 行剧本连续输入和滚动，逐次检查未编辑的正文行是否复用原排版。换回旧缓存时，测试在第一次输入后失败。

## 空闲帧

稿纸只推进仍在动的行。行高或位移变化时才重新定位，选区、节线和命中索引复用已有几何。动画停稳后，光标通过 MyGo 的 `DrawOver` 和 `Painter.After` 重绘。下一次输入仍从最近一次绘制的时间推进弹簧。

2026-12-08 在 Apple M4 Pro、macOS 26.7.3（arm64）、Go 1.27.3、`CGO_ENABLED=0` 和本地 MyGo workspace 下测量。下两节的表格均取三轮中位数。“初始”为逐行推进、整稿解析的版本，“本轮前”为首轮优化的测试程序在本次对照中的读数。

| 行数 | 初始 ns/frame | 本轮前 ns/frame | 本轮后 ns/frame | ns/op 前 → 后 | B/op 前 → 后 | allocs/op 前 → 后 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 5,000 | 414,391 | 50,519 | 6,763 | 24,249 → 3,246 | 3,813 → 0 | 71 → 0 |
| 10,000 | 832,534 | 50,699 | 6,791 | 24,336 → 3,259 | 3,813 → 0 | 71 → 0 |

`BenchmarkEditorIdleFrame` 开稿后先推进 3 秒，再以 16 ms 为步进。`ns/op` 和分配量按每次推进统计，`ns/frame` 按实际绘制帧数折算。仓库原有的光标呼吸频率为 30 Hz，本轮前后均为每次推进平均绘制 0.48 帧。万行每帧比 5,000 行高 0.4%。另用相同步进直接数分配，每组实际绘制 60 帧，均为 0 次堆分配。

```sh
CGO_ENABLED=0 go test -run '^$' -bench '^BenchmarkEditorIdleFrame$/^(5000Lines|10000Lines)$' -benchmem -count=3 ./cmd/ktorium
go test -count=1 -v -run '^Test(EditorIdleFrameAllocations|IdleCaretRepaintsWithoutRebuildingTheView|PaperPlaceRowsMatchesFullPass)$' ./cmd/ktorium
```

`TestPaperPlaceRowsMatchesFullPass` 对照每帧的行坐标、弹簧值、命中列表与滚动上限。光标测试还比较实际像素，确认呼吸时只有光标区域发生变化。Windows 真机核对：2026-12-08 在 AMD Ryzen 9 7900X、Windows 10 22H2、Go 1.27.4 上，用 `CGO_ENABLED=0 go build -ldflags "-H=windowsgui"` 构建，打开稿件、光标留在稿纸里，先等 12 秒，再取 10 秒内的进程 CPU 时间。

| 稿件 | 改动前 | 改动后，窗口在前台 | 改动后，窗口在后台 |
| --- | ---: | ---: | ---: |
| `testdata/benchmarks/10000.ktr` | 11.2%–15.5% | 0.8%–1.4% | 0% |
| 《磷光》 | 3.3% | 0.9%–1.7% | 0%–0.5% |

数字为单核占比。窗口在后台时光标不显示，占用为零。所以前台剩下的约 1% 来自光标呼吸时 MyGo 整窗重绘，与稿件行数无关。同机 `BenchmarkEditorIdleFrame` 两种行数均约 9.9 µs/帧，`BenchmarkEditorMoveCursor` 两种行数均约 0.83 ms，键入为 0.43 ms（5,000 行）和 0.52 ms（万行）。

## 单行增量解析与光标移动

对白或旁白的单行编辑通过上下文检查时，只重新分类这一行，保留行 ID 和结构关系。稿纸窗口复用行、标签和编辑栏的存储，原位平移后续字节范围。后续行达到 8,192 行时，最多分四段更新，全部完成后编辑命令才返回。选项标签按所在行保存相对偏移，默认语言选项的字数修正随结构计算一次。声明、选项、翻译看法、围栏和结构变动仍走全量解析。普通光标移动复用已有投影和排版。

打字和光标移动均在宽 960 的写作看法中测量，关闭舞台预览，启用减少动态效果。键入基准每 32 个字符在计时区外撤销，光标基准在相邻的两个正文栏之间交替按上下键。

| 基准 | 行数 | 初始 ns/op | 本轮前 ns/op | 本轮后 ns/op | B/op 前 → 后 | allocs/op 前 → 后 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkEditorType` | 5,000 | 4,437,844 | 307,259 | 165,854 | 1,812,600 → 446,176 | 310 → 277 |
| `BenchmarkEditorType` | 10,000 | 10,332,570 | 473,193 | 204,584 | 3,589,190 → 856,082 | 343 → 284 |
| `BenchmarkEditorMoveCursor` | 5,000 | 6,033,134 | 320,342 | 321,989 | 18,634 → 20,283 | 373 → 377 |
| `BenchmarkEditorMoveCursor` | 10,000 | 12,614,665 | 321,463 | 324,255 | 18,633 → 20,282 | 373 → 377 |
| `BenchmarkPaperReconcile` | 5,000 | 43,988 | 39,527 | 37,872 | 3,372 → 3,404 | 39 → 39 |
| `BenchmarkPaperReconcile` | 10,000 | 87,555 | 75,194 | 76,526 | 3,372 → 3,404 | 39 → 39 |
| `BenchmarkParse` | 5,000 | 2,323,095 | 2,401,660 | 2,370,408 | 4,527,109 → 4,527,106 | 1,067 → 1,067 |
| `BenchmarkParse` | 10,000 | 4,989,397 | 5,001,874 | 4,884,242 | 10,652,339 → 10,652,339 | 2,097 → 2,097 |

首轮记录的万行键入耗时为 0.480 ms，比 5,000 行高 61.4%。本次同机复测中，差距由 54.0% 降至 23.4%。万行键入耗时下降 56.8%，分配字节数下降 76.1%，每次分配 284 次，初始为 16,462 次。万行稿纸 reconcile 耗时比本轮前高 1.8%。

等价性测试通过后，整组基准另跑三轮，5,000 行和万行键入分别为 0.175 ms 和 0.222 ms，相差 26.8%。这次顺序复测中，万行全量解析和稿纸 reconcile 分别慢了 7.2% 和 7.4%。单独对这两项交替运行前后版本六轮，每轮交换顺序，万行全量解析的中位数为 4.843 → 4.801 ms（−0.9%），稿纸 reconcile 为 73.71 → 77.35 µs（+4.9%）。

```sh
CGO_ENABLED=0 go test -run '^$' -bench '^Benchmark(EditorType|EditorMoveCursor|PaperReconcile|Parse)$/^(5000Lines|10000Lines)$' -benchmem -count=3 ./cmd/ktorium
go test -count=1 -v -run '^Test(IncrementalManuscriptEditing|LongBeatEditsShiftAllSourceRanges|LiveProjectionRetainsEarlierSnapshots|TypingBeforeChoicesKeepsOptionStructure|RandomManuscriptProblemsMatchFullParse|WASMMatchesNativeCore)$' ./...
```

`TestIncrementalManuscriptEditing` 对两份长稿和 `samples/` 下的全部剧本各执行 2,000 次固定种子的编辑、撤销和重做，逐步比较全量解析、结构构建、投影及说话人诊断。两份长稿各有 148 次普通写作编辑，均命中增量路径。`TestRandomManuscriptProblemsMatchFullParse` 在同五份稿件上另跑每份 2,000 步，每步核对应用层问题列表及诊断所在行。

## 舞台预览后端

`BenchmarkCorePreview` 在同一台 M4 Pro 上分别跑 WASM 编译模式、WASM 解释器和 macOS 分发包采用的原生子进程传输。冷启动测量打开后端到解码首个正文回复的时间。热请求从开头到结尾选取等距的五个正文位置，带上实际分支路径和中日双语设置，并在每次操作发送完整剧本。每轮确认 Core 到达目标行并返回舞台数据。计时覆盖请求编码、传输、Core 执行和回复解码。

| 预览后端 | 剧本 | 冷启动到首个回复 (ms) | 热请求均值 (ms) | 单次热请求范围 (ms) | 热请求 B/op | 热请求 allocs/op |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| 编译 | 《磷光》 | 87.86 | 1.23 | 0.65–2.13 | 474,259 | 486 |
| 编译 | 5,000 行 | 98.88 | 25.95 | 10.80–46.14 | 650,078 | 271 |
| 编译 | 10,000 行 | 109.88 | 44.08 | 22.02–59.23 | 1,621,699 | 212 |
| 解释器 | 《磷光》 | 58.52 | 70.37 | 47.62–93.59 | 3,294,099 | 117,877 |
| 解释器 | 5,000 行 | 903.73 | 2,053.21 | 888.57–3,663.17 | 124,110,089 | 5,112,686 |
| 解释器 | 10,000 行 | 1,820.11 | 3,480.85 | 1,796.13–4,544.62 | 190,016,875 | 7,803,024 |
| 原生子进程 | 《磷光》 | 2.75 | 0.70 | 0.39–1.02 | 97,467 | 466 |
| 原生子进程 | 5,000 行 | 6.52 | 12.59 | 4.71–23.56 | 654,587 | 274 |
| 原生子进程 | 10,000 行 | 11.20 | 20.63 | 9.08–28.32 | 1,626,225 | 211 |

表中的冷启动耗时、热请求均值和分配量取三轮结果的中位数，单次范围覆盖每个剧本和后端的全部 15 次热请求。子进程的 `B/op` 和 `allocs/op` 只统计 Go 宿主，Rust 子进程的分配不在这两列内。编辑后的预览由后台工作线程处理，另有 250 ms 去抖。窗口实际刷新还涉及编辑、请求调度、舞台渲染和素材加载。

预览宿主的回放上限为 2,000 步。长路线触发直达命名节的回退时，回复可以到达目标行并报告 `stepLimitHit`，此前路线上的部分舞台事件可能缺失。

分别复跑三个后端。`-benchtime=5x` 保证每次热请求测量覆盖五个位置。原生子进程使用 `core/target/release` 下的预览宿主。

```sh
CGO_ENABLED=0 go test -run '^$' -bench '^BenchmarkCorePreview$/^WASM$' -benchmem -benchtime=5x -count=3 ./cmd/ktorium
CGO_ENABLED=0 go test -run '^$' -bench '^BenchmarkCorePreview$/^WASM$' -benchmem -benchtime=5x -count=3 \
  -ldflags '-X ktorium/cmd/ktorium.forceWASMInterpreter=1' ./cmd/ktorium
(cd core && cargo build --locked --release --bin ktory-core-host)
CGO_ENABLED=0 go test -run '^$' -bench '^BenchmarkCorePreview$/^Subprocess$' -benchmem -benchtime=5x -count=3 ./cmd/ktorium
```

## 静态分析与键入

在 Apple M4 Pro 上用 `testdata/benchmarks/10000.ktr` 复测。`BenchmarkCoreAnalyze` 先用完整原文预热，再交替发送两份只差一个字符的稿件。计时包括 Go 编码、传输、Rust 解析与诊断以及 Go 解码。250 ms 编辑防抖在计时区外。每个后端跑三轮，每轮 20 个热请求。

| 万行热请求 | 三轮均值的中位数 | 三轮均值范围 |
| --- | ---: | ---: |
| 原生子进程 | 9.09 ms | 8.17–9.92 ms |
| WASM 编译模式 | 23.34 ms | 19.62–31.32 ms |

用同一稿件启用实际后台分析，待首个结果交付后再开始编辑计时。键入三轮中位数为 0.227 ms。空闲帧三轮均为 0 B/op、0 allocs/op，中位数为 3.51 µs/op。

```sh
CGO_ENABLED=0 go test -run '^$' -bench '^BenchmarkCoreAnalyze$/^(WASM|Subprocess)$/^10000Lines$' -benchmem -benchtime=20x -count=3 ./cmd/ktorium
CGO_ENABLED=0 go test -run '^$' -bench '^BenchmarkEditor(Type|IdleFrame)$/^10000Lines$' -benchmem -count=3 ./cmd/ktorium
```
