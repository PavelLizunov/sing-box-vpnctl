"""Release safety regression checks; run with Python stdlib unittest."""
import os
from pathlib import Path
import re
import subprocess
import textwrap
from tempfile import TemporaryDirectory
import unittest
import warnings
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
WORKFLOW = ROOT / ".github/workflows/release.yml"
CLI_TAGS = (
    "with_gvisor", "with_quic", "with_dhcp", "with_wireguard", "with_utls",
    "with_clash_api", "with_v2ray_api", "http2legacy", "badlinkname", "tfogo_checklinkname0",
    "with_xhttp", "with_awg", "with_turnrelay", "with_trusttunnel", "with_mieru",
    "with_soar", "with_connectudp",
)
SOURCE_EXTRAS = ("with_acme", "with_cloudflared", "with_openvpn", "with_openconnect", "with_tailscale", "with_usbip")


class ReleaseSecurityTests(unittest.TestCase):
    def test_action_pins(self):
        for name in ("ci.yml", "verify.yml", "release.yml", "android.yml", "transport-upstreams.yml"):
            workflow = WORKFLOW.with_name(name)
            for action in re.findall(r"uses:\s+([^\s]+)", workflow.read_text()):
                if action == "./.github/workflows/android.yml":
                    self.assertIn(name, ("verify.yml", "release.yml"))
                    continue
                self.assertRegex(action, r"^[^@]+@[0-9a-f]{40}$", workflow.name)

    def test_fork_workflows_pin_patched_go(self):
        for name in ("ci.yml", "verify.yml", "release.yml", "android.yml"):
            versions = re.findall(r"go-version:\s*['\"]?([\d.x]+)", (WORKFLOW.parent / name).read_text())
            self.assertTrue(versions, name)
            for version in versions:
                self.assertRegex(version, r"^\d+\.\d+\.\d+$", name)
                self.assertGreaterEqual(tuple(map(int, version.split("."))), (1, 26, 12), name)

    def test_no_clobber_or_forced_tag(self):
        text = WORKFLOW.read_text()
        self.assertNotIn("--clobber", text)
        self.assertNotRegex(text, r'git tag[^\n]* -f')

    def test_release_and_source_profiles(self):
        tags = re.findall(r'^  DEFAULT_TAGS: "([^"]+)"$', WORKFLOW.read_text(), re.MULTILINE)
        self.assertEqual(tags, [",".join(CLI_TAGS)])
        for name in ("DEFAULT_BUILD_TAGS", "DEFAULT_BUILD_TAGS_OTHERS", "DEFAULT_BUILD_TAGS_WINDOWS"):
            with self.subTest(profile=name):
                enabled = (ROOT / "release" / name).read_text().strip().split(",")
                self.assertCountEqual(enabled, CLI_TAGS + SOURCE_EXTRAS)

    def test_exact_revision_and_native_attestation(self):
        text = WORKFLOW.read_text()
        self.assertIn("needs.resolve.outputs.sha", text)
        self.assertIn("actions/attest@", text)
        self.assertIn("attestations: write", text)
        self.assertIn("--verify-tag", text)


class PipelineTests(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)

    def git(self, *args):
        return subprocess.check_output(
            ["git", "-c", "user.name=CI", "-c", "user.email=ci@example.org", *args],
            cwd=self.root, text=True,
        ).strip()

    def commit(self, paths):
        for path in paths:
            file = self.root / path
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text("test\n")
        self.git("add", "-A")
        self.git("commit", "--allow-empty", "-qm", "fixture")
        return self.git("rev-parse", "HEAD")

    def scope(self, base):
        return subprocess.check_output(
            ["bash", ROOT / "release/ci_scope.sh", base], cwd=self.root, text=True,
        ).splitlines()

    def test_wireguard_requires_native_execution_and_propagates_test_failure(self):
        fake_go = self.root / "go"
        fake_go.write_text("""#!/usr/bin/env bash
set -eu
case "$*" in
    'env GOHOSTOS') echo "$HOST_OS" ;;
    'env GOHOSTARCH') echo "$HOST_ARCH" ;;
    'env GOOS') echo "$TARGET_OS" ;;
    'env GOARCH') echo "$TARGET_ARCH" ;;
    version) echo 'go version' ;;
    'test -count=1 -timeout=300s ./device ./conn')
        [[ "$GOTOOLCHAIN" = local && "$GOWORK" = off ]]
        echo tested
        exit 17 ;;
    *) exit 5 ;;
esac
""")
        fake_go.chmod(0o755)
        for platform, host, arch, target, target_arch, expected in (
            ("macOS", "darwin", "arm64", "darwin", "arm64", 17),
            ("Windows", "windows", "amd64", "windows", "amd64", 17),
            ("macOS", "linux", "arm64", "darwin", "arm64", 1),
            ("macOS", "darwin", "arm64", "darwin", "amd64", 1),
            ("Windows", "windows", "amd64", "linux", "amd64", 1),
            ("macOS", "windows", "amd64", "windows", "amd64", 1),
            ("Linux", "linux", "amd64", "linux", "amd64", 2),
        ):
            with self.subTest(platform=platform, host=host, target=target, arch=target_arch):
                env = dict(os.environ, PATH=f"{self.root}{os.pathsep}{os.environ['PATH']}",
                           HOST_OS=host, HOST_ARCH=arch, TARGET_OS=target, TARGET_ARCH=target_arch)
                result = subprocess.run(["bash", ROOT / "release/check_wireguard_native.sh", platform],
                                        cwd=self.root, env=env, capture_output=True, text=True)
                self.assertEqual(result.returncode, expected, result.stderr)
                self.assertEqual("tested" in result.stdout, expected == 17)

    def test_only_superseded_pull_requests_share_a_queue(self):
        ci = WORKFLOW.with_name("ci.yml").read_text()
        self.assertIn("group: ci-${{ github.event_name == 'pull_request' && github.ref || github.run_id }}", ci)
        self.assertIn("cancel-in-progress: ${{ github.event_name == 'pull_request' }}", ci)

    def test_required_check_rejects_skipped_or_failed_work(self):
        ci = WORKFLOW.with_name("ci.yml").read_text()
        gate = ci.split("  smoke-test:\n", 1)[1]
        self.assertIn("needs: [scope, core, transports, android]", gate)
        self.assertIn("if: always()", gate)
        command = textwrap.dedent(gate.split("        run: |\n", 1)[1])
        keys = ("SCOPE", "CODE", "ANDROID", "CORE_RESULT", "TRANSPORT_RESULT", "ANDROID_RESULT")
        for statuses, success in (
            ("success true true success success success", True),
            ("success true false success success skipped", True),
            ("success false false skipped skipped skipped", True),
            ("success false true skipped skipped success", False),
            ("failure false false skipped skipped skipped", False),
            ("success true true skipped success success", False),
            ("success true true success cancelled success", False),
            ("success true true success success failure", False),
            ("success true true success success skipped", False),
            ("success true false success failure skipped", False),
        ):
            with self.subTest(statuses=statuses):
                env = dict(zip(keys, statuses.split(), strict=True))
                result = subprocess.run(["bash", "-ec", command], env=env)
                self.assertEqual(result.returncode == 0, success)

    def test_only_known_documentation_skips_compilation(self):
        self.git("init", "-q")
        initial = self.commit([])
        docs = self.commit(["README.md", "docs/vpnctl/build.md", "release/v1-vpnctl.2.md"])
        self.assertEqual(self.scope(initial), ["code=false", "android=false"])
        tests = self.commit(["transport/wireguard/example_test.go"])
        self.assertEqual(self.scope(docs), ["code=true", "android=false"])
        sources = self.commit(["common/example.go", "docs/vpnctl/another.md"])
        self.assertEqual(self.scope(tests), ["code=true", "android=true"])
        self.git("mv", "common/example.go", "docs/vpnctl/moved.md")
        self.commit([])
        for base in (sources, "", "0" * 40, "unknown"):
            self.assertEqual(self.scope(base), ["code=true", "android=true"])
        for path in ("go.work", "common/data.dat", "third_party/source.S", ".github/workflows/android.yml"):
            base = self.git("rev-parse", "HEAD")
            self.commit([path])
            self.assertEqual(self.scope(base), ["code=true", "android=true"], path)

    def test_release_includes_only_complete_libraries_and_archives(self):
        version = "1.14.11-vpnctl.2"
        inputs = self.root / "artifacts"
        expected = set()
        for platform in ("linux-amd64", "linux-arm64", "linux-armv7", "windows-amd64", "windows-arm64", "darwin-universal"):
            directory = inputs / platform
            directory.mkdir(parents=True)
            for extension in ("zip", "tar.gz"):
                if platform.startswith("windows") and extension != "zip":
                    continue
                if platform.startswith("linux") and extension != "tar.gz":
                    continue
                name = f"sing-box-{version}-{platform}.{extension}"
                (directory / name).write_text(name)
                expected.add(name)
        for profile in ("android-aar", "android-part-arm"):
            (inputs / profile).mkdir()
            for library in ("libbox", "libbox-legacy"):
                (inputs / profile / f"{library}.aar").write_text(profile)
                expected.update((f"{library}.aar", f"{library}-{version}.aar"))

        command = ["bash", ROOT / "release/stage_assets.sh", version]
        subprocess.run(command, cwd=self.root, check=True, capture_output=True)
        out = self.root / "release-assets"
        self.assertEqual({p.name for p in out.iterdir()}, expected | {f"{f}.sha256" for f in expected} | {"SHA256SUMS"})
        for file in out.glob("*.aar"):
            self.assertEqual(file.read_text(), "android-aar")
        subprocess.run(["sha256sum", "-c", "SHA256SUMS"], cwd=out, check=True, capture_output=True)
        self.assertEqual(len((out / "SHA256SUMS").read_text().splitlines()), 11)
        out.rename(self.root / "previous")
        (inputs / "android-aar/libbox-legacy.aar").unlink()
        self.assertNotEqual(subprocess.run(command, cwd=self.root, capture_output=True).returncode, 0)
        self.assertFalse((out / "SHA256SUMS").exists())


class BuildProfileTests(unittest.TestCase):
    ARCHES = {"arm64-v8a": "arm64", "armeabi-v7a": "arm", "x86": "386", "x86_64": "amd64"}
    ABIS = tuple(ARCHES)
    SUBSCRIPTION_TAGS = (
        "with_turnrelay", "with_trusttunnel", "with_mieru", "with_awg", "with_xhttp",
        "with_gvisor", "with_quic", "with_wireguard", "with_utls", "with_clash_api",
        "with_v2ray_api", "with_usbip", "with_openvpn", "with_openconnect", "with_tailscale", "http2legacy",
        "badlinkname", "tfogo_checklinkname0", "ts_omit_logtail", "ts_omit_ssh", "ts_omit_drive",
        "ts_omit_taildrop", "ts_omit_webclient", "ts_omit_doctor", "ts_omit_capture", "ts_omit_kube",
        "ts_omit_aws", "ts_omit_synology", "ts_omit_bird",
    )
    EXPERIMENTAL_TAGS = ("with_soar", "with_connectudp")
    FULL_TAGS = SUBSCRIPTION_TAGS + EXPERIMENTAL_TAGS
    TURN_TAGS = SUBSCRIPTION_TAGS + ("with_turn",)

    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.directory = Path(directory.name)
        fake_go = self.directory / "go"
        fake_go.write_text('#!/bin/bash\nset -eu\n[[ $# == 3 && $1 == version && $2 == -m ]]\ncat "$3"\n')
        fake_go.chmod(0o755)

    def aar(self, name, tags, abis=ABIS, build_info="", extra_entry=None, wrong_abi=None):
        path = self.directory / name
        with ZipFile(path, "w") as archive:
            for abi in abis:
                arch = "386" if abi == wrong_abi else self.ARCHES[abi]
                info = f"\tbuild\tGOOS=android\n\tbuild\tGOARCH={arch}\n"
                archive.writestr(f"jni/{abi}/libbox.so", info + f"\tbuild\t-tags={','.join(tags)}\n{build_info}")
            if extra_entry:
                archive.writestr(extra_entry, b"")
        return path

    def verify(self, *args, error=None, profile="android"):
        env = {**os.environ, "PATH": f"{self.directory}{os.pathsep}{os.environ['PATH']}"}
        result = subprocess.run(
            ["bash", ROOT / f"release/check_{profile}_profile.sh", *args],
            capture_output=True, text=True, env=env,
        )
        if error is None:
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(error, result.stderr)

    def test_cli_profiles_match_the_whole_tag_list(self):
        def binary(tags, deps="\tdep\tgithub.com/getlantern/soar\tv0.2.6\n"):
            path = self.directory / "sing-box"
            path.write_text(f"\tbuild\t-tags={','.join(tags)}\n{deps}")
            return path

        for flags, tags in (((), CLI_TAGS), (("--turn",), CLI_TAGS + ("with_turn",))):
            with self.subTest(flags=flags):
                self.verify(*flags, binary(tags), profile="cli")
                for bad in (tags[:-1], tags + ("with_turn",), tags + ("with_tailscale",)):
                    self.verify(*flags, binary(bad), profile="cli", error="unexpected build tags")
                for deps in ("", "\tdep\tgithub.com/getlantern/soar\tv0.2.6\n\tdep\tcronet-go\tv1\n"):
                    self.verify(*flags, binary(tags, deps), profile="cli", error="unexpected dependencies")

    def test_turn_and_turnrelay_stay_distinct(self):
        aar = self.aar("libbox.aar", self.TURN_TAGS)
        self.verify("--turn", aar)
        self.verify("--subscription", aar, error="includes forbidden with_turn")
        self.verify("--turn", self.aar("libbox.aar", self.SUBSCRIPTION_TAGS), error="is missing with_turn")
        self.verify(self.aar("libbox.aar", self.FULL_TAGS + ("with_turn",)), error="includes forbidden with_turn")
        for tag in self.EXPERIMENTAL_TAGS:
            self.verify("--turn", self.aar("libbox.aar", self.TURN_TAGS + (tag,)), error=f"includes forbidden {tag}")

    def test_android_profile_rejects_extra_tags_and_mispackaged_abis(self):
        for tag in ("with_grpc", "with_quic"):
            self.verify(self.aar("libbox.aar", self.FULL_TAGS + (tag,)), error="unexpected build tags")
        self.verify(self.aar("libbox.aar", self.FULL_TAGS, wrong_abi="x86_64"), error="is not an Android amd64 library")
        with warnings.catch_warnings():
            warnings.filterwarnings("ignore", "Duplicate name:")
            duplicate = self.aar("libbox.aar", self.FULL_TAGS, extra_entry="jni/x86/libbox.so")
        self.verify(duplicate, error="contains duplicate libbox.so")

    def test_full_profile_requires_experimental_tags_and_all_abis(self):
        regular = self.aar("libbox.aar", self.FULL_TAGS)
        legacy = self.aar("libbox-legacy.aar", self.FULL_TAGS)
        self.verify(regular, legacy)
        for feature in self.EXPERIMENTAL_TAGS + ("http2legacy",):
            with self.subTest(feature=feature):
                tags = tuple(tag for tag in self.FULL_TAGS if tag != feature)
                legacy = self.aar("libbox-legacy.aar", tags)
                self.verify(regular, legacy, error=f"libbox-legacy.aar (arm64-v8a) is missing {feature}")
        legacy = self.aar("libbox-legacy.aar", self.FULL_TAGS, self.ABIS[:-1])
        self.verify(regular, legacy, error="libbox-legacy.aar (x86_64) is missing libbox.so")

    def test_subscription_arm64_requires_explicit_mode(self):
        regular = self.aar("libbox.aar", self.SUBSCRIPTION_TAGS, self.ABIS[:1])
        legacy = self.aar("libbox-legacy.aar", self.SUBSCRIPTION_TAGS, self.ABIS[:1])
        self.verify("--subscription", "--arm64-only", regular, legacy)
        self.verify("--arm64-only", regular, legacy, error="Usage:")
        self.verify("--subscription", regular, legacy, error="(armeabi-v7a) is missing libbox.so")
        regular = self.aar("libbox.aar", self.SUBSCRIPTION_TAGS)
        legacy = self.aar("libbox-legacy.aar", self.SUBSCRIPTION_TAGS)
        self.verify("--subscription", regular, legacy)
        self.verify(regular, legacy, error="is missing with_soar")

    def test_subscription_rejects_wrong_tags_and_missing_library(self):
        mode = ("--subscription", "--arm64-only")
        arm64 = self.ABIS[:1]
        regular = self.aar("libbox.aar", self.SUBSCRIPTION_TAGS, arm64)
        for feature in self.EXPERIMENTAL_TAGS:
            with self.subTest(feature=feature):
                legacy = self.aar("libbox-legacy.aar", self.SUBSCRIPTION_TAGS + (feature,), arm64)
                self.verify(*mode, regular, legacy, error=f"libbox-legacy.aar (arm64-v8a) includes forbidden {feature}")
        tags = tuple("with_awg-extra" if tag == "with_awg" else tag for tag in self.SUBSCRIPTION_TAGS)
        legacy = self.aar("libbox-legacy.aar", tags, arm64)
        self.verify(*mode, regular, legacy, error="libbox-legacy.aar (arm64-v8a) is missing with_awg")
        legacy = self.aar("libbox-legacy.aar", self.SUBSCRIPTION_TAGS, (), extra_entry="classes.jar")
        self.verify(*mode, regular, legacy, error="libbox-legacy.aar (arm64-v8a) is missing libbox.so")

    def test_android_profiles_reject_packaged_and_linked_cronet(self):
        for mode, tags in (((), self.FULL_TAGS), (("--subscription",), self.SUBSCRIPTION_TAGS), (("--turn",), self.TURN_TAGS)):
            with self.subTest(mode=mode):
                aar = self.aar("libbox.aar", tags, extra_entry="jni/arm64-v8a/libcronet.so")
                self.verify(*mode, aar, error="Cronet was packaged")
                aar = self.aar("libbox.aar", tags, build_info="\tdep\tgithub.com/sagernet/cronet-go\tv1.0.0\n")
                self.verify(*mode, aar, error="Cronet was linked")
                for feature in ("with_naive_outbound", "with_purego"):
                    aar = self.aar("libbox.aar", tags + (feature,))
                    self.verify(*mode, aar, error="Cronet was linked")


if __name__ == "__main__":
    unittest.main()
