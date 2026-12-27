#!/usr/bin/env bash
set -euo pipefail

case "$1" in
    macOS) expected=darwin ;;
    Windows) expected=windows ;;
    *) echo "Expected macOS or Windows" >&2; exit 2 ;;
esac

export GOTOOLCHAIN=local GOWORK=off
host=$(go env GOHOSTOS)
arch=$(go env GOHOSTARCH)
target=$(go env GOOS)
target_arch=$(go env GOARCH)
if [[ "$host" != "$expected" || "$target" != "$host" || "$target_arch" != "$arch" ]]; then
    echo "Expected native $expected tests, got $target/$target_arch on $host/$arch" >&2
    exit 1
fi

go version
exec go test -count=1 -timeout=300s ./device ./conn
