# 更新 Ktory Core

以下命令从 Ktorium 仓库根目录运行。Rust 版本和 WASM 目标由 `core/rust-toolchain.toml` 固定。

1. 将 `core/Cargo.toml` 的 `ktory-core` `rev` 改为待升级的完整提交 SHA。刷新 `core/Cargo.lock`，确认它锁定同一提交。PR 的 CI 必须能从 `Cargo.toml` 中的 Git 仓库取得这个 SHA。

   ```sh
   (cd core && cargo update -p ktory-core)
   ```

2. 生成内嵌 WASM 和 `core/wasm.sha256`，再从同一个锁文件构建差分测试用的原生宿主。Windows 可以用 `scripts/build-core.ps1` 生成 WASM 和校验文件。

   ```sh
   sh scripts/build-core.sh
   sh scripts/sync-web-player.sh ../Ktory
   (cd core && cargo build --locked --release --bin ktory-core-host)
   ```

3. 运行解析差分、原生与 WASM 协议等价性以及 Go 全量测试。打开 `REQUIRE_KTORY_CORE` 后，原生宿主缺失会使对照测试失败。

   ```sh
   export REQUIRE_KTORY_CORE=1
   go test -count=1 -run '^TestGoProjectionMatchesRustCore$' .
   go test -count=1 -run '^TestWASMMatchesNativeCore$' ./internal/preview
   go test -count=1 ./...
   ```

同一次变更提交 `core/Cargo.toml`、`core/Cargo.lock`、`cmd/ktorium/ktory_core.wasm`、`core/wasm.sha256` 和 `internal/export/webplayer/`。浏览器 WASM 的解释器与宿主 JSON 投影均从锁定的 Ktory 提交构建。编译时需要 Ktory 的 Reader 工具依赖。请让同步播放器的 Ktory 工作树与该提交一致。播放器 JS、CSS 和舞台标签参数表从 Ktory 的 `packages/ktory-web-player/` 同步，动画预设来自 `docs/ktory.stage.v1.animations.json`。Go 的舞台一致性用例来自 Ktory 的 `crates/ktory-conformance/stage/stage-v1.json`，同步脚本更新 `internal/stage/testdata/stage-v1.json` 及校验和。

## 验证正式预览与 H5 导出

原生宿主、编辑器内嵌 WASM 和 H5 播放器使用同一份 Core 锁定提交。常规测试覆盖带参数的值、立绘进退场、发言人身份、表情持续与多文件项目。完成上面的构建后，可以在 Ktorium 根目录单独检查预览和导出，并保留两个样例包。

```sh
out=$(mktemp -d)
REQUIRE_KTORY_CORE=1 KTORIUM_PROJECT_TEST_EXPORT="$out" go test -count=1 -v ./internal/preview ./internal/export \
    -run '^(TestWASMParameterizedValues|TestWASMMatchesNativeCore|TestStageD26PreviewAndExport|TestProjectCorePreviewAndExport)$'
node scripts/smoke-stage-export.mjs "$out/D26-H5"
```

检查 `D26-H5/manifest.json` 和 `Project-H5/manifest.json` 的 `coreRevision` 与 `core/Cargo.lock` 一致。第一个样例验证双人立绘及四次动画，第二个验证跨文件调用。

## 使用本地 Ktory 工作树

要试验还没更新到锁文件的改动，可以用 `sh scripts/build-local-project.sh ../Ktory [输出可执行文件]`。脚本只在临时目录替换依赖，开发版使用两份 WASM 的内容摘要标识导出版本。指定一个新的输出目录可同时保留多文件导出包和双人样稿。

在 macOS 上准备 Go、Rust（含 WASM 目标）、Node 及 Ktory 的 `scripts/reader-tools` 依赖后，从 Ktorium 根目录执行以下命令。选择新的输出目录，脚本会拒绝覆盖已有的应用。

```sh
export PATH="$HOME/.cargo/bin:$PATH"
out="$PWD/dist/project-preview"
mkdir -p "$out"
KTORIUM_PROJECT_TEST_EXPORT="$out" sh scripts/build-local-project.sh ../Ktory "$out/Ktorium.app"
```

脚本依次运行 Rust 宿主测试、预览 WASM 协议测试、舞台共享样例、D26 预览和导出测试，再打包临时签名的 `Ktorium.app`。本地应用使用独立的包标识，不注册文档关联。无 `.app` 后缀的输出路径可生成仅用内嵌预览 WASM 的开发可执行文件。

- 用开发版打开 `D26/main.ktr`，切到舞台，从头播放。两人分别淡入和从右滑入。第一句左侧发言，旁白时两边亮度一致，随后右侧发言。跳出后只剩左侧角色，结尾瞬间清空。
- 用静态 HTTP 服务打开 `D26-H5/` 验证浏览器运行时。同目录的 `Project-H5/` 是多文件回归样例。也可执行 `node scripts/smoke-stage-export.mjs "$out/D26-H5"`，直接加载导出包里的 WASM，核对 5 个对白或旁白拍和 4 次动画。
