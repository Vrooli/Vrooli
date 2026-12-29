import hashlib
import json
import sqlite3
from pathlib import Path

import proof_index
import deliverable_records as records


def _write(path, data):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(data if isinstance(data, bytes) else data.encode("utf-8"))
    return path


def _deliverable(home, payload, *, deliverable_id="book-one", version="v1", title="Book one"):
    owner = home / "research" / "topics" / "books"
    payload_path = _write(owner / f"{deliverable_id}-{version}.txt", payload)
    manifest = {
        "deliverable_id": deliverable_id,
        "version": version,
        "title": title,
        "kind": "demo",
        "at": "2026-12-15",
        "path": payload_path.name,
        "summary": "An exact proof version.",
        "provenance": {"source": "test", "ref": "run"},
    }
    return records.register(owner, manifest, runtime_home=home)


def _video_db(path):
    path.parent.mkdir(parents=True, exist_ok=True)
    with sqlite3.connect(path) as db:
        db.executescript("""
        CREATE TABLE works (id TEXT, title TEXT, summary TEXT, category TEXT, lane TEXT, scope TEXT, status TEXT);
        CREATE TABLE versions (id TEXT, work_id TEXT, version_label TEXT, role TEXT, kind TEXT, status TEXT, origin TEXT,
            owner TEXT, deliverable_id TEXT, manifest_path TEXT, summary TEXT, duration_seconds TEXT, width TEXT, height TEXT,
            size_bytes TEXT, sha256 TEXT, mtime TEXT, created_at TEXT);
        CREATE TABLE media (id TEXT, version_id TEXT, role TEXT, mime_type TEXT, sha256 TEXT);
        CREATE TABLE locations (id TEXT, media_id TEXT, uri TEXT, scheme TEXT, managed TEXT, storage_subpath TEXT,
            available TEXT, rights TEXT, retention TEXT, promotion_status TEXT);
        CREATE TABLE reviews (id TEXT, version_id TEXT, reviewer TEXT, rating TEXT, decision TEXT, feedback TEXT, reviewed_at TEXT);
        """)
        db.execute("INSERT INTO works VALUES (?,?,?,?,?,?,?)",
                   ("float-film", "Float film", "A proof film.", "demo", "demos", "project", "deliverable"))
        db.execute("INSERT INTO versions VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                   ("float-film-v1", "float-film", "v1", "master", "video", "deliverable", "deliverable-record",
                    "/research/run", "float-film", "/research/run/.deliverables/float-film/v1/manifest.json",
                    "A proof film.", "12.0", "1280", "720", "42", "b" * 64, "2026-12-15T12:00:00Z",
                    "2026-12-15T12:00:00Z"))
        db.execute("INSERT INTO media VALUES (?,?,?,?,?)", ("m1", "float-film-v1", "picture", "video/mp4", "b" * 64))
        db.execute("INSERT INTO locations VALUES (?,?,?,?,?,?,?,?,?,?)",
                   ("l1", "m1", "storage://video-studio/data/media/bb/" + "b" * 64 + ".mp4", "storage", "1",
                    "media/bb/" + "b" * 64 + ".mp4", "1", "own-work", "durable", "managed"))
        db.execute("INSERT INTO reviews VALUES (?,?,?,?,?,?,?)",
                   ("r1", "float-film-v1", "catalog-import", "8", "", "[]", "2026-12-15"))


def test_build_joins_scenario_stores_and_reports_drift(tmp_path):
    home = tmp_path / "home"
    payload = b"book proof bytes"
    _deliverable(home, payload)
    _deliverable(home, b"film bytes", deliverable_id="float-film", version="v1", title="Float film")
    digest = hashlib.sha256(payload).hexdigest()
    edition_dir = home / "data" / "vrooli" / "book-studio" / "editions" / ("a" * 64)
    _write(edition_dir / "interior.pdf", payload)
    _write(home / "data" / "vrooli" / "book-studio" / "editions" / "catalog.json", json.dumps({
        "books": [{"key": "book-one", "title": "Book one", "ratings": [],
                   "quality": {"open_findings": 1, "open_blockers": 1, "snapshots": 1, "postures": ["adaptive"]},
                   "editions": [{
            "edition_id": "a" * 64, "book_key": "book-one", "title": "Book one", "label": "Book one",
            "version": "1.0", "kind": "editable", "formats": ["pdf"], "bytes": len(payload),
            "files": ["interior.pdf"], "file_hashes": {"interior.pdf": digest},
            "store_path": str(edition_dir),
            "quality": {"snapshot_id": "s1", "posture": "adaptive", "audit_passed": True,
                        "unknown_count": 0, "open_findings": 1, "open_blockers": 1, "open_finding_ids": ["f" * 32]},
        }]}],
        "counts": {"books": 1, "editions": 1, "quality_snapshots": 1, "open_findings": 1, "open_blockers": 1},
    }))
    proof_dir = home / "cache" / "vrooli" / "book-studio" / "proofs"
    _write(proof_dir / "index.json", json.dumps({
        "count": 1, "generated_at": "2026-12-15T12:00:00Z",
        "proofs": [{"proof_id": "a" * 64, "edition_id": "a" * 64, "title": "Book one", "version": "1.0",
                    "audit_passed": True, "audit_failures": [], "page_count": 8, "updated_at": "2026-12-15T12:00:00Z"}],
    }))
    _write(proof_dir / ("a" * 64) / "proof.json", json.dumps({
        "proof_id": "a" * 64, "title": "Book one", "version": "1.0", "updated_at": "2026-12-15T12:00:00Z",
        "audit": {"passed": True, "gates": []}, "preview": "covers/front.png",
    }))
    repo = tmp_path / "repo"
    _video_db(repo / "scenarios" / "video-studio" / "data" / "video-studio.db")
    index = proof_index.build_index(home, repo)
    summary = proof_index.summarize(index, "2026-12-14")
    book = index["book_studio"]["editions"][0]
    assert book["deliverable_refs"] == ["book-one@v1"]
    assert book["match"] == "sha256" and book["storage_uri"].startswith("storage://book-studio/data/editions/")
    assert book["proof"]["audit_passed"] is True
    video = index["video_studio"]["entries"][0]
    assert video["deliverable_refs"] == ["float-film@v1"]
    assert video["match"] == "logical-id"
    assert video["storage_uri"].startswith("storage://video-studio/data/media/")
    assert summary["book_studio"]["recent_unlinked"] == 0
    assert summary["book_studio"]["quality_snapshots"] == 1
    assert summary["book_studio"]["quality_open_findings"] == 1
    assert summary["book_studio"]["quality_open_blockers"] == 1
    assert book["quality"]["snapshot_id"] == "s1"
    assert book["book_quality"]["open_blockers"] == 1
    report = proof_index.markdown_report(index, summary)
    assert "1 open quality findings" in report
    assert "1 open blocker(s)" in report
    assert any("source tree" in item for item in summary["drift"])
    assert "1 partner-approved" not in report


def test_recent_unlinked_progress_is_visible_and_queryable(tmp_path, capsys):
    home = tmp_path / "home"
    edition_dir = home / "data" / "vrooli" / "book-studio" / "editions" / ("c" * 64)
    _write(edition_dir / "interior.pdf", b"new proof")
    _write(home / "data" / "vrooli" / "book-studio" / "editions" / "catalog.json", json.dumps({
        "books": [{"key": "new-book", "title": "New book", "ratings": [], "editions": [{
            "edition_id": "c" * 64, "book_key": "new-book", "title": "New book", "label": "New book",
            "version": "0.1.0", "kind": "editable", "formats": ["pdf"], "bytes": 9,
            "files": ["interior.pdf"], "file_hashes": {"interior.pdf": "d" * 64},
            "store_path": str(edition_dir),
        }]}],
        "counts": {"books": 1, "editions": 1},
    }))
    repo = tmp_path / "repo"
    index = proof_index.build_index(home, repo)
    summary = proof_index.summarize(index, "2026-12-14")
    assert summary["book_studio"]["recent"] == 1
    assert summary["book_studio"]["recent_unlinked"] == 1
    out = tmp_path / "index.json"
    out.write_text(json.dumps(index))
    proof_index.main(["query", "--index", str(out), "--source", "book-studio", "--unlinked", "--json"])
    rows = json.loads(capsys.readouterr().out)
    assert [row["title"] for row in rows] == ["New book"]


def test_walkthrough_and_review_guidance_follow_book_type_without_invented_scores():
    import review_packet
    import walkthrough

    picture = walkthrough._guidance("picture-book")
    novel = walkthrough._guidance("novel")
    workbook = walkthrough._guidance("exercise-workbook")
    assert any("Story:" in item for item in picture)
    assert any("Typography:" in item for item in novel)
    assert any("Lesson sequence:" in item for item in workbook)
    assert "not against earlier versions" in walkthrough.RATING_GUIDE

    book = {"kind": "book", "deliverable_id": "sample-book", "version": "v2", "at": "2026-12-15"}
    visual = review_packet._recommendation(book, partner=False)
    assert "production readiness" in visual and "/10" not in visual
    copy = review_packet._recommendation({"kind": "copy", "at": "2026-12-15"}, partner=False)
    assert copy.startswith("HOLD") and "nothing published" in copy.lower()
