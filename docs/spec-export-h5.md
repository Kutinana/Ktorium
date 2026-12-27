# Ktorium H5 导出与统一 Web 舞台播放器 · 设计规格

状态：v1.0 规格，首版范围于 2026-12-12 确认

适用范围：`Ktory/packages/ktory-web-player/`、`Ktory/src/Ktory.Reader/`、Ktorium 导出模块  
前置基线：[Ktory Stage Standard v1](../../Ktory/docs/stage-standard-v1.md) · [Ktorium 舞台模式规格](spec-stage.md) · [Ktory Core 升级说明](core-upgrade.md)

## 1. 目标与核心原则

将作者在 Ktorium 中按 **Stage Standard v1（25 个标准标签）** 编排好的视觉小说项目，离线导出为一个**开箱即玩的静态网页目录**，可直接部署到 GitHub Pages / Vercel，或由用户自行打包为 ZIP 上传至 itch.io。

核心架构原则：

1. **Web 端单一舞台播放器真相源**：整个 Ktory 生态只维护**一套** Web 端舞台播放器核心（位于 `Ktory/packages/ktory-web-player/`）。Ktorium 导出直接内嵌它的静态产物；`Ktory.Reader` 的播放区也挂载这套舞台，剧本编辑和高亮由独立模块提供。
2. **零外部工具链、离线导出**：播放器采用纯静态 Vanilla ES Module + CSS + Web Audio API，无前端打包器依赖；通过 `//go:embed` 与 `ktory_wasm.wasm` 一起打入 Ktorium 二进制，用户无需安装 Node.js 或联网即可导出。
3. **100% 复用 `ktory-wasm` 语义**：运行时加载[随播放器同步的 WASM](../internal/export/webplayer/ktory_wasm.wasm)，其来源和摘要见[校验清单](../internal/export/webplayer/player.sha256)。条件分支、`@speaker`、变量、多语言回退和 `exportSnapshot` / `restoreSnapshot` 与 Ktorium / Rust Core 严格一致。
4. **导出目录优先，不强行内置压缩**：导出目标为干净的静态目录，需要上传 itch.io 时由用户自行打包 ZIP；导出完成后提供一键「在浏览器中试玩」的临时本地 HTTP 预览，规避直接双击 `index.html` 触发 `file://` CORS 限制的问题。

## 2. 跨仓模块划分与 `Ktory.Reader` 收敛

### 2.1 统一播放器包（`Ktory/packages/ktory-web-player/`）

纯静态文件集合。25 个标准标签的参数名、类型、必填和位置参数取自 `Ktory/docs/ktory.stage.v1.tags.json`；默认值、取值范围、枚举和归约语义不在这份清单里，由 Ktory 一致性测试中的舞台用例守住（见 2.4）：

| 文件 | 职责 |
| --- | --- |
| `stage-reducer.js` | 将 `ktory-wasm` 产出的有效标签序列归约为目标状态（20 个持续标签归约出的状态 + 5 个一次性标签的动作队列），语义与 Ktorium `internal/stage/reducer.go` 对齐。 |
| `stage-renderer.js` | 渲染 Stage Standard v1 的 7 层结构（背景与 `bgPan` → 三槽立绘与 `expression`/`flip`/`portraitMotion` → CG → `tint` → 黑白转场幕与非盖 UI `fadeOut` → 对话框/选项 → `flash` 与盖 UI `fadeOut`），保证 `cameraZoom` 与 `shake` 仅作用于 1–4 层，并支持 `prefers-reduced-motion`。 |
| `stage-view.js`、`stage.css` | 挂载并排列舞台层，宿主提供对话和选项界面。 |
| `stage-deliveries.js` | 从 WASM 状态提取有序的舞台标签派发，包括条件体与选中选项派发。 |
| `stage-audio.js` | 基于 Web Audio API 的 4 路独立混音器（BGM / Ambience / SE / Voice），支持独立音量、交叉淡入淡出、切拍自动截断语音、首次交互解锁 `AudioContext`，以及将 BGM 播放头位置上报给 `ktory-wasm` 外部时钟 `music.position`。 |
| `player-shell.js` | 面向最终玩家的交互壳子：封面页、本地存档/读档、历史记录（Backlog）、自动播放/快进、音量面板、多语言切换与移动端触摸适配。 |
| `player.css` | 响应式样式与 CSS Custom Properties 主题变量（供安全旋钮和 `custom.css` 覆盖）。 |
| `index.html` | 导出入口页，读取同目录 `manifest.json`，挂载 `ktory-wasm` 与 `player-shell.js`，并在存在时加载 `custom.css`。 |

### 2.2 `Ktory.Reader` 收敛方案

- `reader-editor.js`、`reader-editor.css` 和按需加载的 `editor-highlighting.mjs` 管理源码抽屉、上传、示例、语法高亮和源码诊断。
- 静态 Reader 用 `reader-stage.js` 挂载共享舞台，向它提供资源地址、有序的运行输出和交互事件。Reader 保留滚动对白、轨道和歌词的呈现，VS Code 内嵌试读沿用纯文本呈现。
- Reader 构建从 `packages/ktory-web-player/` 直接复制舞台模块、样式和标准标签参数表。

### 2.3 Ktorium 内嵌与版本同步

沿用 `docs/core-upgrade.md` 的显式同步模式：

- 在 Ktorium 中新增 `internal/export/webplayer/` 目录，存放 `packages/ktory-web-player/` 的静态文件、`packages/ktory-wasm/ktory-wasm.js`、`ktory_wasm.wasm`以及对应的 `player.sha256` 校验清单。
- `scripts/sync-web-player.sh` 同步播放器、`internal/stage/standard_tags.json` 和舞台用例。Go 将播放器与标签参数表嵌入 Ktorium 二进制，校验和覆盖同步的文件。
- **核心版本锁定**：Ktorium 预览用的 `cmd/ktorium/ktory_core.wasm` 与导出用的 `ktory-wasm` 是两个产物，必须来自同一个 Ktory 核心版本（`core/Cargo.lock` 锁定的同一 Core 提交 SHA）。先按 Ktorium 的锁文件更新原生试读 WASM，再用同步脚本从锁定提交构建浏览器 WASM，校验清单记录 Core SHA、锁文件与两套产物的哈希；Ktorium 的测试比对两者记录的核心版本，不一致即失败，报错写明重新运行同步脚本。导出的 `manifest.json` 写入版本号及完整提交 SHA。否则作者在 Ktorium 里看到的演出和玩家在网页上看到的可能不同。

### 2.4 跨端舞台一致性用例

Ktorium（Go）和网页播放器（JS）已逐拍执行 `Ktory/crates/ktory-conformance/stage/stage-v1.json`。输入是 Core 派发的有效标签，校验持续舞台状态、一次性动作、非法参数警告行号和转场停留时长。Ktorium 的同步脚本将这份 JSON 放进 `internal/stage/testdata/`。Unity 与 Godot 的舞台实现可复用同一份用例。

## 3. 导出目录结构与 `manifest.json`

Ktorium 按 [Ktory 跨文件规格](https://github.com/Kutinana/Ktory/blob/3bbf6512ee4b1b2a12ec0f032e271ed58e102a03/docs/multi-file-spec.md) 从项目入口收集静态可达的剧本。清单额外携带 `files`、`entryPath` 和可选的 `entryBlock`、`titles`。每份剧本按项目相对路径拷入 `story/`；运行时按清单读取剧本并启动项目会话。原版单文件清单仍由单文件入口读取。

导出到用户选定的目标文件夹 `<export-dir>/` 后，生成如下结构：

```text
<export-dir>/
  index.html
  manifest.json
  story/
    main.ktr                # 入口剧本，项目的其他所需剧本也按相对路径存放
  assets/                   # 原样保留原项目内的相对路径，仅包含剧本实际引用到的素材
    backgrounds/...
    portraits/...
    cg/...
    audio/...
    bgm/...
    se/...
  runtime/
    ktory-wasm.js
    ktory_wasm.wasm
    stage-reducer.js
    stage-renderer.js
    stage-deliveries.js
    stage-view.js
    stage.css
    stage-audio.js
    player-shell.js
    player.css
    standard_tags.json
  cover.png                 # 可选：从项目外选择的封面，扩展名随图片格式
  custom.css                # 可选：仅当项目根目录存在 ktory.export.css 时拷入
```

`manifest.json` 字段定义：

```json
{
  "schemaVersion": 1,
  "projectId": "3f6c1e9a-7b52-4d0e-9a1c-5e2b8d4f7a10",
  "title": "磷光",
  "entry": "story/main.ktr",
  "locales": ["zh-CN", "ja", "en"],
  "defaultLocale": "zh-CN",
  "aspectRatio": "16:9",
  "coverImage": "assets/backgrounds/cliff_sea.webp",
  "theme": "cinema-dark",
  "customCss": false,
  "assetFolders": {
    "background": ["backgrounds"],
    "portrait": ["portraits"],
    "cg": ["cg", "backgrounds"],
    "music": ["audio", "bgm"],
    "ambience": ["audio", "ambience", "bgm"],
    "sound": ["audio", "se"],
    "voice": ["audio", "voice"]
  },
  "assetIndex": [
    "backgrounds/cliff_sea.webp",
    "portraits/phos_normal.png",
    "portraits/phos_smile.png",
    "audio/night_sea.ogg",
    "audio/night_sea.mp3"
  ],
  "assetMap": {
    "background": { "cliff_sea": ["backgrounds/cliff_sea.webp"] },
    "portrait": { "phos_normal": ["portraits/phos_normal.png"] },
    "music": { "night_sea": ["audio/night_sea.ogg", "audio/night_sea.mp3"] }
  },
  "sections": [{ "name": "Cliff", "startLine": 4, "endLine": 12 }],
  "coreVersion": "0.2.0",
  "coreRevision": "cfe2cb14cb122239383c35cce8551b55e2d0578b",
  "exportedAt": "2026-12-10T01:55:00Z"
}
```

> `defaultLocale` 记录入口文件声明或从工程继承的原文语言。两处都没写 `@defaultLang` 时导出 `null`。`locales` 列出作品中供玩家选择的语言，可以为空。旧版 `zh` 保留在剧本和原有的 `defaultLocale` 中，排除在 `locales` 之外。即使列表只有一项，自动模式也不会把它当作玩家的首选语言。
>
> `projectId` 在第一次导出时生成，记在项目根目录的 `ktory.export.json`，之后每次导出沿用，作者改标题或入口文件也不变。存档按它隔离（见 6.2）。命名节范围用于读档失败后的节入口选择。
>
> `assetMap` 记录每个类别与资源 ID 已在导出时解析出的候选文件，`assetIndex` 是所有已拷贝资源的扁平清单。保留这些字段的原因：浏览器端无法列出服务器目录，导出时原样保留项目内的相对路径（避免不同音频目录下同名文件冲突），由 Ktorium 提前生成实际存在的文件列表，播放器即可在零 404 探测请求的前提下按类别目录优先级完成无扩展名匹配、多格式音频选择（`canPlayType`）与 `expression` 的 `P_id` → `P/id` → `id` 查找。

## 4. 素材静态扫描与原样拷贝规则

1. **只打包用到的素材**：导出器通过 `ktory-core` 解析入口剧本及其依赖，保守扫描所有节、选项和条件分支，包含 `@speaker` 默认修饰符，扫描 25 个标准标签中引用的全部资源 ID：
   - 图片类：`bg`、`cg`、`portrait`，以及 `expression` 组合出的候选名（`{P}_{E}`、`{P}/{E}`、`{E}`）。
   - 音频类：`playBgm`、`playAmbience`、`playSe`、`voice`。
   - 外加用户在导出面板显式指定的封面图（`coverImage`）和项目根目录的可选 `ktory.export.css`。
2. **原样拷贝、不做静默转码**：按项目当前使用的素材文件夹（Ktorium 舞台设置里的文件夹列表，未改动时即 `stage-standard-v1.md` §2.3 的默认目录）和扩展名优先级命中实际文件后，按原项目相对路径原样拷贝到 `<export-dir>/assets/` 下；未被引用的草稿图、`.psd`、隐藏文件一律不拷入。
   - `ktory.export.css` 里 `url(...)` 引用的字体和图片按项目根目录解析，一并拷入并改写为导出目录内的路径；找不到的列入缺失清单。
3. **导出体检与温和提示**：
   - 剧本有语法错误、无法解析的跨文件目标、未知外部条件或不支持的外部时钟时阻断导出，报告位置。项目导出保留所需文件及共享的语言和说话人声明。按每一拍所在的节、文件和工程解析原文语言，入口的 `defaultLocale` 只描述入口文件。
   - 存在找不到的资源时允许继续导出，在完成面板列出缺失清单。播放器对缺失或解码失败的素材按占位或静音降级，并在网页诊断面板和浏览器控制台报告资源、原因及可用的脚本行号。表情匹配依次尝试 `{P}_{E}`、`{P}/{E}`、独立的 `{E}`，最后显示基础立绘。使用后备结果时报告表情回退。剧情执行错误以可见诊断停止播放。
   - 检测到单个未压缩大文件（如 WAV `> 5 MB` 或 PNG `> 4 MB`）或总导出体积偏大（如 `> 100 MB`）时，在结果报告中给出温和提示（音频建议转为 `.mp3` 或 `.m4a`，图片建议转为 `.webp`），不擅自修改用户素材。
   - 保留 Ogg。Ogg Vorbis 和 Opus 从 2025-03-31 发布的 Safari 18.4 开始受支持，WebKit 列明的平台版本包括 macOS 15.4、iOS 18.4 和 iPadOS 18.4。只有 Ogg 时报告兼容性提示，可另备同名 MP3 或 M4A。无扩展名引用保留所有候选格式，播放器先检查格式支持，解码或加载出错时继续尝试后备文件。若有效配乐不可用且剧情已等待 `music.position`，报告门控位置和原因。参见 [WebKit 18.4 发布说明](https://webkit.org/blog/16574/webkit-features-in-safari-18-4/)。

## 5. 字体

H5 读取 [作品字体配置](spec-stage.md#10-项目自定义字体)，将选中的 TTF／OTF 原文件打包到 `assets/fonts/`，并在 `manifest.json` 中按 `speaker`、`content` 写入路径、字重和斜体属性。两项使用同一个文件时只打包一次。字体旁的 `<字体文件名>.license.txt` 会一并打包，选用字体时需确认作品的分发许可。仍可通过 `ktory.export.css` 的 `@font-face` 引用项目内字体。

未配置字体时使用默认字体链。项目字体缺失或无法读取时，导出完成面板报告警告，受影响的角色使用默认字体。网页字体加载失败时在诊断面板和控制台报告 `font.unavailable`，并继续播放。缺字时按实际显示语言回退。

当前完整保留字体文件。自动裁剪作为后续优化，根据分发许可与实际体积评估，届时须验证主副语言、回退文本和缺字表现。

## 6. 玩家壳子规格（v1 必选四件套）

H5 导出面向最终玩家，v1 播放器默认内置以下四项基础交互，并保持克制的视觉语言（与 Ktorium 舞台一致的底部渐暗衬底与居中文本栏）：

### 6.1 封面页与浏览器音频解锁
- **直接双击 `index.html`**（`file://` 打开）时浏览器不允许加载运行时，页面不能是空白：`index.html` 先用不依赖模块加载的内联脚本检测，是 `file://` 时只显示一句说明（按浏览器语言选中／日／英）：“请用 Ktorium 的「在浏览器中试玩」打开，或上传到 itch.io、GitHub Pages 等网站后游玩。”
- 进入页面先显示作品封面、作品标题、「开始阅读」和「读取」。有自动存档时显示「继续阅读」。
- 「设置」中的主语言初始为「自动」，副语言初始为关闭。自动模式向 Core 传入空的语言请求，由剧本逐段决定显示内容。玩家可选具体语言，也能随时切回自动。浏览器语言只影响界面。
- 玩家点击「开始阅读」或「继续阅读」的同一次用户手势内调用 `AudioContext.resume()`，彻底规避 Chrome / Safari 禁止页面自动播放音频的问题。

### 6.2 本地存档与读档
- 底层基于 `ktory-wasm` 的 `exportSnapshot()` 与 `restoreSnapshot(snapshot)`，结合当前归约出的持续舞台状态与近期历史记录摘要，序列化存入浏览器 `localStorage`。
- 存储键按 `manifest.json` 的 `projectId` 隔离。同一浏览器来源内的不同作品各自保存进度和语言偏好。读档时恢复存档中的主副语言选择，包括主语言为自动、副语言关闭时对应的空值。浏览器拒绝存储或配额不足时报告诊断，仍允许阅读。
- **作品更新后的旧存档**：每个存档另记所在节名和保存时的核心版本。读档时：
  - `restoreSnapshot` 成功且未报告剧本变化：直接继续。
  - 成功但报告剧本已变化（`scriptChanged`）：尽力恢复并提醒玩家核对位置。Core 采用结构位置，同类型拍重排时，有可能恢复到不同的拍。
  - 失败：弹窗“作品已更新，这个存档无法回到原来的位置”，提供「从这一节开头继续」（节仍存在时）和「从头开始」，存档本身保留不删。
- 提供 **1 个自动存档槽**（每次推进节拍或做出选择自动更新）+ **6 个手动存档槽**，展示保存时间、章节/行号提示与该拍台词节选。

### 6.3 历史记录（Backlog）
- 交互与 `Ktorium/docs/spec-stage.md` §9 对齐：桌面端在舞台区域向上滚轮、按快捷键 `L` 或点击右下角工具条入口展开；移动端通过底部/角落按钮展开。
- 按顺序展示已到达的对白、旁白和已选分支（含说话人名称、正文、Core 返回的副语言文本）；若该拍绑定了 `.voice()`，在条目旁提供单句语音重播按钮。
- 打开历史记录期间暂停自动播放与打字机计时（不中断 BGM / 环境音），滚到底部继续向下滚轮、按 `Esc` 或点击关闭返回舞台。

### 6.4 播控、音量与移动端适配
- **播控**：自动播放（Auto）、快进（Skip，跳过已读或持续推进，遇选项停住）、隐藏界面临时看图（右键或 `H` 键）、全屏切换。
- **音量**：悬浮设置面板提供主音量 + BGM / 环境音 / 音效 / 语音 4 路独立滑块与一键静音，偏好持久化至 `localStorage`。
- **响应式与触摸**：舞台画布按 `manifest.json` 的画面比例（16:9 / 16:10 / 4:3）在视口内等比缩放居中，兼容 itch.io 嵌入式 iframe 与手机横竖屏（安全区避让、点击画面推进、双指或工具按钮呼出菜单）。

## 7. Ktorium 导出界面与本地试玩

菜单入口为「文件 → 导出 → 导出为网页（H5）…」。向导居中，目标宽 600 px，随窗口收窄，高度上限为 `min(560 px, windowHeight - 64 px)`。复用剧本设置弹窗的遮罩、配色和分段选择器。内容区独立滚动，底部操作栏固定在弹窗内，已完成的步骤可点击回退。

1. **导出体检**。打开时在后台运行 Core 静态分析，再用与正式导出相同的收集规则干跑素材、作品字体、自定义样式与运行时。预检只读取，不创建导出目录、项目 ID 或任何文件。概览显示剧本范围、可选语言及入口原文语言（未指定时显示「跟随剧本」）、实际可打包的素材数量与估计体积、样式与作品字体。语法与跨文件目标错误带文件和行号，阻止进入下一步，可重新检查。缺失素材、超出建议体积、仅有 Ogg、没有配乐的 `music.position` 及其他可降级问题显示提醒，可继续导出。
2. **外观与封面**。比例默认继承舞台，支持深色影院与暖纸浅色预设。有入口原文语言时优先使用 `_project.ktr` 中对应的标题。未指定语言或找不到对应标题时使用剧本文件名。多语言标题随作品导出，输入框提供兜底标题与目录名。封面图片槽点击后直接打开系统图片选择器，可选择任意目录中的 PNG、JPEG 或 WebP，也可为未保存的剧本选图。项目外的封面随导出拷贝到输出目录，来源文件留在原处。选中后可点击图片槽更换，或点击红色「清除」。右栏缩略图实时反映标题、比例、主题与封面，留空时显示纯色封面。
3. **输出设置**。最近一次选定的父目录保存在应用文件状态中。预览完整路径，并使用与实际导出相同的命名和冲突后缀规则，始终新建目录。摘要显示标题、比例、主题、剧本和素材数量、估计体积与提醒数。开始导出后显示进度，可取消并清理本次未完成的目录。
4. **完成与试玩**。在同一向导内显示实际输出目录、文件数、体积与可展开的提醒。可打开输出目录，或用默认浏览器连接仅监听 `127.0.0.1` 的临时试玩服务。关闭向导后保留服务，顶部状态条可重新打开浏览器或停止服务，退出程序时关闭。静态发布时保留整套目录结构。上传到 itch.io 时将 `index.html` 放在 ZIP 根目录，并启用浏览器运行。[GitHub Pages](https://docs.github.com/en/pages/getting-started-with-github-pages/creating-a-github-pages-site) · [itch.io HTML5](https://itch.io/docs/creators/html5)

## 8. 实现顺序与验收标准

### Milestone 1：统一 Web 舞台核心（`Ktory/packages/ktory-web-player/`）
- 实现 `stage-reducer.js`、`stage-renderer.js`、`stage-audio.js` 及 `standard_tags.json` 校验，完整覆盖 Stage Standard v1 全部 25 个标签与 `music.position` 时钟回传。
- **验收**：用《磷光》与 25 标签综合剧本在 Chrome / Safari / Firefox 中播放，7 层叠加顺序、立绘镜像/表情/微动作、CG 遮罩、4 路音频混音及语音截断与 Ktorium 舞台预览一致；开启 Reduced Motion 时动画正确瞬切；Ktory 一致性测试中的舞台用例在 JS 端全部通过。真机另测 iPhone Safari（iOS 18.4 以前与以后各一台）：`.mp3` 正常发声，仅有 `.ogg` 且浏览器无法播放的资源报告诊断，有备选格式时正常播放，遇到依赖播放头的门控时显示错误。

### Milestone 2：玩家壳子与响应式适配
- 实现 `player-shell.js`、`player.css`、`index.html`：封面首击解锁音频、自动+手动本地存档、Backlog（含语音重播）、Auto/Skip、4 路音量调节、多语言切换、`custom.css` 加载与移动端/iframe 适配。
- **验收**：刷新页面后「继续阅读」与手动读档恢复同版本的台词、分支、持续舞台状态及 BGM／环境音的位置；桌面滚轮与手机触控均可正常打开与关闭 Backlog；放入 `custom.css` 可覆盖对话框颜色与字体；改动剧本后重新导出，旧自动存档与手动存档按 6.2 的三种情况处理；同一域名下两部同名作品的存档互不影响；双击 `index.html` 显示说明而不是空白页。

### Milestone 3：Ktorium 离线导出与本地试玩
- 同步内嵌 `web-player` + `ktory-wasm` 到 `internal/export/webplayer/`；实现单文件静态素材扫描拷贝器、按实际语言回退的默认字体、`manifest.json`（含 `projectId`、核心版本）与 `assetIndex` 生成、导出对话框、体积体检提示与临时本地 HTTP 试玩服务。
- **验收**：断网环境下在 Ktorium 导出《磷光》，输出目录仅包含实际引用的素材（无废稿/隐藏文件），无 404 请求；中日文台词、名字与选项均可读，按各自实际语言应用字体回退链；导出的核心版本与 Ktorium 预览一致；点「在浏览器中试玩」可直接发声游玩；将导出目录手动压缩为 ZIP 后可直接在 itch.io HTML5 沙盒或静态托管中运行。

### Milestone 4：`Ktory.Reader` 收敛（已完成）
- 将 `src/Ktory.Reader/wwwroot/` 的剧本编辑及源码诊断拆为 `reader-editor.js` + `reader-editor.css` addition 层，播放区切换为直接挂载 `packages/ktory-web-player/` 核心，删除旧版重复舞台代码。
- **验收**：`Ktory.Reader` 原有编辑高亮、实时试读与调试功能回归通过，同时自动获得 Stage Standard v1 全部 25 标签渲染能力，全仓 Web 端仅存一套舞台实现。
