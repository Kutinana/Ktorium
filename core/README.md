# Preview core

The preview engine behind Ktorium's preview pane. It runs the [Ktory core](https://github.com/Kutinana/Ktory/tree/main/crates/ktory-core) to compute the story up to the caret: the lines shown, timing and stage events. The request and reply format is in [PROTOCOL.md](PROTOCOL.md) (Chinese).

Ktorium embeds this crate as WebAssembly (`cmd/ktorium/ktory_core.wasm`). The same crate builds `ktory-core-host`, a native command that reads one JSON request per line from standard input. The macOS distribution includes it as a signed helper. Tests compare native and WASM replies byte for byte.

## Ktory core version

`Cargo.toml` pins the Ktory core to a commit of the Ktory repository. To move to a newer core, change `rev`, run `cargo update -p ktory-core` in `core`, then rebuild and test as below. The Rust toolchain version and the WebAssembly target come from `rust-toolchain.toml`.

## Rebuild the embedded core

From the repository root:

```powershell
.\scripts\build-core.ps1
```

```sh
sh scripts/build-core.sh
```

Commit `cmd/ktorium/ktory_core.wasm` and `core/wasm.sha256` when releasing core changes. The checksum file binds the embedded binary to the core sources, the dependency lockfile and the toolchain pin. Rust panic locations can record host-specific paths, so CI verifies the checksum file and runs the editor tests with a fresh WASM build.

## Check

In this folder:

```sh
cargo fmt --check
cargo clippy --all-targets -- -D warnings
cargo test
cargo build --release
```

`cargo build --release` produces the native host. With it in place, `go test ./internal/preview` runs `TestWASMMatchesNativeCore`, which sends every sample script to both builds and compares the replies byte by byte. Without it, that test is skipped.
