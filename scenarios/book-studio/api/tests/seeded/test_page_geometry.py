"""Actual-PDF calibration pairs for the page geometry postconditions."""
from __future__ import annotations

import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path

from pypdf import PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject, NumberObject, RectangleObject

from checks.image_bounds import inspect_pdf_images
from checks.page_geometry import _platforms, inspect_pdf_page_geometry


def _plan(profile_id: str, page_count: int) -> list[dict]:
    profile = _platforms()[profile_id]
    width_in, height_in = map(float, profile["trim_sizes_in"][0])
    edge_bleed = float(profile["bleed_in"]["interior_trim_edges"]) * 72
    bind_bleed = float(profile["bleed_in"]["interior_bind_edge"]) * 72
    mark = edge_bleed
    width, height = width_in * 72, height_in * 72
    media_width = width + 2 * mark + edge_bleed + bind_bleed
    media_height = height + 2 * mark + 2 * edge_bleed
    rows = []
    for page_no in range(1, page_count + 1):
        # Odd pages bind at left; even pages bind at right. MediaBox includes a
        # blank marks apron, while BleedBox reflects the platform bleed edges.
        trim_x0 = mark + (bind_bleed if page_no % 2 == 0 else 0)
        trim_y0 = mark + edge_bleed
        trim = [trim_x0, trim_y0, trim_x0 + width, trim_y0 + height]
        bleed = [mark, mark, mark + width + edge_bleed + bind_bleed, mark + height + 2 * edge_bleed]
        rows.append({
            "media": [0, 0, media_width, media_height],
            "crop": [0, 0, media_width, media_height],
            "trim": trim,
            "bleed": bleed,
        })
    return rows


def _layout(kind: str, profile_id: str, page_count: int) -> dict:
    profile = _platforms()[profile_id]
    band = next(row for row in profile["margin_bands_by_page_count"]
                if row["from"] <= page_count <= row["through"])
    outside = float(band["outside_with_bleed_in"]) * 72
    inside = float(band["inside_gutter_in"]) * 72
    plan = _plan(profile_id, page_count)
    recto, verso = plan[0], plan[1]
    trim = recto["trim"]
    x = 100
    y = 300
    word = f"natural{kind.replace('.', '')}"
    image = (plan[0]["bleed"][0], plan[0]["bleed"][1])
    mutation = None
    expected_count = page_count
    if kind == "safe.left":
        x, word = trim[0] + outside - 4, "l"
    elif kind == "safe.right":
        x, word = trim[2] - outside + 1, "x"
    elif kind == "safe.top":
        y, word = trim[3] - outside + 5, "t"
    elif kind == "safe.bottom":
        y, word = trim[1] + outside - 5, "b"
    elif kind == "gutter.recto":
        x, word = trim[0] + outside + 1, "g"
    elif kind == "gutter.verso":
        x, word = verso["trim"][2] - inside - 5, "x"
    elif kind == "text.intersection":
        return {"text_ops": {1: [(x, y, "first"), (x, y, "second")]}, "image_xy": {1: image}, "expected_count": page_count}
    elif kind == "text.separate":
        return {"text_ops": {1: [(x, y, "first"), (x + 90, y, "second")]}, "image_xy": {1: image}, "expected_count": page_count}
    elif kind == "raster.bleed.left":
        image = (plan[0]["bleed"][0] - 1, plan[0]["bleed"][1] + 20)
    elif kind == "raster.bleed.right":
        image = (plan[0]["bleed"][2] - 29, plan[0]["bleed"][1] + 20)
    elif kind == "raster.full-bleed":
        image = (plan[0]["bleed"][0], plan[0]["bleed"][1])
    elif kind == "plan.page_count":
        expected_count = page_count - 1
    elif kind.startswith("plan."):
        key = {"plan.media_box": "media", "plan.crop_box": "crop",
               "plan.trim_box": "trim", "plan.bleed_box": "bleed"}[kind]
        mutation = (1, key, 2, 1)
    elif kind == "profile.band":
        x, word = trim[0] + outside + 20, "band"
    text_page = 2 if kind == "gutter.verso" else 1
    return {"text_ops": {text_page: [(round(x, 3), round(y, 3), word)]},
            "image_xy": {1: image}, "box_mutation": mutation,
            "expected_count": expected_count}


def _pdf(path: Path, *, profile_id: str, page_count: int,
         text_ops: dict[int, list[tuple[float, float, str]]],
         image_xy: dict[int, tuple[float, float]],
         box_mutation: tuple[int, str, int, float] | None = None) -> Path:
    """Create a PDF with an extractable text word and raster XObject per page."""
    plans = _plan(profile_id, page_count)
    writer = PdfWriter()
    font = writer._add_object(DictionaryObject({
        NameObject("/Type"): NameObject("/Font"), NameObject("/Subtype"): NameObject("/Type1"),
        NameObject("/BaseFont"): NameObject("/Helvetica"),
    }))
    image = DecodedStreamObject()
    image.set_data(bytes((220, 60, 40)) * 4)
    image.update({
        NameObject("/Type"): NameObject("/XObject"), NameObject("/Subtype"): NameObject("/Image"),
        NameObject("/Width"): NumberObject(2), NameObject("/Height"): NumberObject(2),
        NameObject("/ColorSpace"): NameObject("/DeviceRGB"), NameObject("/BitsPerComponent"): NumberObject(8),
    })
    image_ref = writer._add_object(image)
    for page_no, boxes in enumerate(plans, 1):
        page = writer.add_blank_page(width=boxes["media"][2], height=boxes["media"][3])
        page[NameObject("/Resources")] = DictionaryObject({
            NameObject("/Font"): DictionaryObject({NameObject("/F1"): font}),
            NameObject("/XObject"): DictionaryObject({NameObject("/Im1"): image_ref}),
        })
        content = bytearray()
        for text_x, text_y, word in text_ops.get(page_no, [(100, 300, f"natural{page_no}")]):
            content.extend(f"BT /F1 12 Tf {text_x} {text_y} Td ({word}) Tj ET\n".encode("ascii"))
        image_x, image_y = image_xy.get(page_no, (boxes["bleed"][0] + 20, boxes["bleed"][1] + 20))
        content.extend(f"q 30 0 0 30 {image_x} {image_y} cm /Im1 Do Q\n".encode("ascii"))
        stream = DecodedStreamObject()
        stream.set_data(bytes(content))
        page[NameObject("/Contents")] = writer._add_object(stream)
        for name in ("MediaBox", "CropBox", "TrimBox", "BleedBox"):
            page[NameObject(f"/{name}")] = RectangleObject(boxes[name[:-3].lower()])
        if box_mutation and page_no == box_mutation[0]:
            _, key, coord, delta = box_mutation
            changed = list(boxes[key])
            changed[coord] += delta
            page[NameObject(f"/{key.title()}Box")] = RectangleObject(changed)
    with path.open("wb") as output:
        writer.write(output)
    return path


def _assert_pdf_has_text_and_raster(path: Path) -> tuple[int, int]:
    root = ET.fromstring(subprocess.check_output(["pdftotext", "-bbox-layout", "-enc", "UTF-8", str(path), "-"]))
    words = sum(node.tag.endswith("word") for node in root.iter())
    rasters = inspect_pdf_images(path)["image_xobjects_checked"]
    if not words or not rasters:
        raise AssertionError(f"calibration PDF lacks extracted text/raster boxes: {words}/{rasters}")
    return words, rasters


class PageGeometryCalibration(unittest.TestCase):
    def inspect(self, path: Path, *, profile_id: str, page_count: int,
                expected_count: int | None = None):
        expected_count = page_count if expected_count is None else expected_count
        return inspect_pdf_page_geometry(
            path, profile_id=profile_id, page_count=expected_count,
            expected_boxes=_plan(profile_id, expected_count), has_bleed=True,
        )

    def _pair(self, case_id: str, seeded_kind: str, natural_kind: str, diagnostic: str,
              *, profile_id: str = "kdp-paperback-us", page_count: int = 24):
        with tempfile.TemporaryDirectory(prefix=f"geometry-{case_id}-") as temp:
            root = Path(temp)
            seeded = _layout(seeded_kind, profile_id, page_count)
            seeded_pdf = _pdf(root / "seeded.pdf", profile_id=profile_id, page_count=page_count,
                              text_ops=seeded["text_ops"], image_xy=seeded["image_xy"],
                              box_mutation=seeded.get("box_mutation"))
            seeded_counts = _assert_pdf_has_text_and_raster(seeded_pdf)
            with self.subTest(case_id=f"{case_id}.seeded"):
                with self.assertRaisesRegex(ValueError, diagnostic):
                    self.inspect(seeded_pdf, profile_id=profile_id, page_count=page_count,
                                 expected_count=seeded.get("expected_count"))

            natural = _layout(natural_kind, profile_id, page_count)
            natural_pdf = _pdf(root / "natural.pdf", profile_id=profile_id, page_count=page_count,
                               text_ops=natural["text_ops"], image_xy=natural["image_xy"],
                               box_mutation=natural.get("box_mutation"))
            natural_counts = _assert_pdf_has_text_and_raster(natural_pdf)
            receipt = self.inspect(natural_pdf, profile_id=profile_id, page_count=page_count,
                                   expected_count=natural.get("expected_count"))
            with self.subTest(case_id=f"{case_id}.natural"):
                self.assertEqual(receipt["pages_checked"], page_count)
                self.assertEqual(receipt["profile"], profile_id)
                self.assertGreater(receipt["text_boxes_checked"], 0)
                self.assertGreater(receipt["raster_boxes_checked"], 0)
                self.assertEqual(natural_counts, (receipt["text_boxes_checked"], receipt["raster_boxes_checked"]))
                self.assertGreater(seeded_counts[0], 0)
                self.assertGreater(seeded_counts[1], 0)

    def test_seeded_defects_fail_and_natural_counterparts_pass(self):
        pairs = [
            ("safe.left", "safe.left", "natural", "safe box"),
            ("safe.right", "safe.right", "natural", "safe box"),
            ("safe.top", "safe.top", "natural", "safe box"),
            ("safe.bottom", "safe.bottom", "natural", "safe box"),
            ("text.intersection", "text.intersection", "text.separate", "intersect"),
            ("gutter.recto", "gutter.recto", "natural", "gutter exclusion"),
            ("gutter.verso", "gutter.verso", "natural", "gutter exclusion"),
            ("raster.bleed.left", "raster.bleed.left", "raster.full-bleed", "BleedBox"),
            ("raster.bleed.right", "raster.bleed.right", "raster.full-bleed", "BleedBox"),
            ("plan.page_count", "plan.page_count", "natural", "page count differs"),
            ("plan.media_box", "plan.media_box", "natural", "media box differs"),
            ("plan.crop_box", "plan.crop_box", "natural", "crop box differs"),
            ("plan.trim_box", "plan.trim_box", "natural", "trim box differs"),
            ("plan.bleed_box", "plan.bleed_box", "natural", "bleed box differs"),
        ]
        self.assertGreaterEqual(len(pairs), 12)
        case_ids = [pair[0] for pair in pairs]
        self.assertEqual(len(set(case_ids)), len(case_ids))
        for case_id, seeded, natural, diagnostic in pairs:
            with self.subTest(pair=case_id):
                if case_id.startswith("gutter."):
                    self._pair(case_id, seeded, natural, diagnostic, page_count=151)
                else:
                    self._pair(case_id, seeded, natural, diagnostic)

    def test_gutter_is_independent_in_kdp_151_page_band(self):
        band = next(row for row in _platforms()["kdp-paperback-us"]["margin_bands_by_page_count"]
                    if row["from"] <= 151 <= row["through"])
        self.assertEqual(band["inside_gutter_in"], "0.5")
        self.assertEqual(band["outside_with_bleed_in"], "0.375")
        self._pair("gutter.independent-151", "gutter.recto", "natural", "gutter exclusion",
                   page_count=151)

    def test_alternate_profile_page_band_pair(self):
        profile_id, page_count = "kdp-hardcover-us", 75
        band = next(row for row in _platforms()[profile_id]["margin_bands_by_page_count"]
                    if row["from"] <= page_count <= row["through"])
        self.assertEqual((band["from"], band["through"]), (75, 150))
        self._pair("profile.kdp-hardcover-75", "safe.left", "natural", "safe box",
                   profile_id=profile_id, page_count=page_count)


if __name__ == "__main__":
    unittest.main()
