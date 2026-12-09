#!/usr/bin/env bash
set -euo pipefail

# Run the release executable on a virtual X11 display. A unique background
# color confirms that the embedded core ran a cue and Stage painted its asset.
executable=$1
output_dir=$2
mkdir -p "$output_dir"
work=$(mktemp -d)
app_pid=
cleanup() {
    if [[ -n "$app_pid" ]]; then
        kill "$app_pid" 2>/dev/null || true
        wait "$app_pid" 2>/dev/null || true
    fi
    rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

export XDG_CONFIG_HOME="$work/config"
mkdir -p "$XDG_CONFIG_HOME/Ktorium" "$work/backgrounds"
printf '{"stageMode":true,"stageMuted":true}\n' > "$XDG_CONFIG_HOME/Ktorium/state-mygo.json"
printf '#.bg(ci-stage)\n: Ktorium package smoke test.\n' > "$work/ktorium-linux-smoke.ktr"
convert -size 320x180 xc:'#ff00ff' "$work/backgrounds/ci-stage.png"

if [[ "$(gio info -a standard::content-type "$work/ktorium-linux-smoke.ktr")" != *'standard::content-type: application/x-ktory-script'* ]]; then
    printf '%s\n' 'Installed MIME metadata did not register .ktr scripts.' >&2
    exit 1
fi

export GDK_BACKEND=x11 LIBGL_ALWAYS_SOFTWARE=1
"$executable" "$work/ktorium-linux-smoke.ktr" > "$output_dir/ktorium.log" 2>&1 &
app_pid=$!
for ((attempt = 1; attempt <= 30; attempt++)); do
    if ! kill -0 "$app_pid" 2>/dev/null; then
        printf '%s\n' 'Ktorium exited before rendering the Stage preview.' >&2
        break
    fi
    window=$(xdotool search --onlyvisible --all --pid "$app_pid" --name 'ktorium-linux-smoke[.]ktr' | head -n 1) || true
    if [[ -n "$window" ]] && import -window "$window" "$output_dir/stage.png"; then
        coverage=$(convert "$output_dir/stage.png" -alpha off -fuzz 8% -transparent '#ff00ff' \
            -alpha extract -negate -format '%[fx:mean]' info:)
        if awk -v coverage="$coverage" 'BEGIN {exit !(coverage > 0.015)}'; then
            printf 'Ktorium opened the test script and rendered its Stage background (%s of window).\n' "$coverage"
            exit 0
        fi
    fi
    sleep 1
done

printf '%s\n' 'Ktorium did not render the test background in its Stage preview.' >&2
tail -n 80 "$output_dir/ktorium.log" >&2
exit 1
