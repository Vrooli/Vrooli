"""Import a copy-only fixed-layout comparison against an exact retained base."""

import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory
from unicodedata import normalize
from zipfile import BadZipFile

from .editions import Edition, FIXED, FileEditionRepository, digest
from .review import FileNoteRepository, Reviews


def normalized_copy(text: str) -> str:
    return " ".join(normalize("NFKC", text).split())


def pdf_page_text(path: Path, expected_pages: int) -> list[str]:
    raw = subprocess.run(["pdftotext", str(path), "-"], check=True,
                         stdout=subprocess.PIPE, timeout=30).stdout
    pages = raw.decode("utf-8").split("\f")
    if len(pages) != expected_pages + 1 or pages[-1].strip():
        raise ValueError("PDF page count differs from the fixed-layout handoff")
    return [normalized_copy(page) for page in pages[:-1]]


def verify_pdf_copy(before: Path, after: Path, pages: int, changes: list[dict]) -> None:
    old, new = (pdf_page_text(proof, pages) for proof in (before, after))
    changed_pdf = {page for page, (a, b) in enumerate(zip(old, new), 1) if a != b}
    if changed_pdf != {row["candidate_page"] for row in changes}:
        raise ValueError(f"{after.name} text changes do not match the changed EPUB pages")
    for row in changes:
        page = row["candidate_page"]
        copy = row.get("copy")
        if not copy:
            raise ValueError(f"no verifiable EPUB wording change on page {page}")
        for version, extracted in (("before", old[page - 1]), ("after", new[page - 1])):
            expected = normalized_copy(" ".join(copy[version]))
            if not expected or f" {expected} " not in f" {extracted} ":
                raise ValueError(f"{after.name} {version} wording differs from the EPUB on page {page}")


def raster_changes(before: Path, after: Path, work: Path, expected_pages: int) -> set[int]:
    rendered = []
    for label, proof in (("base", before), ("candidate", after)):
        prefix = work / label
        subprocess.run(["pdftoppm", "-r", "72", "-png", str(proof), str(prefix)],
                       check=True, stdout=subprocess.DEVNULL, timeout=60)
        files = sorted(work.glob(f"{label}-*.png"))
        if len(files) != expected_pages:
            raise ValueError("rendered PDF page count differs from the fixed-layout handoff")
        rendered.append([digest(path) for path in files])
        for path in files:
            path.unlink()
    return {page for page, (a, b) in enumerate(zip(*rendered), 1) if a != b}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("--sha256", required=True)
    parser.add_argument("--base", required=True)
    parser.add_argument("--store-dir", type=Path, required=True)
    args = parser.parse_args()
    try:
        editions = FileEditionRepository(args.store_dir)
        base = editions.verify(args.base)
        candidate = Edition.read(args.manifest, args.sha256)
        manifest_bytes = args.manifest.read_bytes()
        if hashlib.sha256(manifest_bytes).hexdigest() != args.sha256:
            raise ValueError("candidate handoff changed during intake")
        document = json.loads(manifest_bytes)
        if document["schema"] != FIXED or "review-origin.json" in candidate.files:
            raise ValueError("expected a new fixed-layout page handoff")
        with TemporaryDirectory(prefix="book-studio-fixed-copy-") as temporary:
            root = Path(temporary)
            stage = root / "candidate"
            stage.mkdir()
            for name in candidate.files:
                source = args.manifest.parent / name
                target = stage / name
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(source, target)
            origin = stage / "review-origin.json"
            origin.write_text(json.dumps({"base_edition_id": base.identity}))
            document["files_sha256"]["review-origin.json"] = digest(origin)
            manifest = stage / "manifest.json"
            manifest.write_text(json.dumps(document, ensure_ascii=False, sort_keys=True))
            identity = digest(manifest)
            scratch = FileEditionRepository(root / "editions")
            scratch.import_package(manifest, identity)
            shutil.copytree(editions.root / base.identity, scratch.root / base.identity)
            changes = Reviews(scratch, FileNoteRepository(root / "notes")).revision_pages(identity)
            if not changes:
                raise ValueError("fixed-layout copy comparison contains no changed pages")
            old = scratch.root / base.identity
            new = scratch.root / identity
            expected_changes = {row["candidate_page"] for row in changes}
            raster_pairs = [(old / base.proof_files[0], new / candidate.proof_files[0])]
            press = "press-interior.pdf"
            if (press in base.files) != (press in candidate.files):
                raise ValueError("fixed-layout candidate must retain the base press proof format")
            if press in base.files:
                raster_pairs.append((old / press, new / press))
            if base.files.get("press-cover.pdf") != candidate.files.get("press-cover.pdf"):
                raise ValueError("fixed-layout copy revision changes the press cover")
            for old_pdf, new_pdf in raster_pairs:
                verify_pdf_copy(old_pdf, new_pdf, len(base.pages), changes)
                if raster_changes(old_pdf, new_pdf, root, len(base.pages)) != expected_changes:
                    raise ValueError(f"rendered {new_pdf.name} changes do not match the EPUB pages")
            editions.import_package(manifest, identity)
    except (OSError, ValueError, KeyError, TypeError, BadZipFile, subprocess.SubprocessError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps({"edition_id": identity, "base_edition_id": base.identity, "pages": changes}))


if __name__ == "__main__":
    main()
