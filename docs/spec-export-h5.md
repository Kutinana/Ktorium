# Ktorium H5 导出与统一 Web 舞台播放器 · 设计规格

状态：v1.0 草案（2026-12-10）  
适用范围：`Ktory/packages/ktory-web-player/`、`Ktory/src/Ktory.Reader/`、Ktorium 导出模块  
前置基线：[Ktory Stage Standard v1](../../Ktory/docs/stage-standard-v1.md) · [Ktorium 舞台模式规格](spec-stage.md) · [Ktory Core 升级说明](core-upgrade.md)

## 1. 目标与核心原则

将作者在 Ktorium 中按 **Stage Standard v1（25 个标准标签）** 编排好的视觉小说项目，离线导出为一个**开箱即玩的静态网页目录**，可直接部署到 GitHub Pages / Vercel，或由用户自行打包为 ZIP 上传至 itch.io。

核心架构原则：

1. **Web 端单一舞台播放器真相源**：整个 Ktory 生态只维护**一套** Web 端舞台播放器核心（位于 `Ktory/packages/ktory-web-player/`）。Ktorium 导出直接内嵌它的静态产物；现有的 `Ktory.Reader` 将语法高亮编辑器与调试工具栏拆为独立外挂层（addition），播放区直接挂载同一套舞台核心，绝不维护两套并行实现的 Web 舞台。
2. **零外部工具链、离线导出**：播放器采用纯静态 Vanilla ES Module + CSS + Web Audio API，无前端打包器依赖；通过 `//go:embed` 与 `ktory_wasm.wasm` 一起打入 Ktorium 二进制，用户无需安装 Node.js 或联网即可导出。
3. **100% 复用 `ktory-wasm` 语义**：运行时直接加载 `packages/ktory-wasm`（~487 KB，gzip 后约 160 KB），条件分支、`@speaker`、变量、多语言回退和 `exportSnapshot` / `restoreSnapshot` 与 Ktorium / Rust Core 严格一致。
4. **导出目录优先，不强行内置压缩**：导出目标为干净的静态目录，需要上传 itch.io 时由用户自行打包 ZIP；导出完成后提供一键「在浏览器中试玩」的临时本地 HTTP 预览，规避直接双击 `index.html` 触发 `file://` CORS 限制的问题。

## 2. 跨仓模块划分与 `Ktory.Reader` 收敛

### 2.1 统一播放器包（`Ktory/packages/ktory-web-player/`）

纯静态文件集合，消费 `Ktory/docs/ktory.stage.v1.tags.json` 保持 25 个标准标签的参数、默认值与数值范围同步：

| 文件 | 职责 |
| --- | --- |
| `stage-reducer.js` | 将 `ktory-wasm` 产出的有效标签序列归约为目标状态（18 个持续状态 + 7 个一次性动作队列），语义与 Ktorium `internal/stage/reducer.go` 对齐。 |
| `stage-renderer.js` | 渲染 Stage Standard v1 的 7 层结构（背景与 `bgPan` → 三槽立绘与 `expression`/`flip`/`portraitMotion` → CG → `tint` → 非盖 UI `fadeOut` → 对话框/选项 → `flash` 与盖 UI `fadeOut`），保证 `cameraZoom` 与 `shake` 仅作用于 1–4 层，并支持 `prefers-reduced-motion`。 |
| `stage-audio.js` | 基于 Web Audio API 的 4 路独立混音器（BGM / Ambience / SE / Voice），支持独立音量、交叉淡入淡出、切拍自动截断语音、首次交互解锁 `AudioContext`，以及将 BGM 播放头位置上报给 `ktory-wasm` 外部时钟 `music.position`。 |
| `player-shell.js` | 面向最终玩家的交互壳子：封面页、本地存档/读档、历史记录（Backlog）、自动播放/快进、音量面板、多语言切换与移动端触摸适配。 |
| `player.css` | 响应式样式与 CSS Custom Properties 主题变量（供安全旋钮和 `custom.css` 覆盖）。 |
| `index.html` | 导出入口页，读取同目录 `manifest.json`，挂载 `ktory-wasm` 与 `player-shell.js`，并在存在时加载 `custom.css`。 |

### 2.2 `Ktory.Reader` 收敛方案

现有 `Ktory/src/Ktory.Reader/wwwroot/` 将编辑器高亮与舞台播放耦合在同一个 `app.js` / `style.css` 中。收敛方式如下：

- 将剧本编辑、语法高亮（现有 `editor-highlighting.mjs`）、诊断面板和试读器布局拆分为独立的 `reader-editor.js` + `reader-editor.css` 作为 **Web Reader 的外挂层（addition）**。
- `Ktory.Reader` 的预览播放区直接引入 `packages/ktory-web-player/` 中的 `stage-reducer.js`、`stage-renderer.js` 与 `stage-audio.js`。
- 此后 Web 端任何舞台渲染修复或浏览器兼容微调，只需改 `packages/ktory-web-player/` 一处即可同时惠及 Web Reader 与 Ktorium H5 导出。

### 2.3 Ktorium 内嵌与版本同步

沿用 `docs/core-upgrade.md` 的显式同步模式：

- 在 Ktorium 中新增 `internal/export/webplayer/` 目录，存放 `packages/ktory-web-player/` 的静态文件、`packages/ktory-wasm/ktory-wasm.js`、`ktory_wasm.wasm`、`standard_tags.json` 以及对应的 `player.sha256` 校验清单。
- 提供同步脚本 `scripts/sync-web-player.sh`（同步检查校验和），由 Go 通过 `//go:embed` 打包进 Ktorium 二进制。

## 3. 导出目录结构与 `manifest.json`

导出到用户选定的目标文件夹 `<export-dir>/` 后，生成如下结构：

```text
<export-dir>/
  index.html
  manifest.json
  story/
    main.ktr                # 主剧本（多文件项目保留相对路径，含 .ktl 与 ktory.tags.json）
  assets/
    backgrounds/            # 仅包含剧本实际引用到的素材，保留原相对子目录
    portraits/
    cg/
    audio/
  runtime/
    ktory-wasm.js
    ktory_wasm.wasm
    stage-reducer.js
    stage-renderer.js
    stage-audio.js
    player-shell.js
    player.css
    standard_tags.json
  custom.css                # 可选：仅当项目根目录存在 ktory.export.css 时拷入
```

`manifest.json` 字段定义：

```json
{
  "schemaVersion": 1,
  "title": "磷光",
  "entry": "story/main.ktr",
  "locales": ["zh-CN", "ja", "en"],
  "defaultLocale": "zh-CN",
  "aspectRatio": "16:9",
  "coverImage": "assets/backgrounds/cliff_sea.webp",
  "theme": "cinema-dark",
  "customCss": false,
  "assetIndex": {
    "backgrounds": ["cliff_sea.webp"],
    "portraits": ["phos_normal.png", "phos_smile.png"],
    "cg": [],
    "audio": ["night_sea.ogg"]
  },
  "ktoryVersion": "0.2.0",
  "exportedAt": "2026-12-10T01:55:00Z"
}
```

> 写入 `assetIndex` 的原因：浏览器端无法列出服务器目录，导出时由 Ktorium 提前生成实际存在的文件索引，播放器即可在零 404 探测请求的前提下完成无扩展名资源匹配与 `expression` 的 `P_id` → `P/id` → `id` 查找。

## 4. 素材静态扫描与原样拷贝规则

1. **只打包用到的素材**：导出器通过 `ktory-core` 解析整个项目（含所有可达块与 `@speaker` 默认修饰符），扫描 25 个标准标签中引用的全部资源 ID：
   - 图片类：`bg`、`cg`、`portrait`，以及 `expression` 组合出的候选名（`{P}_{E}`、`{P}/{E}`、`{E}`）。
   - 音频类：`playBgm`、`playAmbience`、`playSe`、`voice`。
   - 外加用户在导出面板显式指定的封面图（`coverImage`）和项目根目录的可选 `ktory.export.css`。
2. **原样拷贝、不做静默转码**：按 `stage-standard-v1.md` §2.3 的目录和扩展名优先级命中实际文件后，原样拷贝到 `<export-dir>/assets/` 并保留相对路径；未被引用的草稿图、`.psd`、隐藏文件一律不拷入。
3. **导出体检与温和提示**：
   - 存在剧本语法错误时阻断导出，提示错误行号。
   - 存在找不到的资源时允许继续导出（播放器端按占位/静默降级），但在导出结果里列出缺失清单。
   - 检测到单个未压缩大文件（如 WAV `> 5 MB` 或 PNG `> 4 MB`）或总导出体积偏大（如 `> 100 MB`）时，在结果报告中给出温和提示（建议转为 `.ogg` / `.webp` 以提升网页加载速度），不擅自修改用户素材。

## 5. 玩家壳子规格（v1 必选四件套）

H5 导出面向最终玩家，v1 播放器默认内置以下四项基础交互，并保持克制的视觉语言（与 Ktorium 舞台一致的底部渐暗衬底与居中文本栏）：

### 5.1 封面页与浏览器音频解锁
- 进入页面先显示作品封面（背景可选封面图或深色底纹、作品标题、「开始阅读」、有自动存档时显示「继续阅读」、「读取存档」、多语言项目显示语言切换）。
- 玩家点击「开始阅读」或「继续阅读」的同一次用户手势内调用 `AudioContext.resume()`，彻底规避 Chrome / Safari 禁止页面自动播放音频的问题。

### 5.2 本地存档与读档
- 底层基于 `ktory-wasm` 的 `exportSnapshot()` 与 `restoreSnapshot(snapshot)`，结合当前归约出的 18 项持续舞台状态与近期历史记录摘要，序列化存入浏览器 `localStorage`。
- 存储键按项目唯一标识（标题 + 入口路径哈希）隔离，避免同域名下（如多个 GitHub Pages 子路径或 localhost 预览）串档。
- 提供 **1 个自动存档槽**（每次推进节拍或做出选择自动更新）+ **6 个手动存档槽**，展示保存时间、章节/行号提示与该拍台词节选。

### 5.3 历史记录（Backlog）
- 交互与 `Ktorium/docs/spec-stage.md` §9 对齐：桌面端在舞台区域向上滚轮、按快捷键 `L` 或点击右下角工具条入口展开；移动端通过底部/角落按钮展开。
- 按顺序展示已到达的对白、旁白和已选分支（含说话人名称、正文、开启副语言时附带副语言文本）；若该拍绑定了 `.voice()`，在条目旁提供单句语音重播按钮。
- 打开历史记录期间暂停自动播放与打字机计时（不中断 BGM / 环境音），滚到底部继续向下滚轮、按 `Esc` 或点击关闭返回舞台。

### 5.4 播控、音量与移动端适配
- **播控**：自动播放（Auto）、快进（Skip，跳过已读或持续推进，遇选项停住）、隐藏界面临时看图（右键或 `H` 键）、全屏切换。
- **音量**：悬浮设置面板提供主音量 + BGM / 环境音 / 音效 / 语音 4 路独立滑块与一键静音，偏好持久化至 `localStorage`。
- **响应式与触摸**：舞台画布按 `manifest.json` 的画面比例（16:9 / 16:10 / 4:3）在视口内等比缩放居中，兼容 itch.io 嵌入式 iframe 与手机横竖屏（安全区避让、点击画面推进、双指或工具按钮呼出菜单）。

## 6. Ktorium 导出界面与本地试玩

- **菜单入口**：「文件 → 导出为网页（H5）...」。
- **精简导出弹窗（少量安全旋钮 + 逃生舱）**：
  - **作品标题**：默认取项目名或剧本文件名。
  - **输出目录**：选择空目录或新建子目录（若目标目录非空，弹窗二次确认再覆盖）。
  - **画面比例**：默认继承当前舞台设置（16:9 / 16:10 / 4:3）。
  - **封面图（可选）**：可留空（纯色排版封面），或从已索引的背景/CG 中选择。
  - **界面预设**：`深色影院`（默认，同 Ktorium 舞台）或 `暖纸浅色`；若项目根目录检测到 `ktory.export.css`，弹窗内显示「已检测到自定义样式 `ktory.export.css`，将随导出打包」。
- **导出完成面板**：
  - 显示导出文件数、总体积、缺失资源与大文件提示。
  - 提供两个按钮：**「打开文件夹」** 与 **「在浏览器中试玩」**。
  - 点击「在浏览器中试玩」时，Ktorium 在 `127.0.0.1` 随机空闲端口启动一个只读临时 HTTP 服务指向导出目录，并用系统默认浏览器打开；关闭导出面板或退出 Ktorium 时自动关闭该服务。

## 7. 实现顺序与验收标准

### Milestone 1：统一 Web 舞台核心（`Ktory/packages/ktory-web-player/`）
- 实现 `stage-reducer.js`、`stage-renderer.js`、`stage-audio.js` 及 `standard_tags.json` 校验，完整覆盖 Stage Standard v1 全部 25 个标签与 `music.position` 时钟回传。
- **验收**：用《磷光》与 25 标签综合剧本在 Chrome / Safari / Firefox 中播放，7 层叠加顺序、立绘镜像/表情/微动作、CG 遮罩、4 路音频混音及语音截断与 Ktorium 舞台预览一致；开启 Reduced Motion 时动画正确瞬切。

### Milestone 2：玩家壳子与响应式适配
- 实现 `player-shell.js`、`player.css`、`index.html`：封面首击解锁音频、自动+手动本地存档、Backlog（含语音重播）、Auto/Skip、4 路音量调节、多语言切换、`custom.css` 加载与移动端/iframe 适配。
- **验收**：刷新页面后「继续阅读」与手动读档可 100% 恢复当前台词、分支状态、背景/立绘/CG/滤镜/镜头/BGM/环境音；桌面滚轮与手机触控均可正常打开与关闭 Backlog；放入 `custom.css` 可覆盖对话框颜色与字体。

### Milestone 3：Ktorium 离线导出与本地试玩
- 同步内嵌 `web-player` + `ktory-wasm` 到 `internal/export/webplayer/`；实现静态素材扫描拷贝器、`manifest.json` 与 `assetIndex` 生成、导出对话框、体积体检提示与临时本地 HTTP 试玩服务。
- **验收**：断网环境下在 Ktorium 导出《磷光》，输出目录仅包含实际引用的素材（无废稿/隐藏文件），无 404 请求；点「在浏览器中试玩」可直接发声游玩；将导出目录手动压缩为 ZIP 后可直接在 itch.io HTML5 沙盒或静态托管中运行。

### Milestone 4：`Ktory.Reader` 收敛
- 将 `src/Ktory.Reader/wwwroot/` 的高亮编辑器与调试壳子拆为 `reader-editor.js` + `reader-editor.css` addition 层，播放区切换为直接挂载 `packages/ktory-web-player/` 核心，删除旧版重复舞台代码。
- **验收**：`Ktory.Reader` 原有编辑高亮、实时试读与调试功能回归通过，同时自动获得 Stage Standard v1 全部 25 标签渲染能力，全仓 Web 端仅存一套舞台实现。
