import hashlib
from importlib.util import find_spec
from io import BytesIO
import json
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest
from zipfile import ZipFile


SCRIPT = Path(__file__).with_name("package.py")


class ManuscriptPackageTest(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        project = self.root / "project"
        project.mkdir()
        (project / "bib").mkdir()
        self.source = project / "main.tex"
        self.source.write_text("Manuscript source\n")
        (project / "bib" / "sources.bib").write_text("Bibliography\n")
        (project / ".editor-backup").write_text("Do not package this file.\n")
        self.evidence = self.root / "review.md"
        self.evidence.write_text("Supporting review.\n")
        self.output = self.root / "papers" / "result.zip"

        receipt = {
            "format_version": 1,
            "problem_id": "problem",
            "statement_review": {"reviewer": "test"},
            "receipt": {"receipt_id": "receipt", "problem_id": "problem", "verdict": "verified"},
        }
        self.proof_bundle = self.root / "fixture.zip"
        with ZipFile(self.proof_bundle, "w") as archive:
            archive.writestr("manifest.json", json.dumps(receipt))
            archive.writestr("Statement.md", "Published theorem.\n")
            archive.writestr("Target.lean", "def Goal := True\n")
            archive.writestr("Proof.lean", "by trivial\n")
            archive.writestr("replay.sh", "#!/bin/sh\nexit 0\n")

        self.cli = self.executable("math-research", f"""
import hashlib
import json
from pathlib import Path
import sys

assert sys.argv[1:9] == ["--instance", "shadow", "--api-base", "http://localhost:1",
                         "proof", "export", "problem", "receipt"]
assert sys.argv[9] == "--output" and sys.argv[11] == "--json"
data = Path({str(self.proof_bundle)!r}).read_bytes()
Path(sys.argv[10]).write_bytes(data)
print(json.dumps({{"sha256": hashlib.sha256(data).hexdigest()}}))
""")
        self.tectonic = self.executable("tectonic", f"""
from pathlib import Path
import sys

if sys.argv[1:] == ["--version"]:
    print("tectonic 0.15.0Tectonic 0.15.0")
    sys.exit(0)

assert Path.cwd() != Path({str(project)!r})
assert Path("main.tex").read_text() == "Manuscript source\\n"
assert Path("bib/sources.bib").read_text() == "Bibliography\\n"
assert "--only-cached" in sys.argv
outdir = Path(sys.argv[sys.argv.index("--outdir") + 1])
(outdir / "main.log").write_text("")
(outdir / "main.pdf").write_bytes(b"%PDF-fixture")
""")

    def executable(self, name, script):
        path = self.root / name
        path.write_text(f"#!{sys.executable}\n{script}")
        path.chmod(0o755)
        return path

    def run_package(self, output=None, cli=None):
        return subprocess.run([
            sys.executable, str(SCRIPT), "problem", "--instance", "shadow", "receipt", str(self.source),
            str(output or self.output), "--tectonic", str(self.tectonic), "--math-research", str(cli or self.cli),
            "--api-base", "http://localhost:1", "--evidence", str(self.evidence),
        ], capture_output=True, text=True)

    def run_local_package(self, replay, output=None, *options):
        return subprocess.run([
            sys.executable, str(SCRIPT), "problem", str(self.source), str(output or self.output),
            "--tectonic", str(self.tectonic), "--replay", str(replay), "--evidence", str(self.evidence),
            *options,
        ], capture_output=True, text=True)

    def test_package_contains_reproducible_manuscript_and_exact_receipt(self):
        result = self.run_package()
        self.assertEqual(result.returncode, 0, result.stderr)
        metadata = json.loads(result.stdout)
        self.assertEqual(metadata["output"], str(self.output))
        self.assertEqual(metadata["sha256"], hashlib.sha256(self.output.read_bytes()).hexdigest())

        with ZipFile(self.output) as archive:
            self.assertEqual(archive.read("manuscript/bib/sources.bib"), b"Bibliography\n")
            self.assertEqual(archive.read("manuscript/main.tex"), self.source.read_bytes())
            self.assertEqual(archive.read("manuscript.pdf"), b"%PDF-fixture")
            self.assertEqual(archive.read("proof/receipt.zip"), self.proof_bundle.read_bytes())
            self.assertEqual(archive.read("proof/Proof.lean"), b"by trivial\n")
            self.assertEqual(archive.read("evidence/review.md"), self.evidence.read_bytes())
            self.assertNotIn("manuscript/.editor-backup", archive.namelist())
            instructions = archive.read("README.md").decode()
            self.assertIn("math-research proof replay-export --bundle proof/receipt.zip", instructions)
            self.assertIn("Use Python 3 and Tectonic 0.15.0 with", instructions)
            self.assertIn(metadata["proof_sha256"], instructions)
            self.assertIn(metadata["pdf_sha256"], instructions)
            checksums = dict(line.split("  ", 1)[::-1] for line in archive.read("SHA256SUMS").decode().splitlines())
            self.assertEqual(set(checksums), set(archive.namelist()) - {"SHA256SUMS"})
            for name, digest in checksums.items():
                self.assertEqual(digest, hashlib.sha256(archive.read(name)).hexdigest())

        second_output = self.output.with_name("again.zip")
        second = self.run_package(second_output)
        self.assertEqual(second.returncode, 0, second.stderr)
        self.assertEqual(self.output.read_bytes(), second_output.read_bytes())

    def test_export_refusal_leaves_no_zip(self):
        refused = self.executable("refused", 'raise SystemExit("statement review is required")\n')
        result = self.run_package(cli=refused)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("statement review is required", result.stderr)
        self.assertFalse(self.output.exists())

    def test_existing_archive_is_preserved(self):
        self.output.parent.mkdir()
        self.output.write_bytes(b"previous archive")
        result = self.run_package()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("output already exists", result.stderr)
        self.assertEqual(self.output.read_bytes(), b"previous archive")

    def test_receipt_digest_mismatch_leaves_no_zip(self):
        script = self.cli.read_text().replace("hashlib.sha256(data).hexdigest()", '"0" * 64')
        self.cli.write_text(script)
        result = self.run_package()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("differs from the CLI export digest", result.stderr)
        self.assertFalse(self.output.exists())

    def test_local_package_replays_sibling_evidence_and_rebuilds_identically(self):
        script = self.root / "local replay.py"
        script.write_text(f"#!{sys.executable}\nfrom pathlib import Path\n"
                          "assert Path('review.md').read_text() == 'Supporting review.\\n'\n")
        result = self.run_local_package(script)
        self.assertEqual(result.returncode, 0, result.stderr)
        metadata = json.loads(result.stdout)
        self.assertEqual(set(metadata), {"output", "sha256", "pdf_sha256"})
        self.assertEqual(metadata["sha256"], hashlib.sha256(self.output.read_bytes()).hexdigest())

        extracted = self.root / "extracted"
        with ZipFile(self.output) as archive:
            self.assertFalse(any(name.startswith("proof/") for name in archive.namelist()))
            self.assertEqual(archive.read("manuscript.pdf"), b"%PDF-fixture")
            self.assertEqual(archive.read("evidence/review.md"), self.evidence.read_bytes())
            replay_entry = archive.getinfo("evidence/local replay.py")
            self.assertEqual(replay_entry.external_attr >> 16, 0o100755)
            instructions = archive.read("README.md").decode()
            self.assertIn("cd evidence && './local replay.py'", instructions)
            self.assertIn(f"{hashlib.sha256(script.read_bytes()).hexdigest()}  {replay_entry.filename}\n",
                          archive.read("SHA256SUMS").decode())
            archive.extractall(extracted)

        (extracted / replay_entry.filename).chmod(replay_entry.external_attr >> 16)
        replay = subprocess.run(["sh", "-c", "cd evidence && './local replay.py'"], cwd=extracted)
        self.assertEqual(replay.returncode, 0)
        second_output = self.output.with_name("local-again.zip")
        second = self.run_local_package(script, second_output)
        self.assertEqual(second.returncode, 0, second.stderr)
        self.assertEqual(self.output.read_bytes(), second_output.read_bytes())

    def test_local_replay_conflicts_leave_no_zip(self):
        script = self.executable("replay", "pass\n")
        result = self.run_local_package(script, None, "--evidence", str(script))
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("duplicate evidence filename", result.stderr)
        self.assertFalse(self.output.exists())

        result = self.run_local_package(script, None, "--instance", "shadow")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("require a verified receipt ID", result.stderr)
        self.assertFalse(self.output.exists())

    def test_local_replay_without_shebang_leaves_no_zip(self):
        script = self.root / "replay.py"
        script.write_text("pass\n")
        result = self.run_local_package(script)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("must start with an interpreter shebang", result.stderr)
        self.assertFalse(self.output.exists())

    def test_pdf_alone_supplies_the_exact_replay_archive(self):
        if not find_spec("pypdf") or not shutil.which("pdfdetach"):
            self.skipTest("Install pypdf and pdfdetach to test real PDF attachments.")
        from pypdf import PdfWriter

        rendered = self.root / "rendered.pdf"
        writer = PdfWriter()
        writer.add_blank_page(width=612, height=792)
        writer.write(rendered)
        self.tectonic.write_text(self.tectonic.read_text().replace(
            'b"%PDF-fixture"', f'Path({str(rendered)!r}).read_bytes()',
        ))
        script = self.executable("replay.py", "from pathlib import Path\nassert Path('review.md').is_file()\n")
        result = self.run_local_package(script, None, "--embed-replay")
        self.assertEqual(result.returncode, 0, result.stderr)

        receipt = json.loads(result.stdout)["pdf_attachment"]
        standalone = self.root / "standalone.pdf"
        with ZipFile(self.output) as archive:
            standalone.write_bytes(archive.read("manuscript.pdf"))
            attachment = archive.read(receipt["name"])
            self.assertIn("--attachment replay-evidence.zip", archive.read("README.md").decode())
        extracted = self.root / "detached.zip"
        subprocess.run(["pdfdetach", "-save", "1", "-o", str(extracted), str(standalone)], check=True)
        self.assertEqual(extracted.read_bytes(), attachment)
        self.assertEqual(receipt["sha256"], hashlib.sha256(attachment).hexdigest())
        with ZipFile(BytesIO(attachment)) as replay:
            self.assertEqual(replay.read("evidence/replay.py"), script.read_bytes())
            self.assertEqual(replay.read("evidence/review.md"), self.evidence.read_bytes())
            self.assertIn(f"{hashlib.sha256(script.read_bytes()).hexdigest()}  evidence/replay.py",
                          replay.read("SHA256SUMS").decode())
            replay.extractall(self.root / "replay")
        subprocess.run([sys.executable, "-I", "-B", "replay.py"], cwd=self.root / "replay/evidence", check=True)

        second = self.output.with_name("embedded-again.zip")
        repeated = self.run_local_package(script, second, "--embed-replay")
        self.assertEqual(repeated.returncode, 0, repeated.stderr)
        self.assertEqual(self.output.read_bytes(), second.read_bytes())

    def test_embed_failure_leaves_no_package(self):
        if not find_spec("pypdf"):
            self.skipTest("Install pypdf to test attachment failure.")
        script = self.executable("replay.py", "pass\n")
        result = self.run_local_package(script, None, "--embed-replay")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Could not embed and verify the PDF attachment", result.stderr)
        self.assertFalse(self.output.exists())


if __name__ == "__main__":
    unittest.main()
