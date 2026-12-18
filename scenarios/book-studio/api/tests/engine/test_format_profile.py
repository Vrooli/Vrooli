import json
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
from pathlib import Path
from unittest.mock import patch

from build_interior import format_trim
from platforms import resolve_format_trim


ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
SOURCE = {"trim": {"width_in": 6, "height_in": 9, "margin_in": 0.5}}
sys.path.insert(0, str(ENGINE))
import package_book


class ProfileFormatTests(unittest.TestCase):
    def test_all_named_print_formats_use_kdp_catalog_trims(self):
        for name, expected in (("letter", (8.5, 11)), ("trade", (6, 9)), ("large_print", (8.5, 11))):
            with self.subTest(format=name):
                trim = resolve_format_trim(name, format_trim(name, SOURCE))
                self.assertEqual((trim["width_in"], trim["height_in"]), expected)

    def test_supported_custom_trim_is_bounded_by_profile_range(self):
        custom = {**format_trim("trade", SOURCE), "width_in": 6.25, "height_in": 9.5}
        resolved = resolve_format_trim("trade", custom)
        self.assertEqual((resolved["width_in"], resolved["height_in"]), (6.25, 9.5))

    def test_unsupported_custom_trim_fails_closed(self):
        custom = {**format_trim("trade", SOURCE), "width_in": 8.51, "height_in": 9.5}
        with self.assertRaisesRegex(ValueError, "outside kdp-paperback-us custom trim range"):
            resolve_format_trim("trade", custom)

    def test_editorial_typography_remains_in_formats_data(self):
        formats = json.loads((ENGINE / "formats.json").read_text(encoding="utf-8"))["formats"]
        self.assertEqual(formats["trade"]["body_pt"], 10.5)
        self.assertEqual(formats["trade"]["leading"], 1.45)
        self.assertEqual(formats["trade"]["heading_pt"], 24)
        self.assertEqual(formats["trade"]["writing_line_in"], 0.30)

    def test_package_selection_writes_the_resolved_profile_trim(self):
        source = ENGINE / "sources/BK3-source.json"
        customization = ENGINE / "customizations/BK3.json"
        with tempfile.TemporaryDirectory() as temp:
            output_root = Path(temp) / "packages"
            args = ["package_book.py", str(source), "--customization", str(customization),
                    "--format", "trade", "--version", "0.0.1", "--root", str(output_root), "--epub"]
            errors = StringIO()
            with patch.object(sys, "argv", args), redirect_stdout(StringIO()), redirect_stderr(errors):
                status = package_book.main()
            self.assertEqual(status, 0, errors.getvalue())
            manifest_path = next(output_root.rglob("manifest.json"))
            trim = json.loads(manifest_path.read_text(encoding="utf-8"))["trim"]
            self.assertEqual((trim["width_in"], trim["height_in"]), (6, 9))
            self.assertEqual(trim["profile_id"], "kdp-paperback-us")


if __name__ == "__main__":
    unittest.main()
