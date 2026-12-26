#!/usr/bin/env bash
set -euo pipefail

abis=(arm64-v8a armeabi-v7a x86 x86_64)
required=(with_turnrelay with_trusttunnel with_mieru with_awg with_xhttp
    with_gvisor with_quic with_wireguard with_utls with_clash_api with_v2ray_api
    with_usbip with_openvpn with_openconnect with_tailscale http2legacy
    badlinkname tfogo_checklinkname0 ts_omit_logtail ts_omit_ssh ts_omit_drive
    ts_omit_taildrop ts_omit_webclient ts_omit_doctor ts_omit_capture ts_omit_kube
    ts_omit_aws ts_omit_synology ts_omit_bird)
experimental=(with_soar with_connectudp)
forbidden=(with_turn)

if [[ ${1:-} == --subscription ]]; then
    shift
    forbidden+=("${experimental[@]}")
    if [[ ${1:-} == --arm64-only ]]; then
        shift
        abis=(arm64-v8a)
    fi
elif [[ ${1:-} == --turn ]]; then
    shift
    required+=(with_turn)
    forbidden=("${experimental[@]}")
else
    required+=("${experimental[@]}")
fi
if [[ $# -eq 0 || $1 == -* ]]; then
    echo "Usage: $0 [--subscription [--arm64-only] | --turn] AAR..." >&2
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
        case "$abi" in
            arm64-v8a) arch=arm64 ;;
            armeabi-v7a) arch=arm ;;
            x86) arch=386 ;;
            x86_64) arch=amd64 ;;
        esac
        if [[ $(grep -Fxc "jni/$abi/libbox.so" <<< "$entries") -gt 1 ]]; then
            echo "$aar ($abi) contains duplicate libbox.so" >&2
            exit 1
        fi
        if ! unzip -p "$aar" "jni/$abi/libbox.so" > "$binary"; then
            echo "$aar ($abi) is missing libbox.so" >&2
            exit 1
        fi
        build_info=$(go version -m "$binary")
        if ! grep -Eq '^[[:space:]]*build[[:space:]]+GOOS=android$' <<< "$build_info" ||
           ! grep -Eq "^[[:space:]]*build[[:space:]]+GOARCH=$arch$" <<< "$build_info"; then
            echo "$aar ($abi) is not an Android $arch library" >&2
            exit 1
        fi
        tags=$(sed -n 's/^[[:space:]]*build[[:space:]]*-tags=//p' <<< "$build_info")
        for feature in "${required[@]}"; do
            if [[ ,$tags, != *",$feature,"* ]]; then
                echo "$aar ($abi) is missing $feature" >&2
                exit 1
            fi
        done
        for feature in "${forbidden[@]}"; do
            if [[ ,$tags, == *",$feature,"* ]]; then
                echo "$aar ($abi) includes forbidden $feature" >&2
                exit 1
            fi
        done
        if grep -Eq 'cronet-go|with_naive_outbound|with_purego' <<< "$build_info"; then
            echo "Cronet was linked in $aar ($abi)" >&2
            exit 1
        fi
        IFS=, read -ra actual <<< "$tags"
        if [[ ! $tags =~ ^[a-z0-9_]+(,[a-z0-9_]+)*$ || ${#actual[@]} -ne ${#required[@]} ]]; then
            echo "$aar ($abi) has unexpected build tags: $tags" >&2
            exit 1
        fi
    done
done
