import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from zipfile import ZipFile

from audio_checkpoint_archive import freeze
import test_audio_checkpoint


class Archive(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name)
        self.output = self.root / "selection.pyz"
        self.decision = self.root / "decision.json"
        self.contract = self.root / "contract.json"
        fixture = test_audio_checkpoint.Checkpoints()
        fixture.setUp()
        self.contract.write_text(json.dumps(fixture.contract))
        self.runs = []
        for name, (plan, rows) in (("old", fixture.old), ("new", fixture.new)):
            run = self.root / name
            run.mkdir()
            (run / "replay.json").write_text(json.dumps(plan))
            (run / "records.json").write_text(json.dumps(rows))
            (run / "audio_checkpoint.py").write_text("raise AssertionError")
            self.runs.append(run)

    def record(self, baseline=False):
        args = [sys.executable, Path(__file__).with_name("audio_checkpoint.py")]
        if baseline:
            args.append("--baseline")
        result = subprocess.run([*args, self.contract, *self.runs], capture_output=True)
        self.assertEqual(result.returncode, 3 if baseline else 0, result.stderr)
        self.decision.write_bytes(result.stdout)

    def test_portable_incumbent_selection(self):
        self.record()
        digest = freeze(self.output, self.decision, self.contract, self.runs)
        self.assertEqual(digest, hashlib.sha256(self.output.read_bytes()).hexdigest())
        with self.assertRaises(FileExistsError):
            freeze(self.output, self.decision, self.contract, self.runs)
        self.contract.unlink()
        self.runs[0].rename(self.root / "moved")
        result = subprocess.run([sys.executable, "-I", "-S", self.output],
                                cwd=self.root, capture_output=True, check=True)
        self.assertEqual(self.decision.read_bytes(), result.stdout)
        with ZipFile(self.output) as archive:
            self.assertEqual(archive.read("decision.json"), result.stdout)

    def test_rejection_and_stale_evidence(self):
        self.runs = self.runs[:1]
        self.record(baseline=True)
        freeze(self.output, self.decision, self.contract, self.runs, baseline=True)
        self.output.unlink()
        self.decision.write_bytes(self.decision.read_bytes() + b" ")
        with self.assertRaisesRegex(ValueError, "differs"):
            freeze(self.output, self.decision, self.contract, self.runs, baseline=True)
        self.assertFalse(self.output.exists())
