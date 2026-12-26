"""Retain a publisher EPUB beside the verified print proof it accompanies."""

import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
from tempfile import TemporaryDirectory

from .editions import FileEditionRepository, RETAINED_MANIFEST, digest


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("base")
    parser.add_argument("epub", type=Path)
    parser.add_argument("--pdf-sha256", required=True)
    parser.add_argument("--epub-sha256", required=True)
    parser.add_argument("--listing", type=Path)
    parser.add_argument("--listing-sha256")
    parser.add_argument("--epubcheck", type=Path, required=True)
    parser.add_argument("--store-dir", type=Path, required=True)
    args = parser.parse_args()
    if bool(args.listing) != bool(args.listing_sha256):
        parser.error("--listing and --listing-sha256 must be supplied together")
    try:
        editions = FileEditionRepository(args.store_dir)
        base = editions.verify(args.base)
        if "publisher.epub" in base.files or (base.kind == "editable" and not base.version):
            raise ValueError("expected a retained proof with no publisher EPUB")
        if base.files[base.proof_files[0]] != args.pdf_sha256:
            raise ValueError("the base PDF does not match the publisher print proof")
        with TemporaryDirectory(prefix="book-studio-publisher-review-") as temporary:
            stage = Path(temporary)
            raw = (editions.root / base.identity / RETAINED_MANIFEST).read_bytes()
            if hashlib.sha256(raw).hexdigest() != base.identity:
                raise ValueError("retained edition manifest changed")
            document = json.loads(raw)
            for name in base.files:
                target = stage / name
                target.parent.mkdir(parents=True, exist_ok=True)
                with editions.open_artifact(base.identity, name) as source, target.open("wb") as out:
                    shutil.copyfileobj(source, out)
            epub = stage / "publisher.epub"
            shutil.copyfile(args.epub, epub)
            if digest(epub) != args.epub_sha256:
                raise ValueError("publisher EPUB SHA-256 mismatch")
            completed = subprocess.run(["java", "-jar", str(args.epubcheck.resolve(strict=True)), epub.name],
                                       cwd=stage, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                       timeout=60, check=True)
            report = stage / "publisher-epubcheck.txt"
            report.write_bytes(completed.stdout)
            origin = stage / "publisher-proof-origin.json"
            identities = {"source_edition_id": base.identity,
                          "interior_pdf_sha256": args.pdf_sha256,
                          "publisher_epub_sha256": args.epub_sha256}
            retained = [epub, report, origin]
            suffix = "publisher-review"
            if args.listing:
                listing = stage / "publisher-listing.md"
                shutil.copyfile(args.listing, listing)
                if digest(listing) != args.listing_sha256:
                    raise ValueError("publisher listing SHA-256 mismatch")
                identities["publisher_listing_sha256"] = args.listing_sha256
                retained.append(listing)
                suffix = "publisher-packet"
            origin.write_text(json.dumps(identities, sort_keys=True))
            if base.kind == "editable":
                document["version"] = f"{base.version}-{suffix}"
                files = document["files"]
            else:
                document["title"] = f"{base.label} · {suffix.replace('-', ' ')}"
                files = document["files_sha256"]
            for path in retained:
                files[path.name] = digest(path)
            manifest = stage / "manifest.json"
            manifest.write_text(json.dumps(document, ensure_ascii=False, sort_keys=True))
            edition = editions.import_package(manifest, digest(manifest))
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps({"edition_id": edition.identity, "source_edition_id": base.identity,
                      "publisher_epub_sha256": args.epub_sha256}))


if __name__ == "__main__":
    main()
