#!/bin/sh
set -eu

valid_tag() {
    case "$1" in
        *[!0-9A-Za-z.+-]*) return 1 ;;
    esac
    printf '%s\n' "$1" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
}

usage() {
    printf 'Usage: sh %s [--prepare-notarization | --update-app PATH/TO/Ktorium.app] vMAJOR.MINOR.PATCH[-PRERELEASE] OUTPUT_DIRECTORY\n' "$0" >&2
    exit 2
}

prepare_notarization=0
update_app=
case "${1:-}" in
    --prepare-notarization)
        prepare_notarization=1
        shift
        ;;
    --update-app)
        [ "$#" -eq 4 ] || usage
        update_app=${2%/}
        [ "${update_app##*/}" = Ktorium.app ] || usage
        case "$update_app" in
            /*) ;;
            *) update_app="$PWD/$update_app" ;;
        esac
        shift 2
        ;;
esac
[ "$#" -eq 2 ] && valid_tag "$1" || usage

tag=$1
version=${tag#v}
short_version=${version%%[-+]*}
without_build=${version%%+*}
if printf '%s\n' "$without_build" | grep -Eq '^[^-]+-([0-9A-Za-z-]+\.)*0[0-9]+(\.|$)'; then
    printf '%s\n' 'Numeric prerelease identifiers must not have leading zeros.' >&2
    exit 2
fi
signing_identity=${MACOS_SIGNING_IDENTITY:-}
notary_profile=${MACOS_NOTARY_PROFILE:-}
keychain=${MACOS_SIGNING_KEYCHAIN:-}
if [ "$prepare_notarization" -eq 1 ] && [ -z "$signing_identity" ]; then
    printf '%s\n' 'Preparing a DMG for notarization requires a Developer ID signing identity.' >&2
    exit 2
fi
if { [ -n "$signing_identity" ] && [ -z "$notary_profile" ]; } ||
   { [ -z "$signing_identity" ] && [ -n "$notary_profile" ]; }; then
    printf '%s\n' 'Set both MACOS_SIGNING_IDENTITY and MACOS_NOTARY_PROFILE for Developer ID distribution.' >&2
    exit 2
fi

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
mkdir -p "$2"
output_dir=$(CDPATH= cd -- "$2" && pwd)
dmg_name="Ktorium-$tag-macos-arm64.dmg"
if [ -e "$output_dir/$dmg_name" ] || [ -L "$output_dir/$dmg_name" ]; then
    printf 'Choose an output directory without %s.\n' "$dmg_name" >&2
    exit 2
fi
if ! dmgbuild --version >/dev/null 2>&1; then
    printf '%s\n' 'Install the DMG build tools from packaging/macos/requirements.txt as described in docs/release.md.' >&2
    exit 2
fi
work=$(mktemp -d "$output_dir/.ktorium-macos.XXXXXX")
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM

cd "$project_dir"
app="$work/Ktorium.app"
resources="$app/Contents/Resources"
helper="$app/Contents/Helpers/ktory-core-host"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Helpers" "$resources/licenses"
cp packaging/macos/Info.plist "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$short_version" "$app/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$short_version" "$app/Contents/Info.plist"
minimum_macos=$(plutil -extract LSMinimumSystemVersion raw -o - "$app/Contents/Info.plist")
cp LICENSE "$resources/licenses/Ktorium.txt"
cp data/licenses/*.txt "$resources/licenses/"

iconset="$work/Ktorium.iconset"
mkdir "$iconset"
for size in 16 32 128 256 512; do
    sips -Z "$size" packaging/macos/ktorium_logo.png --out "$iconset/icon_${size}x${size}.png" >/dev/null
    sips -Z "$((size * 2))" packaging/macos/ktorium_logo.png --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$iconset" -o "$resources/Ktorium.icns"

swift packaging/macos/render-background.swift packaging/macos/background.svg "$work/background@2x.png"
sips -Z 600 "$work/background@2x.png" --out "$work/background.png" >/dev/null

CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath \
    -ldflags "-s -w -X main.releaseVersion=$tag -X main.useBundledPreviewCore=1 -X main.forceWASMInterpreter=1 -X github.com/egoist/mygo.production=1" \
    -o "$app/Contents/MacOS/Ktorium" ./cmd/ktorium

(cd core && MACOSX_DEPLOYMENT_TARGET="$minimum_macos" cargo build --locked --release \
    --target-dir "$project_dir/core/target" --bin ktory-core-host)
install -m 755 "$project_dir/core/target/release/ktory-core-host" "$helper"
if [ "$(lipo -archs "$helper")" != arm64 ]; then
    printf '%s\n' 'Build the macOS package with the native Apple silicon Rust toolchain.' >&2
    exit 1
fi

sign() {
    if [ -n "$keychain" ]; then
        set -- --keychain "$keychain" "$@"
    fi
    codesign --force --sign "$signing_identity" "$@"
}

notarize() {
    archive=$1
    shift
    if [ -n "$keychain" ]; then
        set -- --keychain "$keychain" "$@"
    fi
    xcrun notarytool submit "$archive" --keychain-profile "$notary_profile" \
        --output-format json "$@" >"$work/notary-submission.json"
    submission=$(plutil -extract id raw -o - "$work/notary-submission.json")
    printf 'Apple notarization submission for %s: %s\n' "${archive##*/}" "$submission"
    if xcrun notarytool wait "$submission" --keychain-profile "$notary_profile" \
        --timeout 2h --output-format json "$@" >"$work/notary-result.json"; then
        cat "$work/notary-result.json"
        if [ "$(plutil -extract status raw -o - "$work/notary-result.json")" = Accepted ]; then
            return 0
        fi
        xcrun notarytool log "$submission" --keychain-profile "$notary_profile" "$@" || true
        return 1
    else
        wait_result=$?
        printf 'Notarization wait ended with exit %s for submission %s.\n' "$wait_result" "$submission" >&2
        xcrun notarytool info "$submission" --keychain-profile "$notary_profile" \
            --output-format json "$@" || true
        return "$wait_result"
    fi
}

if [ -n "$signing_identity" ]; then
    sign --identifier ink.ktory.ktorium.preview --options runtime --timestamp "$helper"
    sign --options runtime --timestamp "$app"
else
    printf '%s\n' 'Creating a locally testable ad hoc build. Developer ID distribution requires signing and notarization.'
    codesign --force --sign - --identifier ink.ktory.ktorium.preview --options runtime "$helper"
    codesign --force --sign - --options runtime "$app"
fi
codesign --verify --deep --strict "$app"

attempt=1
while ! dmgbuild -s packaging/macos/dmg-settings.py -D "app=$app" Ktorium "$work/$dmg_name" >"$work/dmgbuild.log" 2>&1; do
    cat "$work/dmgbuild.log" >&2
    if [ "$attempt" -ge 3 ] || ! grep -Eiq 'resource (busy|temporarily unavailable)' "$work/dmgbuild.log"; then
        exit 1
    fi
    sleep "$attempt"
    attempt=$((attempt + 1))
done
cat "$work/dmgbuild.log"
if [ -n "$signing_identity" ]; then
    sign --timestamp "$work/$dmg_name"
    if [ "$prepare_notarization" -eq 0 ]; then
        notarize "$work/$dmg_name"
        xcrun stapler staple "$work/$dmg_name"
        xcrun stapler validate "$work/$dmg_name"
    fi
fi
hdiutil verify -quiet "$work/$dmg_name"
mv "$work/$dmg_name" "$output_dir/$dmg_name"
printf 'Built %s\n' "$output_dir/$dmg_name"

# Save the verified DMG even if the optional local install cannot proceed.
if [ -n "$update_app" ]; then
    (
        # Stage on the destination volume so the final swap is atomic.
        parent=$(dirname "$update_app")
        mkdir -p "$parent"
        stage=$(mktemp -d "$parent/.ktorium-update.XXXXXX")
        trap 'rm -rf "$stage"' EXIT
        ditto "$app" "$stage/Ktorium.app"
        codesign --verify --deep --strict "$stage/Ktorium.app"
        swift packaging/macos/update-local-app.swift "$stage/Ktorium.app" "$update_app"
    )
    printf 'Installed %s\n' "$update_app"
fi
