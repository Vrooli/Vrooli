"""Bind a verified fixed-layout PDF to explicit physical-page review anchors."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys
from tempfile import TemporaryDirectory

from pypdf import PdfReader

from .editions import FIXED_PDF, FileEditionRepository, digest

MAX_PAGES = 1000


def import_pdf(raw: bytes, expected_sha256: str, store: Path) -> dict:
    if not re.fullmatch(r"[0-9a-f]{64}", expected_sha256):
        raise ValueError("expected a lowercase PDF SHA-256")
    actual = hashlib.sha256(raw).hexdigest()
    if actual != expected_sha256:
        raise ValueError(f"PDF SHA-256 mismatch: expected {expected_sha256}, received {actual}")
    if not raw.startswith(b"%PDF-"):
        raise ValueError("uploaded artifact is not a PDF")
    with TemporaryDirectory(prefix="book-studio-pdf-intake-") as temporary:
        root = Path(temporary)
        pdf = root / "read-aloud-review.pdf"
        pdf.write_bytes(raw)
        reader = PdfReader(str(pdf), strict=True)
        if reader.is_encrypted:
            raise ValueError("encrypted PDFs cannot be imported as review editions")
        page_count = len(reader.pages)
        if not 1 <= page_count <= MAX_PAGES:
            raise ValueError(f"PDF page count must be between 1 and {MAX_PAGES}")
        title = str(getattr(reader.metadata, "title", "") or "").strip()[:200]
        if not title:
            title = f"PDF {expected_sha256[:12]}"
        manifest_data = {
            "schema": FIXED_PDF,
            "title": title,
            "anchor_model": "pdf-page-only",
            "pages": [{"pdf_page": number} for number in range(1, page_count + 1)],
            "files_sha256": {pdf.name: expected_sha256},
        }
        manifest = root / "manifest.json"
        manifest.write_text(json.dumps(manifest_data, sort_keys=True, separators=(",", ":")), encoding="utf-8")
        identity = digest(manifest)
        edition = FileEditionRepository(store).import_package(manifest, identity)
        return {"edition_id": edition.identity, "title": edition.label, "pages": page_count,
                "pdf_sha256": edition.files[edition.proof_files[0]], "anchor_model": "pdf-page-only"}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, required=True)
    parser.add_argument("--sha256", required=True)
    args = parser.parse_args()
    try:
        result = import_pdf(sys.stdin.buffer.read(), args.sha256, args.store_dir)
    except (OSError, ValueError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
