import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch
from zipfile import ZipFile

import publication


MANUSCRIPT = Path(__file__).resolve().parent


def reviewed_limits(kind):
    manuscript = "manuscript/main.tex"
    rows = [
        ("Method attribution", [manuscript], "The manuscript credits the notation's source where it appears."),
        ("Novelty scope", [manuscript], "The contribution is limited to the displayed arithmetic result."),
    ]
    if kind != "manuscript":
        rows.extend([
            ("Central replay coverage", [manuscript, "evidence/replay.py"], "The checker asserts the displayed inequality."),
            ("Replay portability", ["evidence/replay.py"], "The replay needs Python and runs without external inputs."),
        ])
    return "Single value\n\nPublication assessment\n" + "\n".join(
        f"- {label} (supported) {json.dumps(paths)} — {detail}" for label, paths, detail in rows
    )


class PublicationAssessmentTest(unittest.TestCase):
    def test_owner_acceptance_alone_does_not_qualify_a_frozen_replay(self):
        kind = "exact_computation"
        evidence_kind = "PEER_REVIEW_EVIDENCE_KIND_EXACT_COMPUTATION"
        claim_id = "claim-example"
        claim = {"claim_id": claim_id}
        pins = {"draft_sha256": "a" * 64, "target_sha256": "b" * 64}
        result = {"claim": claim, "dispositions": [{"evidence_kind": evidence_kind, "verdict": publication.ACCEPTED}]}
        value = {**pins, "claim_id": claim_id, "verdict": publication.ACCEPTED, "evidence_kind": evidence_kind}
        record = {"review_id": "review-example", "current": True, "input": value}
        arguments = ([], MANUSCRIPT, claim_id, kind, pins, {"manuscript/main.tex", "evidence/replay.py"}, "evidence/replay.py")
        with patch.object(publication, "pages", return_value=(result, [record])):
            valid = reviewed_limits(kind)
            for unreviewed in (
                "Only an ordinary review.",
                valid.replace("evidence/replay.py", "evidence/invented.py"),
                valid.replace("manuscript/main.tex", "manuscript/../ignored.tex"),
                valid.replace('["evidence/replay.py"]', '["manuscript/main.tex"]'),
                valid.replace("Central replay coverage (supported)", "Central replay coverage (defect)"),
            ):
                with self.subTest(coverage=unreviewed):
                    value["coverage_limits"] = unreviewed
                    with self.assertRaisesRegex(ValueError, "complete publication assessment"):
                        publication.read_review(*arguments)
            value["coverage_limits"] = valid
            self.assertEqual(publication.read_review(*arguments), (claim, [record]))


class PublicationTest(unittest.TestCase):
    def setUp(self):
        self.tectonic = os.environ.get("MATH_RESEARCH_TECTONIC") or shutil.which("tectonic")
        if not self.tectonic:
            self.skipTest("Install Tectonic to run publication package tests.")
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.source = self.root / "paper/main.tex"
        self.source.parent.mkdir()
        self.source.write_text(r"""\documentclass[10pt,reqno]{amsart}
\usepackage[T1]{fontenc}
\usepackage{lmodern}
\newtheorem{theorem}{Theorem}
\begin{document}
\begin{theorem}\label{thm:example}
The integer one is nonzero.
\end{theorem}
We use the notation in \cite{example}.
\begin{thebibliography}{9}
\bibitem{example} https://example.org/number
\end{thebibliography}
\end{document}
""")
        self.replay = self.root / "replay.py"
        self.replay.write_text(f"#!{sys.executable}\nassert 1 != 0\nprint('integer check passed')\n")
        self.spec = {
            "format_version": 1, "venue": {"name": "Example venue", "url": "https://example.org/submit"},
            "citations": {"example": ["https://example.org/number"]}, "replay_inputs": [],
            "claims": [{
                "label": "thm:example", "claim_id": "claim-example", "evidence_kind": "exact_computation",
                "statement": "The integer one is nonzero.", "coverage": "The replay checks the single arithmetic value.",
                "citations": ["example"], "artifacts": ["evidence/replay.py"], "replay_id": "replay-example",
            }],
        }
        self.spec_path = self.root / "publication.json"
        self.spec_path.write_text(json.dumps(self.spec))
        self.output = self.root / "publication.zip"
        self.cli = self.root / "math-research"
        self.pins = self.root / "pins.json"
        self.review_input = self.root / "review-input"
        result = subprocess.run([sys.executable, str(MANUSCRIPT / "publication.py"), str(self.source), str(self.spec_path),
                                 "--replay", str(self.replay), "--review-input-dir", str(self.review_input)],
                                capture_output=True, text=True, check=True)
        self.pins.write_text(result.stdout)
        self.make_cli()

    def make_cli(self, disposition="PEER_REVIEW_VERDICT_ACCEPTED", stale=False):
        limits = {"PEER_REVIEW_EVIDENCE_KIND_" + kind.upper(): reviewed_limits(kind)
                  for kind in ("exact_computation", "manuscript")}
        self.cli.write_text(f"""#!{sys.executable}
import hashlib
import json
from pathlib import Path
import sys
pins = json.loads(Path({str(self.pins)!r}).read_bytes())
claim_id = "claim-example"
claim = {{"claim_id": claim_id, "input": {{"source_locator": "https://example.org/number",
                                         "source_version": "v1", "statement": "The integer one is nonzero."}}}}
if sys.argv[1:3] == ["claim", "get"]:
    replay = {{"replay_id": "replay-example", "input": {{
        "claim_id": claim_id, "kind": "RESEARCH_REPLAY_KIND_EXACT_COMPUTATION",
        "outcome": "RESEARCH_REPLAY_OUTCOME_PASSED", "checker": "Python integer assertion",
        "checker_version": "Python 3", "checker_sha256": "0" * 64,
        "checked_scope": "Single arithmetic value", "coverage_limits": "Single arithmetic value",
        "artifacts": [{{"sha256": hashlib.sha256(Path({str(self.replay)!r}).read_bytes()).hexdigest()}}],
    }}}}
    print(json.dumps({{"claim": claim, "replays": [replay]}}))
else:
    assert sys.argv[1:4] == ["claim", "peer-reviews", claim_id], sys.argv
    received = {{"target_sha256": sys.argv[5], "draft_sha256": sys.argv[7]}}
    if received != pins or {stale!r}:
        print(json.dumps({{"claim": claim}}))
    else:
        verdict = {disposition!r}
        kinds = ["PEER_REVIEW_EVIDENCE_KIND_EXACT_COMPUTATION", "PEER_REVIEW_EVIDENCE_KIND_MANUSCRIPT"]
        limits = {limits!r}
        records = [{{
            "review_id": "review-" + kind, "current": True,
            "input": {{**pins, "evidence_kind": kind, "verdict": verdict, "claim_id": claim_id,
                      "reviewer": "Independent fixture", "reviewed_scope": "Single value",
                      "coverage_limits": limits[kind], "replay_id": "replay-example"}},
        }} for kind in kinds]
        dispositions = [{{"evidence_kind": kind, "verdict": verdict}} for kind in kinds]
        print(json.dumps({{"claim": claim, "dispositions": dispositions, "reviews": records}}))
""")
        self.cli.chmod(0o755)

    def run_package(self):
        return subprocess.run([sys.executable, str(MANUSCRIPT / "package.py"), "example", str(self.source),
                               str(self.output), "--replay", str(self.replay), "--tectonic", str(self.tectonic),
                               "--math-research", str(self.cli), "--publication", str(self.spec_path)],
                              capture_output=True, text=True)

    def test_builds_verification_and_replays_from_archive(self):
        result = self.run_package()
        self.assertEqual(result.returncode, 0, result.stderr)
        with ZipFile(self.output) as archive:
            self.assertEqual(archive.read("manuscript/main.tex"), self.source.read_bytes())
            self.assertIn(b"Claim-level verification", archive.read("manuscript/verification.tex"))
            self.assertIn(b"[evidence/replay.py](evidence/replay.py)", archive.read("VERIFICATION.md"))
            self.assertIn(b"- [ ] Inspect the rendered PDF", archive.read("VENUE-CHECKLIST.md"))
            report = json.loads(archive.read("verification.json"))
            self.assertEqual(report["validation"]["rebuild"], "byte_identical")
            self.assertEqual(report["validation"]["proof_replay"], "passed")
            self.assertEqual(report["claims"][0]["artifacts"]["evidence/replay.py"],
                             hashlib.sha256(self.replay.read_bytes()).hexdigest())
            for name in ("draft", "target"):
                body = archive.read(f"review-input/{name}.txt")
                self.assertEqual(body, (self.review_input / f"{name}.txt").read_bytes())
                self.assertEqual(report["pins"][f"{name}_sha256"], hashlib.sha256(body).hexdigest())
            sources = json.loads((self.review_input / "package-sources.json").read_bytes())
            self.assertEqual(sources["manuscript/main.tex"].encode(), self.source.read_bytes())
            self.assertEqual(sources["evidence/replay.py"].encode(), self.replay.read_bytes())
            replay = json.loads(archive.read("replay-result.json"))
            self.assertEqual(replay["stdout"], "integer check passed\n")

    def test_source_change_invalidates_stale_reviews(self):
        self.source.write_text(self.source.read_text().replace("integer one", "integer two"))
        result = self.run_package()
        self.assertIn("no current accepted exact_computation review", result.stderr)
        self.assertFalse(self.output.exists())

    def test_current_changes_required_prevents_packaging(self):
        self.make_cli("PEER_REVIEW_VERDICT_CHANGES_REQUIRED")
        result = self.run_package()
        self.assertIn("no current accepted exact_computation review", result.stderr)
        self.assertFalse(self.output.exists())

    def test_missing_linked_artifact_prevents_packaging(self):
        self.spec["claims"][0]["artifacts"].append("evidence/missing.md")
        self.spec_path.write_text(json.dumps(self.spec))
        result = self.run_package()
        self.assertIn("archive artifact is missing: evidence/missing.md", result.stderr)
        self.assertFalse(self.output.exists())

    def test_unmapped_statement_prevents_packaging(self):
        self.source.write_text(self.source.read_text().replace(r"\end{document}", r"""
\begin{theorem}\label{thm:missing} Another statement.\end{theorem}
\end{document}"""))
        result = self.run_package()
        self.assertIn("claim statement coverage differs", result.stderr)
        self.assertIn("thm:missing", result.stderr)
        self.assertFalse(self.output.exists())

    def test_unused_citation_cannot_be_satisfied_by_generated_section(self):
        self.source.write_text(self.source.read_text().replace(r"\cite{example}", "a defined convention"))
        self.pins.write_text(subprocess.check_output([sys.executable, str(MANUSCRIPT / "publication.py"),
                                                     str(self.source), str(self.spec_path), "--replay", str(self.replay)]).decode())
        result = self.run_package()
        self.assertIn("compiled citation coverage differs", result.stderr)
        self.assertFalse(self.output.exists())

    def test_failed_fresh_replay_prevents_packaging(self):
        self.replay.write_text(f"#!{sys.executable}\nraise SystemExit('fresh failure')\n")
        self.pins.write_text(subprocess.check_output([sys.executable, str(MANUSCRIPT / "publication.py"),
                                                     str(self.source), str(self.spec_path), "--replay", str(self.replay)]).decode())
        result = self.run_package()
        self.assertIn("fresh failure", result.stderr)
        self.assertFalse(self.output.exists())


if __name__ == "__main__":
    unittest.main()
