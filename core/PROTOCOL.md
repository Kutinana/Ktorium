# 试读到光标 · 接口约定

Ktorium 的试读区用这份约定取得试读结果，实现在本目录（Rust，调用 Ktory Core）。macOS 分发包优先在后台启动原生 `ktory-core-host`，宿主启动失败时使用内嵌 WebAssembly。两种接口都收发 UTF-8 JSON 行（每条以 `\n` 结尾）。

每次请求都从头计算、彼此独立（没有会话状态），所以宿主可以随时丢弃旧请求的结果，只用最新一次。

## 请求

```json
{"id": 7, "text": "…完整原文…", "entryBlock": "Watch", "targetLine": 59, "choicePath": [48], "locale": "zh", "secondaryLocale": "ja", "extraSteps": 0}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | 整数 | 宿主自增的请求编号，原样回传。 |
| `text` | 字符串 | 编辑中的完整原文（不含草稿拍）。 |
| `mode` | 可选字符串 | 省略时试读。`analyze` 运行静态检查并返回诊断和符号表。 |
| `entryBlock` | 字符串或 null | 光标所在的节名（历史从这一节开始显示）；null 表示光标在根层级。执行本身总是从根开始，见推进规则。 |
| `targetLine` | 整数 | 目标行号（从 1 起）。自动推进到出现目标那一拍为止：行号正好等于它，或者和它同属一节（`entryBlock`，为空时是根）且行号更大。别的节里的拍（调用、跳转进去的）不算到达。目标行是跳转、调用、`-> return`／`end`／`break` 时不执行它：改用同一层里它前面最近的拍或选择的行号；它是选项分支的第一条时改用这一组 `#choice` 的行号；前面什么都没有时保持原行号。目标是 `#choice` 行时停在这个选择上。 |
| `choicePath` | 整数数组 | 按优先顺序列出要选的选项行号（`*`／`+` 那一行）。每个数组元素只用一次。要重复选择同一个 `+` 选项，可以重复填写它的行号。 |
| `locale` | 字符串或 null | 试读主语言（如 `zh`、`ja`、`en`）；null 用剧本默认语言。 |
| `secondaryLocale` | 字符串或 null | 试读副语言；null 表示不显示副语言。与主语言相同时按 null 处理。传给 Core 的副语言参数（`KtorySequencer.Start` 的 secondary locale），由 Core 解析。 |
| `extraSteps` | 整数 | 到达目标之后再往后推进几拍（作者在试读区点击“继续”的次数）。 |
| `project` | 可选布尔值 | 项目模式为 `true`，即使当前没有提供外部符号。项目里的节也可能由其他文件进入，分析时省略单稿的开篇可达性提醒。 |
| `externalSections` | 可选数组 | 每项含 `name`、项目相对 `path` 和从 1 起的 `line`，用于识别当前剧本以外的节。 |
| `sharedSpeakers` | 可选数组 | 每项含独立的声明 `source`、项目相对 `path` 和从 1 起的 `line`。Core 用同一个说话人解析器处理这些声明。 |

预览和分析都接收这两组项目上下文。`text` 是当前稿件的完整 UTF-8 原文，保留 BOM 和换行。Core 优先解析本地节，再查找唯一的外部节。跨文件跳转或调用到达目标时，试读在当前文件交接并返回目标文件位置。共享说话人按别名区分大小写，本地声明优先。

## 推进规则

1. 解析 `text`，**总是从根开始执行**（不管 `entryBlock` 是什么），这样根上建立的时钟、音乐、变量、立绘等状态都在。直接从某一节起演会丢掉这些状态（例如 `scarborough.ktr` 的歌词节依赖根上 `.clock(name="scarborough", …)` 建立的时钟，直接起演会报“Clock 'scarborough' has not been created”）。
2. **记哪条线、从哪里开始记**：
   - `entryBlock` 为 null：记主线，从开头记起。
   - `entryBlock` 为节名，且主线执行进入这一节（出现的文字拍或选择属于这一节）：从那一刻起记主线；进入之前的推进照常执行，但不记入历史。
   - `entryBlock` 为节名，且这一节是由 `#.track(source="节名", …)` 启动的副轨：记这条副轨出现的内容（从副轨开始记起）；主线照常推进（让时钟、等待照常往前走），但不记入历史。
   - 从根推进到结束、达到步数上限或停在待选时，这一节既没被主线进入、也没作为副轨启动（例如入口在别的选项分支里）：退回直接从这一节开始执行并记历史（这时根上的状态缺失，出错就按错误返回）。
3. 推进中：
   - 出现文字拍（记录的那条线上）：记入历史。若它的行号等于 `targetLine`，或者它和目标同属一节（`entryBlock`，为空时是根）且行号大于 `targetLine`，并且还没到达过目标，记为“当前拍”（到达目标）。
   - 出现选择（主线上）时，按 `choicePath` 的顺序找第一个尚未用过、属于这组且当前可选（`canSelect` 为 true）的元素，选中对应选项并用掉该元素。正在记录时，选择记入历史并列出全部选项。没有匹配项时按以下规则处理。
     - 已到达目标时，停在这次选择并标为“待选”。
     - 未到达目标且为普通选择时，重用这组上次从 `choicePath` 选中的选项（仍可选时），否则选第一个可选的选项。
     - 未到达目标且为循环选择时，按以下优先级取原文中第一个符合条件且可选的选项。
       1. 能直接 `break` 的选项。检查选项行及分支当前层级的 `-> break`。
       2. 直接 `-> 节名` 跳到 `entryBlock` 的选项。检查选项行及分支当前层级，不进入嵌套选项组。光标在根层级时跳过这条规则。
       3. `*` 选项。
       4. 循环声明了 `.loop(n)` 或 `.loop(count=n)` 且 `n > 1` 时，任一可选项。
     - 循环选择没有符合上述条件的选项时，停在这次选择并标为“待选”，此时 `stepLimitHit` 为 false。若已在记录主线，`currentIndex` 指向这次选择。没有可选项的选择由 Core 自动跳过。
   - 按时间等待的停顿（`#.wait`）、计时门、`.at(value=…, clock=…)`：立即满足。宿主来源的时钟（如 `.clock(name=…, source="music.position")`）在试读里当作随推进时间增长的数值来源：推进时钟时同时把它的来源位置推进同样多（参照网页试读器 `app.js` 对 `sourcePositions` 的做法）。副轨上按时钟值出现的内容按时钟值的先后依次出现。
   - 不在记录中的那条线（未进入记录前的主线、记录副轨时的主线、记录主线时的副轨）的内容不记入历史。
4. 到达目标后再推进 `extraSteps` 拍（记录线上每出现一个文字拍或选择算一拍）。若文字拍后紧接着回到它所属的循环选择，且这次选择待选，则把待选追加到历史，当前拍仍指向文字拍。这种待选在额外拍数用完时也会显示。
5. 停止条件：剧本结束（记录副轨时，副轨结束也算结束）；遇到待选的选择；已到达目标且额外拍数用完；总推进步数达到 2000（包括不记录的那部分，防止循环剧本；结果里 `stepLimitHit` 为 true）。
6. 一直没到达目标就结束了（例如目标在没走到的分支里）：当前拍取历史里最后一个文字拍。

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
    {"kind": "line", "lineNumber": 59, "speakerId": "yue", "speakerName": "月岛", "text": "……那是船吗？", "actualLocale": "zh", "secondaryText": "……あれ、船？"}
  ],
  "currentIndex": 2,
  "ended": false,
  "stepLimitHit": false,
  "languages": ["zh", "ja", "en"],
  "locale": "zh",
  "secondaryLocale": "ja",
  "error": null
}
```

| 字段 | 说明 |
| --- | --- |
| `ok` | 解析和执行都成功为 true。 |
| `items` | 演过的历史，按出现顺序。`kind` 为 `line`（文字拍）或 `choice`（选择）。`line` 的 `speakerName` 是按试读语言解析好的显示名，旁白时 `speakerId` 和 `speakerName` 都是 null；`text` 是按试读语言取的台词。`choice` 的 `lineNumber` 是 Core 报告的选择所在行，`options` 按原文顺序，`pending` 为 true 时没有选项被选中。 |
| `loop` | 布尔值。循环选择（`#choice.loop`）为 true，其余项省略。 |
| `loopLimit` | 整数。循环选择的 `.loop(n)` 或 `.loop(count=n)` 中的 `n`，仅在 `n > 1` 时输出。 |
| `currentIndex` | 当前拍在 `items` 里的下标；历史为空时为 -1。 |
| `ended` | 剧本是否已结束。 |
| `stepLimitHit` | 是否因为 2000 步上限而停下。 |
| `languages` | 剧本里出现的语言代码，默认语言在前，其余按首次出现顺序。 |
| `locale` | 实际使用的试读主语言。 |
| `secondaryLocale` | 实际使用的副语言；没有副语言时为 null。 |
| `actualLocale` | `line` 和 `options` 里的每一项都有：`text` 实际取自哪种语言（Core 的 `ActualLanguage`）。 |
| `requestedLocale` | `line` 和 `options` 里的每一项都有：这一项的主语言实际要的是哪种语言（Core 的 `RequestedLanguage`）。段落固定了主语言（`@primaryLang`）时它是段落的语言，不一定等于回复的 `locale`。`actualLocale` 和它不同，说明这一句缺这门语言的译文、Core 回退到了原文，试读区和翻译看法据此标“未译”。 |
| `secondaryText` | `line` 和 `options` 里的每一项都有：对照语言的那一行，直接取 Core 的副语言输出。段落固定了主语言而没固定副语言时，读者的主语言会被让到对照位置（即使请求没开对照）；段落写了 `@secondaryLang: off` 时没有；只取精确译文，缺译时为 null（不回退成主语言文字）。 |
| `secondaryTextLocale` | 有 `secondaryText` 时给出：这一行是哪种语言，用来选字体（例如歌词段日文对照用日文字体）。没有 `secondaryText` 时省略。不要用回复的 `secondaryLocale` 代替：没开对照时它是 null，而歌词段仍有对照行。 |
| `error` | `ok` 为 false 时为诊断对象，含 `line`、`column`、`code`、`params` 和 `message`。行列从 1 起，未定位时为 0。此时 `items` 为空数组，宿主保留上一份成功的结果。 |

`code` 是稳定诊断码。宿主可用 `code` 和 `params` 选择本地化文案，`message` 提供可读的兜底文本。`params` 始终为对象，诊断不需要的参数会省略。

| `code` | `params` |
| --- | --- |
| `missing_section` | `target` 是目标节名。`action` 是 `jump`、`call`、`track` 或 `entry`。可定位到源码时附 `line`。 |
| `external_section` | `target` 是外部节名，`action` 是 `jump` 或 `call`。`line` 是引用行，`path` 是目标文件，`relatedLine` 是该文件的节声明行。分析把它作为信息，试读执行到该转移时返回交接提示。 |
| `ambiguous_section` | `target` 是存在多个外部声明的节名，`action` 是引用方式，`line` 是引用行。 |
| `ambiguous_speaker` | `target` 是匹配到冲突共享声明的说话人别名，`line` 是对白行。 |
| `duplicate_section` | `target` 是重复节名，`line` 是重复声明行，`relatedLine` 是首次声明行。 |
| `invalid_section_name` | `target` 是源码节名，`line` 是声明行。保留名附 `action: "reserved"`。 |
| `syntax_error` | `line` 是语法错误所在行。 |
| `runtime_error` | 可定位到源码时附 `line`。 |
| `request_error` | 空对象 `{}`。 |

请求本身不是合法 JSON 时，回复 `{"id": null, "ok": false, "error": {"line": 0, "column": 0, "code": "request_error", "params": {}, "message": "…"}}`，进程继续等下一条。

## 编辑器诊断

原生和 WASM 的 JSON 行接口都接受 `{"id": 7, "mode": "analyze", "text": "…完整原文…"}`。分析运行解析和静态校验，统一返回 `complete`、`diagnostics`、`sections`、`speakers` 和 `languageDeclarations`。`ok` 表示请求执行成功。剧本可以包含错误。诊断包含 `severity`，沿用 Core 的数值枚举。`complete: false` 表示 Core 无法可靠识别剩余源码，其他局部错误可以恢复并随同后续诊断一起返回。编辑器保留该快照用于当前稿件，另行检查本地素材和用户标签清单。

`speakers` 列出当前稿件的声明。存在可用的项目共享声明时，`sharedSpeakers` 列出 Core 实际接入的符号，含声明文件的 `path`、`line`、说话人 `id`、`aliases` 和本地化 `names`。共享声明的行号属于原始文件。

## 分析命令

`ktory-core-host analyze < story.ktr` 从标准输入读取 UTF-8 剧本，再把一个 JSON 对象写到标准输出。命令只运行解析和静态校验。行号从 1 起，行范围含首尾两行，列范围使用 UTF-16 且不含末列。

| 字段 | 内容 |
| --- | --- |
| `complete` | 是否已解析全文。可定位的校验错误仍可带回完整结构。解析中止时返回已识别的前缀。 |
| `sections` | 命名节的 `name`、`startLine` 和 `endLine`。 |
| `transfers` | 跳转、调用及内建控制流的 `line`、`kind`、`target`，包括选项内联跳转与调用。 |
| `speakers` | 说话人声明的 `line`、`id` 和按语言索引的 `names`。无显式 ID 时 `id` 是空字符串。 |
| `languages` | 文件及节的语言指令，包含 `line`、`name` 和 `value`。 |
| `lines` | 每个物理源码行的 `line` 和 `kind`，包括空行、注释与围栏续行。 |
| `tags` | 解析到的标签名 `name` 和 `line`、`column`、`endLine`、`endColumn`。 |
| `diagnostics` | 上述结构化错误和静态检查结果，`severity` 沿用 Core 的数值枚举。 |
