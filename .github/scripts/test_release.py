"""check which tags the release workflow accepts, in a throwaway repository."""

import os
import pathlib
import subprocess
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("release-check-tag.sh")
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


if __name__ == "__main__":
    unittest.main()
