#!/usr/bin/env bash
# Behavior tests for scripts/release_notes.sh.
set -euo pipefail
cd "$(dirname "$0")/.."
validator=scripts/release_notes.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

accepts() { # NAME TEXT: the validator must succeed.
    printf '%s' "$2" >"$work/notes.txt"
    "$validator" "$work/notes.txt" || { echo "FAIL: $1 should be accepted"; exit 1; }
}
rejects() { # NAME TEXT: the validator must fail.
    printf '%s' "$2" >"$work/notes.txt"
    if "$validator" "$work/notes.txt" 2>/dev/null; then
        echo "FAIL: $1 should be rejected"
        exit 1
    fi
}

accepts plain "Fixed mouse selection in the timeline."
accepts exactly_500_chars "$(printf 'x%.0s' {1..500})"
rejects empty ""
rejects whitespace_only "   "
rejects placeholder "bug fixes and improvements"
rejects commit_subject "fix: repair the sidebar width"
rejects bulleted_commit "- feat: add room pins"
rejects over_500_chars "$(printf 'x%.0s' {1..501})"
# 251 emoji is 502 UTF-16 code units, over the limit.
rejects emoji_over_limit "$(printf '\xf0\x9f\x98\x80%.0s' {1..251})"

# A destination receives the normalized text with one trailing newline.
printf 'Fixed thing.' >"$work/notes.txt"
"$validator" "$work/notes.txt" "$work/nested/out.txt"
[[ $(<"$work/nested/out.txt") == "Fixed thing." ]]
[[ $(wc -c <"$work/nested/out.txt") == 13 ]]

echo "release notes validator: ok"