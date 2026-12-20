#!/usr/bin/env python3
"""Poster compiler and durable poster library CLI (Graphics Studio)."""
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
if str(HERE.parent) not in sys.path:
    sys.path.insert(0, str(HERE.parent))

from poster_library.model import (  # noqa: E402
    FLOORS_CLI,
    LAYOUTS,
    REGISTRY,
    ROOT,
    PosterError,
    load_layouts,
    load_registry,
    pick_card,
    spec_for,
    validate,
)
from poster_library.store import LibraryError, PosterLibrary  # noqa: E402


def add_store_arg(parser: argparse.ArgumentParser) -> None:
    parser.add_argument("--store", help="poster library directory (default: graphics-studio storage posters path)")


def parse_tags(value: str | None) -> list[str]:
    if not value:
        return []
    return [t.strip() for t in value.split(",") if t.strip()]


def cmd_validate(_args) -> int:
    errors = validate()
    if errors:
        for e in errors:
            print("ERROR:", e, file=sys.stderr)
        return 1
    data = load_registry()
    layouts = load_layouts()
    print(
        f"ok: {len(data['archetypes'])} poster archetypes, {len(layouts['templates'])} layout templates, "
        f"{len(data['palettes'])} palettes, {len(data['typefaces'])} typefaces"
    )
    return 0


def cmd_pick(args) -> int:
    try:
        card = pick_card(load_registry(), args)
    except PosterError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    print(json.dumps({k: v for k, v in card.items() if k not in {"randomisation_note"}}, indent=2))
    return 0


def cmd_templates(_args) -> int:
    layouts = load_layouts()
    for tid, template in layouts["templates"].items():
        print(f"{tid:<26} art={template['art_mode']:<20} requires_art={str(template.get('requires_art')):<5} {template.get('label','')}")
    return 0


def cmd_compose(args) -> int:
    store = PosterLibrary(args.store)
    try:
        record = store.compose(
            title=args.title or args.headline,
            headline=args.headline,
            endline=args.endline or "",
            brand=args.brand or "",
            archetype=args.archetype,
            palette=args.palette,
            typeface=args.typeface,
            surface=args.surface,
            seed=args.seed,
            image=args.image,
            work_id=args.work_id,
            tags=parse_tags(args.tags),
            status=args.status,
            series=args.series or "",
            provenance_note=args.provenance or "",
            no_fail=args.no_fail,
            export_dir=Path(args.out) if args.out else None,
        )
    except (PosterError, LibraryError) as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    print(json.dumps(summarize_record(record), indent=2))
    return 0


def summarize_record(record: dict) -> dict:
    return {
        "id": record["id"],
        "work_id": record["work_id"],
        "version_number": record.get("version_number"),
        "title": record.get("title"),
        "status": record.get("status"),
        "kind": record.get("kind"),
        "style": record.get("style", {}),
        "files": record.get("files", {}),
        "floors": (record.get("floors") or {}).get("summary", {}),
        "parent_version_id": record.get("parent_version_id", ""),
        "tags": record.get("tags", []),
        "store": str(Path(record.get("_store", ""))) if record.get("_store") else "",
    }


def cmd_remix(args) -> int:
    store = PosterLibrary(args.store)
    try:
        record = store.remix(
            args.version_id,
            title=args.title or "",
            headline=args.headline or "",
            endline=args.endline if args.endline is not None else "",
            brand=args.brand or "",
            archetype=args.archetype or "",
            palette=args.palette or "",
            typeface=args.typeface or "",
            surface=args.surface or "",
            seed=args.seed,
            image=args.image or "",
            tags=parse_tags(args.tags),
            no_fail=args.no_fail,
            export_dir=Path(args.out) if args.out else None,
        )
    except (PosterError, LibraryError) as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    print(json.dumps(summarize_record(record), indent=2))
    return 0


def cmd_export(args) -> int:
    store = PosterLibrary(args.store)
    try:
        written = store.export_version(args.version_id, args.out)
    except LibraryError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    print(json.dumps(written, indent=2))
    return 0


def cmd_import(args) -> int:
    store = PosterLibrary(args.store)
    try:
        record = store.import_file(
            args.file,
            work_id=args.work_id,
            title=args.title,
            version_label=args.version_label,
            tags=parse_tags(args.tags),
            status=args.status,
            source=args.source or "",
            notes=args.notes or "",
            html_path=args.html,
            preview_path=args.preview,
            art_path=args.art,
            export_dir=Path(args.out) if args.out else None,
        )
    except LibraryError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    print(json.dumps(summarize_record(record), indent=2))
    return 0


def cmd_import_compiled(args) -> int:
    store = PosterLibrary(args.store)
    try:
        record = store.import_compiled(
            args.directory,
            work_id=args.work_id,
            title=args.title,
            tags=parse_tags(args.tags),
            status=args.status,
            art_path=args.art,
            provenance_note=args.provenance or "",
            export_dir=Path(args.out) if args.out else None,
        )
    except LibraryError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    print(json.dumps(summarize_record(record), indent=2))
    return 0


def cmd_list(args) -> int:
    store = PosterLibrary(args.store)
    works = {w["id"]: w for w in store.list_works()}
    versions = store.list_versions()
    if args.query:
        q = args.query.lower()
        versions = [v for v in versions if q in json.dumps({"title": v.get("title"), "id": v.get("id"), "tags": v.get("tags"), "style": v.get("style"), "copy": v.get("copy")}).lower()]
    if args.tags:
        wanted = set(parse_tags(args.tags))
        versions = [v for v in versions if wanted & set(v.get("tags", []))]
    if args.archetype:
        versions = [v for v in versions if v.get("style", {}).get("archetype") == args.archetype]
    if args.status:
        versions = [v for v in versions if v.get("status") == args.status]
    if args.json:
        print(json.dumps({"versions": versions, "total": len(versions)}, indent=2))
        return 0
    print(f"{len(versions)} poster version(s)")
    for v in sorted(versions, key=lambda x: (x.get("work_id", ""), int(x.get("version_number", 0)))):
        style = v.get("style", {})
        floor = (v.get("floors") or {}).get("summary", {})
        print(f"{v['id']:<34} {v.get('status',''):<8} {style.get('archetype',''):<24} {v.get('title','')[:48]:<48} floors={floor.get('fail', '-')}")
    return 0


def cmd_show(args) -> int:
    store = PosterLibrary(args.store)
    try:
        if (store.versions_dir / f"{args.id}.json").is_file():
            record = store.get_version(args.id)
        elif (store.works_dir / f"{args.id}.json").is_file():
            record = store.get_work(args.id)
        elif (store.showcases_dir / f"{args.id}.json").is_file():
            record = store.get_showcase(args.id)
        else:
            raise LibraryError(f"poster/version/work/showcase {args.id!r} not found")
    except LibraryError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    if args.json:
        print(json.dumps(record, indent=2))
    else:
        print(json.dumps(summarize_record(record) if "files" in record and "work_id" in record else record, indent=2))
    return 0


def cmd_showcase(args) -> int:
    if not args.showcase_cmd:
        print("usage: poster_library showcase create|list|show|export ...", file=sys.stderr)
        return 2
    store = PosterLibrary(args.store)
    if args.showcase_cmd == "create":
        try:
            record = store.showcase_create(
                title=args.title,
                version_ids=args.version or None,
                work_ids=args.work or None,
                tags=parse_tags(args.tags) if args.tags else None,
                cols=args.cols,
                width=args.width,
                showcase_id=args.id,
                note=args.note or "",
                export_dir=Path(args.out) if args.out else None,
            )
        except LibraryError as exc:
            print(f"ERROR: {exc}", file=sys.stderr)
            return 1
        print(json.dumps(record, indent=2))
        return 0
    if args.showcase_cmd == "list":
        showcases = store.list_showcases()
        if args.json:
            print(json.dumps({"showcases": showcases, "total": len(showcases)}, indent=2))
        else:
            print(f"{len(showcases)} showcase(s)")
            for s in showcases:
                meta = s.get("files", {}).get("sheet", {})
                print(f"{s['id']:<40} {s.get('title',''):<42} {meta.get('width','x')}x{meta.get('height','')} versions={len(s.get('version_ids', []))}")
        return 0
    if args.showcase_cmd == "show":
        try:
            record = store.get_showcase(args.showcase_id)
        except LibraryError as exc:
            print(f"ERROR: {exc}", file=sys.stderr)
            return 1
        print(json.dumps(record, indent=2))
        return 0
    if args.showcase_cmd == "export":
        try:
            written = store.export_showcase(args.showcase_id, args.out)
        except LibraryError as exc:
            print(f"ERROR: {exc}", file=sys.stderr)
            return 1
        print(json.dumps(written, indent=2))
        return 0
    return 2


def cmd_library(args) -> int:
    store = PosterLibrary(args.store)
    if args.library_cmd == "validate":
        result = store.validate()
        print(json.dumps(result, indent=2))
        return 0 if result["ok"] else 1
    if args.library_cmd == "reindex":
        print(json.dumps(store.rebuild_catalog()["counts"], indent=2))
        return 0
    if args.library_cmd == "stats":
        print(json.dumps(store.rebuild_catalog()["counts"], indent=2))
        return 0
    return 2


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)

    sub.add_parser("validate").set_defaults(func=cmd_validate)
    sub.add_parser("templates").set_defaults(func=cmd_templates)

    p = sub.add_parser("pick")
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--archetype")
    p.add_argument("--palette")
    p.add_argument("--typeface")
    p.add_argument("--surface", default="poster.feed")
    p.add_argument("--no-art", action="store_true")
    p.set_defaults(func=cmd_pick)

    c = sub.add_parser("compose")
    add_store_arg(c)
    c.add_argument("--work-id")
    c.add_argument("--title")
    c.add_argument("--headline", required=True)
    c.add_argument("--endline", default="")
    c.add_argument("--brand", default="VROOLI")
    c.add_argument("--archetype")
    c.add_argument("--palette")
    c.add_argument("--typeface")
    c.add_argument("--surface", default="poster.feed")
    c.add_argument("--seed", type=int, default=1)
    c.add_argument("--image")
    c.add_argument("--tags", default="")
    c.add_argument("--series", default="")
    c.add_argument("--status", default="review")
    c.add_argument("--provenance", default="")
    c.add_argument("--out", help="optional export folder for a copy of the rendered files")
    c.add_argument("--no-fail", action="store_true")
    c.set_defaults(func=cmd_compose)

    r = sub.add_parser("remix")
    add_store_arg(r)
    r.add_argument("version_id")
    r.add_argument("--title")
    r.add_argument("--headline")
    r.add_argument("--endline", default=None)
    r.add_argument("--brand")
    r.add_argument("--archetype")
    r.add_argument("--palette")
    r.add_argument("--typeface")
    r.add_argument("--surface")
    r.add_argument("--seed", type=int)
    r.add_argument("--image")
    r.add_argument("--tags", default="")
    r.add_argument("--out", help="optional export folder")
    r.add_argument("--no-fail", action="store_true")
    r.set_defaults(func=cmd_remix)

    e = sub.add_parser("export")
    add_store_arg(e)
    e.add_argument("version_id")
    e.add_argument("out")
    e.set_defaults(func=cmd_export)

    i = sub.add_parser("import")
    add_store_arg(i)
    i.add_argument("file")
    i.add_argument("--work-id", required=True)
    i.add_argument("--title", required=True)
    i.add_argument("--version-label", default="v1")
    i.add_argument("--tags", default="")
    i.add_argument("--status", default="legacy")
    i.add_argument("--source", default="")
    i.add_argument("--notes", default="")
    i.add_argument("--html")
    i.add_argument("--preview")
    i.add_argument("--art")
    i.add_argument("--out", help="optional export folder")
    i.set_defaults(func=cmd_import)

    ic = sub.add_parser("import-compiled")
    add_store_arg(ic)
    ic.add_argument("directory")
    ic.add_argument("--work-id", required=True)
    ic.add_argument("--title", required=True)
    ic.add_argument("--tags", default="")
    ic.add_argument("--status", default="review")
    ic.add_argument("--art")
    ic.add_argument("--provenance", default="")
    ic.add_argument("--out", help="optional export folder")
    ic.set_defaults(func=cmd_import_compiled)

    ls = sub.add_parser("list")
    add_store_arg(ls)
    ls.add_argument("--query")
    ls.add_argument("--tags", default="")
    ls.add_argument("--archetype")
    ls.add_argument("--status")
    ls.add_argument("--json", action="store_true")
    ls.set_defaults(func=cmd_list)

    sh = sub.add_parser("show")
    add_store_arg(sh)
    sh.add_argument("id")
    sh.add_argument("--json", action="store_true")
    sh.set_defaults(func=cmd_show)

    sc = sub.add_parser("showcase")
    add_store_arg(sc)
    sc.add_argument("showcase_cmd", choices=["create", "list", "show", "export"])
    sc.add_argument("showcase_id", nargs="?")
    sc.add_argument("out", nargs="?")
    sc.add_argument("--title", default="Poster showcase")
    sc.add_argument("--id")
    sc.add_argument("--version", action="append", help="poster version id to include (repeatable)")
    sc.add_argument("--work", action="append", help="work id to include latest version (repeatable)")
    sc.add_argument("--tags", default="")
    sc.add_argument("--cols", type=int, default=4)
    sc.add_argument("--width", type=int, default=1600)
    sc.add_argument("--note", default="")
    sc.add_argument("--json", action="store_true")
    sc.add_argument("--out")
    sc.set_defaults(func=cmd_showcase)

    lib = sub.add_parser("library")
    add_store_arg(lib)
    lib.add_argument("library_cmd", choices=["validate", "reindex", "stats"])
    lib.set_defaults(func=cmd_library)

    args = parser.parse_args()
    try:
        return args.func(args)
    except (PosterError, LibraryError) as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
