#!/usr/bin/env python3
"""Integrity, backup and recovery operations for the Content Desk outreach domain.

This is the maturity/ops surface: it verifies registry/DB consistency, links,
packets, privacy and backups; creates portable verified backup bundles in the
scenario's declared data storage; and restores only into a staging directory
after verification. It never sends, approves or touches private stores.
"""
from __future__ import annotations

import hashlib
import json
import os
import re
import sqlite3
import tempfile
import zipfile
from pathlib import Path

import outreach_store as store

REPO_ROOT = store.SCENARIO.parents[1]
MANIFEST_PATH = store.OUTREACH / "manifest.json"
DEFAULT_BACKUP_DIR = store.SCENARIO / "data" / "outreach" / "backups"
SKIP_TOP = {"outreach.db", "outreach.db-wal", "outreach.db-shm", "backups", "__pycache__"}


def _sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def load_manifest(path: Path | None = None) -> dict:
    return json.loads((path or MANIFEST_PATH).read_text())


def _workspace_path(raw: str) -> Path:
    return Path(os.path.expanduser(raw))


def _iter_outreach_files() -> list[Path]:
    out = []
    for p in sorted(store.OUTREACH.rglob("*")):
        if not p.is_file():
            continue
        rel = p.relative_to(store.OUTREACH)
        if rel.parts and rel.parts[0] in SKIP_TOP:
            continue
        if "__pycache__" in rel.parts:
            continue
        out.append(p)
    return out


def create_backup(conn: sqlite3.Connection, out_path: Path | None = None) -> dict:
    """Create a verified backup zip containing consistent DB + all tracked outreach files."""
    store.ensure_db(conn)
    if out_path is None:
        DEFAULT_BACKUP_DIR.mkdir(parents=True, exist_ok=True)
        stamp = store.utcnow().replace(":", "").replace("-", "").replace("T", "T").replace("Z", "Z")
        stamp = re.sub(r"[^0-9TZ]", "", stamp)
        out_path = DEFAULT_BACKUP_DIR / f"outreach-backup-{stamp}.zip"
    out_path = Path(out_path)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    created_at = store.utcnow()
    status = store.db_status(conn, store.OUTREACH)
    manifest = {
        "schema": "vrooli.outreach.backup/v1",
        "created_at": created_at,
        "schema_version": store.SCHEMA_VERSION,
        "owner_scenario": "content-desk",
        "private_stores_included": False,
        "excluded_private_paths": [
            "~/private/scryr/prospects/outreach-pack-20261215.json",
            "~/private/marketing/operator-setup.json",
        ],
        "db_counts": {k: status.get(k) for k in (
            "campaigns", "leads", "sequences", "prepared_packets", "suppressions",
            "events", "response_drafts", "outcomes", "experiments", "experiment_assignments",
            "approvals", "deliveries",
        )},
        "files": [],
    }
    with tempfile.TemporaryDirectory(prefix="outreach-backup-") as tmp:
        tmp_path = Path(tmp)
        db_copy = tmp_path / "outreach.db"
        dst = sqlite3.connect(str(db_copy))
        try:
            conn.backup(dst)
        finally:
            dst.close()
        files = [("outreach.db", db_copy)]
        for p in _iter_outreach_files():
            files.append(("files/" + str(p.relative_to(store.OUTREACH)), p))
        for arcname, path in files:
            data = path.read_bytes()
            manifest["files"].append({
                "path": arcname,
                "bytes": len(data),
                "sha256": _sha256_bytes(data),
            })
        with zipfile.ZipFile(out_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            for arcname, path in files:
                zf.write(path, arcname)
            zf.writestr("backup-manifest.json", json.dumps(manifest, indent=2, ensure_ascii=False) + "\n")
    verify = verify_backup(out_path)
    return {
        "path": str(out_path),
        "bytes": out_path.stat().st_size,
        "files": len(manifest["files"]),
        "created_at": created_at,
        "schema_version": store.SCHEMA_VERSION,
        "verified": verify["ok"],
        "verification": verify,
    }


def verify_backup(bundle_path: Path | str) -> dict:
    path = Path(bundle_path)
    errors: list[str] = []
    files_checked = 0
    db_integrity = None
    schema_version = None
    if not path.exists():
        return {"ok": False, "errors": [f"backup not found: {path}"], "files": 0}
    try:
        with zipfile.ZipFile(path, "r") as zf:
            names = set(zf.namelist())
            if "backup-manifest.json" not in names:
                return {"ok": False, "errors": ["backup-manifest.json missing"], "files": 0}
            manifest = json.loads(zf.read("backup-manifest.json"))
            if manifest.get("schema") != "vrooli.outreach.backup/v1":
                errors.append("wrong backup manifest schema")
            if manifest.get("private_stores_included") is not False:
                errors.append("backup manifest does not exclude private stores")
            schema_version = manifest.get("schema_version")
            listed = set()
            for entry in manifest.get("files") or []:
                arc = entry.get("path")
                if not arc or arc in listed:
                    errors.append(f"invalid/duplicate manifest entry: {arc}")
                    continue
                listed.add(arc)
                if arc not in names:
                    errors.append(f"missing from zip: {arc}")
                    continue
                data = zf.read(arc)
                if len(data) != entry.get("bytes"):
                    errors.append(f"size mismatch: {arc}")
                if _sha256_bytes(data) != entry.get("sha256"):
                    errors.append(f"sha256 mismatch: {arc}")
                files_checked += 1
            extra = sorted(names - listed - {"backup-manifest.json"})
            if extra:
                errors.append(f"unlisted files in zip: {', '.join(extra[:5])}")
            if "outreach.db" not in names:
                errors.append("outreach.db missing")
            else:
                with tempfile.TemporaryDirectory(prefix="outreach-verify-") as tmp:
                    db_path = Path(tmp) / "outreach.db"
                    db_path.write_bytes(zf.read("outreach.db"))
                    try:
                        c = sqlite3.connect(str(db_path))
                        row = c.execute("PRAGMA integrity_check").fetchone()
                        db_integrity = row[0] if row else "unknown"
                        if db_integrity != "ok":
                            errors.append(f"sqlite integrity_check: {db_integrity}")
                        meta = c.execute("SELECT value FROM meta WHERE key='schema_version'").fetchone()
                        if not meta or meta[0] != schema_version:
                            errors.append("db schema_version does not match backup manifest")
                        c.close()
                    except Exception as exc:
                        errors.append(f"backup db unreadable: {exc}")
    except zipfile.BadZipFile:
        errors.append("not a valid zip file")
    except Exception as exc:
        errors.append(f"backup verification error: {exc}")
    return {"ok": not errors, "errors": errors, "files": files_checked,
            "schema_version": schema_version, "database_integrity": db_integrity}


def restore_backup(bundle_path: Path | str, to_dir: Path | str, *, force: bool = False) -> dict:
    verify = verify_backup(bundle_path)
    if not verify["ok"]:
        raise ValueError("backup verification failed: " + "; ".join(verify["errors"]))
    path = Path(bundle_path)
    target = Path(to_dir).expanduser()
    if target.exists() and any(target.iterdir()) and not force:
        raise ValueError(f"restore target is not empty: {target} (pass --force to overwrite)")
    target.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(path, "r") as zf:
        manifest = json.loads(zf.read("backup-manifest.json"))
        for entry in manifest.get("files") or []:
            arc = entry["path"]
            if arc == "outreach.db":
                dest = target / "outreach.db"
            elif arc.startswith("files/"):
                rel = Path(arc[len("files/"):])
                if rel.is_absolute() or ".." in rel.parts:
                    raise ValueError(f"unsafe backup path: {arc}")
                dest = target / rel
            else:
                raise ValueError(f"unexpected backup path: {arc}")
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(zf.read(arc))
        (target / "backup-manifest.json").write_bytes(zf.read("backup-manifest.json"))
    # Verify extracted files against manifest.
    extracted_errors = []
    for entry in manifest.get("files") or []:
        arc = entry["path"]
        dest = target / "outreach.db" if arc == "outreach.db" else target / Path(arc[len("files/"):])
        if not dest.exists() or _sha256_file(dest) != entry.get("sha256"):
            extracted_errors.append(arc)
    if extracted_errors:
        raise ValueError("extracted files failed hash verification: " + ", ".join(extracted_errors[:5]))
    return {"restored_to": str(target), "files": len(manifest.get("files") or []),
            "verified": True, "schema_version": manifest.get("schema_version")}


def doctor(
    conn: sqlite3.Connection,
    *,
    manifest_path: Path | None = None,
    include_workspace: bool = True,
    include_backup: bool = True,
) -> dict:
    store.ensure_db(conn)
    errors: list[str] = []
    warnings: list[str] = []
    checks: list[dict] = []

    def check(name: str, ok: bool, detail: str = "", severity: str = "error") -> None:
        status = "pass" if ok else severity
        checks.append({"check": name, "status": status, "detail": detail})
        if not ok:
            (errors if severity == "error" else warnings).append(f"{name}: {detail}")

    # DB integrity/schema.
    integrity = conn.execute("PRAGMA integrity_check").fetchone()[0]
    check("sqlite_integrity", integrity == "ok", integrity)
    fk = conn.execute("PRAGMA foreign_key_check").fetchall()
    check("sqlite_foreign_keys", not fk, f"{len(fk)} violations")
    meta = conn.execute("SELECT value FROM meta WHERE key='schema_version'").fetchone()
    db_schema = meta["value"] if meta else ""
    check("schema_version", db_schema == store.SCHEMA_VERSION, f"db={db_schema} expected={store.SCHEMA_VERSION}")
    mig = conn.execute("SELECT MAX(version) AS v FROM schema_migrations").fetchone()
    check("schema_migrations", bool(mig and int(mig["v"] or 0) >= int(store.SCHEMA_VERSION)), f"max={mig['v'] if mig else None}")
    check("schema_file", store.SCHEMA_PATH.exists(), str(store.SCHEMA_PATH))
    check("schema_sql_idempotent", "CREATE TABLE IF NOT EXISTS" in store.schema_sql(), "schema file uses IF NOT EXISTS")

    # Registry <-> DB consistency.
    campaigns = store.load_campaigns_dir(store.OUTREACH)
    seqs = store.load_sequences_dir(store.OUTREACH)
    db_campaigns = {r["id"] for r in conn.execute("SELECT id FROM campaigns").fetchall()}
    check("campaign_ids_match", set(campaigns) == db_campaigns,
          f"registry={sorted(campaigns)} db={sorted(db_campaigns)}")
    for cid, c in campaigns.items():
        reg_ids = sorted(l.get("lead_id") for l in c.get("leads", []) if l.get("lead_id"))
        db_ids = sorted(r["lead_id"] for r in conn.execute("SELECT lead_id FROM leads WHERE campaign_id=?", (cid,)).fetchall())
        check(f"leads_match:{cid}", reg_ids == db_ids, f"registry={len(reg_ids)} db={len(db_ids)}")
        for seq_id in c.get("sequence_ids", []):
            stem = seq_id.removeprefix("scryr-")
            check(f"sequence_ref:{cid}:{seq_id}", stem in seqs, "referenced sequence file missing")
        for asset in c.get("proof_assets", []):
            p = asset.get("path") if isinstance(asset, dict) else str(asset)
            if p:
                check(f"proof_ref:{cid}:{Path(p).name}", (REPO_ROOT / p).exists(), p)
    db_seqs = {r["id"]: r["sha256"] for r in conn.execute("SELECT id, sha256 FROM sequences").fetchall()}
    check("sequence_ids_match", set(seqs) == set(db_seqs), f"registry={len(seqs)} db={len(db_seqs)}")
    for sid in sorted(seqs):
        path = next(store.OUTREACH.joinpath("sequences").rglob(f"{sid}.json"), None)
        if not path:
            check(f"sequence_file:{sid}", False, "file not found")
            continue
        expected = _sha256_bytes(path.read_bytes())
        actual = db_seqs.get(sid)
        check(f"sequence_hash:{sid}", actual == expected, "DB hash matches file" if actual == expected else "DB hash drift; run db sync")

    # Required files/dirs from manifest.
    required = [
        MANIFEST_PATH, store.OUTREACH / "INDEX.md", store.OUTREACH / "README.md",
        store.OUTREACH / "operator-setup.example.json", store.OUTREACH / "suppressions.json",
        store.OUTREACH / "rules" / "register.json", store.OUTREACH / "sources" / "registry.json",
        store.OUTREACH / "schema" / "schema-v4.sql", store.OUTREACH / "qualification" / "state-2026-12-15.json",
        store.OUTREACH / "dashboard" / "index.html", store.OUTREACH / "dashboard" / "dashboard.json",
        store.OUTREACH / "planning" / "README.md", store.OUTREACH / "planning" / "opportunities.json",
        store.OUTREACH / "planning" / "schedule.json", store.OUTREACH / "planning" / "model.json",
        store.OUTREACH / "proof" / "money-sprint-plan" / "index.html",
        store.OUTREACH / "proof" / "proposed-posts" / "README.md",
        store.OUTREACH / "proof" / "proposed-posts" / "posts.json",
        store.OUTREACH / "proof" / "content-sample-month" / "index.html",
        store.SCENARIO / "docs" / "domains" / "outreach" / "README.md",
        store.SCENARIO / "docs" / "domains" / "outreach" / "DATA.md",
        REPO_ROOT / "docs" / "marketing" / "evidence" / "outreach" / "README.md",
    ]
    for p in required:
        check(f"file_exists:{p.name}", p.exists(), str(p))

    # Packet folders and lead references.
    for packet in sorted((store.OUTREACH / "prepared").glob("*/*/packet.md")):
        cid, lid = packet.parts[-3], packet.parts[-2]
        folder = packet.parent
        ok = all((folder / n).exists() for n in ("packet.md", "draft.request.template.json", "review.request.template.json"))
        check(f"packet_files:{cid}/{lid}", ok, str(folder))
        check(f"packet_lead:{cid}/{lid}", bool(store.get_lead(conn, cid, lid)), "lead exists in DB")
    for packet in sorted((store.OUTREACH / "responses").glob("*/*/*/packet.md")):
        cid, lid = packet.parts[-4], packet.parts[-3]
        folder = packet.parent
        ok = all((folder / n).exists() for n in ("packet.md", "draft.request.template.json", "review.request.template.json"))
        check(f"reply_packet_files:{cid}/{lid}/{packet.parts[-2]}", ok, str(folder))

    # Manifest link inventory.
    manifest = load_manifest(manifest_path or MANIFEST_PATH)
    for raw in manifest.get("canonical_docs", []):
        check(f"link:canonical:{Path(raw).name}", (REPO_ROOT / raw).exists(), raw)
    links = manifest.get("links") or {}
    for raw in links.get("playbooks") or []:
        check(f"link:playbook:{Path(raw).name}", (REPO_ROOT / raw).exists(), raw)
    if links.get("evidence_index"):
        check("link:evidence_index", (REPO_ROOT / links["evidence_index"]).exists(), links["evidence_index"])
    for raw in links.get("prose_studio_situations") or []:
        check(f"link:prose:{Path(raw).name}", (REPO_ROOT / raw).exists(), raw)
    for group, strict in (("portfolio_lines", include_workspace), ("research_topics", include_workspace)):
        for item in links.get(group) or []:
            p = _workspace_path(item["path"])
            if strict:
                check(f"workspace:{item.get('objective') or item.get('topic')}", p.exists(), str(p))
            else:
                checks.append({"check": f"workspace:{item.get('objective') or item.get('topic')}", "status": "skipped", "detail": str(p)})
    for key, raw in (manifest.get("paths") or {}).items():
        if raw.startswith("~"):
            p = _workspace_path(raw)
            if key == "operator_setup_private":
                checks.append({"check": "operator_setup_private", "status": "info",
                               "detail": "present" if p.exists() else "absent (operator action required)"})
            elif include_workspace:
                check(f"private_path:{key}", p.exists(), str(p), severity="warning")
        elif key == "backup_runtime_dir":
            continue
        else:
            p = REPO_ROOT / raw
            check(f"path:{key}", p.exists(), str(p))

    # Privacy scan (lazy import avoids circular import).
    try:
        import outreach as outreach_cli
        hits, pr_errors = outreach_cli.privacy_scan()
        if any("private store unavailable" in e for e in pr_errors):
            check("privacy_scan", True, "private store unavailable; comparison skipped", severity="warning")
        else:
            check("privacy_scan", not pr_errors, "; ".join(pr_errors[:3]) or "clean")
    except Exception as exc:
        check("privacy_scan", False, f"could not run privacy scan: {exc}", severity="warning")

    # Dated plan/model/schedule/proposed-post validation.
    try:
        import outreach_planning as planning_mod
        plan_errors = planning_mod.validate(conn)
        check("planning_validate", not plan_errors, "; ".join(plan_errors[:3]) or "ok")
    except Exception as exc:
        check("planning_validate", False, f"planning validation error: {exc}")

    # Latest backup verification.
    if include_backup:
        backups = sorted(DEFAULT_BACKUP_DIR.glob("outreach-backup-*.zip")) if DEFAULT_BACKUP_DIR.exists() else []
        if not backups:
            check("latest_backup", False, f"no backup yet in {DEFAULT_BACKUP_DIR}", severity="warning")
        else:
            latest = backups[-1]
            v = verify_backup(latest)
            check("latest_backup", v["ok"], f"{latest.name}: {len(v['errors'])} errors" if not v["ok"] else latest.name)

    status = "errors" if errors else ("warnings" if warnings else "ok")
    return {
        "schema": "vrooli.outreach.doctor/v1",
        "generated_at": store.utcnow(),
        "status": status,
        "errors": errors,
        "warnings": warnings,
        "checks": checks,
        "external_effects": "none",
    }
