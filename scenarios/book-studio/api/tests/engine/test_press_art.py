import hashlib
import io
from pathlib import Path
import sys
import tempfile
import unittest

from PIL import Image
from pypdf import PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject, NumberObject

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from checks.press_art import inspect_press_art


def fixture_pdf(path: Path, pixels: bytes, placement_pt: int = 72) -> None:
    writer = PdfWriter()
    page = writer.add_blank_page(width=432, height=648)
    image = DecodedStreamObject()
    image.set_data(pixels)
    image.update({
        NameObject("/Type"): NameObject("/XObject"),
        NameObject("/Subtype"): NameObject("/Image"),
        NameObject("/Width"): NumberObject(300),
        NameObject("/Height"): NumberObject(300),
        NameObject("/ColorSpace"): NameObject("/DeviceRGB"),
        NameObject("/BitsPerComponent"): NumberObject(8),
    })
    page[NameObject("/Resources")] = DictionaryObject({
        NameObject("/XObject"): DictionaryObject({NameObject("/Im0"): writer._add_object(image)})
    })
    stream = DecodedStreamObject()
    stream.set_data(f"q {placement_pt} 0 0 {placement_pt} 72 72 cm /Im0 Do Q".encode())
    page[NameObject("/Contents")] = writer._add_object(stream)
    with path.open("wb") as output:
        writer.write(output)


class PressArtTests(unittest.TestCase):
    def test_source_pixels_and_300_dpi_pass_but_pixel_and_dpi_defects_fail(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            source = root / "source.png"
            Image.new("RGB", (300, 300), (240, 20, 10)).save(source)
            with Image.open(source) as image:
                raw = image.tobytes()
            record = [{"page": 1, "path": str(source), "sha256": hashlib.sha256(source.read_bytes()).hexdigest()}]

            clean = root / "clean.pdf"
            fixture_pdf(clean, raw)
            result = inspect_press_art(clean, record)
            self.assertEqual(result["placements"][0]["effective_dpi"], 300.0)
            self.assertTrue(result["placements"][0]["source_pixel_match"])

            changed = root / "changed.pdf"
            fixture_pdf(changed, Image.new("RGB", (300, 300), (20, 240, 10)).tobytes())
            with self.assertRaisesRegex(ValueError, "pixels differ from source"):
                inspect_press_art(changed, record)

            low_dpi = root / "low-dpi.pdf"
            fixture_pdf(low_dpi, raw, placement_pt=144)
            with self.assertRaisesRegex(ValueError, "below 300 DPI"):
                inspect_press_art(low_dpi, record)

    def test_source_hash_mismatch_fails_closed(self):
        with tempfile.TemporaryDirectory() as temp:
            source = Path(temp) / "source.png"
            Image.new("RGB", (300, 300), "red").save(source)
            pdf = Path(temp) / "clean.pdf"
            fixture_pdf(pdf, Image.new("RGB", (300, 300), "red").tobytes())
            with self.assertRaisesRegex(ValueError, "source hash mismatch"):
                inspect_press_art(pdf, [{"page": 1, "path": str(source), "sha256": "0" * 64}])


if __name__ == "__main__":
    unittest.main()
