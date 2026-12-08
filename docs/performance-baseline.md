# 长剧本性能基线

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
