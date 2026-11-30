import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest


MANUSCRIPT_DIR = Path(__file__).resolve().parent
TECTONIC = os.environ.get("MATH_RESEARCH_TECTONIC", "tectonic")


def run_build(source, output, tectonic=TECTONIC):
    return subprocess.run(
        [
            sys.executable, str(MANUSCRIPT_DIR / "build.py"),
            "--tectonic", str(tectonic), str(source), str(output),
        ],
        capture_output=True,
        text=True,
    )


class ManuscriptBuildTest(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)

    def require_tectonic(self):
        if shutil.which(TECTONIC) is None:
            self.skipTest("Install Tectonic to run the manuscript build tests.")

    def test_reproducible_pdf_with_relative_input(self):
        self.require_tectonic()
        template = (MANUSCRIPT_DIR / "template.tex").read_text()
        digest = None
        for project_name in ("first project", "second project"):
            project = self.root / project_name
            project.mkdir()
            source = project / "main.tex"
            source.write_text(template.replace(
                r"\end{document}", "\\input{details}\n\\end{document}",
            ))
            (project / "details.tex").write_text("The inequality also holds when $x=0$.\n")
            output = self.root / "review PDFs" / f"{project_name}.pdf"

            result = run_build(source, output)

            self.assertEqual(result.returncode, 0, result.stderr)
            data = output.read_bytes()
            self.assertTrue(data.startswith(b"%PDF-"))
            actual = hashlib.sha256(data).hexdigest()
            self.assertEqual(result.stdout.strip(), f"{actual}  {output}")
            if digest is not None:
                self.assertEqual(actual, digest)
            digest = actual
            self.assertEqual(
                sorted(path.name for path in project.iterdir()), ["details.tex", "main.tex"],
            )

    def test_unresolved_references_preserve_previous_pdf(self):
        self.require_tectonic()
        template = (MANUSCRIPT_DIR / "template.tex").read_text()
        source = self.root / "main.tex"
        template = template.replace(r"\ref{thm:mean}", r"\ref{thm:missing}")
        source.write_text(template.replace(
            r"\end{document}", "\\cite{missing-entry}\n\\end{document}",
        ))
        output = self.root / "paper.pdf"
        output.write_bytes(b"previous build")

        result = run_build(source, output)

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Reference `thm:missing'", result.stderr)
        self.assertIn("Citation `missing-entry'", result.stderr)
        self.assertEqual(output.read_bytes(), b"previous build")
        self.assertEqual(
            sorted(path.name for path in self.root.iterdir()), ["main.tex", "paper.pdf"],
        )

    def test_missing_engine_has_actionable_diagnostic(self):
        source = MANUSCRIPT_DIR / "template.tex"
        output = self.root / "paper.pdf"

        result = run_build(source, output, tectonic=self.root / "missing-tectonic")

        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Tectonic was not found", result.stderr)
        self.assertFalse(output.exists())


if __name__ == "__main__":
    unittest.main()
