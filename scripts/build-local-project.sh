#!/bin/sh
# Build a separate development executable from a sibling Ktory source tree.
set -eu

base=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ktory=$(CDPATH= cd -- "${1:-$base/../Ktory}" && pwd)
output=${2:-$base/dist/Ktorium-project-dev}
case $output in /*) ;; *) output="$PWD/$output";; esac
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT HUP INT TERM

mkdir -p "$build/ktorium" "$build/ktory/scripts/reader-tools"
rsync -a --exclude='/.git' --exclude='/dist' --exclude='/core/target' "$base/" "$build/ktorium/"
cp "$ktory/Cargo.toml" "$ktory/Cargo.lock" "$ktory/LICENSE" "$build/ktory/"
cp -R "$ktory/crates" "$ktory/packages" "$build/ktory/"
cp "$ktory/scripts/build-js-package.mjs" "$ktory/scripts/reader-assets.mjs" "$build/ktory/scripts/"
cp "$ktory/scripts/reader-tools/rust-toolchain.toml" "$build/ktory/scripts/reader-tools/"
ln -s "$ktory/scripts/reader-tools/node_modules" "$build/ktory/scripts/reader-tools/node_modules"

cd "$build/ktorium"
# Rewrite only the temporary build manifest. The checked-in pin is untouched.
sed 's|^ktory-core = { git = .*|ktory-core = { path = "../../ktory/crates/ktory-core" }|' core/Cargo.toml > core/Cargo.local.toml
mv core/Cargo.local.toml core/Cargo.toml
(cd core && cargo build --offline --release --target wasm32-unknown-unknown --lib --target-dir "$build/ktorium/core/target")
install -m 644 core/target/wasm32-unknown-unknown/release/ktory_core_host.wasm cmd/ktorium/ktory_core.wasm
node "$build/ktory/scripts/build-js-package.mjs"
for file in index.html player.css player-shell.js stage-audio.js stage-deliveries.js stage-renderer.js stage-reducer.js stage-view.js stage.css; do
    install -m 644 "$build/ktory/packages/ktory-web-player/$file" "internal/export/webplayer/$file"
done
for file in ktory-wasm.js ktory_wasm.wasm; do
    install -m 644 "$build/ktory/packages/ktory-wasm/$file" "internal/export/webplayer/$file"
done
install -m 644 "$build/ktory/packages/ktory-web-player/standard_tags.json" internal/stage/standard_tags.json
install -m 644 "$build/ktory/LICENSE" internal/export/webplayer/LICENSE
version=$(sed -n 's/^version = "\([^"]*\)"/\1/p' "$build/ktory/crates/ktory-core/Cargo.toml")
printf '%s-dev.project\n' "$version" > internal/export/webplayer/core-version
if command -v sha256sum >/dev/null 2>&1; then
    hash=sha256sum
else
    hash='shasum -a 256'
fi
# Label development exports with a digest of both embedded runtimes.
$hash cmd/ktorium/ktory_core.wasm internal/export/webplayer/ktory_wasm.wasm | $hash |
    cut -c1-40 > internal/export/webplayer/player.sha256

if [ -n "${KTORIUM_PROJECT_TEST_EXPORT-}" ]; then
    GOWORK=off go test -count=1 -v ./internal/export -run '^TestProjectCorePreviewAndExport$'
fi

mkdir -p "$(dirname -- "$output")"
GOWORK=off go build -o "$output" ./cmd/ktorium
printf '%s\n' "$output"
