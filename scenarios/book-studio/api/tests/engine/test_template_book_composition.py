"""Calibration pairs for the template-driven book renderer and composition checks."""
from __future__ import annotations

import copy
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

from pypdf import PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject, NumberObject, RectangleObject

ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
if str(ENGINE) not in sys.path:
    sys.path.insert(0, str(ENGINE))

import book_interiors
import template_book
from build_interior import resolve_type_preset
from checks import rule
from checks.composition import check_by_id, inspect_composition_pdf, inspect_zone_plan

SAMPLE_SOURCE = ENGINE / "source" / "template-picture-book-sample.json"


def _write_synthetic_pdf(path: Path, *, pages: int, weak: bool) -> Path:
    """Create a minimal paged PDF with image boxes and extractable text."""
    writer = PdfWriter()
    image = DecodedStreamObject()
    image.set_data(bytes((35, 78, 112)) * 4)
    image.update({
        NameObject("/Type"): NameObject("/XObject"),
        NameObject("/Subtype"): NameObject("/Image"),
        NameObject("/Width"): NumberObject(2),
        NameObject("/Height"): NumberObject(2),
        NameObject("/ColorSpace"): NameObject("/DeviceRGB"),
        NameObject("/BitsPerComponent"): NumberObject(8),
    })
    image_ref = writer._add_object(image)
    font = writer._add_object(DictionaryObject({
        NameObject("/Type"): NameObject("/Font"),
        NameObject("/Subtype"): NameObject("/Type1"),
        NameObject("/BaseFont"): NameObject("/Helvetica"),
    }))
    for page_no in range(1, pages + 1):
        page = writer.add_blank_page(width=612, height=612)
        page[NameObject("/Resources")] = DictionaryObject({
            NameObject("/Font"): DictionaryObject({NameObject("/F1"): font}),
            NameObject("/XObject"): DictionaryObject({NameObject("/Im1"): image_ref}),
        })
        content = bytearray()
        if weak:
            # 180 x 120 pt image high on the page with a centred caption below.
            content.extend(b"q 180 0 0 120 216 390 cm /Im1 Do Q\n")
            content.extend(b"BT /F1 12 Tf 245 340 Td (A small picture with text below.) Tj ET\n")
        else:
            # Alternate full-spread coverage and one full art page so the
            # footprint changes and every spread carries enough art.
            if page_no % 4 in (0, 1):
                content.extend(b"q 612 0 0 612 0 0 cm /Im1 Do Q\n")
            if page_no % 4 == 2:
                content.extend(b"q 612 0 0 612 0 0 cm /Im1 Do Q\n")
        stream = DecodedStreamObject()
        stream.set_data(bytes(content))
        page[NameObject("/Contents")] = writer._add_object(stream)
        for name in ("MediaBox", "CropBox", "TrimBox", "BleedBox"):
            page[NameObject(f"/{name}")] = RectangleObject([0, 0, 612, 612])
    with path.open("wb") as handle:
        writer.write(handle)
    return path


def _render_with_chrome(html_path: Path, pdf_path: Path) -> None:
    staging = pdf_path.parent
    chrome_tmp = staging / "chrome-tmp"
    chrome_tmp.mkdir(exist_ok=True)
    env = os.environ.copy()
    env.update({
        "TMPDIR": str(chrome_tmp),
        "XDG_CACHE_HOME": str(staging / ".cache"),
        "FONTCONFIG_CACHE": str(staging / ".font-cache"),
    })
    subprocess.run([
        "google-chrome", "--headless", "--no-sandbox", "--disable-gpu",
        "--disable-dev-shm-usage", "--disable-application-cache",
        "--disable-extensions", "--disable-background-networking",
        "--disable-default-apps", "--disable-sync", "--disable-component-update",
        "--no-first-run", "--disable-crash-reporter", "--disk-cache-size=1",
        "--media-cache-size=1", "--no-pdf-header-footer",
        f"--user-data-dir={staging / '.chrome-profile'}",
        f"--disk-cache-dir={staging / '.chrome-cache'}",
        f"--print-to-pdf={pdf_path}", html_path.as_uri(),
    ], check=True, capture_output=True, text=True, env=env)


class TemplateBookCompositionTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.source = json.loads(SAMPLE_SOURCE.read_text(encoding="utf-8"))
        cls.document, cls.compiled = template_book.render_template_book_html(cls.source)
        cls.tempdir = tempfile.TemporaryDirectory(prefix="book-studio-template-test-")
        staging = Path(cls.tempdir.name)
        for spread in cls.compiled["spreads"]:
            art = spread["art_reference"]
            target = staging / art["path"]
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ENGINE / art["path"], target)
        cls.html_path = staging / "interior.html"
        cls.pdf_path = staging / "interior.pdf"
        cls.html_path.write_text(cls.document, encoding="utf-8")
        _render_with_chrome(cls.html_path, cls.pdf_path)

    @classmethod
    def tearDownClass(cls) -> None:
        cls.tempdir.cleanup()

    def test_catalog_templates_and_checks_are_repository_data(self) -> None:
        self.assertEqual(len(book_interiors.template_ids()), 13)
        self.assertEqual(len(book_interiors.checks()), 128)
        template = book_interiors.template("picture-book")
        self.assertEqual(template["type"], "picture-book")
        self.assertEqual(len(template["page_types"]), 12)
        for template_id in book_interiors.template_ids():
            level = book_interiors.reading_level_for(template_id)
            preset, fonts = resolve_type_preset(level)
            self.assertTrue(preset["reading_level"])
            self.assertEqual(set(fonts), {"body", "display"})
        self.assertEqual(resolve_type_preset("book-chapter")[0]["text_align"], "justify")

    def test_plan_uses_page_types_zones_and_measured_contrast(self) -> None:
        self.assertEqual(self.compiled["page_count"], 32)
        self.assertEqual(self.compiled["spread_count"], 12)
        self.assertGreaterEqual(len(self.compiled["distinct_page_types"]), 3)
        self.assertEqual(self.document.count('class="sheet'), 32)
        self.assertIn('data-page-type="FB"', self.document)
        self.assertIn('by Matt Halloran', self.document)
        self.assertIn('data-page-type="WL"', self.document)
        self.assertTrue(all(spread["contrast"]["worst_contrast"] >= 4.5 for spread in self.compiled["spreads"] if spread["contrast"]))
        self.assertTrue(all(spread["contrast"] is not None for spread in self.compiled["spreads"] if not spread["wordless"]))
        result = inspect_zone_plan(self.compiled)
        self.assertTrue(result["passed"], result)

    def test_rendered_template_book_passes_every_composition_rule(self) -> None:
        result = inspect_composition_pdf(self.pdf_path, template_id="picture-book")
        self.assertTrue(result["page_count_multiple"]["passed"], result["page_count_multiple"])
        self.assertTrue(result["small_picture_text_band"]["passed"], result["small_picture_text_band"])
        self.assertTrue(result["art_share_spread_floor"]["passed"], result["art_share_spread_floor"])
        self.assertTrue(result["footprint_repeat"]["passed"], result["footprint_repeat"])
        self.assertTrue(result["text_contrast_on_art"]["passed"], result["text_contrast_on_art"])
        self.assertTrue(result["child_text_integration"]["passed"], result["child_text_integration"])
        for check_id in (
            "composition.page_count_multiple",
            "composition.small_picture_text_band",
            "composition.art_share_spread_floor",
            "composition.footprint_repeat",
            "composition.text_contrast_on_art",
            "composition.child_text_integration",
        ):
            self.assertTrue(check_by_id(check_id, pdf=self.pdf_path, template_id="picture-book")["passed"], check_id)
        self.assertTrue(check_by_id("composition.zone_plan", compiled=self.compiled)["passed"])

    def test_every_picture_book_text_page_carries_a_story_spot(self) -> None:
        geometry = template_book.page_geometry_catalog()["templates"]["picture-book"]
        page_types = geometry["page_types"]
        expected = sum(
            1 for spread in self.compiled["spreads"]
            if not spread["wordless"] and page_types[spread["page_type"]].get("text_page_spot")
        )
        self.assertGreaterEqual(expected, 5)
        self.assertEqual(self.document.count('class="text-page-spot'), expected)
        self.assertGreaterEqual(geometry["story_text_pt"], 24)
        self.assertIn(f"font-size: {geometry['story_text_pt']:.1f}pt", self.document)

    def test_weak_form_pdf_fails_named_checks_and_natural_counterpart_passes(self) -> None:
        with tempfile.TemporaryDirectory(prefix="book-studio-weak-form-") as scratch:
            weak_pdf = _write_synthetic_pdf(Path(scratch) / "weak.pdf", pages=32, weak=True)
            result = inspect_composition_pdf(weak_pdf, template_id="picture-book")
            self.assertFalse(result["small_picture_text_band"]["passed"])
            self.assertGreaterEqual(len(result["small_picture_text_band"]["failing_pages"]), 3)
            self.assertFalse(result["footprint_repeat"]["passed"])
            self.assertFalse(result["art_share_spread_floor"]["passed"])
            natural_pdf = _write_synthetic_pdf(Path(scratch) / "natural.pdf", pages=32, weak=False)
            natural = inspect_composition_pdf(natural_pdf, template_id="picture-book")
            self.assertTrue(natural["small_picture_text_band"]["passed"], natural["small_picture_text_band"])
            self.assertTrue(natural["footprint_repeat"]["passed"], natural["footprint_repeat"])
            self.assertTrue(natural["art_share_spread_floor"]["passed"], natural["art_share_spread_floor"])

    def test_seeded_page_count_and_plan_defects_fail_closed(self) -> None:
        with tempfile.TemporaryDirectory(prefix="book-studio-seeded-") as scratch:
            short_pdf = _write_synthetic_pdf(Path(scratch) / "short.pdf", pages=30, weak=False)
            result = inspect_composition_pdf(short_pdf, template_id="picture-book")
            self.assertFalse(result["page_count_multiple"]["passed"])

        bad_contrast = copy.deepcopy(self.compiled)
        bad_contrast["spreads"][0]["contrast"]["worst_contrast"] = 2.0
        failed = inspect_zone_plan(bad_contrast)
        self.assertFalse(failed["passed"])
        self.assertTrue(any(item.get("reason") == "worst_contrast" for item in failed["failures"]))

        bad_variety = copy.deepcopy(self.compiled)
        for spread in bad_variety["spreads"]:
            spread["page_type"] = "FB"
        failed = inspect_zone_plan(bad_variety)
        self.assertFalse(failed["passed"])
        self.assertTrue(any(item.get("reason") == "page_type_variety" for item in failed["failures"]))

        missing_wordless = copy.deepcopy(self.compiled)
        for spread in missing_wordless["spreads"]:
            spread["wordless"] = False
        failed = inspect_zone_plan(missing_wordless)
        self.assertFalse(failed["passed"])
        self.assertTrue(any(item.get("reason") == "wordless_spread" for item in failed["failures"]))

    def test_invalid_template_sources_fail_with_named_reasons(self) -> None:
        source = json.loads(SAMPLE_SOURCE.read_text(encoding="utf-8"))
        unknown_template = copy.deepcopy(source)
        unknown_template["template_id"] = "not-a-template"
        with self.assertRaisesRegex(ValueError, "template_book_geometry_unknown"):
            template_book.compile_template_book(unknown_template)

        repeated = copy.deepcopy(source)
        repeated["spreads"][1]["page_type"] = repeated["spreads"][0]["page_type"]
        repeated["spreads"][1]["zone_choice"] = repeated["spreads"][0]["zone_choice"]
        with self.assertRaisesRegex(ValueError, "template_book_page_type_repeat"):
            template_book.compile_template_book(repeated)

        bad_zone = copy.deepcopy(source)
        bad_zone["spreads"][0]["zone_choice"] = "missing-zone"
        with self.assertRaisesRegex(ValueError, "template_book_zone_unknown"):
            template_book.compile_template_book(bad_zone)

        crossed = copy.deepcopy(source)
        crossed["spreads"][0]["zone_choice"] = "bottom-left"
        crossed["spreads"][0]["page_type"] = "WS"  # only a right-paper zone on WS
        with self.assertRaisesRegex(ValueError, "template_book_zone_unknown"):
            template_book.compile_template_book(crossed)

        text_on_art = copy.deepcopy(source)
        text_on_art["spreads"][1]["zone_choice"] = "right"
        # HP has right paper zone; swap art_page geometry via a custom geometry copy.
        geometry = template_book.page_geometry_catalog()
        geometry["templates"]["picture-book"]["page_types"]["HP"]["art_page"] = "right"
        with self.assertRaisesRegex(ValueError, "places text on the art page"):
            template_book.compile_template_book(text_on_art, geometry=geometry)

    def test_early_reader_source_renders_dedicated_type_chassis(self) -> None:
        rain = json.loads((ENGINE / "source" / "a-place-out-of-the-rain-collage.json").read_text(encoding="utf-8"))
        arts = [spread["art_reference"] for spread in rain["spreads"]]
        plan = [
            ("S1", "right", "Rain fell all morning. Mango looked out the door."),
            ("BP", "top-right", "Boots on!"),
            ("S1", "right", "Mango jumped in the big puddle. Splash!"),
            ("BP", "top-left", "Too big!"),
            ("S1", "right", "Next they found a little puddle. Too small."),
            ("BP", "top-right", "Muddy puddle. Squelch!"),
            ("S1", "right", "Mango laughed. Mud is nice."),
            ("WL", None, ""),
            ("S1", "right", "Then Mango saw it. A big shiny puddle."),
            ("BP", "top-left", "Hello, duck!"),
            ("S1", "right", "Mango sat down. Pip sat too."),
            ("BP", "top-right", "The best puddle was for sharing."),
        ]
        spreads = []
        for index, (page_type, zone, copy) in enumerate(plan, 1):
            spread = {"id": f"spread-{index:02d}", "page_type": page_type, "art_reference": dict(arts[index - 1])}
            if zone:
                spread["zone_choice"] = zone
            if copy:
                spread["copy"] = copy
            spreads.append(spread)
        source = {
            "schema_version": 1, "template_id": "early-reader", "title": "The Very Best Puddle",
            "subtitle": "An early reader about sharing", "reader_promise": "A bright early reader.",
            "language": "en", "design": {"paper": "#FBF3E2", "accent": "#D94F3D"},
            "front_matter": [{"title": "For every new reader", "text": "Take your time."}],
            "back_matter": [{"title": "Talk about it", "text": "Which puddle was best?"}],
            "provenance": {"content_origin": "Test", "generated_with_ai": False, "external_assets": []},
            "spreads": spreads,
        }
        document, compiled = template_book.render_template_book_html(source)
        self.assertEqual(compiled["page_count"], 32)
        self.assertEqual(compiled["distinct_page_types"], ["BP", "S1", "WL"])
        self.assertIn('class="template-early-reader"', document)
        self.assertIn("font-size: 40.0pt", document)
        self.assertIn("circle-wash", document)

    def test_composition_rules_link_to_critic_evidence(self) -> None:
        for check_id in (
            "composition.page_count_multiple",
            "composition.small_picture_text_band",
            "composition.art_share_spread_floor",
            "composition.footprint_repeat",
            "composition.text_contrast_on_art",
            "composition.zone_plan",
        ):
            row = rule(check_id)
            self.assertIn("severity", row)
            self.assertIn("evidence", row)
            self.assertIn("critic_check", row)
            critic = book_interiors.check(row["critic_check"])
            self.assertIn(critic["severity"], {"blocker", "high", "medium", "low"})


if __name__ == "__main__":
    unittest.main()
