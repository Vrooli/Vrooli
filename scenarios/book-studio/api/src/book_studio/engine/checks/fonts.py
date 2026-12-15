"""Verify that a generated PDF embeds the registry families it requested."""
from __future__ import annotations

import re
import subprocess
from pathlib import Path


def _family_key(value: str) -> str:
    # Poppler reports subsetted PostScript names such as ABCDEF+Literata.
    # The PostScript style suffix (for example `-SemiBold`) is not part of the
    # family requested by the registry.
    name = value.casefold().split("+")[-1].split("-", 1)[0]
    return re.sub(r"[^a-z0-9]", "", name)


def inspect_pdf_fonts(path: Path, requested_families: list[str]) -> dict:
    """Fail closed when pdffonts cannot prove every requested family is embedded."""
    if not requested_families or any(not isinstance(name, str) or not name.strip() for name in requested_families):
        raise ValueError("book_pdf_font_request_missing: expected registry font families are required")
    try:
        result = subprocess.run(["pdffonts", str(path)], check=True, capture_output=True, text=True)
    except (OSError, subprocess.CalledProcessError) as exc:
        raise ValueError(f"book_pdf_font_inspection_failed: {exc}") from exc

    rows = [line.split()[0] for line in result.stdout.splitlines()[2:] if line.split()]
    embedded = sorted({_family_key(name) for name in rows if _family_key(name)})
    missing = [name for name in requested_families if _family_key(name) not in embedded]
    if missing:
        shown = ", ".join(rows) if rows else "none"
        raise ValueError(
            "book_pdf_font_family_mismatch: requested registry families "
            f"{', '.join(requested_families)}; embedded PDF families {shown}; "
            f"missing {', '.join(missing)}"
        )
    return {"requested_registry_families": requested_families, "embedded_pdf_families": rows}
