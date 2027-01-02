#!/bin/sh
# Build a separate development executable from a sibling Ktory source tree.
set -eu

base=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
ktory=$(CDPATH= cd -- "${1:-$base/../Ktory}" && pwd)
output=${2:-$base/dist/Ktorium-project-dev}
case $output in /*) ;; *) output="$PWD/$output";; esac
if [ -n "${KTORIUM_PROJECT_TEST_EXPORT-}" ]; then
    KTORIUM_PROJECT_TEST_EXPORT=$(CDPATH= cd -- "$KTORIUM_PROJECT_TEST_EXPORT" && pwd)
    export KTORIUM_PROJECT_TEST_EXPORT
    for name in D26 D26-H5 Project-H5; do
        if [ -e "$KTORIUM_PROJECT_TEST_EXPORT/$name" ] || [ -L "$KTORIUM_PROJECT_TEST_EXPORT/$name" ]; then
            printf '%s\n' "Refusing to replace $KTORIUM_PROJECT_TEST_EXPORT/$name" >&2
            exit 1
        fi
    done
fi
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT HUP INT TERM

mkdir -p "$build/ktorium" "$build/ktory/scripts/reader-tools" "$build/ktory/docs"
cp "$ktory/docs/ktory.stage.v1.animations.json" "$build/ktory/docs/"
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
(
    cd core
    # The release Core pin predates D26. Keep the adapter and its tests
    # opt-in until the matching Ktory commit is available.
    export RUSTFLAGS="${RUSTFLAGS-} --cfg ktory_d26"
    cargo test --offline
    case "$output" in
        *.app) cargo build --offline --release --bin ktory-core-host ;;
    esac
    cargo build --offline --release --target wasm32-unknown-unknown --lib --target-dir "$build/ktorium/core/target"
)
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
install -m 644 "$build/ktory/docs/ktory.stage.v1.animations.json" internal/stage/animations.json
install -m 644 "$build/ktory/crates/ktory-conformance/stage/stage-v1.json" internal/stage/testdata/stage-v1.json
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

GOWORK=off go test -tags ktory_d26 -count=1 ./internal/preview -run '^TestWASMParameterizedValues$'
GOWORK=off go test -tags ktory_d26 -count=1 ./internal/stage ./internal/export ./cmd/ktorium -run '^(TestSharedStageConformance|TestStageD26.*)$'
if [ -n "${KTORIUM_PROJECT_TEST_EXPORT-}" ]; then
    sample="$KTORIUM_PROJECT_TEST_EXPORT/D26"
    bundle="$KTORIUM_PROJECT_TEST_EXPORT/D26-H5"
    node scripts/smoke-stage-export.mjs "$bundle"
    mkdir "$sample"
    cp "$bundle/story/main.ktr" "$sample/main.ktr"
    cp -R "$bundle/assets/portraits" "$sample/"
    GOWORK=off go test -count=1 -v ./internal/export -run '^TestProjectCorePreviewAndExport$'
fi

mkdir -p "$(dirname -- "$output")"
case "$output" in
    *.app)
        if [ -e "$output" ] || [ -L "$output" ]; then
            printf '%s\n' "Refusing to replace $output" >&2
            exit 1
        fi
        # Neither replace an installation nor claim the user's file associations.
        app="$build/Ktorium.app"
        mkdir -p "$app/Contents/MacOS" "$app/Contents/Helpers" "$app/Contents/Resources/licenses"
        cp packaging/macos/Info.plist "$app/Contents/Info.plist"
        plutil -replace CFBundleIdentifier -string ink.ktory.ktorium.local "$app/Contents/Info.plist"
        plutil -replace CFBundleDisplayName -string 'Ktorium Local' "$app/Contents/Info.plist"
        plutil -remove CFBundleDocumentTypes "$app/Contents/Info.plist"
        cp LICENSE "$app/Contents/Resources/licenses/Ktorium.txt"
        cp data/licenses/*.txt "$app/Contents/Resources/licenses/"
        iconset="$build/Ktorium.iconset"
        mkdir "$iconset"
        for size in 16 32 128 256 512; do
            sips -Z "$size" packaging/macos/ktorium_logo.png --out "$iconset/icon_${size}x${size}.png" >/dev/null
            sips -Z "$((size * 2))" packaging/macos/ktorium_logo.png --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
        done
        iconutil -c icns "$iconset" -o "$app/Contents/Resources/Ktorium.icns"
        GOWORK=off go build -trimpath -ldflags "-X main.useBundledPreviewCore=1 -X main.forceWASMInterpreter=1" -o "$app/Contents/MacOS/Ktorium" ./cmd/ktorium
        install -m 755 core/target/release/ktory-core-host "$app/Contents/Helpers/ktory-core-host"
        codesign --force --sign - "$app/Contents/Helpers/ktory-core-host"
        codesign --force --sign - "$app"
        codesign --verify --deep --strict "$app"
        mv "$app" "$output"
        ;;
    *) GOWORK=off go build -o "$output" ./cmd/ktorium ;;
esac
printf '%s\n' "$output"
