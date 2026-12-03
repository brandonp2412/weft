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

# Check the theme colors and kitten photo before replacing the published PNGs.
python3 - "$work" <<'PY'
from collections import Counter
import pathlib
import subprocess
import sys

for name, colors in {
    "kitten-preview": ("F0B76F", "B8CDE5", "23211E", "191816"),
    "room-picker": ("F0B76F", "23211E"),
}.items():
    path = pathlib.Path(sys.argv[1]) / f"{name}.png"
    with path.open("rb") as png:
        # PNG IHDR color type 2 explicitly encodes RGB without alpha.
        if png.read(26)[25] != 2:
            sys.exit(f"{name}: expected an opaque RGB PNG")
    rgb = subprocess.check_output([
        "ffmpeg", "-v", "error", "-i", str(path),
        "-f", "rawvideo", "-pix_fmt", "rgb24", "-threads", "1", "-",
    ])
    palette = Counter(zip(rgb[::3], rgb[1::3], rgb[2::3]))
    for color in colors:
        if tuple(bytes.fromhex(color)) not in palette:
            sys.exit(f"{name}: missing expected color #{color}")
    if name == "kitten-preview":
        # The photo adds many shades that cover more pixels than antialiased text.
        photo_colors = sum(30 <= count <= 1200 for count in palette.values())
        blue_pixels = sum(count for (r, g, b), count in palette.items() if r < g < b and b - r > 20 and b > 80)
        if photo_colors < 48 or blue_pixels < 15000:
            sys.exit(f"{name}: kitten photo is missing from the capture")
PY

python3 - "$work" <<'PY'
import hashlib, json, pathlib, struct, sys
root = pathlib.Path(sys.argv[1])
names = ("inbox", "keyboard-help", "message-selected", "room-filtered",
         "garden-room", "search-prompt", "search-results", "account-details",
         "pinned-room", "kitten-preview", "room-picker")
shots = []
seen = set()
for name in names:
    data = (root / (name + ".png")).read_bytes()
    assert data.startswith(b"\x89PNG\r\n\x1a\n"), name
    digest = hashlib.sha256(data).hexdigest()
    assert digest not in seen, f"Duplicate capture: {name}"
    seen.add(digest)
    width, height = struct.unpack(">II", data[16:24])
    shots.append(dict(name=name, file=name + ".png", width=width, height=height, sha256=digest))
(root / "manifest.json").write_text(json.dumps(shots, indent=2) + "\n")
PY
mv "$work/"*.png "$work/manifest.json" "$output/"
