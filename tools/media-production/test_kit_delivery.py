import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from kit_delivery import attach, digest, validate


class DeliveryTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.cover = Path(tmp.name) / "cover.jpg"
        self.cover.write_bytes(b"first")
        self.stamp = dict(sha256="master", duration=21.5, size=[720, 1280])
        self.cut = dict(id="cut", sha256="master", width=720, height=1280,
                        duration_seconds=21.5, media=[])
        self.work = dict(purpose="showcase", tags=["library:kit:example"], versions=[self.cut])

    def test_scope_digest_and_dimensions(self):
        validate(self.work, "cut", self.stamp, {})
        for stamp in (dict(sha256="another"), dict(size=[1280, 720]), dict(duration=19)):
            with self.assertRaises(ValueError):
                validate(self.work, "cut", self.stamp | stamp, {})
        with self.assertRaises(ValueError):
            validate(self.work | {"purpose": "concept"}, "cut", self.stamp, {})

    def test_retry_does_not_replace_reviewed_media(self):
        files = {"kit-cover": self.cover}
        location = dict(managed=True, available=True, verified_checksum=digest(self.cover))
        self.cut["media"].append(dict(role="kit-cover", locations=[location]))
        with patch("kit_delivery.studio") as studio:
            attach(validate(self.work, "cut", self.stamp, files), files)
            studio.assert_not_called()
        self.cover.write_bytes(b"second")
        with self.assertRaises(ValueError):
            validate(self.work, "cut", self.stamp, files)

    def test_plan_uses_measured_dimensions_and_quotes_paths(self):
        from argparse import Namespace
        import shlex
        from kit_delivery import registration
        args = Namespace(work="river", version="river-first", label="Long take",
                         owner="Studio team", manifest=self.cover, video=self.cover,
                         models='{"voice":"local"}')
        cmd = shlex.split(registration(args, self.stamp | {"fps": 30}))
        for flag, value in {"--width":"720", "--height":"1280", "--duration":"21.5",
                            "--owner":"Studio team", "--label":"Long take"}.items():
            self.assertEqual(cmd[cmd.index(flag) + 1], value)

    def test_caption_region_can_change_but_picture_must_match(self):
        from kit_delivery import compare_screening
        with patch.dict("kit_delivery.check", {"run_tool": lambda *args: "same"}), \
             patch("kit_delivery.subprocess.check_output") as read:
            read.side_effect = [bytes(256), bytes(192) + bytes([200])*64]
            compare_screening("clean", "captions")
            read.side_effect = [bytes(256), bytes([200])*256]
            with self.assertRaisesRegex(ValueError, "alignment"):
                compare_screening("clean", "wrong cut")
