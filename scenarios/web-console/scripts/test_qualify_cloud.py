import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest

from qualify_cloud import validate_bundle


class BundleIdentity(unittest.TestCase):
    def write(self, path, apps):
        with tarfile.open(path, "w:gz") as archive:
            for app in apps:
                raw = json.dumps({"scenario": {"id": app}}).encode()
                info = tarfile.TarInfo(".vrooli/cloud/manifest.json")
                info.size = len(raw)
                archive.addfile(info, io.BytesIO(raw))

    def test_only_one_web_console_manifest_is_accepted(self):
        with tempfile.TemporaryDirectory() as work:
            artifact = Path(work) / "fixture"
            self.write(artifact, ["web-console"])
            validate_bundle(artifact)
            for apps in ([], ["other-app"], ["web-console", "web-console"]):
                self.write(artifact, apps)
                with self.subTest(apps=apps), self.assertRaises(ValueError):
                    validate_bundle(artifact)
