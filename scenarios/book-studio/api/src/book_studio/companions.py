"""Link a standalone lesson to an immutable PDF edition without rewriting it."""
import argparse
from hashlib import sha256
from pathlib import Path

from .editions import FileEditionRepository, SHA256, digest


def _external(root: Path, identity: str) -> Path | None:
    folder = root / ".companions" / identity
    if folder.resolve() != folder.absolute():
        return None
    matches = [file for file in folder.glob("*.html")
               if SHA256.fullmatch(file.stem) and not file.is_symlink() and file.is_file()]
    return matches[0] if len(matches) == 1 else None


def available(root: Path, identity: str) -> bool:
    try:
        edition = FileEditionRepository(root).get(identity)
        return "interactive.html" in edition.files or _external(root, identity) is not None
    except (OSError, ValueError):
        return False


def download(repository: FileEditionRepository, identity: str, destination: Path) -> dict:
    edition = repository.get(identity)
    if "interactive.html" in edition.files:
        expected = edition.files["interactive.html"]
        with repository.open_artifact(identity, "interactive.html") as stream:
            data = stream.read()
    else:
        path = _external(repository.root, identity)
        if path is None:
            raise ValueError("No unique companion for this edition")
        expected = path.stem
        data = path.read_bytes()
    if sha256(data).hexdigest() != expected:
        raise ValueError("Lesson checksum mismatch")
    with destination.open("xb") as output:
        output.write(data)
    return {"edition_id": identity, "sha256": expected, "destination": str(destination)}


def register(root: Path, identity: str, pdf: Path, html: Path) -> None:
    edition = FileEditionRepository(root).verify(identity)
    if digest(pdf) != edition.files[edition.proof_files[0]]:
        raise ValueError("PDF does not match retained edition")
    data = html.read_bytes()
    folder = root / ".companions" / identity
    if folder.resolve() != folder.absolute() or "interactive.html" in edition.files:
        raise ValueError("Invalid companion destination")
    folder.parent.mkdir(exist_ok=True)
    target = folder / (sha256(data).hexdigest() + ".html")
    if _external(root, identity) == target and target.read_bytes() == data:
        return
    folder.mkdir()
    target.write_bytes(data)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, required=True)
    parser.add_argument("edition_id")
    parser.add_argument("pdf", type=Path)
    parser.add_argument("html", type=Path)
    args = parser.parse_args()
    register(args.store_dir.resolve(), args.edition_id, args.pdf, args.html)
