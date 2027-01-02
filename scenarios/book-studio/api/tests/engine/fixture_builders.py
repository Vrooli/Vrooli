"""Build the small raster PDFs used by the image-bounds contract tests."""

import json
from pathlib import Path
import subprocess
import zlib


def _stream(dictionary: bytes, data: bytes) -> bytes:
    return b"<< " + dictionary + b" /Length " + str(len(data)).encode("ascii") + b" >>\nstream\n" + data + b"\nendstream"


def _write_pdf(path: Path, objects: list[bytes]) -> None:
    output = bytearray(b"%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
    offsets = [0]
    for number, body in enumerate(objects, 1):
        offsets.append(len(output))
        output.extend(f"{number} 0 obj\n".encode("ascii"))
        output.extend(body)
        output.extend(b"\nendobj\n")
    xref = len(output)
    output.extend(f"xref\n0 {len(objects) + 1}\n0000000000 65535 f \n".encode("ascii"))
    for offset in offsets[1:]:
        output.extend(f"{offset:010d} 00000 n \n".encode("ascii"))
    output.extend(f"trailer\n<< /Size {len(objects) + 1} /Root 1 0 R >>\nstartxref\n{xref}\n%%EOF\n".encode("ascii"))
    path.write_bytes(output)


def _image_pdf(path: Path, *, x: int, nested: bool) -> None:
    pixels = zlib.compress(bytes((210, 72, 42)) * (120 * 80))
    if nested:
        content = b"q 1 0 0 1 " + str(x).encode() + b" 72 cm /Fm1 Do Q"
        resources = b"/XObject << /Fm1 5 0 R >>"
        form = _stream(
            b"/Type /XObject /Subtype /Form /FormType 1 /BBox [0 0 90 60] /Matrix [1 0 0 1 0 0] /Resources << /XObject << /Im1 6 0 R >> >>",
            b"q 90 0 0 60 0 0 cm /Im1 Do Q",
        )
        image = _stream(b"/Type /XObject /Subtype /Image /Width 120 /Height 80 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode", pixels)
        objects = [
            b"<< /Type /Catalog /Pages 2 0 R >>",
            b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
            b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 432 648] /Resources << " + resources + b" >> /Contents 4 0 R >>",
            _stream(b"", content), form, image,
        ]
    else:
        content = b"q 90 0 0 60 " + str(x).encode() + b" 72 cm /Im1 Do Q"
        image = _stream(b"/Type /XObject /Subtype /Image /Width 120 /Height 80 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode", pixels)
        objects = [
            b"<< /Type /Catalog /Pages 2 0 R >>",
            b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
            b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 432 648] /Resources << /XObject << /Im1 5 0 R >> >> /Contents 4 0 R >>",
            _stream(b"", content), image,
        ]
    _write_pdf(path, objects)


def _nested_form_pdf(path: Path, x: int) -> None:
    pixels = zlib.compress(bytes((210, 72, 42)))
    content = f"q 1 0 0 1 {x} 200 cm /Fm1 Do Q".encode("ascii")
    form = _stream(
        b"/Type /XObject /Subtype /Form /FormType 1 /BBox [0 0 100 100] /Matrix [2 0 0 2 0 0] /Resources << /XObject << /Im1 6 0 R >> >>",
        b"q 100 0 0 100 0 0 cm /Im1 Do Q",
    )
    image = _stream(b"/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode", pixels)
    _write_pdf(path, [
        b"<< /Type /Catalog /Pages 2 0 R >>",
        b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 432 648] /Resources << /XObject << /Fm1 5 0 R >> >> /Contents 4 0 R >>",
        _stream(b"", content), form, image,
    ])


def build_image_bounds_fixtures(root: Path) -> Path:
    """Build the five positive and negative PDFs in a caller-owned temp directory."""
    root.mkdir(parents=True, exist_ok=True)
    for name, x, nested in (("within", 72, False), ("nested", 72, True), ("escape", 400, False)):
        _image_pdf(root / f"{name}.pdf", x=x, nested=nested)
    _nested_form_pdf(root / "form-within.pdf", 100)
    _nested_form_pdf(root / "form-escape.pdf", 350)
    (root / "receipt.json").write_text(json.dumps({"status": "image-bounds-gate-proved"}) + "\n", encoding="utf-8")
    return root


def build_fallback_font_pdf(path: Path) -> Path:
    """Print a small PDF with the host's Liberation Sans fallback font."""
    html = path.with_suffix(".html")
    html.write_text("<style>@page{size:6in 9in}body{font:12pt 'Liberation Sans'}</style><p>font fallback fixture</p>", encoding="utf-8")
    subprocess.run([
        "google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
        "--no-pdf-header-footer", f"--print-to-pdf={path}", html.resolve().as_uri(),
    ], check=True, capture_output=True, text=True)
    html.unlink()
    return path
