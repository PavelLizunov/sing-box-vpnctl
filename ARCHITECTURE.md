# Architecture

sing-box-vpnctl is upstream [sing-box](https://github.com/SagerNet/sing-box) plus a layer of its own. The upstream part is taken as it is and replaced with every core update; the layer is the only thing this repository maintains.

## The boundary

- `release/FORK_UPSTREAM_BASE` names the upstream commit the tree is based on.
- `release/FORK_OWNED` lists every path that may differ from that commit, in three groups:
  - **owned**: files the fork added;
  - **derived**: the embedded WireGuard engine in `submodules/wireguard-go`, a copy of SagerNet wireguard-go with the AmneziaWG device logic. It takes bug fixes only, so that the next port can be compared with its upstream line by line;
  - **hooks**: upstream files that carry a few fork lines, each with the largest size it may have.
- `release/fork_boundary_test.py` fails CI when any other file differs from upstream or a hook grows. A fix that seems to belong in an upstream file goes into an owned file and is called through a hook.

## Where the layer lives

AmneziaWG:

- `option/wireguard_awg.go`: the options and their JSON names.
- `transport/wireguard/device_awg.go`: validation and translation of the options into device configuration lines. Limits that protect the device (junk sizes, key format, prefix sizes with header protection, rekey range) are enforced here.
- `transport/wireguard/*_awg.go`: signature packets and protocol masquerade (QUIC Initial, DNS, SIP, STUN).
- `submodules/wireguard-go/device`: the wire format (prefixes, magic headers, header protection, trailers, content padding). It follows the official amneziawg-go wire format; `go.mod` replaces the wireguard-go module with this directory.

XHTTP:

- `option/v2ray_xhttp.go`: the options.
- `transport/v2rayxhttp`: the client (three modes, connection pool with limits and a failure breaker, deadlines).
- `transport/v2ray/registry.go` and `include/v2rayxhttp.go`: registration behind the `with_xhttp` build tag.

Hooks in upstream files are one or a few lines each: the option structs embed the fork options, the endpoint passes them on, the transport switch asks the registry, the Clash API adds `user`, the build tag lists gain `with_awg`, `with_xhttp` and `with_v2ray_api`.

## Optional TURN and transport management

The `with_turn` build registers the client in `include/turn.go` through the existing fork outbound hook. `protocol/turn` uses the core dialer and TLS configuration for its only client socket and Pion for UDP allocations. WireGuard can use it as a detour. The shared DNS, route and interface managers retain ownership of network policy. The [research and acceptance results](docs/vpnctl/transports.md) track the reviewed revisions and the management contracts with VPNRouter and vpnctl.

## Rules for the fork's own code

- Go files of the layer carry no comments, except a single line above a statement that starts with `Invariant:`, `Race:`, `Quirk:` or `Protocol:` and states a reason the code cannot show. CI rejects other new comments (`release/hygiene/`).
- Dated plans, reviews and logs are not kept in the tree.

## Checks

- `ci.yml` checks the fork boundary and workflow rules on pull requests and pushes to `main`. Pull requests also enforce the comment rule. Only edits confined to known documentation skip compilation. Go tests and release configuration checks run alongside TurnRelay and DNSTT tests. Changes to Android build inputs also run the ARM64 subscription builds. The required `Build & Smoke Test` job checks the outcome of every selected job. A newer pull request revision cancels its predecessor. Each push to `main` runs independently.
- `verify.yml` runs on demand and on pushes to `verify/**`. The full Go suite, race detector and vet, isolated network tests, macOS and Windows device tests, six cross-builds, vulnerability scan and Android builds run independently. Cross-builds and Android builds cache compiler output separately for each target.
- `android.yml` builds both API levels for four architectures in parallel. The upstream AAR merger checks the shared entries before combining the native libraries. Both complete archives must pass the release profile checks. Verify also builds and checks the optional TURN profile.
- `release.yml` builds the exact tagged commit without restoring CI caches. Publication takes only the seven platform archives and two complete Android libraries. It creates versioned copies, checksums and build attestations and refuses to replace an existing release.
- `transport-upstreams.yml` checks up to four repositories at once each week or on demand. The report preserves inventory order and records partial failures.

## Taking a new upstream version

1. Merge the upstream tag into a branch cut from current `main`, and update `release/FORK_UPSTREAM_BASE` in the same change.
2. Port the changes of SagerNet wireguard-go between the old and the new version into `submodules/wireguard-go`, as separate commits.
3. Run `verify.yml` on the branch. The boundary test shows every upstream file that still differs.
4. Check on a test setup that AmneziaWG and XHTTP still pass traffic before tagging a release.

## History

Dated reviews, task specs and progress logs stay readable in git at the last commit that held them:

```bash
git ls-tree -r --name-only 4a5352eb470c92aa8569ceeac4b8d674dfcc980e docs/reviews docs/specs SPECS
git show 4a5352eb470c92aa8569ceeac4b8d674dfcc980e:docs/reviews/2026-10-core/core-review.md
git show 4a5352eb470c92aa8569ceeac4b8d674dfcc980e:ROADMAP.md
```

The later AWG validation notes and security/release reports are preserved at
`2977c52fbd7a166fe0766bfced97c786cdb4b03a`:

```bash
git show 2977c52fbd7a166fe0766bfced97c786cdb4b03a:.dsh/security-review-report.md
git show 2977c52fbd7a166fe0766bfced97c786cdb4b03a:SPECS/awg31-validation-status.md
git show 2977c52fbd7a166fe0766bfced97c786cdb4b03a:release/vpnctl5-final-verification.md
```

The reusable AWG probes remain in `scripts/` and are listed individually in
`release/FORK_OWNED`. Historical results do not replace testing a new candidate.
