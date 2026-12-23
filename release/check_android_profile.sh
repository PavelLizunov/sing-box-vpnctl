#!/usr/bin/env bash
set -euo pipefail

abis=(arm64-v8a armeabi-v7a x86 x86_64)
required=(with_turnrelay with_trusttunnel with_mieru with_awg with_xhttp
    with_gvisor with_quic with_wireguard with_utls with_clash_api with_v2ray_api
    with_usbip with_openvpn with_openconnect with_tailscale http2legacy)
experimental=(with_soar with_connectudp)
profile=full

if [[ ${1:-} == --subscription ]]; then
    shift
    profile=subscription
    if [[ ${1:-} == --arm64-only ]]; then
        shift
        abis=(arm64-v8a)
    fi
else
    required+=("${experimental[@]}")
fi
if [[ $# -eq 0 || $1 == -* ]]; then
    echo "Usage: $0 [--subscription [--arm64-only]] AAR..." >&2
    exit 2
fi

binary=$(mktemp)
trap 'rm -f -- "$binary"' EXIT

for aar in "$@"; do
    unzip -tq "$aar"
    entries=$(unzip -Z1 "$aar")
    if grep -qi cronet <<< "$entries"; then
        echo "Cronet was packaged in $aar" >&2
        exit 1
    fi
    for abi in "${abis[@]}"; do
        if ! unzip -p "$aar" "jni/$abi/libbox.so" > "$binary"; then
            echo "$aar ($abi) is missing libbox.so" >&2
            exit 1
        fi
        build_info=$(go version -m "$binary")
        tags=$(sed -n 's/^[[:space:]]*build[[:space:]]*-tags=//p' <<< "$build_info")
        for feature in "${required[@]}"; do
            if [[ ,$tags, != *",$feature,"* ]]; then
                echo "$aar ($abi) is missing $feature" >&2
                exit 1
            fi
        done
        for feature in "${experimental[@]}"; do
            if [[ $profile == subscription && ,$tags, == *",$feature,"* ]]; then
                echo "$aar ($abi) includes forbidden $feature" >&2
                exit 1
            fi
        done
        if grep -Eq 'cronet-go|with_naive_outbound|with_purego' <<< "$build_info"; then
            echo "Cronet was linked in $aar ($abi)" >&2
            exit 1
        fi
    done
done
