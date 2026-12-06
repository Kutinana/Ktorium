#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
core_dir=$(CDPATH= cd -- "$project_dir/../core-host-rs" && pwd)
target_dir="$core_dir/target"

cd "$core_dir"
cargo build --release --target wasm32-unknown-unknown --lib --target-dir "$target_dir"
install -m 644 "$target_dir/wasm32-unknown-unknown/release/ktory_core_host.wasm" "$project_dir/cmd/ktory-lab/ktory_core.wasm"
