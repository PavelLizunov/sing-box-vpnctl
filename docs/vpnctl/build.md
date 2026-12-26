# Builds, releases and verifying a download

## Build tags

Release binaries include the following fork features:

- `with_awg`: AmneziaWG options for the WireGuard endpoint.
- `with_xhttp`: the XHTTP client transport.
- `with_v2ray_api`: the V2Ray stats API.
- `with_trusttunnel`: TrustTunnel inbound and outbound.
- `with_mieru`: Mieru inbound and outbound.
- `with_soar`: the [Soar DNS tunnel outbound](soar.md).
- `with_connectudp`: the [HTTP/3 CONNECT-UDP outbound](transports.md#connect-udp).

The exact list is `DEFAULT_TAGS` in `.github/workflows/release.yml`. Both Android release AARs also include TrustTunnel and Mieru.

Desktop release binaries and both Android profiles exclude the NaiveProxy outbound and its native Cronet dependency. An existing `naive` outbound causes config validation and startup to fail with `naive outbound is not included in this build`.

The optional `with_turn` tag adds [TURN over TLS](turn.md) for controlled relays. Release profiles omit it.

The optional `with_connectudp` tag adds the [HTTP/3 CONNECT-UDP outbound](transports.md#connect-udp). It works independently of `with_quic`. It is part of the release profiles from `v1.14.7-vpnctl.1`; without the tag the `connect-udp` outbound type stays registered as a stub and rejects its configuration with `connect-udp is not included in this build, rebuild with -tags with_connectudp`.

The optional `with_soar` tag adds the [Soar DNS tunnel outbound](soar.md). It is part of the release profiles from `v1.14.7-vpnctl.1`. Without the tag the `soar` outbound type stays registered as a stub and rejects its configuration with `soar is not included in this build, rebuild with -tags with_soar`; the `github.com/getlantern/soar` module is then absent from the binary.

Desktop release profiles and both Android release AARs include `with_turnrelay`, `with_soar` and `with_connectudp`. The `with_turnrelay` tag enables [TurnRelay exit](turnrelay.md) with static TURN credentials, a pinned exit certificate, and two allocations by default. To build the shipped Android AARs from this checkout, install the gomobile tools with `make lib_install` and run `go run -tags with_turnrelay,with_soar,with_connectudp ./cmd/internal/build_libbox -target android`. Verify them with `bash release/check_android_profile.sh libbox.aar libbox-legacy.aar`. The default check requires all four Android ABIs in each AAR.

From v1.14.11, applications implementing the Java `ShellSession` interface must implement `int stderrFD()`. Rebuild against the matching AAR.

From v1.14.10, Java implementations of `PlatformInterface` must implement `boolean underAppStore()`. Return the value appropriate to the distribution channel.

## Opt-in Android subscription profile

This profile targets configurations emitted by vpnctl for Android subscriptions. It keeps TurnRelay, Mieru, TrustTunnel, XHTTP, AmneziaWG and the builder's other standard Android features. It omits Soar and CONNECT-UDP because vpnctl does not emit them for these subscriptions. Existing raw JSON profiles that use those outbounds require the full release AARs. The subscription build rejects those outbounds through the existing stubs. The choice is about configuration compatibility and is independent of Google scanning.

Reproduce the CI build from the repository root with Go 1.26.12, OpenJDK 17, an Android SDK and NDK r28.

```bash
make lib_install
export PATH="$(go env GOPATH)/bin:$PATH"
go run -tags with_turnrelay ./cmd/internal/build_libbox -target android -platform android/arm64
bash release/check_android_profile.sh --subscription --arm64-only libbox.aar libbox-legacy.aar
```

The CI check reads the Go build tags in the native library in each AAR (API 24 and API 21). To build and verify all four ABIs for a custom subscription build, omit `-platform android/arm64` and `--arm64-only`. The opt-in AARs are built locally or in CI for verification. GitHub Releases carry the full AARs.

## Building from source

CI, verification and release workflows pin Go 1.26.12. Desktop and Android builds use the upstream `http2legacy` tag. The [transport guide](transports.md) records the toolchain for each measurement.

```bash
git clone \
  https://github.com/PavelLizunov/sing-box-vpnctl.git
cd sing-box-vpnctl
TAGS="$(grep -oP 'DEFAULT_TAGS: "\K[^"]+' \
  .github/workflows/release.yml)"
go build -trimpath -tags "$TAGS" \
  -ldflags "-s -w -checklinkname=0" \
  -o sing-box ./cmd/sing-box
```

`-checklinkname=0` is required: the tree uses linkname in the same way upstream does.

## What a release contains

- Linux: `tar.gz` archives for amd64, arm64 and armv7.
- Windows: `zip` archives for amd64 and arm64.
- macOS ships one universal binary in both `tar.gz` and `zip`. A Linux runner cross-compiles both Go targets with CGO disabled. LLVM combines the binaries and extracts the Intel and Apple Silicon slices for a byte comparison before packaging.
- Android: `libbox.aar` (Android 7.0, API 24, and newer) and `libbox-legacy.aar` (Android 5.0, API 21, and newer).
- `SHA256SUMS` and a `.sha256` file next to every asset.

Releases are built by GitHub Actions from the exact tagged commit. The workflow refuses to replace an existing release.

## Verifying a download

Download the asset and `SHA256SUMS` from the same release:

```bash
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify ./ASSET_FILE \
  --repo PavelLizunov/sing-box-vpnctl
```

The attestation ties the file to the release workflow run. Compare the source commit it reports with the commit of the release tag.

## What is checked before a release

See the Checks section of [ARCHITECTURE.md](../../ARCHITECTURE.md). Verify includes synthetic TCP/UDP interop with official AmneziaWG `v3.1.20260828` in an isolated Linux namespace. This is not a native `.conf` import test. Real Android devices, physical suspend/resume and production reverse-proxy paths still need separate testing. Xray interoperability is a candidate acceptance check, not part of the checked-in Verify matrix.
