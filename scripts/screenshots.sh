#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

output=docs/screenshots
mkdir -p "$output"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cat > "$work/settings.toml" <<'TOML'
keyboard_mode = "vi"
time_format = "12h"
TOML

# Use a private display and explicit preferences, even when run locally.
# Set COLORTERM inside xterm: xterm can override the inherited value.
TZ=UTC LC_ALL=C.UTF-8 xvfb-run -a -s '-screen 0 1600x1000x24' bash -euo pipefail -c '
    work=$1
    xterm -ti vt340 -tn xterm-256color -T "hidden weft preview" -geometry 110x36+0+0 -fa "DejaVu Sans Mono" -fs 13 \
        -b 16 -bg "#282828" -fg "#ebdbb2" -cr "#add8e6" +sb \
        -xrm "XTerm*color0: #282828" -xrm "XTerm*color7: #a89984" \
        -e env -u NO_COLOR -u CLICOLOR_FORCE COLORTERM=truecolor TMPDIR="$work" "$PWD/bin/weft" --config "$work/settings.toml" --demo &
    terminal=$!
    trap '\''kill "$terminal" 2>/dev/null || true; wait "$terminal" 2>/dev/null || true'\'' EXIT

    window=$(timeout 10s xdotool search --sync --onlyvisible --pid "$terminal" --name "^hidden weft preview$")
    xdotool windowfocus --sync "$window"

    capture() {
        sleep 1
        xwd -silent -id "$window" -out "$work/window.xwd"
        # XWD can carry an unused alpha channel with zeroes over sixel pixels.
        ffmpeg -nostdin -loglevel error -y -i "$work/window.xwd" -frames:v 1 -pix_fmt rgb24 -threads 1 -update 1 "$work/$1.png"
    }

    # Capture genuine terminal states, using the isolated seeded database.
    key() {
        xdotool key --clearmodifiers --delay 250 "$@"
        sleep 0.3
    }
    command() {
        key Escape
        key colon
        xdotool type --clearmodifiers --delay 70 "$1 "
        key Return
        key Escape
    }

    sleep 1
    capture inbox
    key i
    xdotool type --clearmodifiers --delay 0 "that paw haha"
    # Force a fresh terminal frame after composing so xterm repaints sixels.
    xdotool windowsize --usehints "$window" 110 37
    sleep 0.3
    xdotool windowsize --usehints "$window" 110 36
    capture kitten-preview
    key Escape
    key ctrl+k
    capture room-picker
    key Escape
    key d d

    key F1
    capture keyboard-help
    key Escape
    key ctrl+Up
    capture message-selected
    key Escape
    key f
    xdotool type --clearmodifiers --delay 70 "garden"
    capture room-filtered
    key Return
    capture garden-room
    key f
    xdotool type --clearmodifiers --delay 70 "studio"
    key Return
    key slash
    xdotool type --clearmodifiers --delay 70 "room"
    capture search-prompt
    key Return
    capture search-results
    key Escape
    key colon
    xdotool type --clearmodifiers --delay 70 "whoami "
    key Return
    capture account-details
    key Escape
    command "pin"
    capture pinned-room
    command "unpin"
    key Escape
    key ctrl+q
' preview "$work"

# Check the theme colors and kitten photo, then write the capture manifest.
go run ./scripts/screenshot_checks "$work"
mv "$work/"*.png "$work/manifest.json" "$output/"
