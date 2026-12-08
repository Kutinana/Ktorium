# Preview core

The preview engine behind Ktorium's preview pane. It runs the [Ktory core](https://github.com/Kutinana/Ktory/tree/main/crates/ktory-core) to compute the story up to the caret: the lines shown, timing and stage events. The request and reply format is in [PROTOCOL.md](PROTOCOL.md) (Chinese).

Ktorium embeds this crate as WebAssembly (`cmd/ktorium/ktory_core.wasm`). The same crate also builds a native `ktory-core-host` command that reads one JSON request per line from standard input. Tests use it to check that the embedded build gives byte-identical replies.

## Ktory core version

`Cargo.toml` pins the Ktory core to a commit of the Ktory repository. To move to a newer core, change `rev`, then rebuild and test as below. The Rust toolchain version and the WebAssembly target come from `rust-toolchain.toml`.

## Rebuild the embedded core

From the repository root:

```powershell
.\scripts\build-core.ps1
```

```sh
./scripts/build-core.sh
```

Then build Ktorium as usual.

## Check

In this folder:

```sh
cargo fmt --check
cargo clippy --all-targets -- -D warnings
cargo test
cargo build --release
```

`cargo build --release` produces the native host. With it in place, `go test ./cmd/ktorium` also runs `TestWASMMatchesNativeCore`, which sends every sample script to both builds and compares the replies byte by byte. Without it, that test is skipped.
