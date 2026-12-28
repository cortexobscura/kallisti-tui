"""check which tags the release workflow accepts and how it publishes, offline."""

import hashlib
import os
import pathlib
import subprocess
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("release-check-tag.sh")
PUBLISH = SCRIPT.with_name("release-publish.sh")
ENV = {
    "PATH": os.environ["PATH"],
    "GIT_CONFIG_GLOBAL": os.devnull,
    "GIT_CONFIG_NOSYSTEM": "1",
    **{f"GIT_{role}_{key}": "test@example.org" for role in ("AUTHOR", "COMMITTER") for key in ("NAME", "EMAIL")},
}


class CheckTag(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.repo = temp.name
        self.git("init", "-q", "-b", "main")
        self.git("commit", "-q", "--allow-empty", "-m", "first")
        self.git("commit", "-q", "--allow-empty", "-m", "second")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")
        self.git("switch", "-q", "-c", "other")
        self.git("commit", "-q", "--allow-empty", "-m", "not merged")

    def git(self, *args):
        subprocess.run(["git", *args], cwd=self.repo, env=ENV, check=True)

    def check(self, tag):
        return subprocess.run(["sh", SCRIPT, tag], cwd=self.repo, env=ENV, capture_output=True, text=True)

    def test_accepts_commits_on_main(self):
        self.git("tag", "v0.1.0-rc.1", "main~1")
        self.git("tag", "-a", "-m", "annotated", "v0.1.0", "main")
        for tag in ("v0.1.0-rc.1", "v0.1.0"):
            result = self.check(tag)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_refuses_commits_outside_main(self):
        self.git("tag", "v0.1.0", "other")
        self.git("tag", "-a", "-m", "annotated", "v0.2.0", "other")
        for tag in ("v0.1.0", "v0.2.0"):
            result = self.check(tag)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("not on main", result.stderr)

    def test_refuses_malformed_or_missing_tags(self):
        for tag in ("v1", "v0.1.0-rc1", "v0.1.0-beta.1", "v01.0.0", "v0.1.0-rc.1+x"):
            self.git("tag", tag, "main")
            result = self.check(tag)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("is not vX.Y.Z", result.stderr)
        self.assertNotEqual(self.check("v9.9.9").returncode, 0)


class Publish(unittest.TestCase):
    """run the publish script against a stand-in for gh that knows one tag."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = pathlib.Path(temp.name)
        self.dir = self.root / "release"
        self.dir.mkdir()
        (self.dir / "a.tar.gz").write_bytes(b"archive")
        digest = hashlib.sha256(b"archive").hexdigest()
        (self.dir / "SHA256SUMS").write_text(f"{digest}  a.tar.gz\n")
        gh = self.root / "gh"
        gh.write_text(
            """#!/bin/sh
case "$1 $2" in
"api repos/o/r/commits/refs/tags/$KNOWN") echo good ;;
"release create") echo "$@" >"$CREATED" ;;
*) echo "HTTP 422" >&2; exit 1 ;;
esac
"""
        )
        gh.chmod(0o755)
        self.created = self.root / "created"

    def publish(self, tag, commit, *options, known=None):
        env = {
            "PATH": f"{self.root}:{os.environ['PATH']}",
            "GH_REPO": "o/r",
            "KNOWN": known or tag,
            "CREATED": str(self.created),
        }
        command = ["sh", PUBLISH, "release", tag, commit, *options]
        return subprocess.run(command, cwd=self.root, env=env, capture_output=True, text=True)

    def test_publishes_and_marks_candidates(self):
        base = "release create {0} release/SHA256SUMS release/a.tar.gz --verify-tag --title {0} --generate-notes"
        for tag, flags in (("v0.1.0", ""), ("v0.1.0-rc.1", " --prerelease --latest=false")):
            result = self.publish(tag, "good")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(self.created.read_text().strip(), base.format(tag) + flags)

    def test_dry_run_creates_nothing(self):
        result = self.publish("v0.1.0", "good", "--dry-run")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("would run: gh release create v0.1.0 ", result.stdout)
        self.assertFalse(self.created.exists())

    def test_refuses_what_was_not_tested(self):
        self.assertIn("points to good", self.publish("v0.1.0", "other").stderr)
        self.assertNotEqual(self.publish("v0.1.0", "good", known="v0.2.0").returncode, 0)
        self.assertNotEqual(self.publish("v0.1.0", "good", "--dryrun").returncode, 0)
        (self.dir / "a.tar.gz").write_bytes(b"changed")
        self.assertNotEqual(self.publish("v0.1.0", "good").returncode, 0)
        self.assertFalse(self.created.exists())


if __name__ == "__main__":
    unittest.main()
