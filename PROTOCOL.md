# 试读到光标 · 接口约定

两版样机的试读区都用这份约定取得试读结果。实现在 `editor-lab/core-host/`（C#，直接编译 Ktory Core 的源码，不另写解析和执行）。

- Avalonia 版：在本进程里引用 `core-host/src/KtoryLab.Preview/KtoryLab.Preview.csproj`，调用 `PreviewEngine.Run(PreviewRequest)`。
- MyGo 版：启动 `ktory-core-host`（Windows 下为 `ktory-core-host.exe`，与 `ktory-lab.exe` 放在同一目录），通过标准输入输出逐行收发 JSON（UTF-8，每条一行，以 `\n` 结尾）。标准输入关闭时它退出。

每次请求都从头计算、彼此独立（没有会话状态），所以宿主可以随时丢弃旧请求的结果，只用最新一次。

## 请求

```json
{"id": 7, "text": "…完整原文…", "entryBlock": "Watch", "targetLine": 59, "choicePath": [48], "locale": "zh", "extraSteps": 0}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | 整数 | 宿主自增的请求编号，原样回传。（Avalonia 进程内调用时不用。） |
| `text` | 字符串 | 编辑中的完整原文（不含草稿拍）。 |
| `entryBlock` | 字符串或 null | 起点节名；null 表示从根开始。 |
| `targetLine` | 整数 | 目标行号（从 1 起）。自动推进到出现的那一拍行号 ≥ 它为止。 |
| `choicePath` | 整数数组 | 要选的选项的行号（`*`／`+` 那一行）。遇到选择时，若有选项的行号在这个数组里就选它。 |
| `locale` | 字符串或 null | 试读语言（如 `zh`、`ja`、`en`）；null 用剧本默认语言。 |
| `extraSteps` | 整数 | 到达目标之后再往后推进几拍（作者在试读区点击“继续”的次数）。 |

## 推进规则

1. 解析 `text`，从 `entryBlock` 开始执行。
2. 反复推进：
   - 出现文字拍：记入历史。若它的行号 ≥ `targetLine` 且还没到达过目标，记为“当前拍”（到达目标）。
   - 出现选择：记入历史（列出全部选项）。到达目标之前：选 `choicePath` 里的那个；没有就选第一个可选的选项。到达目标之后：只选 `choicePath` 里的那个；没有就停下，把这次选择标为“待选”。
   - 按时间等待的停顿、计时门：立即完成（推进时钟）。
   - 多轨的副轨内容不记入历史，只记主线。
3. 到达目标后再推进 `extraSteps` 拍（每出现一个文字拍或选择算一拍）。
4. 停止条件：剧本结束；遇到待选的选择；已到达目标且额外拍数用完；总推进步数达到 2000（防止循环剧本，结果里 `stepLimitHit` 为 true）。
5. 一直没到达目标就结束了（例如目标在没走到的分支里）：当前拍取历史里最后一个文字拍。

## 回复

```json
{
  "id": 7,
  "ok": true,
  "items": [
    {"kind": "choice", "lineNumber": 40, "pending": false, "options": [
      {"lineNumber": 41, "text": "请他上来", "chosen": false, "canSelect": true},
      {"lineNumber": 48, "text": "说不用了", "chosen": true, "canSelect": true}
    ]},
    {"kind": "line", "lineNumber": 56, "speakerId": null, "speakerName": null, "text": "远处，一点微光从雾里浮了出来。"},
    {"kind": "line", "lineNumber": 59, "speakerId": "yue", "speakerName": "月岛", "text": "……那是船吗？"}
  ],
  "currentIndex": 2,
  "ended": false,
  "stepLimitHit": false,
  "languages": ["zh", "ja", "en"],
  "locale": "zh",
  "error": null
}
```

| 字段 | 说明 |
| --- | --- |
| `ok` | 解析和执行都成功为 true。 |
| `items` | 演过的历史，按出现顺序。`kind` 为 `line`（文字拍）或 `choice`（选择）。`line` 的 `speakerName` 是按试读语言解析好的显示名，旁白时 `speakerId` 和 `speakerName` 都是 null；`text` 是按试读语言取的台词。`choice` 的 `lineNumber` 是 Core 报告的选择所在行，`options` 按原文顺序，`pending` 为 true 时没有选项被选中。 |
| `currentIndex` | 当前拍在 `items` 里的下标；历史为空时为 -1。 |
| `ended` | 剧本是否已结束。 |
| `stepLimitHit` | 是否因为 2000 步上限而停下。 |
| `languages` | 剧本里出现的语言代码，默认语言在前，其余按首次出现顺序。 |
| `locale` | 实际使用的试读语言。 |
| `error` | `ok` 为 false 时为 `{"line": 12, "column": 5, "message": "…"}`（Core 给出的行列与信息；没有行号时为 0）；`items` 此时为空数组，宿主保留上一份成功的结果。 |

请求本身不是合法 JSON 时，回复 `{"id": null, "ok": false, "error": {"line": 0, "column": 0, "message": "…"}}`，进程继续等下一条。
