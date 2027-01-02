import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from qualify_desktop import check_bundle, check_image, check_launch


class DesktopQualification(unittest.TestCase):
    def test_requires_linux_x64_appimage(self):
        with tempfile.TemporaryDirectory() as work:
            artifact = Path(work) / "image"
            artifact.write_bytes(b"\x7fELF\x02\x01\x01\x00AI\x02" + bytes(7) + b"\x3e\x00")
            check_image(artifact)
            artifact.write_bytes(b"\x1f\x8b")
            with self.assertRaises(ValueError):
                check_image(artifact)

    def test_requires_bundle_identity(self):
        with tempfile.TemporaryDirectory() as work:
            manifest = Path(work) / "resources/bundle/bundle.json"
            manifest.parent.mkdir(parents=True)
            dist = manifest.parent / "ui/dist"
            dist.mkdir(parents=True)
            entry = dist / "index.html"
            entry.write_bytes(b"fresh")
            asset = {"path": "ui/dist/index.html", "sha256": hashlib.sha256(b"fresh").hexdigest(), "size_bytes": 5}
            ui = {"type": "ui-bundle", "id": "ui", "dist_root": "ui/dist", "assets": [asset]}
            manifest.write_text(json.dumps({"app": {"scenario": "web-console", "version": "1.2.3"}, "services": [ui]}))
            self.assertEqual(check_bundle(Path(work)), "1.2.3")
            entry.write_bytes(b"stale")
            with self.assertRaisesRegex(ValueError, "digest"):
                check_bundle(Path(work))
            entry.write_bytes(b"fresh")
            (dist / "old.js").write_bytes(b"unused")
            with self.assertRaisesRegex(ValueError, "Unrecorded"):
                check_bundle(Path(work))
            manifest.write_text(json.dumps({"app": {"name": "Aquila", "version": "1.2.3"}}))
            with self.assertRaises(ValueError):
                check_bundle(Path(work))

    def test_rejects_incomplete_or_contradictory_smoke_results(self):
        valid = "SMOKE_TEST_READY=true\nSMOKE_TEST_RESULT=passed\nSMOKE_TEST_EXIT=clean"
        check_launch(valid)
        for invalid in ("SMOKE_TEST_RESULT=passed", valid + "\nSMOKE_TEST_ERROR runtime"):
            with self.assertRaises(ValueError):
                check_launch(invalid)
