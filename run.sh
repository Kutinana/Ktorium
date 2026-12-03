#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ "$#" -gt 1 ]; then
    printf 'Usage: %s [script.ktr]\n' "$0" >&2
    exit 2
fi

script_path=${1:-"$project_dir/samples/lab.ktr"}
case "$script_path" in
    /*) ;;
    *) script_path="$PWD/$script_path" ;;
esac

cd "$project_dir"
mkdir -p dist
host_arch=$(go env GOHOSTARCH)
CGO_ENABLED=0 GOOS=darwin GOARCH="$host_arch" go build -o dist/ktory-lab ./cmd/ktory-lab
exec ./dist/ktory-lab "$script_path"
