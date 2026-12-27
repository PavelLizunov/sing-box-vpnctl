#!/usr/bin/env bash
set -euo pipefail

base=$1
code=true
android=true
if [[ $base =~ ^[0-9a-f]{40}$ ]] && git cat-file -e "$base^{commit}" 2>/dev/null; then
    if git diff --no-renames --quiet "$base" HEAD -- . \
        ':(exclude)README.md' ':(exclude)README.ru.md' ':(exclude)ARCHITECTURE.md' \
        ':(exclude)AGENTS.md' ':(exclude,glob)docs/vpnctl/**/*.md' \
        ':(exclude,glob)release/v*-vpnctl.*.md'; then
        code=false
        android=false
    elif git diff --no-renames --quiet "$base" HEAD -- \
        .github/workflows/ci.yml .github/workflows/release.yml .github/workflows/android.yml \
        .gitmodules Makefile go.mod go.sum go.work go.work.sum '*.go' '*.s' '*.S' '*.c' '*.h' '*.cc' '*.cpp' \
        cmd/internal/build_libbox/ common/ \
        cmd/internal/build_shared/ experimental/libbox/ include/ option/ protocol/ transport/ \
        submodules/wireguard-go/ release/check_android_profile.sh release/ci_scope.sh \
        release/security_workflow_test.py ':(exclude,glob)**/*_test.go'; then
        android=false
    fi
fi
printf 'code=%s\nandroid=%s\n' "$code" "$android"
