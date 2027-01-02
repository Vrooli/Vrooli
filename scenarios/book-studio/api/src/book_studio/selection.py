"""Track the currently selected editable edition and promote verified successors."""

import argparse
from contextlib import closing
import json
from pathlib import Path
import sqlite3

from .editions import FileEditionRepository
from .review import FileNoteRepository
from .revision import SOURCE_ANCHOR, prepare_chapter_draft


class EditionSelection:
    def __init__(self, editions: FileEditionRepository):
        self.editions = editions
        self.database = editions.root / ".selection.sqlite3"

    def _open(self) -> sqlite3.Connection:
        self.editions.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        connection = sqlite3.connect(self.database)
        connection.execute("""
            CREATE TABLE IF NOT EXISTS selected_edition (
                book TEXT PRIMARY KEY,
                edition_id TEXT NOT NULL
            )
        """)
        return connection

    def get(self, book: str) -> str | None:
        return self.current_by_book().get(book)

    def current_by_book(self) -> dict[str, str]:
        if not self.database.exists():
            return {}
        with closing(sqlite3.connect(self.database.as_uri() + "?mode=ro", uri=True)) as connection:
            return dict(connection.execute("SELECT book, edition_id FROM selected_edition"))

    def begin(self, edition_id: str) -> str:
        edition = self.editions.verify(edition_id)
        if edition.kind != "editable" or not edition.label:
            raise ValueError("selection requires a named editable edition")
        with closing(self._open()) as connection, connection:
            connection.execute(
                "INSERT INTO selected_edition(book, edition_id) VALUES (?, ?) ON CONFLICT(book) DO NOTHING",
                (edition.label, edition.identity),
            )
            row = connection.execute(
                "SELECT edition_id FROM selected_edition WHERE book = ?", (edition.label,),
            ).fetchone()
            return row[0]

    def promote(self, base_id: str, candidate_id: str) -> str:
        base = self.editions.verify(base_id)
        candidate = self.editions.verify(candidate_id)
        if (base.kind != "editable" or candidate.kind != "editable" or not base.label or
                candidate.label != base.label or candidate.identity == base.identity):
            raise ValueError("candidate must be a distinct editable edition of the same book")
        with self.editions.open_artifact(candidate_id, "review-origin.json") as artifact:
            origin = json.load(artifact)
        if (origin.get("base_edition_id") != base.identity or
                origin.get("base_source_sha256") != base.files["source.json"]):
            raise ValueError("candidate lineage does not match the selected base")
        source_anchor = origin.get("source_anchor", "")
        location = SOURCE_ANCHOR.fullmatch(source_anchor)
        if location is None:
            raise ValueError("candidate lineage has no editable source anchor")
        chapter, section = map(int, location.groups())
        with self.editions.open_artifact(candidate_id, "source.json") as artifact:
            candidate_source = json.load(artifact)
        try:
            replacement = candidate_source["chapters"][chapter - 1]["sections"][section - 1]["text"]
        except (IndexError, KeyError, TypeError) as error:
            raise ValueError("candidate source does not contain the note target") from error
        draft = prepare_chapter_draft(
            self.editions, FileNoteRepository(self.editions.root / ".review-notes"),
            base.identity, origin["note_id"], replacement,
        )
        if draft.source_anchor != source_anchor or draft.manuscript != candidate_source:
            raise ValueError("candidate contains changes outside its anchored revision")
        with closing(self._open()) as connection, connection:
            updated = connection.execute(
                "UPDATE selected_edition SET edition_id = ? WHERE book = ? AND edition_id = ?",
                (candidate.identity, base.label, base.identity),
            )
            if updated.rowcount == 1:
                return candidate.identity
            row = connection.execute(
                "SELECT edition_id FROM selected_edition WHERE book = ?", (base.label,),
            ).fetchone()
            if row and row[0] == candidate.identity:
                return candidate.identity
            raise ValueError("selected edition changed; reopen it before promoting")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", required=True, type=Path)
    commands = parser.add_subparsers(dest="command", required=True)
    show = commands.add_parser("show")
    show.add_argument("book")
    select = commands.add_parser("begin")
    select.add_argument("edition_id")
    promote = commands.add_parser("promote")
    promote.add_argument("base_id")
    promote.add_argument("candidate_id")
    args = parser.parse_args()
    selection = EditionSelection(FileEditionRepository(args.store_dir))
    try:
        if args.command == "show":
            edition = selection.get(args.book)
        elif args.command == "begin":
            edition = selection.begin(args.edition_id)
        else:
            edition = selection.promote(args.base_id, args.candidate_id)
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps({"selected_edition_id": edition}))


if __name__ == "__main__":
    main()
