"""Release safety regression checks; run with Python stdlib unittest."""
import os
from pathlib import Path
import re
import subprocess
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
        for workflow in (WORKFLOW, WORKFLOW.with_name("ci.yml"), WORKFLOW.with_name("verify.yml")):
            for action in re.findall(r"uses:\s+([^\s]+)", workflow.read_text()):
                self.assertRegex(action, r"^[^@]+@[0-9a-f]{40}$", workflow.name)

    def test_fork_workflows_pin_patched_go(self):
        for name in ("ci.yml", "verify.yml", "release.yml"):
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
