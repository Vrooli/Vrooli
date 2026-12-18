"""Prepare one owner-authored text change from an exact retained review note."""

import argparse
from dataclasses import asdict, dataclass
import json
from pathlib import Path
import re
import sys
from typing import Any

from .editions import FileEditionRepository
from .review import FileNoteRepository, NoteRepository

SOURCE_ANCHOR = re.compile(r"chapter-([1-9][0-9]*)/section-([1-9][0-9]*)")
MAX_TEXT_LENGTH = 4_000


@dataclass(frozen=True)
class ChapterDraft:
    edition_id: str
    note_id: str
    source_sha256: str
    source_anchor: str
    manuscript: dict[str, Any]


def prepare_chapter_draft(
    editions: FileEditionRepository, notes: NoteRepository, edition_id: str,
    note_id: str, replacement: str,
) -> ChapterDraft:
    edition = editions.get(edition_id)
    if edition.kind != "editable":
        raise ValueError("chapter drafts require an editable edition")
    matching = [note for note in notes.list(edition.identity) if note.id == note_id]
    if len(matching) != 1 or matching[0].edition_id != edition.identity or not matching[0].block_id:
        raise ValueError("note does not identify a block on this edition")
    note = matching[0]
    with editions.open_artifact(edition_id, "page-map.json") as stream:
        page_map = json.load(stream)
    blocks = [
        block for page in page_map["pages"] if page["index"] == note.page
        for block in page["blocks"] if block["id"] == note.block_id
    ]
    if len(blocks) != 1:
        raise ValueError("review block is missing or ambiguous in the retained page map")
    anchor = blocks[0].get("attrs", {}).get("data-source-id", "")
    location = SOURCE_ANCHOR.fullmatch(anchor)
    if location is None:
        raise ValueError("review block has no editable chapter source anchor")
    chapter_number, section_number = map(int, location.groups())
    with editions.open_artifact(edition_id, "source.json") as stream:
        source = json.load(stream)
    try:
        block = source["chapters"][chapter_number - 1]["sections"][section_number - 1]
    except (IndexError, KeyError, TypeError) as error:
        raise ValueError("review block does not identify a manuscript section") from error
    if block["type"] not in {"paragraph", "subheading"}:
        raise ValueError("review block is not an editable text section")
    text = replacement.strip()
    if not text or len(text) > MAX_TEXT_LENGTH or text == block["text"]:
        raise ValueError("replacement must change the retained text and fit within 4,000 characters")
    block["text"] = text
    return ChapterDraft(edition.identity, note.id, edition.files["source.json"], anchor, source)


def verify_export(
    editions: FileEditionRepository, notes: NoteRepository, exported: dict[str, Any],
) -> ChapterDraft:
    location = SOURCE_ANCHOR.fullmatch(exported["source_anchor"])
    if location is None:
        raise ValueError("draft export does not identify a chapter section")
    chapter, section = map(int, location.groups())
    try:
        replacement = exported["manuscript"]["chapters"][chapter - 1]["sections"][section - 1]["text"]
    except (IndexError, KeyError, TypeError) as error:
        raise ValueError("draft export does not contain the replacement text") from error
    if not isinstance(replacement, str):
        raise ValueError("draft replacement must be text")
    draft = prepare_chapter_draft(editions, notes, exported["edition_id"], exported["note_id"], replacement)
    if asdict(draft) != exported:
        raise ValueError("draft export does not match the retained base and single anchored replacement")
    return draft


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", required=True, type=Path)
    parser.add_argument("edition_id", nargs="?")
    parser.add_argument("note_id", nargs="?")
    parser.add_argument("--render-source", type=Path, help="verify a downloaded draft and emit engine manuscript JSON")
    args = parser.parse_args()
    editions = FileEditionRepository(args.store_dir)
    notes = FileNoteRepository(args.store_dir / ".review-notes")
    if args.render_source and (args.edition_id or args.note_id):
        parser.error("--render-source requires only the downloaded draft")
    if not args.render_source and not (args.edition_id and args.note_id):
        parser.error("edition and note IDs are required when preparing a new draft")
    try:
        if args.render_source:
            draft = verify_export(editions, notes, json.loads(args.render_source.read_bytes()))
            result = draft.manuscript
        else:
            replacement = sys.stdin.read(MAX_TEXT_LENGTH + 1)
            if len(replacement) > MAX_TEXT_LENGTH:
                raise ValueError("replacement exceeds 4,000 characters")
            result = asdict(prepare_chapter_draft(editions, notes, args.edition_id, args.note_id, replacement))
    except (OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
