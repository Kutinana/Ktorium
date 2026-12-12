#!/bin/sh
set -eu

usage() {
    printf 'Usage: sh %s vMAJOR.MINOR.PATCH[-PRERELEASE] OUTPUT_DIRECTORY\n' "$0" >&2
    exit 2
}

[ "$#" -eq 2 ] || usage
tag=$1
case "$tag" in
    *[!0-9A-Za-z.+-]*) usage ;;
    v[0-9]*) ;;
    *) usage ;;
esac

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
mkdir -p "$2"
output_dir=$(CDPATH= cd -- "$2" && pwd)
work=$(mktemp -d "$output_dir/.ktorium-linux.XXXXXX")
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM

cd "$project_dir"
GOWORK=off CGO_ENABLED=0 MYGO_LDFLAGS="-X main.releaseVersion=$tag" \
    go tool mygo build -platform linux/amd64 -version "$tag" -o "$work"

packaged="$work/linux-amd64"
set -- "$packaged"/ktorium_*_amd64.deb
if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then
    printf 'Expected one amd64 Debian package in %s\n' "$packaged" >&2
    exit 1
fi
deb="Ktorium-$tag-linux-amd64.deb"
mv "$1" "$packaged/$deb"
archive="Ktorium-$tag-linux-amd64.tar.gz"
mv "$packaged/ktorium-${tag#v}-linux-amd64.tar.gz" "$packaged/$archive"
(
    cd "$packaged"
    sha256sum "$deb" "$archive" > "Ktorium-$tag-linux-amd64-SHA256SUMS.txt"
)
mv "$packaged/$deb" "$packaged/$archive" "$packaged/Ktorium-$tag-linux-amd64-SHA256SUMS.txt" "$output_dir/"
