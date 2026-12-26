"""Recover verified chapter jumps from named destinations in a retained PDF."""

import argparse
import json
from pathlib import Path
from unicodedata import normalize
import re

from .editions import FileEditionRepository

CHAPTER = re.compile(r"chapter-([1-9][0-9]*)")


def words(text: str, limit: int | None = None) -> str:
    tokens = re.findall(r"\w+", normalize("NFKC", text).casefold())
    return " ".join(tokens[:limit])


def verify_unnamed_pages(logical: list[dict], rows: list[dict], pdf_text: list[str]) -> None:
    boundaries = [(-1, 0)]
    boundaries.extend((index, row["physical_pages"][0]) for index, row in enumerate(rows)
                      if row["physical_pages"])
    boundaries.append((len(rows), len(pdf_text)))
    for (start, lower), (end, upper) in zip(boundaries, boundaries[1:]):
        if end == start + 1:
            continue
        matches = []
        for index in range(start + 1, end):
            blocks = list(dict.fromkeys(words(block.get("text", ""), 8)
                                        for block in logical[index]["blocks"][:3]))
            signatures = [f" {text} " for text in blocks if text]
            if len(signatures) < 2:
                continue
            candidates = [
                number for number in range(lower + 1, upper)
                if signatures[0] in pdf_text[number]
                and any(signature in pdf_text[number] for signature in signatures[1:])
            ]
            if len(candidates) == 1:
                matches.append((index, candidates[0]))
        physical = [page for _, page in matches]
        if physical != sorted(set(physical)):
            continue
        for index, page in matches:
            rows[index]["physical_pages"] = [page]
            rows[index]["method"] = "unique matching blocks within chapter bounds"


def named_page_map(editions: FileEditionRepository, edition_id: str) -> dict:
    from pypdf import PdfReader

    edition = editions.get(edition_id)
    if edition.kind != "editable":
        raise ValueError("named chapter destinations require an editable edition")
    with editions.open_artifact(edition_id, "page-map.json") as stream:
        logical = json.load(stream)
    rows = []
    last = 0
    with editions.open_artifact(edition_id, edition.proof_files[0]) as stream:
        pdf = PdfReader(stream)
        destinations_by_name = pdf.named_destinations
        for page in logical["pages"]:
            mapped = []
            chapter = CHAPTER.fullmatch(page["id"])
            if chapter:
                names = [page["id"], "/" + page["id"]]
                destinations = [destinations_by_name[name] for name in names if name in destinations_by_name]
                if len(destinations) > 1:
                    raise ValueError(f"ambiguous PDF destination for {page['id']}")
                if destinations:
                    index = pdf.get_destination_page_number(destinations[0])
                    if index is None or not last <= index < len(pdf.pages):
                        raise ValueError(f"invalid or unordered PDF destination for {page['id']}")
                    text = pdf.pages[index].extract_text().splitlines()
                    pattern = re.compile(rf"CHAPTER\s+0*{chapter[1]}\b", re.IGNORECASE)
                    if not any(pattern.fullmatch(line.strip()) for line in text):
                        raise ValueError(f"missing matching chapter heading at PDF destination for {page['id']}")
                    last = index + 1
                    mapped.append(last)
            rows.append({"logical_page": page["index"], "logical_page_id": page["id"], "physical_pages": mapped})
            if mapped:
                rows[-1]["method"] = "named destination with matching printed chapter heading"
        count = len(pdf.pages)
        if last and any(not row["physical_pages"] for row in rows):
            text = [""] + [f" {words(page.extract_text())} " for page in pdf.pages]
            verify_unnamed_pages(logical["pages"], rows, text)
    if not last:
        raise ValueError("retained PDF has no verified chapter destinations")
    return {"schema": "book-studio.pdf-page-map.v1", "logical_page_map_hash": logical["page_map_hash"],
            "pdf_sha256": edition.files[edition.proof_files[0]], "pdf_page_count": count,
            "logical_pages": rows, "method": {"page_assignment": "named destinations and unique bounded block matches"}}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edition_id")
    parser.add_argument("--store-dir", type=Path, required=True)
    args = parser.parse_args()
    try:
        result = named_page_map(FileEditionRepository(args.store_dir), args.edition_id)
    except (OSError, ImportError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
