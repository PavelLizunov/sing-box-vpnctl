#!/usr/bin/env bash
set -euo pipefail

workflow=$(dirname "$0")/../.github/workflows/release.yml
expected=$(sed -n 's/^  DEFAULT_TAGS: "\(.*\)"/\1/p' "$workflow")
[[ $expected =~ ^[a-z0-9_]+(,[a-z0-9_]+)*$ ]] || { echo "Invalid DEFAULT_TAGS" >&2; exit 1; }
if [[ ${1:-} == --turn ]]; then
    shift
    expected+=,with_turn
fi
if [[ $# -eq 0 || $1 == -* ]]; then
    echo "Usage: $0 [--turn] BINARY..." >&2
    exit 2
fi

for binary in "$@"; do
    info=$(go version -m "$binary")
    tags=$(sed -n 's/^[[:space:]]*build[[:space:]]*-tags=//p' <<< "$info")
    if [[ $tags != "$expected" ]]; then
        echo "$binary has unexpected build tags: $tags (expected $expected)" >&2
        exit 1
    fi
    if grep -Fq 'cronet-go' <<< "$info" || ! grep -Fq $'dep\tgithub.com/getlantern/soar\t' <<< "$info"; then
        echo "$binary has unexpected dependencies (expected Soar and no Cronet)" >&2
        exit 1
    fi
done
