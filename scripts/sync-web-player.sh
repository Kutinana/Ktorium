#!/bin/sh
set -eu

base=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$base"
destination=internal/export/webplayer
manifest="$destination/player.sha256"
core_rev=$(sed -n 's/^source = "git+.*Ktory?rev=[0-9a-f]*#\([0-9a-f]*\)"$/\1/p' core/Cargo.lock)
[ "${#core_rev}" -eq 40 ]

checksums() {
    if command -v sha256sum >/dev/null 2>&1; then
        set -- sha256sum
    else
        set -- shasum -a 256
    fi
    printf '%s\n' "$core_rev"
    find "$destination" -type f ! -name player.sha256 -exec "$@" {} + | LC_ALL=C sort -k2
    "$@" cmd/ktorium/ktory_core.wasm core/Cargo.lock core/wasm.sha256 internal/stage/standard_tags.json internal/stage/animations.json internal/stage/testdata/stage-v1.json
}

if [ "${1-}" = '--check' ]; then
    if [ ! -f "$manifest" ] || [ "$(checksums)" != "$(cat "$manifest")" ]; then
        printf '%s\n' 'Embedded H5 player is stale. Run scripts/sync-web-player.sh after building the preview core.' >&2
        exit 1
    fi
    exit 0
fi

ktory=$(CDPATH= cd -- "${1:-../Ktory}" && pwd)
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT HUP INT TERM
git -C "$ktory" archive "$core_rev" | tar -xf - -C "$build"
ln -s "$ktory/scripts/reader-tools/node_modules" "$build/scripts/reader-tools/node_modules"
node "$build/scripts/build-js-package.mjs"
mkdir -p "$destination"
for file in index.html player.css player-shell.js stage-audio.js stage-deliveries.js stage-renderer.js stage-reducer.js stage-view.js stage.css; do
    install -m 644 "$ktory/packages/ktory-web-player/$file" "$destination/$file"
done
install -m 644 "$ktory/packages/ktory-web-player/standard_tags.json" internal/stage/standard_tags.json
install -m 644 "$ktory/docs/ktory.stage.v1.animations.json" internal/stage/animations.json
mkdir -p internal/stage/testdata
install -m 644 "$ktory/crates/ktory-conformance/stage/stage-v1.json" internal/stage/testdata/stage-v1.json
for file in ktory-wasm.js ktory_wasm.wasm; do
    install -m 644 "$build/packages/ktory-wasm/$file" "$destination/$file"
done
install -m 644 "$build/LICENSE" "$destination/LICENSE"
sed -n 's/^version = "\([^"]*\)"/\1/p' "$build/crates/ktory-core/Cargo.toml" > "$destination/core-version"
checksums > "$manifest"
