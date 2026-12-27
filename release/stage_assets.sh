#!/usr/bin/env bash
set -euo pipefail

version=$1
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+-vpnctl\.[0-9]+$ ]]
mkdir release-assets
for target in linux-amd64 linux-arm64 linux-armv7 darwin-universal; do
    cp "artifacts/$target/sing-box-$version-$target.tar.gz" release-assets/
done
for target in windows-amd64 windows-arm64 darwin-universal; do
    cp "artifacts/$target/sing-box-$version-$target.zip" release-assets/
done
for library in libbox libbox-legacy; do
    cp "artifacts/android-aar/$library.aar" release-assets/
    cp "release-assets/$library.aar" "release-assets/$library-$version.aar"
done

cd release-assets
files=(*)
[[ ${#files[@]} -eq 11 ]]
for file in "${files[@]}"; do
    test -s "$file"
    sha256sum "$file" > "$file.sha256"
done
cat -- *.sha256 | tee SHA256SUMS
