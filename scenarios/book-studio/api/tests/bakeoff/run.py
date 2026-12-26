"""Reproduce the BK-37 engine availability and retained-PDF baseline table."""
from __future__ import annotations

import argparse
import csv
import hashlib
import importlib.util
import json
import shutil
import subprocess
import sys
from pathlib import Path

from pypdf import PdfReader
from pypdf.generic import ContentStream


HERE = Path(__file__).resolve().parent
SCENARIO = HERE.parents[2]
REPO = SCENARIO.parents[1]
STORE = Path.home() / ".vrooli/data/vrooli/book-studio/editions"
PINNED = STORE / (
    "bk-24-pinned-artifacts/topic/runs/direct-maturation/portfolio-review/"
    "2026-12-01/books"
)
BK1_ID = "1eb2c17eb3b0677da88235a5e7dbadc68fd8eae881348133a8053454cd3ee78c"

# Hashes and page counts are copied from the retained proving-ground test and
# artifact verification records. No fixture is generated from mutable research.
BOOKS = (
    {
        "id": "BK1-trade",
        "title": "BK1 trade (Birding Field Notes)",
        "path": STORE / BK1_ID / "interior.pdf",
        "sha256": "07fe2a24c40e532af3d6b1a7bf02f95a0abb6d1ea4a6a2c1a971cea36c71bb48",
        "logical_pages": 46,
        "logical_pages_source": "edition page-map.json (retained edition)",
    },
    {
        "id": "a-place-out-of-the-rain",
        "title": "A Place Out of the Rain",
        "path": PINNED / "a-place-out-of-the-rain/complete-book.pdf",
        "sha256": "9c62651209df0dc372aba8f5a7ad30cd63a55eec0163d0040b10042d31c7b37a",
        "logical_pages": "",
        "logical_pages_source": "verification.json supplies 32 matched interior pages, no logical page map",
    },
    {
        "id": "tap-tap",
        "title": "Tap, Tap",
        "path": PINNED / "tap-tap/complete-book.pdf",
        "sha256": "98dbe93295d417abdc4e67434a7dffc979e837d88a82b9fa671a94f7a0f97d3d",
        "logical_pages": "",
        "logical_pages_source": "verification.json names an eight-page story, no logical page map",
    },
)

# All candidates described by map/07 §7.2. These entries report capability
# availability only; none is silently treated as a completed render.
ENGINES = (
    ("chrome-ghostscript", "google-chrome", "gs", "book-studio print adapter"),
    ("weasyprint", "weasyprint", "weasyprint-python", "python module"),
    ("vivliostyle", "vivliostyle", "vivliostyle", "CLI"),
    ("typst", "typst", "typst", "CLI"),
)
FIELDS = (
    "engine", "book_id", "book_title", "status", "input_sha256",
    "rendered_pdf_sha256", "logical_pages", "pdf_pages",
    "logical_pdf_pages_equal", "page_boxes_exact", "fonts_embedded",
    "embedded_font_count", "bleed_box_pages", "cmyk_pages",
    "pdfx_declared", "pdfx_validated", "blank_pages",
    "elapsed_seconds", "peak_ram_bytes", "note",
)


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def null_row(engine: str, book: dict, status: str, note: str) -> dict:
    marker = "not_measured_engine_unavailable" if status == "engine_unavailable" else "not_rendered_no_authorized_adapter"
    row = {field: marker for field in FIELDS}
    row.update(engine=engine, book_id=book["id"], book_title=book["title"], status=status, note=note)
    row["logical_pages"] = book["logical_pages"] if isinstance(book["logical_pages"], int) else "unknown_page_map"
    return row


def box(page, key: str):
    value = page.get(key)
    if value is None:
        return None
    return tuple(round(float(item), 4) for item in value)


def color_spaces(page) -> set[str]:
    found: set[str] = set()
    seen: set[tuple[int, int] | int] = set()

    def visit(resources) -> None:
        if resources is None:
            return
        try:
            resources = resources.get_object()
            ref = getattr(resources, "indirect_reference", None)
            if ref is not None:
                marker = (ref.idnum, ref.generation)
                if marker in seen:
                    return
                seen.add(marker)
            for spec in (resources.get("/ColorSpace") or {}).values():
                spec = spec.get_object()
                if isinstance(spec, str):
                    found.add(str(spec))
                elif spec:
                    name = str(spec[0]) if isinstance(spec, (list, tuple)) else str(spec)
                    if name == "/ICCBased" and len(spec) > 1:
                        n = spec[1].get_object().get("/N")
                        found.add(f"ICCBased-{n}c")
                    else:
                        found.add(name)
            for xobj in (resources.get("/XObject") or {}).values():
                obj = xobj.get_object()
                if obj.get("/Subtype") == "/Image" and obj.get("/ColorSpace"):
                    cs = obj["/ColorSpace"]
                    cs = cs.get_object() if hasattr(cs, "get_object") else cs
                    if isinstance(cs, (list, tuple)) and cs and str(cs[0]) == "/ICCBased":
                        found.add(f"ICCBased-{cs[1].get_object().get('/N')}c")
                    else:
                        found.add(str(cs))
                visit(obj.get("/Resources"))
        except Exception:
            found.add("unreadable")

    visit(page.get("/Resources"))
    return found


def inspect(book: dict) -> dict:
    path = book["path"]
    if not path.is_file():
        raise FileNotFoundError(f"retained input missing: {path}")
    actual_hash = sha256(path)
    expected_hash = book["sha256"]
    if expected_hash and actual_hash != expected_hash:
        raise ValueError(f"retained input hash mismatch for {book['id']}: {actual_hash}")

    reader = PdfReader(str(path), strict=True)
    pages = list(reader.pages)
    normalized_boxes = []
    bleed_count = 0
    cmyk_count = 0
    blank_candidates = []
    for number, page in enumerate(pages, 1):
        normalized_boxes.append(tuple(box(page, key) for key in ("/MediaBox", "/CropBox", "/TrimBox", "/BleedBox")))
        trim, bleed = box(page, "/TrimBox"), box(page, "/BleedBox")
        if trim is not None and bleed is not None and trim != bleed:
            bleed_count += 1
        spaces = color_spaces(page)
        content = page.get_contents()
        operators = [] if content is None else ContentStream(content, reader).operations
        operation_names = {operator for _, operator in operators}
        if any("CMYK" in item.upper() or item == "ICCBased-4c" for item in spaces) or any(
            operator in operation_names for operator in (b"k", b"K")
        ):
            cmyk_count += 1
        has_text = bool((page.extract_text() or "").strip())
        resources = page.get("/Resources") or {}
        xobjects = resources.get("/XObject") or {}
        has_image = any(x.get_object().get("/Subtype") == "/Image" for x in xobjects.values())
        # Empty pages carry no text, image XObject, or stream content. This
        # identifies structural blank candidates without misclassifying
        # vector-only picture-book pages as blank.
        paint_ops = {b"S", b"s", b"f", b"F", b"f*", b"B", b"B*", b"b", b"b*", b"Do", b"sh"}
        if not has_text and not has_image and not operation_names.intersection(paint_ops):
            blank_candidates.append(number)

    fonts = subprocess.run(["pdffonts", str(path)], capture_output=True, text=True, check=True)
    font_rows = [line.split() for line in fonts.stdout.splitlines()[2:] if line.split()]
    embedded = [row for row in font_rows if len(row) >= 5 and row[4].lower() == "yes"]
    metadata = reader.metadata or {}
    metadata_text = " ".join(str(value) for value in metadata.values()).casefold()
    pdfx_declared = any(token in metadata_text for token in ("pdf/x", "pdfx", "pdf/x-1", "pdf/x-4"))
    expected_pages = book["logical_pages"]
    page_count = len(pages)
    return {
        "engine": "retained-output-baseline",
        "book_id": book["id"],
        "book_title": book["title"],
        "status": "measured-retained-pdf; not a fresh engine render",
        "input_sha256": actual_hash,
        "rendered_pdf_sha256": actual_hash,
        "logical_pages": expected_pages,
        "pdf_pages": page_count,
        "logical_pdf_pages_equal": expected_pages == page_count if isinstance(expected_pages, int) else "unknown_page_map",
        "page_boxes_exact": len(set(normalized_boxes)) == 1,
        "fonts_embedded": bool(font_rows) and len(embedded) == len(font_rows),
        "embedded_font_count": len(embedded),
        "bleed_box_pages": bleed_count,
        "cmyk_pages": cmyk_count,
        "pdfx_declared": pdfx_declared,
        "pdfx_validated": "not_run_validator_unavailable",
        "blank_pages": ";".join(map(str, blank_candidates)) if blank_candidates else "none_detected_structural",
        "elapsed_seconds": "not_retained_original_render",
        "peak_ram_bytes": "not_retained_original_render",
        "note": (
            f"Source: {book['logical_pages_source']}. Blank-page result is a conservative text/image absence candidate; "
            "PDF/X conformance validator was not available. Timing/RAM for original render were not retained."
        ),
    }


def engine_status() -> dict[str, str]:
    result = {}
    for engine, executable, second, kind in ENGINES:
        if kind == "python module":
            present = importlib.util.find_spec(executable) is not None
        else:
            present = shutil.which(executable) is not None
            if second not in {"book-studio print adapter"}:
                present = present and shutil.which(second) is not None
        if not present:
            result[engine] = "engine_unavailable"
        else:
            result[engine] = "no_authorized_same_source_adapter"
    return result


def rows() -> list[dict]:
    baseline = [inspect(book) for book in BOOKS]
    availability = engine_status()
    matrix = []
    for engine, _, _, _ in ENGINES:
        for book in BOOKS:
            status = availability[engine]
            note = (
                "Engine is not installed."
                if status == "engine_unavailable"
                else "Engine is present, but this harness has no authorized same-source production render adapter."
            )
            matrix.append(null_row(engine, book, status, note))
    return [*baseline, *matrix]


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail if committed CSV differs from current pinned inputs")
    args = parser.parse_args()
    output = HERE / "results.csv"
    generated = rows()
    import io
    buffer = io.StringIO(newline="")
    writer = csv.DictWriter(buffer, fieldnames=FIELDS, lineterminator="\n")
    writer.writeheader()
    writer.writerows(generated)
    content = buffer.getvalue()
    if args.check:
        if not output.is_file() or output.read_text(encoding="utf-8") != content:
            print(f"stale bake-off table: rerun {Path(__file__).relative_to(REPO)}", file=sys.stderr)
            return 1
        print(f"BK-37 table reproducible: {len(generated)} rows -> {output}")
        return 0
    output.write_text(content, encoding="utf-8")
    print(f"wrote {len(generated)} rows -> {output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
