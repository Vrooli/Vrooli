"""Disposable server, corpus and database helpers for comparison checks.

All writes stay inside a temporary directory owned by this process. The
retained Forge plan, manifest references and evaluation are read-only.
"""

import json
import os
import sqlite3
import subprocess
import tempfile
import time
import uuid
from contextlib import contextmanager
from pathlib import Path

import requests

from check_studio import ROOT

GUIDE_CORPUS_NAME = "Prose Studio author guide"
GUIDE_CORPUS_PAYLOAD = {
    "name": GUIDE_CORPUS_NAME,
    "description": "Held-out comparison for the Prose Studio author guide",
    "authorId": "prose-studio",
    "sourceKind": "manual",
    "kind": "Guide",
    "art": 0,
}


@contextmanager
def browser_fixture(dist: Path):
    """Run the disposable real-handler server and yield its URL and temp store."""
    with tempfile.TemporaryDirectory(prefix="prose-comparison-diagnostics-") as folder:
        temp_root = Path(folder)
        (temp_root / "dist").symlink_to(dist, target_is_directory=True)
        marker = temp_root / "url"
        # t.TempDir uses TMPDIR (or GOTMPDIR); both point at this owned folder.
        go_tmp = Path(tempfile.mkdtemp(prefix="go-", dir=temp_root))
        go_tmp.chmod(0o700)
        with subprocess.Popen(
            [
                "go",
                "test",
                "-count=1",
                "-timeout=10m",
                "-run",
                "^TestBrowserDesk$",
                ".",
            ],
            cwd=ROOT / "api",
            env={
                **os.environ,
                "PROSE_BROWSER_TEST_DIR": folder,
                "GOTMPDIR": str(go_tmp),
                "TMPDIR": str(go_tmp),
            },
        ) as server:
            try:
                while not marker.is_file():
                    if server.poll() is not None:
                        raise RuntimeError("Browser fixture failed to start")
                    time.sleep(0.1)
                yield marker.read_text().strip(), go_tmp
            finally:
                marker.unlink(missing_ok=True)
            if server.wait():
                raise RuntimeError("Browser fixture failed")


def create_author_guide_corpus(base: str) -> str:
    """Create the empty Prose Studio author guide corpus through the real API."""
    response = requests.post(
        base + "/api/v1/models/corpora",
        json=GUIDE_CORPUS_PAYLOAD,
        headers={"Idempotency-Key": str(uuid.uuid4())},
        timeout=30,
    )
    response.raise_for_status()
    corpus = response.json()
    if corpus.get("name") != GUIDE_CORPUS_NAME:
        raise RuntimeError("author guide corpus was not created with the expected title")
    if corpus.get("total") != 0 or corpus.get("train") != 0 or corpus.get("holdout") != 0:
        raise RuntimeError("author guide corpus was not created empty")
    if not corpus.get("id"):
        raise RuntimeError("author guide corpus has no ID")
    print(
        f"GUIDE CORPUS: name={GUIDE_CORPUS_NAME!r} id={corpus['id']} "
        f"total={corpus['total']}",
        flush=True,
    )
    return corpus["id"]


def find_fixture_db(go_tmp: Path) -> Path:
    """Locate the single fixture DB inside the owned Go test temp folder."""
    matches = list(go_tmp.rglob("fixture.db"))
    if len(matches) != 1 or not matches[0].is_file():
        raise RuntimeError(
            f"expected exactly one fixture.db under {go_tmp}, found {len(matches)}"
        )
    return matches[0]


def attach_retained_job(
    fixture_dir: Path,
    corpus_id: str,
    job_id: str,
    plan_path: Path,
    manifest_path: Path,
) -> Path:
    """Attach the frozen retained snapshot and job only to the disposable DB."""
    database = find_fixture_db(fixture_dir)
    with sqlite3.connect(str(database), timeout=15) as connection:
        row = connection.execute(
            "SELECT payload FROM training_corpora WHERE id=?", (corpus_id,)
        ).fetchone()
        if not row:
            raise RuntimeError("new corpus was not found in the isolated fixture DB")
        corpus = json.loads(row[0])
        corpus["jobs"] = [job_id]
        connection.execute(
            "UPDATE training_corpora SET payload=? WHERE id=?",
            (json.dumps(corpus), corpus_id),
        )
        connection.execute(
            "INSERT OR REPLACE INTO training_snapshots(manifest,corpus,revoked) VALUES(?,?,0)",
            (str(manifest_path), corpus_id),
        )
        connection.execute(
            "INSERT OR REPLACE INTO training_jobs(id,manifest,plan) VALUES(?,?,?)",
            (job_id, str(manifest_path), str(plan_path)),
        )
        connection.commit()
    return database


def assert_no_votes_or_promotion(database: Path, job_id: str, expected: int) -> dict:
    """Check the disposable DB after browser use: readings exist, votes and voices do not."""
    if not database.is_file():
        raise AssertionError("disposable fixture database is unavailable")
    with sqlite3.connect(str(database), timeout=15) as connection:
        readings = connection.execute(
            "SELECT count(*) FROM training_readings WHERE job=?", (job_id,)
        ).fetchone()[0]
        voted = connection.execute(
            "SELECT count(*) FROM training_readings WHERE job=? AND coalesce(vote,'')<>''",
            (job_id,),
        ).fetchone()[0]
        voices = connection.execute(
            "SELECT count(*) FROM training_voices WHERE job=?", (job_id,)
        ).fetchone()[0]
    if readings != expected:
        raise AssertionError(
            f"expected {expected} locked readings, found {readings} in the disposable DB"
        )
    if voted:
        raise AssertionError(f"expected no votes, found {voted} voted reading(s)")
    if voices:
        raise AssertionError(f"expected no promoted voice, found {voices} voice row(s)")
    counts = {"readings": readings, "votes": voted, "voices": voices}
    print(
        "DB CHECK PASS: "
        f"readings={readings} votes={voted} voices={voices}",
        flush=True,
    )
    return counts
