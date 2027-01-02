#!/usr/bin/env python3
"""Durable 3D asset library under Asset Studio's declared storage.

Archives full asset-3d bundles (with every target file, receipt, preview and
manifest) as content-addressed objects plus a queryable catalog. The pipeline
can keep working in temporary workspaces; final assets are imported here so
they remain findable, verifiable and exportable by stable id.
"""
from __future__ import annotations

import argparse
import datetime as dt
import hashlib
import json
import mimetypes
import os
import re
import shutil
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCHEMA_CATALOG = "vrooli.asset-3d-library.catalog/v1"
SCHEMA_ASSET = "vrooli.asset-3d-library.asset/v1"


class LibraryError(Exception):
    pass


def default_store_dir() -> Path:
    override = os.environ.get("ASSET_STUDIO_3D_LIBRARY") or os.environ.get("ASSET_3D_LIBRARY_DIR")
    if override:
        return Path(override).expanduser().resolve()
    return Path.home() / ".vrooli" / "data" / "vrooli" / "asset-studio" / "asset-3d-library"


def utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def write_json_atomic(path: Path, value) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    tmp.replace(path)


def write_bytes_atomic(path: Path, data: bytes) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_bytes(data)
    tmp.replace(path)


def safe_slug(value: str) -> str:
    slug = re.sub(r"[^a-z0-9]+", "-", (value or "").strip().lower()).strip("-")
    return slug or "asset-3d"


class Asset3DLibrary:
    def __init__(self, store_dir: Path | str | None = None):
        self.dir = Path(store_dir).expanduser().resolve() if store_dir else default_store_dir()
        self.objects_dir = self.dir / "objects"
        self.assets_dir = self.dir / "assets"
        self.objects_dir.mkdir(parents=True, exist_ok=True)
        self.assets_dir.mkdir(parents=True, exist_ok=True)
        self.catalog_path = self.dir / "catalog.json"

    def put_object(self, data: bytes) -> str:
        digest = sha256_bytes(data)
        path = self.objects_dir / digest[:2] / digest
        if not path.exists():
            write_bytes_atomic(path, data)
        return digest

    def object_path(self, digest: str) -> Path:
        return self.objects_dir / digest[:2] / digest

    def object_bytes(self, digest: str) -> bytes:
        if not re.match(r"^[0-9a-f]{64}$", digest or ""):
            raise LibraryError(f"invalid object digest {digest!r}")
        path = self.object_path(digest)
        if not path.is_file():
            raise LibraryError(f"object {digest} is missing")
        data = path.read_bytes()
        if sha256_bytes(data) != digest:
            raise LibraryError(f"object {digest} failed its content hash check")
        return data

    def list_assets(self) -> list[dict]:
        return [json.loads(p.read_text(encoding="utf-8")) for p in sorted(self.assets_dir.glob("*.json"))]

    def get_asset(self, asset_id: str) -> dict:
        if not re.match(r"^[a-zA-Z0-9][a-zA-Z0-9._-]*$", asset_id):
            raise LibraryError(f"invalid asset id {asset_id!r}")
        path = self.assets_dir / f"{asset_id}.json"
        if not path.is_file():
            raise LibraryError(f"3D asset {asset_id!r} not found")
        return json.loads(path.read_text(encoding="utf-8"))

    def import_bundle(
        self,
        directory: Path | str,
        *,
        asset_id: str,
        title: str,
        tags: list[str] | None = None,
        source: str = "",
        notes: str = "",
        verification_path: Path | str | None = None,
    ) -> dict:
        src = Path(directory).expanduser().resolve()
        if not src.is_dir():
            raise LibraryError(f"bundle directory not found: {src}")
        aid = safe_slug(asset_id)
        if (self.assets_dir / f"{aid}.json").exists():
            raise LibraryError(f"3D asset {aid!r} already exists")
        files: dict[str, dict] = {}
        total_bytes = 0
        for path in sorted(src.rglob("*")):
            if not path.is_file() or path.is_symlink():
                continue
            rel = path.relative_to(src).as_posix()
            data = path.read_bytes()
            digest = self.put_object(data)
            files[rel] = {"object": digest, "sha256": digest, "bytes": len(data)}
            total_bytes += len(data)
        if not files:
            raise LibraryError(f"bundle contains no files: {src}")
        native_asset = {}
        asset_json_path = src / "asset.json"
        if asset_json_path.is_file():
            try:
                native_asset = json.loads(asset_json_path.read_text(encoding="utf-8"))
            except Exception:  # noqa: BLE001
                native_asset = {}
        verification = None
        verification_object = None
        vpath = Path(verification_path).expanduser().resolve() if verification_path else (src.parent / "verification.json")
        if vpath.is_file():
            vbytes = vpath.read_bytes()
            verification_object = self.put_object(vbytes)
            try:
                verification = json.loads(vbytes.decode("utf-8"))
            except Exception:  # noqa: BLE001
                verification = {"raw_object": verification_object}
        record = {
            "schema": SCHEMA_ASSET,
            "id": aid,
            "title": title or native_asset.get("title") or aid,
            "kind": native_asset.get("kind", "model-3d"),
            "status": "archived",
            "tags": sorted(set(tags or [])),
            "created_at": utc_now(),
            "source": {
                "path": source or str(src),
                "original_path": str(src),
                "imported_at": utc_now(),
                "notes": notes,
            },
            "native_manifest": {
                "schema": native_asset.get("schema", ""),
                "id": native_asset.get("id", ""),
                "title": native_asset.get("title", ""),
                "kind": native_asset.get("kind", ""),
                "route": (native_asset.get("route") or {}).get("id", ""),
                "license": native_asset.get("license", {}),
                "style_card": native_asset.get("style_card", {}),
                "brief": native_asset.get("brief", ""),
            },
            "files": files,
            "counts": {"files": len(files), "bytes": total_bytes},
            "verification": verification,
            "verification_object": verification_object,
        }
        write_json_atomic(self.assets_dir / f"{aid}.json", record)
        self.rebuild_catalog()
        return record

    def import_file(
        self,
        path: Path | str,
        *,
        asset_id: str,
        title: str,
        tags: list[str] | None = None,
        source: str = "",
        notes: str = "",
    ) -> dict:
        src = Path(path).expanduser().resolve()
        if not src.is_file():
            raise LibraryError(f"file not found: {src}")
        aid = safe_slug(asset_id)
        if (self.assets_dir / f"{aid}.json").exists():
            raise LibraryError(f"3D asset {aid!r} already exists")
        data = src.read_bytes()
        digest = self.put_object(data)
        rel = src.name
        record = {
            "schema": SCHEMA_ASSET,
            "id": aid,
            "title": title or src.name,
            "kind": "model-3d",
            "status": "archived",
            "tags": sorted(set(tags or [])),
            "created_at": utc_now(),
            "source": {
                "path": source or str(src),
                "original_path": str(src),
                "imported_at": utc_now(),
                "notes": notes,
            },
            "native_manifest": {"schema": "", "id": "", "title": "", "kind": "model-3d", "route": "", "license": {}},
            "files": {rel: {"object": digest, "sha256": digest, "bytes": len(data)}},
            "counts": {"files": 1, "bytes": len(data)},
            "verification": None,
            "verification_object": None,
        }
        write_json_atomic(self.assets_dir / f"{aid}.json", record)
        self.rebuild_catalog()
        return record

    def export_asset(self, asset_id: str, out_dir: Path | str) -> dict:
        record = self.get_asset(asset_id)
        out = Path(out_dir).expanduser().resolve()
        out.mkdir(parents=True, exist_ok=True)
        written = {}
        for rel, meta in record.get("files", {}).items():
            target = (out / rel).resolve()
            if out not in target.parents and target != out:
                raise LibraryError(f"unsafe bundle path {rel!r}")
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(self.object_bytes(meta["object"]))
            written[rel] = str(target)
        (out / "library-asset.json").write_text(json.dumps(record, indent=2) + "\n", encoding="utf-8")
        return written

    def rebuild_catalog(self) -> dict:
        assets = self.list_assets()
        catalog = {
            "schema": SCHEMA_CATALOG,
            "updated_at": utc_now(),
            "assets": assets,
            "counts": {
                "assets": len(assets),
                "files": sum(int(a.get("counts", {}).get("files", 0)) for a in assets),
                "bytes": sum(int(a.get("counts", {}).get("bytes", 0)) for a in assets),
                "objects": len(list(self.objects_dir.glob("*/*"))),
            },
        }
        write_json_atomic(self.catalog_path, catalog)
        return catalog

    def validate(self) -> dict:
        errors: list[str] = []
        referenced: set[str] = set()
        for asset in self.list_assets():
            aid = asset.get("id", "?")
            for rel, meta in asset.get("files", {}).items():
                obj = meta.get("object", "")
                referenced.add(obj)
                path = self.object_path(obj)
                if not path.is_file():
                    errors.append(f"asset {aid}: file {rel} object {obj} missing")
                elif sha256_bytes(path.read_bytes()) != obj:
                    errors.append(f"asset {aid}: file {rel} object {obj} failed hash check")
            if asset.get("verification_object"):
                referenced.add(asset["verification_object"])
                if not self.object_path(asset["verification_object"]).is_file():
                    errors.append(f"asset {aid}: verification object missing")
        stored = {p.name for p in self.objects_dir.glob("*/*") if p.is_file()}
        orphans = sorted(stored - referenced)
        return {
            "ok": not errors,
            "errors": errors,
            "counts": {
                "assets": len(self.list_assets()),
                "objects": len(stored),
                "orphan_objects": len(orphans),
            },
            "orphans": orphans,
        }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)
    store_parent = argparse.ArgumentParser(add_help=False)
    store_parent.add_argument("--store", help="asset-3d library directory (default: asset-studio storage asset-3d-library path)")

    imp = sub.add_parser("import-bundle", parents=[store_parent])
    imp.add_argument("directory")
    imp.add_argument("--asset-id", required=True)
    imp.add_argument("--title", required=True)
    imp.add_argument("--tags", default="")
    imp.add_argument("--source", default="")
    imp.add_argument("--notes", default="")
    imp.add_argument("--verification")

    impf = sub.add_parser("import-file", parents=[store_parent])
    impf.add_argument("file")
    impf.add_argument("--asset-id", required=True)
    impf.add_argument("--title", required=True)
    impf.add_argument("--tags", default="")
    impf.add_argument("--source", default="")
    impf.add_argument("--notes", default="")

    ls = sub.add_parser("list", parents=[store_parent])
    ls.add_argument("--query")
    ls.add_argument("--tags")
    ls.add_argument("--json", action="store_true")

    sh = sub.add_parser("show", parents=[store_parent])
    sh.add_argument("asset_id")
    sh.add_argument("--json", action="store_true")

    ex = sub.add_parser("export", parents=[store_parent])
    ex.add_argument("asset_id")
    ex.add_argument("out")

    val = sub.add_parser("validate", parents=[store_parent])
    reindex = sub.add_parser("reindex", parents=[store_parent])

    args = parser.parse_args()
    try:
        lib = Asset3DLibrary(getattr(args, "store", None))
        if args.cmd == "import-bundle":
            rec = lib.import_bundle(args.directory, asset_id=args.asset_id, title=args.title, tags=[t.strip() for t in args.tags.split(",") if t.strip()], source=args.source, notes=args.notes, verification_path=args.verification)
            print(json.dumps({"id": rec["id"], "title": rec["title"], "counts": rec["counts"], "store": str(lib.dir)}, indent=2))
            return 0
        if args.cmd == "import-file":
            rec = lib.import_file(args.file, asset_id=args.asset_id, title=args.title, tags=[t.strip() for t in args.tags.split(",") if t.strip()], source=args.source, notes=args.notes)
            print(json.dumps({"id": rec["id"], "title": rec["title"], "counts": rec["counts"], "store": str(lib.dir)}, indent=2))
            return 0
        if args.cmd == "list":
            assets = lib.list_assets()
            if args.query:
                q = args.query.lower()
                assets = [a for a in assets if q in json.dumps(a).lower()]
            if args.tags:
                wanted = {t.strip() for t in args.tags.split(",") if t.strip()}
                assets = [a for a in assets if wanted & set(a.get("tags", []))]
            if args.json:
                print(json.dumps({"assets": assets, "total": len(assets)}, indent=2))
            else:
                print(f"{len(assets)} 3D asset(s)")
                for a in assets:
                    print(f"{a['id']:<26} {a.get('kind',''):<12} {a.get('title','')[:44]:<44} files={a.get('counts',{}).get('files',0):<3} bytes={a.get('counts',{}).get('bytes',0)}")
            return 0
        if args.cmd == "show":
            rec = lib.get_asset(args.asset_id)
            print(json.dumps(rec if args.json else {k: rec.get(k) for k in ("id", "title", "kind", "tags", "source", "counts", "native_manifest", "files", "verification")}, indent=2))
            return 0
        if args.cmd == "export":
            print(json.dumps(lib.export_asset(args.asset_id, args.out), indent=2))
            return 0
        if args.cmd == "validate":
            result = lib.validate()
            print(json.dumps(result, indent=2))
            return 0 if result["ok"] else 1
        if args.cmd == "reindex":
            print(json.dumps(lib.rebuild_catalog()["counts"], indent=2))
            return 0
    except LibraryError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
