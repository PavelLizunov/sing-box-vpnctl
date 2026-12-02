"""Release safety regression checks; run with Python stdlib unittest."""
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[1]
WORKFLOW = ROOT / ".github/workflows/release.yml"


class ReleaseSecurityTests(unittest.TestCase):
    def test_action_pins(self):
        for action in re.findall(r"uses:\s+([^\s]+)", WORKFLOW.read_text()):
            self.assertRegex(action, r"^[^@]+@[0-9a-f]{40}$")

    def test_fork_workflows_pin_patched_go(self):
        for name in ("ci.yml", "verify.yml", "release.yml"):
            versions = re.findall(r"go-version:\s*['\"]?([\d.x]+)", (WORKFLOW.parent / name).read_text())
            self.assertTrue(versions, name)
            for version in versions:
                self.assertRegex(version, r"^\d+\.\d+\.\d+$", name)
                self.assertGreaterEqual(tuple(map(int, version.split("."))), (1, 26, 10), name)

    def test_no_clobber_or_forced_tag(self):
        text = WORKFLOW.read_text()
        self.assertNotIn("--clobber", text)
        self.assertNotRegex(text, r'git tag[^\n]* -f')

    def test_default_build_tags_include_transports_and_exclude_cronet(self):
        tags = re.search(r'^  DEFAULT_TAGS: "([^"]+)"$', WORKFLOW.read_text(), re.MULTILINE)
        self.assertIsNotNone(tags)
        profiles = {WORKFLOW.name: tags[1]}
        for path in (ROOT / "release").glob("DEFAULT_BUILD_TAGS*"):
            profiles[path.name] = path.read_text().strip()
        for name, tags in profiles.items():
            with self.subTest(profile=name):
                enabled = set(tags.split(","))
                self.assertTrue({"with_trusttunnel", "with_mieru", "with_soar", "with_connectudp"} <= enabled)
                self.assertTrue({"with_naive_outbound", "with_purego"}.isdisjoint(enabled))

    def test_exact_revision_and_native_attestation(self):
        text = WORKFLOW.read_text()
        self.assertIn("needs.resolve.outputs.sha", text)
        self.assertIn("actions/attest@", text)
        self.assertIn("attestations: write", text)
        self.assertIn("--verify-tag", text)


if __name__ == "__main__":
    unittest.main()
