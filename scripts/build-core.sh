#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
core_dir="$project_dir/core"
target_dir="$core_dir/target"
embedded=cmd/ktorium/ktory_core.wasm
manifest=core/wasm.sha256

checksums() {
    if command -v sha256sum >/dev/null 2>&1; then
        set -- sha256sum
    else
        set -- shasum -a 256
    fi
    "$@" "$embedded" || return
    inputs=$(find core/src core/Cargo.lock core/Cargo.toml core/rust-toolchain.toml \
        -type f -exec "$@" {} +) || return
    printf '%s\n' "$inputs" | LC_ALL=C sort -k2
}

cd "$project_dir"
case "$*" in
    --check)
        if [ ! -f "$manifest" ] || [ "$(checksums)" != "$(cat "$manifest")" ]; then
            printf '%s\n' "Embedded ktory_core.wasm is stale. Run 'sh scripts/build-core.sh' (or scripts/build-core.ps1 on Windows) and commit $embedded and $manifest." >&2
            exit 1
        fi
        ;;
    '') ;;
    *) printf 'Usage: sh scripts/build-core.sh [--check]\n' >&2; exit 2 ;;
esac

(cd "$core_dir" && cargo build --locked --release --target wasm32-unknown-unknown --lib --target-dir "$target_dir")
if [ "$#" -eq 0 ]; then
    install -m 644 "$target_dir/wasm32-unknown-unknown/release/ktory_core_host.wasm" "$embedded"
    sums=$(checksums)
    printf '%s\n' "$sums" > "$manifest"
fi
