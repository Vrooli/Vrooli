"""Read-only cross-store proof index for the portfolio.

Ownership stays where it already is: scenario stores own bytes, deliverable records own exact-version
judgements, and this module joins them by content hash or logical id. It never copies an artifact.
"""
from __future__ import annotations

import argparse
import datetime as dt
import json
import os
import sqlite3
import sys
from collections import Counter, defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
DELIVERABLE_TOOLS = HERE.parent / "deliverable-records"
if str(DELIVERABLE_TOOLS) not in sys.path:
    sys.path.insert(0, str(DELIVERABLE_TOOLS))

import deliverable_records as records  # noqa: E402


def _date(value):
    if not value:
        return None
    if isinstance(value, (int, float)):
        return dt.datetime.fromtimestamp(value, dt.timezone.utc).date().isoformat()
    text = str(value).strip()
    if not text:
        return None
    try:
        return dt.datetime.fromisoformat(text.replace("Z", "+00:00")).date().isoformat()
    except ValueError:
        try:
            return dt.date.fromisoformat(text[:10]).isoformat()
        except ValueError:
            return None


def _mtime_date(path):
    try:
        return dt.datetime.fromtimestamp(Path(path).stat().st_mtime, dt.timezone.utc).date().isoformat()
    except OSError:
        return None


def _load_json(path):
    path = Path(path)
    if not path.is_file():
        return None
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None


def load_deliverables(runtime_home, portfolio):
    """Scan exact-version deliverable records and summarize their review and partner state."""
    inventory = records.scan_portfolio(Path(runtime_home), portfolio=Path(portfolio) if portfolio else None)
    entries = []
    for entry in inventory["entries"]:
        manifest = entry["manifest"]
        verdict = records.effective_verdict(entry) if entry.get("status") == "verified" else None
        choice = records.partner_choice(entry) if entry.get("status") == "verified" else None
        scores = records.scores(entry) if entry.get("status") == "verified" else {}
        operator_score = (scores.get("operator") or {}).get("score")
        critic_score = None
        for event in reversed(entry.get("critiques") or []):
            if str(event.get("judge") or "").startswith("critic:") and event.get("score") is not None:
                critic_score = event["score"]
                break
        entries.append({
            "source": "deliverable-records",
            "deliverable_id": manifest.get("deliverable_id"),
            "version": manifest.get("version"),
            "title": manifest.get("title"),
            "summary": entry.get("summary") or manifest.get("summary"),
            "kind": manifest.get("kind"),
            "group": records.kind_info(manifest.get("kind"))["group"],
            "operator_review": records.kind_info(manifest.get("kind"))["operator_review"],
            "line": manifest.get("line"),
            "at": manifest.get("at"),
            "status": entry.get("status"),
            "decision": (verdict or {}).get("decision"),
            "operator_score": operator_score,
            "critic_score": critic_score,
            "partner": (choice or {}).get("partner", {}).get("show") if choice else None,
            "partner_summary": manifest.get("partner_summary"),
            "weekly_outcome": manifest.get("weekly_outcome"),
            "review_requested": bool(manifest.get("review_requested")),
            "review_prompt": manifest.get("review_prompt"),
            "sha256": manifest.get("sha256"),
            "parts": [{"role": p.get("role"), "sha256": p.get("sha256"), "bytes": p.get("bytes")}
                      for p in manifest.get("parts", [])],
            "owner": entry.get("owner"),
            "path": entry.get("path"),
            "manifest_path": entry.get("manifest_path"),
            "issues": [],
        })
    issues = inventory.get("issues", [])
    return {"entries": entries, "issues": issues, "withdrawn": inventory.get("withdrawn", [])}


def _deliverable_index(deliverables):
    by_hash = defaultdict(list)
    by_identity = defaultdict(list)
    for entry in deliverables:
        ref = f"{entry.get('deliverable_id')}@{entry.get('version')}"
        by_identity[entry.get("deliverable_id")].append(entry)
        if entry.get("sha256"):
            by_hash[entry["sha256"]].append(ref)
        for part in entry.get("parts", []):
            if part.get("sha256"):
                by_hash[part["sha256"]].append(ref)
    return by_hash, by_identity


def _matches(refs):
    return sorted(set(refs))


def load_book_studio(runtime_home, book_store=None, book_proofs=None):
    """Read Book Studio's retained edition catalog and derived proof-library index."""
    home = Path(runtime_home).expanduser()
    store = Path(book_store).expanduser() if book_store else home / "data" / "vrooli" / "book-studio" / "editions"
    proofs_root = Path(book_proofs).expanduser() if book_proofs else home / "cache" / "vrooli" / "book-studio" / "proofs"
    catalog = _load_json(store / "catalog.json")
    proof_index = _load_json(proofs_root / "index.json") or {}
    proofs = {row.get("proof_id") or row.get("edition_id"): row
              for row in proof_index.get("proofs", []) if isinstance(row, dict)}
    books = []
    if isinstance(catalog, dict):
        for book in catalog.get("books", []):
            if isinstance(book, dict):
                books.append(book)
    editions = []
    for book in books:
        for row in book.get("editions", []):
            edition_id = row.get("edition_id")
            path = row.get("store_path")
            proof = proofs.get(edition_id)
            detail = _load_json(proofs_root / str(edition_id) / "proof.json") if proof else None
            at = None
            if detail and detail.get("updated_at"):
                at = _date(detail["updated_at"])
            elif proof and proof.get("updated_at"):
                at = _date(proof["updated_at"])
            at = at or _mtime_date(path)
            files = row.get("files") or []
            hashes = row.get("file_hashes") or {}
            editions.append({
                "source": "book-studio",
                "source_id": edition_id,
                "book_key": row.get("book_key") or book.get("key"),
                "title": row.get("title") or book.get("title"),
                "label": row.get("label"),
                "version": row.get("version"),
                "kind": "book-record",
                "format": row.get("kind"),
                "at": at,
                "bytes": row.get("bytes"),
                "formats": row.get("formats", []),
                "files": files,
                "file_hashes": hashes,
                "storage_uri": f"storage://book-studio/data/editions/{edition_id}",
                "path": path,
                "manifest_path": str(Path(path) / ".edition.json") if path else None,
                "proof": ({
                    "proof_id": proof.get("proof_id"),
                    "audit_passed": proof.get("audit_passed"),
                    "audit_failures": proof.get("audit_failures", []),
                    "audit_warnings": proof.get("audit_warnings", []),
                    "page_count": proof.get("page_count"),
                    "scene_count": proof.get("scene_count"),
                    "spread_count": proof.get("spread_count"),
                    "cover_count": proof.get("cover_count"),
                    "first_cover_style": proof.get("first_cover_style"),
                    "updated_at": proof.get("updated_at"),
                    "proof_path": str(proofs_root / str(edition_id) / "proof.json"),
                    "preview": proof.get("cover_front"),
                    "whole_book": (str(proofs_root / str(edition_id) / "assets" / (detail.get("package") or {}).get("whole_book_asset"))
                                   if detail and (detail.get("package") or {}).get("whole_book_asset") else None),
                    "api": f"/api/proofs/{edition_id}",
                } if proof else None),
                "ratings": list(book.get("ratings", [])),
                "quality": row.get("quality"),
                "book_quality": book.get("quality"),
                "missing": bool(path) and not Path(path).is_dir(),
            })
    return {
        "store": str(store),
        "proofs_root": str(proofs_root),
        "catalog_updated": _mtime_date(store / "catalog.json"),
        "proof_index_updated": (proof_index or {}).get("generated_at"),
        "books": len(books),
        "editions": editions,
        "proof_records": len(proofs),
        "counts": (catalog or {}).get("counts", {}),
    }


def _video_db_paths(runtime_home, repo_root, override=None):
    home = Path(runtime_home).expanduser()
    root = Path(repo_root).expanduser() if repo_root else Path.cwd()
    canonical = home / "data" / "vrooli" / "video-studio" / "video-studio.db"
    source = root / "scenarios" / "video-studio" / "data" / "video-studio.db"
    if override:
        chosen = Path(override).expanduser()
        return chosen, chosen, canonical, source
    if canonical.is_file() and canonical.stat().st_size > 0:
        return canonical, canonical, canonical, source
    if source.is_file() and source.stat().st_size > 0:
        return source, source, canonical, source
    return canonical, source, canonical, source


def load_video_studio(runtime_home, repo_root, db_override=None):
    """Read Video Studio's works, versions, media, locations and reviews from its SQLite library."""
    db_path, _, canonical, source = _video_db_paths(runtime_home, repo_root, db_override)
    home = Path(runtime_home).expanduser()
    data_root = home / "data" / "vrooli" / "video-studio"
    drift = []
    if not db_path.is_file() or db_path.stat().st_size == 0:
        return {"db": str(db_path), "available": False, "drift": ["video-studio database missing or empty"], "entries": []}
    if db_path == source and source != canonical:
        drift.append(f"video-studio database lives in the source tree ({source}); declared storage is {canonical}")
    conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
    conn.row_factory = sqlite3.Row
    try:
        works = {row["id"]: dict(row) for row in conn.execute("SELECT * FROM works")}
        versions = [dict(row) for row in conn.execute("SELECT * FROM versions")]
        media_rows = [dict(row) for row in conn.execute("SELECT * FROM media")]
        location_rows = [dict(row) for row in conn.execute("SELECT * FROM locations")]
        review_rows = [dict(row) for row in conn.execute("SELECT * FROM reviews")]
    finally:
        conn.close()
    media_by_version = defaultdict(list)
    for row in media_rows:
        media_by_version[row.get("version_id")].append(row)
    locations_by_media = defaultdict(list)
    for row in location_rows:
        locations_by_media[row.get("media_id")].append(row)
    reviews_by_version = defaultdict(list)
    for row in review_rows:
        reviews_by_version[row.get("version_id")].append(row)

    def resolve_local(location):
        if not location:
            return None
        if location.get("scheme") == "storage" and location.get("storage_subpath"):
            return str(data_root / location["storage_subpath"])
        if location.get("scheme") == "file" and str(location.get("uri", "")).startswith("file://"):
            return str(location["uri"])[len("file://"):]
        return None

    entries = []
    for version in versions:
        work = works.get(version.get("work_id"), {})
        media = media_by_version.get(version.get("id"), [])
        primary_media = next((m for m in media if m.get("role") in ("picture", "video", "master")), media[0] if media else None)
        locations = [loc for m in media for loc in locations_by_media.get(m.get("id"), [])]
        managed = next((loc for loc in locations if loc.get("scheme") == "storage" and loc.get("managed")), None)
        original = next((loc for loc in locations if loc.get("scheme") == "file"), None)
        reviews = reviews_by_version.get(version.get("id"), [])
        latest_review = reviews[-1] if reviews else None
        at = (_date(version.get("mtime")) or _date((latest_review or {}).get("reviewed_at"))
              or _date(version.get("created_at")))
        storage_uri = managed.get("uri") if managed else (f"storage://video-studio/data/{managed.get('storage_subpath')}" if managed and managed.get("storage_subpath") else None)
        local_path = resolve_local(managed) if managed else resolve_local(original)
        entries.append({
            "source": "video-studio",
            "source_id": version.get("id"),
            "work_id": version.get("work_id"),
            "title": work.get("title"),
            "version": version.get("version_label"),
            "version_role": version.get("role"),
            "kind": "video-record",
            "scope": work.get("scope"),
            "work_status": work.get("status"),
            "status": version.get("status"),
            "category": work.get("category"),
            "lane": work.get("lane"),
            "at": at,
            "summary": work.get("summary"),
            "deliverable_id": version.get("deliverable_id"),
            "origin": version.get("origin"),
            "owner": version.get("owner"),
            "manifest_path": version.get("manifest_path"),
            "sha256": version.get("sha256"),
            "bytes": version.get("size_bytes"),
            "duration_seconds": version.get("duration_seconds"),
            "width": version.get("width"),
            "height": version.get("height"),
            "storage_uri": storage_uri,
            "original_uri": original.get("uri") if original else None,
            "path": local_path,
            "managed": bool(managed),
            "locations": [{
                "uri": loc.get("uri"), "scheme": loc.get("scheme"), "managed": bool(loc.get("managed")),
                "availability": loc.get("available"), "rights": loc.get("rights"),
                "retention": loc.get("retention"), "promotion_status": loc.get("promotion_status"),
            } for loc in locations],
            "review": {
                "rating": latest_review.get("rating"),
                "reviewer": latest_review.get("reviewer"),
                "decision": latest_review.get("decision"),
                "reviewed_at": latest_review.get("reviewed_at"),
                "feedback": latest_review.get("feedback"),
            } if latest_review else None,
            "missing": bool(local_path) and not Path(local_path).is_file(),
            "media_count": len(media),
        })
    return {
        "db": str(db_path),
        "available": True,
        "drift": drift,
        "works": len(works),
        "versions": len(versions),
        "media": len(media_rows),
        "locations": len(location_rows),
        "managed_locations": sum(1 for row in location_rows if row.get("scheme") == "storage"),
        "reviews": len(review_rows),
        "entries": entries,
    }


def build_index(runtime_home, repo_root, portfolio=None, book_store=None, book_proofs=None, video_db=None):
    """Build one linked proof index across deliverable records and scenario-owned stores."""
    home = Path(runtime_home).expanduser()
    portfolio = Path(portfolio).expanduser() if portfolio else home / "portfolio"
    deliverables = load_deliverables(home, portfolio)
    by_hash, by_identity = _deliverable_index(deliverables["entries"])
    book = load_book_studio(home, book_store, book_proofs)
    video = load_video_studio(home, repo_root, video_db)

    for edition in book["editions"]:
        refs = []
        for digest in edition.get("file_hashes", {}).values():
            refs.extend(by_hash.get(digest, []))
        edition["deliverable_refs"] = _matches(refs)
        edition["match"] = "sha256" if edition["deliverable_refs"] else "none"

    for version in video["entries"]:
        refs = list(by_hash.get(version.get("sha256"), [])) if version.get("sha256") else []
        match = "sha256" if refs else "none"
        if version.get("deliverable_id"):
            logical = [f"{e.get('deliverable_id')}@{e.get('version')}" for e in by_identity.get(version["deliverable_id"], [])]
            if logical:
                refs.extend(logical)
                if match == "none":
                    match = "logical-id"
        version["deliverable_refs"] = _matches(refs)
        version["match"] = match if version["deliverable_refs"] else "none"

    return {
        "schema": "vrooli.proof-index/v1",
        "generated_at": dt.datetime.now(dt.timezone.utc).isoformat(),
        "runtime_home": str(home),
        "deliverables": {
            "entries": deliverables["entries"],
            "issues": deliverables["issues"],
            "withdrawn": len(deliverables["withdrawn"]),
        },
        "book_studio": book,
        "video_studio": video,
    }


def summarize(index, since=None):
    """Count coverage, recent progress, partner readiness and drift for a built index."""
    deliverables = index["deliverables"]["entries"]
    book = index["book_studio"]
    video = index["video_studio"]
    recent = lambda row: since is None or (row.get("at") or "") >= since
    recent_deliverables = [row for row in deliverables if recent(row)]
    recent_outcomes = [row for row in recent_deliverables if row.get("group") == "outcome"]
    recent_process = [row for row in recent_deliverables if row.get("group") == "process"]
    recent_books = [row for row in book["editions"] if recent(row)]
    recent_video = [row for row in video["entries"] if recent(row)]
    project_video = [row for row in video["entries"] if row.get("scope") == "project"]
    research_video = [row for row in video["entries"] if row.get("scope") == "research"]
    drift = []
    if video.get("drift"):
        drift.extend(video["drift"])
    missing_deliverables = [row for row in deliverables if row.get("status") not in ("verified", None)]
    if missing_deliverables:
        drift.append(f"{len(missing_deliverables)} deliverable records are missing/invalid; see deliverables.issues")
    if index["deliverables"]["issues"]:
        drift.append(f"deliverable audit reports {len(index['deliverables']['issues'])} issue(s)")
    if book.get("editions") and not book.get("proof_records"):
        drift.append("Book Studio has retained editions but no derived proof-library index")
    missing_book = [row for row in book["editions"] if row.get("missing")]
    missing_video = [row for row in video["entries"] if row.get("missing")]
    if missing_book:
        drift.append(f"{len(missing_book)} Book Studio edition path(s) missing")
    if missing_video:
        missing_project = sum(1 for row in missing_video if row.get("scope") == "project")
        missing_research = len(missing_video) - missing_project
        titles = sorted({row.get("title") for row in missing_video if row.get("title")})
        hint = f" (all research: {titles[0]})" if not missing_project and len(titles) == 1 else ""
        drift.append(f"{len(missing_video)} Video Studio media file(s) missing ({missing_project} project, {missing_research} research){hint}")
    return {
        "since": since,
        "deliverables": {
            "total": len(deliverables),
            "verified": sum(1 for row in deliverables if row.get("status") == "verified"),
            "issues": len(index["deliverables"]["issues"]),
            "recent": len(recent_deliverables),
            "recent_outcomes": len(recent_outcomes),
            "recent_process": len(recent_process),
            "recent_with_weekly_outcome": sum(1 for row in recent_deliverables if row.get("weekly_outcome")),
            "recent_outcomes_with_weekly_outcome": sum(1 for row in recent_outcomes if row.get("weekly_outcome")),
            "recent_with_partner_summary": sum(1 for row in recent_deliverables if row.get("partner_summary")),
            "recent_outcomes_with_partner_summary": sum(1 for row in recent_outcomes if row.get("partner_summary")),
            "recent_review_requested": sum(1 for row in recent_deliverables if row.get("review_requested")),
            "recent_outcomes_review_requested": sum(1 for row in recent_outcomes if row.get("review_requested")),
            "recent_partner_approved": sum(1 for row in recent_deliverables if row.get("partner") is True),
            "recent_outcomes_partner_approved": sum(1 for row in recent_outcomes if row.get("partner") is True),
            "recent_rated": sum(1 for row in recent_deliverables if row.get("operator_score") is not None or row.get("critic_score") is not None),
        },
        "book_studio": {
            "books": book.get("books"),
            "editions": len(book.get("editions", [])),
            "proof_records": book.get("proof_records"),
            "proof_audit_passed": sum(1 for row in book.get("editions", []) if (row.get("proof") or {}).get("audit_passed") is True),
            "recent": len(recent_books),
            "recent_unlinked": sum(1 for row in recent_books if not row.get("deliverable_refs")),
            "linked": sum(1 for row in book.get("editions", []) if row.get("deliverable_refs")),
            "unlinked": sum(1 for row in book.get("editions", []) if not row.get("deliverable_refs")),
            "quality_snapshots": sum(1 for row in book.get("editions", []) if (row.get("quality") or {}).get("snapshot_id")),
            "quality_open_findings": sum(int((row.get("quality") or {}).get("open_findings") or 0) for row in book.get("editions", [])),
            "quality_open_blockers": sum(int((row.get("quality") or {}).get("open_blockers") or 0) for row in book.get("editions", [])),
            "quality_editions_with_open_findings": sum(
                1 for row in book.get("editions", []) if int((row.get("quality") or {}).get("open_findings") or 0) > 0
            ),
            "recent_titles": [{"id": row.get("source_id"), "title": row.get("title"), "version": row.get("version"),
                               "at": row.get("at"), "linked": bool(row.get("deliverable_refs")),
                               "audit_passed": (row.get("proof") or {}).get("audit_passed"),
                               "quality": row.get("quality")}
                              for row in sorted(recent_books, key=lambda r: (r.get("at") or "", r.get("title") or ""), reverse=True)],
        },
        "video_studio": {
            "available": video.get("available"),
            "db": video.get("db"),
            "works": video.get("works"),
            "versions": len(video.get("entries", [])),
            "project_versions": len(project_video),
            "research_versions": len(research_video),
            "media": video.get("media"),
            "managed_locations": video.get("managed_locations", 0),
            "recent": len(recent_video),
            "recent_project": sum(1 for row in recent_video if row.get("scope") == "project"),
            "linked": sum(1 for row in video.get("entries", []) if row.get("deliverable_refs")),
            "unlinked": sum(1 for row in video.get("entries", []) if not row.get("deliverable_refs")),
            "project_linked": sum(1 for row in project_video if row.get("deliverable_refs")),
            "project_unlinked": sum(1 for row in project_video if not row.get("deliverable_refs")),
        },
        "drift": drift,
    }


def markdown_report(index, summary):
    """A compact readable report for the operator and the work record."""
    d, b, v = summary["deliverables"], summary["book_studio"], summary["video_studio"]
    lines = [
        "# Proof index",
        "",
        f"Generated {index['generated_at']} · since {summary['since'] or 'beginning'}",
        "",
        "## Deliverable records (judgements, ratings, partner answers)",
        "",
        f"- {d['total']} exact-version records · {d['verified']} verified · {d['issues']} audit issues",
        f"- Since {summary['since'] or 'beginning'}: {d['recent']} records ({d['recent_outcomes']} outcome-kind, {d['recent_process']} process) · "
        f"{d['recent_with_weekly_outcome']} with weekly outcome ({d['recent_outcomes_with_weekly_outcome']} outcome-kind) · "
        f"{d['recent_with_partner_summary']} with partner summary ({d['recent_outcomes_with_partner_summary']} outcome-kind) · "
        f"{d['recent_review_requested']} requesting review ({d['recent_outcomes_review_requested']} outcome-kind) · "
        f"{d['recent_partner_approved']} partner-approved ({d['recent_outcomes_partner_approved']} outcome-kind) · {d['recent_rated']} rated",
        "",
        "## Book Studio (scenario-owned editions and proof library)",
        "",
        f"- {b['books']} books · {b['editions']} retained editions · {b['proof_records']} derived proof records · "
        f"{b['proof_audit_passed']} recent proof audits passed",
        f"- {b['linked']} editions linked to a deliverable record · {b['unlinked']} unlinked",
        f"- {b['quality_snapshots']} production snapshots · {b['quality_open_findings']} open quality findings · "
        f"{b['quality_open_blockers']} open blocker(s) across {b['quality_editions_with_open_findings']} edition(s)",
        f"- Since {summary['since'] or 'beginning'}: {b['recent']} editions · {b['recent_unlinked']} unlinked",
    ]
    for row in b["recent_titles"][:12]:
        state = "audit pass" if row["audit_passed"] else ("audit fail" if row["audit_passed"] is False else "no proof audit")
        lines.append(f"  - {row['at']} · {row['title']} {row['version'] or ''} · {state} · "
                     f"{'linked' if row['linked'] else 'unlinked'} · `{row['id'][:12]}`")
    lines += [
        "",
        "## Video Studio (scenario-owned works, versions and media)",
        "",
        f"- {v['works']} works · {v['versions']} versions ({v['project_versions']} project, {v['research_versions']} research) · "
        f"{v['media']} media · {v['managed_locations']} managed `storage://` locations",
        f"- {v['linked']} versions linked to a deliverable record · {v['unlinked']} unlinked; "
        f"project scope: {v['project_linked']} linked, {v['project_unlinked']} unlinked",
        f"- Since {summary['since'] or 'beginning'}: {v['recent']} versions ({v['recent_project']} project)",
        f"- Database: `{v['db']}`",
        "",
        "## Drift and gaps",
        "",
    ]
    lines += [f"- {item}" for item in summary["drift"]] or ["- None detected by this index."]
    return "\n".join(lines) + "\n"


def _matches_filters(entry, args):
    if args.source and entry.get("source") != args.source:
        return False
    if args.line and entry.get("line") != args.line:
        return False
    if args.scope and entry.get("scope") != args.scope:
        return False
    if getattr(args, "recent", False) and args.since and (entry.get("at") or "") < args.since:
        return False
    if args.unlinked and entry.get("deliverable_refs"):
        return False
    if args.linked and not entry.get("deliverable_refs"):
        return False
    if args.search:
        haystack = " ".join(str(entry.get(key) or "") for key in
                            ("title", "label", "summary", "source_id", "work_id", "deliverable_id", "version", "line", "kind"))
        if args.search.lower() not in haystack.lower():
            return False
    return True


def _index_entries(index):
    rows = []
    for entry in index["book_studio"].get("editions", []):
        row = dict(entry)
        row["deliverable_refs"] = entry.get("deliverable_refs", [])
        rows.append(row)
    for entry in index["video_studio"].get("entries", []):
        row = dict(entry)
        row["deliverable_refs"] = entry.get("deliverable_refs", [])
        rows.append(row)
    for entry in index["deliverables"].get("entries", []):
        row = dict(entry)
        row.setdefault("source_id", f"{entry.get('deliverable_id')}@{entry.get('version')}")
        row["deliverable_refs"] = [f"{entry.get('deliverable_id')}@{entry.get('version')}"]
        rows.append(row)
    return rows


def cmd_build(args):
    index = build_index(args.runtime_home, args.repo_root, portfolio=args.portfolio,
                        book_store=args.book_store, book_proofs=args.book_proofs, video_db=args.video_db)
    summary = summarize(index, args.since)
    index["summary"] = summary
    if args.out:
        out = Path(args.out).expanduser()
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(json.dumps(index, indent=2, ensure_ascii=False, sort_keys=True) + "\n", encoding="utf-8")
    report = markdown_report(index, summary)
    if args.markdown:
        path = Path(args.markdown).expanduser()
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(report, encoding="utf-8")
    if args.json:
        print(json.dumps(summary, indent=2, ensure_ascii=False, sort_keys=True))
    else:
        print(report)


def cmd_query(args):
    index = _load_json(args.index)
    if not isinstance(index, dict):
        raise SystemExit(f"cannot read proof index: {args.index}")
    rows = [row for row in _index_entries(index) if _matches_filters(row, args)]
    rows.sort(key=lambda row: (row.get("at") or "", row.get("title") or "", row.get("source_id") or ""), reverse=True)
    if args.json:
        print(json.dumps(rows, indent=2, ensure_ascii=False, sort_keys=True))
        return
    for row in rows[:args.limit]:
        refs = ", ".join(row.get("deliverable_refs") or []) or "unlinked"
        uri = row.get("storage_uri") or row.get("path") or row.get("manifest_path") or ""
        print(f"{row.get('at') or 'unknown'} · {row.get('source')} · {row.get('title') or ''} · "
              f"{row.get('version') or row.get('kind') or ''} · {row.get('source_id')} · {refs} · {uri}")
    if len(rows) > args.limit:
        print(f"... {len(rows) - args.limit} more; use --limit or filters")


def cmd_check(args):
    index = _load_json(args.index) if args.index else None
    if not isinstance(index, dict):
        index = build_index(args.runtime_home, args.repo_root, portfolio=args.portfolio,
                            book_store=args.book_store, book_proofs=args.book_proofs, video_db=args.video_db)
    summary = summarize(index, args.since)
    failures = []
    for item in summary["drift"]:
        if args.strict or any(token in item for token in ("source tree", "Book Studio has retained editions but no derived", "edition path(s) missing")):
            failures.append(item)
    recent_unlinked = [row for row in index.get("book_studio", {}).get("editions", [])
                       if (row.get("deliverable_refs") is not None and not row.get("deliverable_refs"))
                       and (row.get("at") or "") >= (args.since or "")
                       and (((row.get("proof") or {}).get("audit_passed")) is True)]
    if recent_unlinked:
        failures.append(f"{len(recent_unlinked)} recent Book Studio proof edition(s) passed audit but are not linked to a deliverable record")
    warnings = list(summary["drift"])
    if summary["book_studio"]["recent_unlinked"] > len(recent_unlinked):
        warnings.append(f"{summary['book_studio']['recent_unlinked'] - len(recent_unlinked)} recent Book Studio proof edition(s) are unlinked and not audit-passed yet")
    if summary["book_studio"].get("quality_open_blockers"):
        warnings.append(
            f"{summary['book_studio']['quality_open_blockers']} open Book Studio quality blocker(s) "
            f"across {summary['book_studio']['quality_editions_with_open_findings']} edition(s)"
        )
    if args.json:
        print(json.dumps({"ok": not failures, "failures": failures, "warnings": [w for w in warnings if w not in failures],
                          "summary": summary}, indent=2, ensure_ascii=False, sort_keys=True))
    else:
        print("ok" if not failures else f"{len(failures)} check(s) failed")
        for item in failures:
            print(f"- {item}")
        for item in warnings:
            if item not in failures:
                print(f"warning: {item}")
    raise SystemExit(0 if not failures else 1)


def cmd_review_packet(args):
    from review_packet import build_packet, html_document, markdown

    index = _load_json(args.index)
    if not isinstance(index, dict):
        raise SystemExit(f"cannot read proof index: {args.index}")
    packet = build_packet(index, args.since)
    out = Path(args.out).expanduser()
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(markdown(packet), encoding="utf-8")
    if args.html:
        page = Path(args.html).expanduser()
        page.parent.mkdir(parents=True, exist_ok=True)
        page.write_text(html_document(packet), encoding="utf-8")
    print(f"{len(packet['partner'])} partner proposals, {len(packet['review'])} operator review outcomes, "
          f"{packet.get('excluded_owner_evidence', 0)} owner/process records kept out -> {out}")


def cmd_present(args):
    from presentation import build_presentation

    path, stats = build_presentation(args.index, args.groups, args.repo_root, args.out, args.title, args.since)
    print(f"wrote {path} {json.dumps(stats, ensure_ascii=False)}")


def parser():
    p = argparse.ArgumentParser(description=__doc__)
    sub = p.add_subparsers(dest="command", required=True)
    b = sub.add_parser("build", help="read stores and build a linked proof index")
    b.add_argument("--runtime-home", default="~/.vrooli")
    b.add_argument("--repo-root", default=".")
    b.add_argument("--portfolio")
    b.add_argument("--book-store")
    b.add_argument("--book-proofs")
    b.add_argument("--video-db")
    b.add_argument("--since")
    b.add_argument("--out")
    b.add_argument("--markdown")
    b.add_argument("--json", action="store_true")
    b.set_defaults(func=cmd_build)
    q = sub.add_parser("query", help="query a built proof index")
    q.add_argument("--index", required=True)
    q.add_argument("--source", choices=["book-studio", "video-studio", "deliverable-records"])
    q.add_argument("--line")
    q.add_argument("--scope", choices=["project", "research"])
    q.add_argument("--since")
    q.add_argument("--recent", action="store_true")
    q.add_argument("--unlinked", action="store_true")
    q.add_argument("--linked", action="store_true")
    q.add_argument("--search")
    q.add_argument("--limit", type=int, default=50)
    q.add_argument("--json", action="store_true")
    q.set_defaults(func=cmd_query)
    c = sub.add_parser("check", help="build or read an index and fail on actionable drift")
    c.add_argument("--index")
    c.add_argument("--runtime-home", default="~/.vrooli")
    c.add_argument("--repo-root", default=".")
    c.add_argument("--portfolio")
    c.add_argument("--book-store")
    c.add_argument("--book-proofs")
    c.add_argument("--video-db")
    c.add_argument("--since")
    c.add_argument("--strict", action="store_true", help="fail on warnings such as legacy record issues too")
    c.add_argument("--json", action="store_true")
    c.set_defaults(func=cmd_check)
    r = sub.add_parser("review-packet", help="write a low-effort operator decision packet from an index")
    r.add_argument("--index", required=True)
    r.add_argument("--since", required=True)
    r.add_argument("--out", required=True)
    r.add_argument("--html", help="also write an interactive decision sheet")
    r.set_defaults(func=cmd_review_packet)
    pr = sub.add_parser("present", help="render an organized, format-specific proof presentation")
    pr.add_argument("--index", required=True)
    pr.add_argument("--groups", required=True)
    pr.add_argument("--repo-root", default=".")
    pr.add_argument("--out", required=True)
    pr.add_argument("--title")
    pr.add_argument("--since")
    pr.set_defaults(func=cmd_present)
    return p


def main(argv=None):
    args = parser().parse_args(argv)
    args.func(args)


if __name__ == "__main__":
    main()
