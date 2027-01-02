"""Tests for install_tree.py. Run: python3 -I test_install_tree.py.

The live tree is a copy of the real research-coordination tree and the topics are the wave-1 models, so the sweep
at the end of an install is the real `certify --stale`.
"""

from __future__ import annotations

import hashlib
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import install_tree  # noqa: E402

ROOT = Path(__file__).resolve().parent.parent
DATA = Path(__file__).resolve().parent / "testdata" / "model"
NEXT = "scripts/research_model/next_move.py"
NEW = "scripts/research_model/zz_added.py"
OLD = "scripts/zz_retired.py"
README = "verification/README.md"
INCOME = "portfolio-income-modeling"


def sha(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


class Install(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.base = tempfile.TemporaryDirectory()
        keep = shutil.ignore_patterns("testdata", "__pycache__", "test_*.py", "*.tmp*")
        cls.pristine = Path(cls.base.name) / "pristine"
        for part in ("scripts", "verification", "references"):
            shutil.copytree(ROOT / part, cls.pristine / part, ignore=keep)
        (cls.pristine / OLD).write_text("# retired by this upgrade\n")

    @classmethod
    def tearDownClass(cls):
        cls.base.cleanup()

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        work = Path(self.tmp.name)
        self.live, self.staged, self.before = work / "live", work / "staged", work / "before" / "L4b"
        shutil.copytree(self.pristine, self.live)
        shutil.copytree(self.pristine, self.staged)
        (self.staged / OLD).unlink()
        (self.staged / NEXT).write_text((self.staged / NEXT).read_text().replace("is above its limit.", "is over its limit."))
        (self.staged / README).write_text((self.staged / README).read_text() + "\nUpgraded.\n")
        (self.staged / NEW).write_text('"""A new module."""\n')
        self.home = work / "home"
        (self.home / "cohorts").mkdir(parents=True)
        shutil.copytree(DATA, self.home / "topics")
        self.plan = work / "INSTALL.json"
        self.review = work / "SHADOW.json"
        self.write_review()
        self.write_plan([README, NEXT, NEW], remove=[OLD])
        self.original = {p: sha(self.live / p) for p in (README, NEXT, OLD)}

    def write_review(self, **changes):
        """The review `certify --shadow STAGED --keep DIR` leaves, written after the last change to STAGED."""
        self.review.write_text(json.dumps({"candidate": str(self.staged), "blocking": [], "regressed": [], **changes}))

    def write_plan(self, files, **extra):
        self.plan.write_text(json.dumps({"files": files, **extra}))

    def run_install(self, *extra):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = install_tree.main([str(self.staged), "--plan", str(self.plan), "--review", str(self.review), "--before", str(self.before),
                                      "--target", str(self.live), "--home", str(self.home), "--json", *extra])
        return code, out.getvalue(), err.getvalue()

    def assert_untouched(self):
        self.assertEqual({p: sha(self.live / p) for p in (README, NEXT, OLD)}, self.original)
        self.assertFalse((self.live / NEW).exists())
        self.assertFalse((self.live / install_tree.MARKER).exists())

    def test_install_backs_up_adds_first_replaces_in_order_removes_and_sweeps(self):
        code, out, err = self.run_install()
        self.assertEqual(code, 0, err)
        result = json.loads(out)
        self.assertEqual([(d["do"], d["path"]) for d in result["done"]],
                         [("add", NEW), ("replace", README), ("replace", NEXT), ("remove", OLD)])
        for rel in (README, NEXT, NEW):
            self.assertEqual(sha(self.live / rel), sha(self.staged / rel))
        self.assertFalse((self.live / OLD).exists())
        self.assertEqual(sha(self.before / NEXT), self.original[NEXT])
        self.assertEqual(sha(self.before / OLD), self.original[OLD])
        self.assertFalse((self.before / NEW).exists(), "a new file has nothing to back up")
        sums = (self.before / "SHA256SUMS").read_text().splitlines()
        self.assertEqual(sorted(sums), sorted(f"{self.original[p]}  {self.before / p}" for p in (README, NEXT, OLD)))
        self.assertFalse((self.live / install_tree.MARKER).exists())
        self.assertEqual(result["sweep_exit"], 0)
        self.assertIn("topics need recertifying", result["stale"])
        self.assertEqual([p.name for p in (self.live / "scripts" / "research_model").glob(".*") if p.name.startswith(".")], [])

    def test_a_reader_during_the_swap_is_told_unverified_not_refused(self):
        seen = []
        real_put = install_tree.put

        def put(source, dest):
            if not seen:  # the first file is down, the rest are not: the tree is mixed
                out = Path(self.tmp.name) / "trial"
                proc = subprocess.run([sys.executable, "-I", "-B", str(self.live / "scripts" / "model.py"), "status", "--home",
                                       str(self.home), "--topic", INCOME, "--out", str(out), "--json"],
                                      capture_output=True, text=True, env={**os.environ, "VROOLI_LEAN": str(out / "no-lean")})
                seen.append((proc.returncode, json.loads((out / INCOME / "STATUS.json").read_text())["certificate"]))
            real_put(source, dest)

        with mock.patch.object(install_tree, "put", put):
            code, _, err = self.run_install()
        self.assertEqual(code, 0, err)
        self.assertEqual((seen[0][0], seen[0][1]["status"], seen[0][1]["reason"]), (0, "unverified", "an upgrade is installing"))

    def test_a_failure_part_way_puts_everything_back(self):
        real_put, calls = install_tree.put, []

        def put(source, dest):
            calls.append(dest.name)
            if len(calls) == 3:  # the new file and README are down; NEXT fails
                raise OSError("disk full")
            real_put(source, dest)

        with mock.patch.object(install_tree, "put", put):
            code, _, err = self.run_install()
        self.assertEqual(code, 1)
        self.assertIn("restored", err)
        self.assert_untouched()

    def test_a_plan_that_cannot_be_followed_touches_nothing(self):
        for files, remove, why in (([README, "scripts/not_staged.py"], [], "not in the staged tree"),
                                   (["../outside.py"], [], "not a path inside the tree"),
                                   ([README, README], [], "listed twice"),
                                   ([README], ["scripts/no_such.py"], "cannot remove")):
            self.write_plan(files, remove=remove)
            code, _, err = self.run_install()
            self.assertEqual(code, 2, files)
            self.assertIn(why, err)
            self.assertFalse(self.before.exists())
            self.assertEqual(sha(self.live / README), self.original[README])

    def test_a_review_that_blocks_or_does_not_cover_this_tree_installs_nothing(self):
        self.write_review(blocking=["math-research", "tool-sites"], regressed=["math-research"])
        code, _, err = self.run_install()
        self.assertEqual(code, 2)
        self.assertIn("cannot certify math-research, tool-sites", err)
        self.assert_untouched()
        self.write_review(candidate=str(self.live))
        self.assertIn("not " + str(self.staged), self.run_install()[2])
        self.write_review()
        later = time.time() + 5  # an edit to the staged tree after the review voids it
        os.utime(self.staged / NEXT, (later, later))
        code, _, err = self.run_install()
        self.assertEqual(code, 2)
        self.assertIn("changed after the review", err)
        self.assert_untouched()

    def test_an_install_without_a_review_is_not_a_route(self):
        with redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as exit_:
            install_tree.main([str(self.staged), "--plan", str(self.plan), "--before", str(self.before), "--target", str(self.live)])
        self.assertEqual(exit_.exception.code, 2)
        self.assert_untouched()

    def test_a_dry_run_changes_nothing_and_says_what_it_would_do(self):
        code, out, _ = self.run_install("--dry-run")
        self.assertEqual(code, 0)
        self.assertEqual(json.loads(out)["plan"], {"add": [NEW], "replace": [README, NEXT], "remove": [OLD], "unchanged": []})
        self.assert_untouched()
        self.assertFalse(self.before.exists())

    def test_installing_twice_is_a_no_op_the_second_time(self):
        self.assertEqual(self.run_install()[0], 0)
        self.write_plan([README, NEXT, NEW])
        code, out, _ = self.run_install()
        self.assertEqual(code, 0)
        self.assertEqual(json.loads(out)["plan"]["unchanged"], [README, NEXT, NEW])

    def test_a_fresh_marker_means_another_install_is_running(self):
        (self.live / install_tree.MARKER).write_text("{}")
        code, _, err = self.run_install()
        self.assertEqual(code, 2)
        self.assertIn("another install is in progress", err)
        old = time.time() - 3600
        os.utime(self.live / install_tree.MARKER, (old, old))
        self.assertEqual(self.run_install()[0], 0)

    def test_the_marker_file_name_is_the_one_certificates_watch(self):
        from research_model import certificate
        self.assertEqual(certificate.INSTALLING.name, install_tree.MARKER)


if __name__ == "__main__":
    unittest.main()
