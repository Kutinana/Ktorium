# MyGo 本地补丁

Ktorium 通过根 `go.mod` 的 `replace` 使用这份 MyGo 副本。基线是 [v0.11.1](https://github.com/egoist/mygo/releases/tag/v0.11.1) 对应的 [a6b1443931c10e6308c5fec726ec9544ee54bba5](https://github.com/egoist/mygo/commit/a6b1443931c10e6308c5fec726ec9544ee54bba5)。将裁剪前的 Ktorium 源码与这个提交的公开源码包逐文件比对，确认有 8 组行为补丁，共涉及 22 个源码和测试文件。第一版的 `ui/editor/` 改动已还原，整个目录与基线一致。上游归档中的 `packages/cli/bin/mygo.js` 在最初引入 MyGo 时就没有入库。

## 在用补丁

| 行为 | 文件 | 提回上游的建议 |
| --- | --- | --- |
| 输入法范围与候选窗 `5aaeba5`。自绘稿纸的说话人栏限制为半角英数，正文恢复默认。AppKit 接收输入源提示，Win32 保存并恢复 IMM 转换模式，还精确回答组字光标位置、刷新候选窗位置并处理负偏移。 | `internal/platform/surface.go`、`internal/darwin/surface.go`、`internal/windows/surface.go`、`internal/windows/surface_input.go`、`ui/input.go`、`ui/text_input_client.go`、`ui/text_input_client_test.go` | 可拆成输入范围 API 和 Windows 候选窗修正两个 PR。附微软拼音、日语输入法及非 100% DPI 的复现。 |
| Windows 精确触控板 `5aaeba5`。`GetCurrentInputMessageSource` 能识别整刻度增量的触控板事件，供稿纸区分连贯滚动和鼠标滚轮。 | `internal/windows/pointer.go`、`internal/windows/surface.go` | 可独立提交平台修复。用精确触控板验证整刻度增量，并测试旧驱动的增量回退。 |
| `TextLayout.InkBounds` `03906bf`。按 UTF-16 范围查询实际字形墨迹，用来给成对符号确认框定位。 | `ui/text_layout.go`、`ui/text_layout_test.go` | 可独立提通用范围 API。保留空白字符与非 ASCII 字形的回归。 |
| `ShapeRichTextWithGaps` `6b9e8ec`。在稿纸及试读文本的 CJK 和拉丁字母或数字之间添加视觉间隔。文字原样保留，光标、命中测试、选区和折行共享间隔几何。 | `internal/text/caret.go`、`internal/text/edit.go`、`internal/text/gaps.go`、`internal/text/layout.go`、`internal/text/paragraph.go`、`ui/text_layout.go` | 先提文字塑形的通用额外进位接口。字符分类与四分之一 em 的策略由 Ktorium 提供。 |
| 原生文本输入的 `ObserveInput` `a712597`。自定义客户端也会通知上屏、组字和取消组字，避免事件分发重复通知。 | `ui/input.go`、`ui/observe_input_test.go`、`ui/text_input_client.go` | 可独立提事件一致性修复，带同一个客户端走原生和分发路径的测试。 |
| `Painter.ClipLinearGradient` `90aa175`。绘制舞台换景时，用渐变透明度裁剪一段绘制操作。 | `ui/mask.go` | 可独立提裁剪 API。说明它与现有元素遮罩和 `Painter.ClipPath` 的组合方式。 |
| `Element.ScrollThrough` `7e2e3ce`。设置页和菜单的幕布透传滚轮及触控板滚动，仍可响应点击关闭浮层。 | `ui/api_gen.go`、`ui/element.go`、`ui/input.go`、`ui/layoutcache_test.go`、`ui/runtime.go` | 可独立提命中策略。覆盖点击留在浮层、滚动交给后方的回归。 |
| `Context.PixelScale` `754f5a0`。在布局阶段取得含缩放的设备像素比例，用于选择缩略图的像素尺寸和缓存。 | `ui/context.go` | 可独立提 Context 查询。上游已有绘制阶段的 `Painter.Scale`，提案应展示布局阶段取值的场景。 |

建议先提输入事件观察和 Windows 触控板两个小修复。MyGo [v1.0.0-beta.6](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.6) 已重构部分 UI 和输入实现，提 PR 时应把每组行为迁移到当前接口，按可复现行为与测试提交。

## 本地副本范围

更新基线时，保留桌面构建、桌面测试和 `go run github.com/egoist/mygo/cmd/mygo generate` 所需的文件。CLI 编译时嵌入的移动端模板及桌面 WebView 使用的 JavaScript 桥也属于这些依赖。上游 CI、协作工具配置、文档站、基准和诊断工具、演示项目、移动端与浏览器运行时以及未用到的音频解码器可随副本裁剪。
