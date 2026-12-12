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

同一次变更提交 `core/Cargo.toml`、`core/Cargo.lock`、`cmd/ktorium/ktory_core.wasm`、`core/wasm.sha256` 和 `internal/export/webplayer/`。浏览器 WASM 从锁定的 Core 提交构建，编译时需要 Ktory 的 Reader 工具依赖。播放器 JS、CSS 和舞台标签参数表从 Ktory 的 `packages/ktory-web-player/` 同步。Go 的舞台一致性用例来自 Ktory 的 `crates/ktory-conformance/stage/stage-v1.json`，同步脚本更新 `internal/stage/testdata/stage-v1.json` 及校验和。
