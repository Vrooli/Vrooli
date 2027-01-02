"""Small synthetic fixtures. No product recordings, model or qualification material."""
import hashlib
import random
import struct
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import dictation_corpus as corpus


def signal(seed, gain=1):
    rng = random.Random(seed)
    samples = [rng.randrange(-1000, 1000) * gain for _ in range(16000)]
    return struct.pack("<16000h", *samples)


def fixture(unused, root):
    rows = []
    (root / "audio").mkdir(parents=True)
    name = root.name
    corpus.add(root, rows, name, "reader-" + name, name, "read", signal(name), "words for " + name)
    if name == "validation":
        corpus.add(root, rows, "quiet", "", "silence", "negative", bytes(32000), "")
    return corpus.freeze(root, rows, [{"attribution": "Synthetic test tones"}])


class Partitions(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.dir = Path(temp.name)

    def test_only_explicit_matching_commitment_releases_synthetic_cases(self):
        with patch.multiple(corpus, development=fixture, validation=fixture, qualification=fixture):
            out = self.dir / "frozen"
            sealed = corpus.build(None, None, out)
            self.assertFalse(sealed["qualification_opened"])
            self.assertFalse((out / "qualification/cases.json").exists())
            self.assertFalse((out / "qualification/audio").exists())
            manifest = corpus.cohort(out / "validation/cases.json", None)
            self.assertEqual(manifest["scope"], "licensed_validation")
            self.assertEqual({r["no_target"] for r in manifest["cases"]}, {False, True})
            self.assertEqual(manifest["attribution_sha256"], corpus.sha256_file(out / "validation/ATTRIBUTION.json"))
            with self.assertRaises(FileExistsError):
                corpus.build(None, None, out)
            with self.assertRaisesRegex(ValueError, "commitment"):
                corpus.build(None, None, self.dir / "bad", "0" * 64)
            self.assertFalse((self.dir / "bad").exists())
            digest = sealed["partitions"]["qualification"]["sha256"]
            opened = corpus.build(None, None, self.dir / "open", digest)
            self.assertTrue(opened["qualification_opened"])
            self.assertEqual(digest, corpus.sha256_file(self.dir / "open/qualification/cases.json"))
            self.assertEqual(opened["partitions"], sealed["partitions"])

    def test_speaker_recording_source_gain_and_text_leaks_are_rejected(self):
        dev = fixture(None, self.dir / "development")
        val = fixture(None, self.dir / "validation")
        first, second = dev["cases"][0], val["cases"][-1]
        first["recording_id"] = "broadcast"
        for key in ("speaker_id", "source_id", "recording_id", "audio_sha256", "reference"):
            row = {**second, key: first[key]}
            if key == "reference":
                row[key] = row[key].upper() + "!"
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, "overlap"):
                corpus.audit({"development": dev, "validation": {"cases": [row]}})
        rows = []
        corpus.add(self.dir / "validation", rows, "louder", "other", "different", "read",
                   signal("development", gain=2), "different text")
        rows[0]["audio_path"] = str(self.dir / "validation" / rows[0]["audio_path"])
        with self.assertRaisesRegex(ValueError, "overlap"):
            corpus.audit({"development": dev, "validation": {"cases": rows}})

    def test_pins_and_positive_references_are_required(self):
        with self.assertRaisesRegex(ValueError, "digest"):
            corpus.verified(b"substitution", hashlib.sha256(b"pinned").hexdigest())
        with self.assertRaisesRegex(ValueError, "missing speaker"):
            corpus.add(self.dir, [], "lost", "speaker", "source", "read", b"00", "")

    def test_a_long_overlap_cannot_become_a_solo_run(self):
        events = [(0, 32000, "a", "long"), (100, 1000, "b", "short"),
                  (25000, 31000, "c", "also"), (36800, 41000, "a", "next")]
        self.assertEqual(list(corpus.islands(events)), [events[:3], events[3:]])


if __name__ == "__main__":
    unittest.main()
