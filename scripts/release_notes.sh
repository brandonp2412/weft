#!/usr/bin/env bash
# Validate handwritten release notes and copy them to destinations.
set -euo pipefail
export LC_ALL=C.UTF-8

if (($# < 1)); then
    echo "usage: ${0##*/} SOURCE [DESTINATION...]" >&2
    exit 1
fi
source=$1
shift
destinations=("$@")

fail() {
    echo "Release notes: $1" >&2
    exit 1
}

[[ -r $source ]] || fail "cannot read $source"
text=$(<"$source")

# Trim whitespace from both ends.
while [[ $text == [[:space:]]* ]]; do text=${text:1}; done
while [[ $text == *[[:space:]] ]]; do text=${text:0:${#text}-1}; done

[[ -n $text ]] || fail "Write 1–500 characters of user-facing release notes."
# Count UTF-16 code units, so emoji count as two characters.
if ! units=$(printf '%s' "$text" | iconv -f UTF-8 -t UTF-16LE | wc -c); then
    fail "notes must be valid UTF-8 text"
fi
if ((units / 2 > 500)); then
    fail "Write 1–500 characters of user-facing release notes."
fi

probe=$(printf '%s' "${text,,}" | sed -E 's/^[ .•-]+//; s/[ .•-]+$//')
case $probe in
    "bug fixes and improvements" | "maintenance and internal changes" | "release notes" | tbd | todo)
        fail "Describe actual changes, not a placeholder."
        ;;
esac

if grep -qiE '^([[:space:]]*)([-•][[:space:]]*)?(feat|fix|chore|ci|refactor|test|docs|build|perf|style)(\([^)]*\))?:' <<<"$text"; then
    fail "Rewrite commit subjects in plain English."
fi

for dest in "${destinations[@]}"; do
    mkdir -p "$(dirname "$dest")"
    printf '%s\n' "$text" >"$dest"
done