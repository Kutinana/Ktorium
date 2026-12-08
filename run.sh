#!/bin/sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ "$#" -gt 1 ]; then
    printf 'Usage: %s [script.ktr or project-folder]\n' "$0" >&2
    exit 2
fi

if [ "$#" -eq 1 ]; then
    case "$1" in
        /*) ;;
        *) set -- "$PWD/$1" ;;
    esac
fi

cd "$project_dir"
mkdir -p dist
host_arch=$(go env GOHOSTARCH)
CGO_ENABLED=0 GOOS=darwin GOARCH="$host_arch" go build -o dist/ktorium ./cmd/ktorium
exec ./dist/ktorium "$@"
