"""BK-35 contract fixture for versioned engine/font provenance."""
from __future__ import annotations

import json
import os
from pathlib import Path
import unittest

from book_studio.editions import FileEditionRepository


STORE = Path(os.environ.get(
    "BOOK_STUDIO_EDITION_STORE",
    Path.home() / ".vrooli/data/vrooli/book-studio/editions",
)).expanduser()
EDITIONS = (
    ("BK1", "1eb2c17eb3b0677da88235a5e7dbadc68fd8eae881348133a8053454cd3ee78c"),
    ("A Season We Can Hold", "082582ac341f005a3567670ddca734af38cab0bd274adb3a7ef3c22e5ed65db0"),
    ("Five Minutes of Noticing", "f2355bb45b87b8f530420a476e973fce5b4806e6c5a071eae83ac655458a2efb"),
)


class VersionBumpRequired(AssertionError):
    pass


def require_version_bump(previous: dict, rebuilt: dict) -> None:
    """Reject changed renderer/font inputs that reuse an edition version."""
    changed = previous["fingerprints"] != rebuilt["fingerprints"]
    if changed and previous["package_version"] == rebuilt["package_version"]:
        raise VersionBumpRequired(
            "engine or font fingerprint changed without a package_version bump"
        )


def provenance_gaps(manifest: dict) -> list[str]:
    """Return missing data required to bind renderer and fonts to an edition."""
    record = manifest.get("reproducibility_proof")
    if not isinstance(record, dict):
        return ["reproducibility_proof"]
    gaps = []
    version = manifest.get("package_version")
    if not version or record.get("package_version") != version:
        gaps.append("reproducibility_proof.package_version")
    engine = record.get("engine")
    if not isinstance(engine, dict) or not engine.get("version") or not engine.get("sha256"):
        gaps.append("reproducibility_proof.engine.version+sha256")
    fonts = record.get("fonts")
    if not isinstance(fonts, list) or not fonts or any(
        not isinstance(font, dict) or not font.get("id") or not font.get("sha256")
        for font in fonts
    ):
        gaps.append("reproducibility_proof.fonts[id+sha256]")
    return gaps


class ReproducibilityContractTests(unittest.TestCase):
    def test_same_edition_version_rejects_engine_or_font_fingerprint_changes(self):
        baseline = {
            "package_version": "0.1.0",
            "fingerprints": {"engine": "engine-a", "fonts": {"body": "font-a"}},
        }
        for fingerprints in (
            {"engine": "engine-b", "fonts": {"body": "font-a"}},
            {"engine": "engine-a", "fonts": {"body": "font-b"}},
        ):
            with self.subTest(fingerprints=fingerprints):
                with self.assertRaisesRegex(VersionBumpRequired, "without a package_version bump"):
                    require_version_bump(baseline, {**baseline, "fingerprints": fingerprints})

    def test_version_bump_allows_a_new_engine_or_font_fingerprint(self):
        baseline = {
            "package_version": "0.1.0",
            "fingerprints": {"engine": "engine-a", "fonts": {"body": "font-a"}},
        }
        rebuilt = {
            "package_version": "0.1.1",
            "fingerprints": {"engine": "engine-b", "fonts": {"body": "font-b"}},
        }
        require_version_bump(baseline, rebuilt)

    @unittest.expectedFailure
    @unittest.skipUnless(STORE.is_dir(), "requires retained Book Studio edition store")
    def test_three_retained_editions_have_engine_font_rebuild_provenance(self):
        editions = FileEditionRepository(STORE)
        gaps = []
        for label, identity in EDITIONS:
            edition = editions.verify(identity)
            self.assertEqual(edition.identity, identity)
            manifest_path = STORE / identity / "engine-manifest.json"
            manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
            missing = provenance_gaps(manifest)
            gaps.extend(f"{label} {field}" for field in missing)
        self.assertEqual([], gaps, "BK-35 renderer/font provenance gaps: " + "; ".join(gaps))


if __name__ == "__main__":
    unittest.main()
