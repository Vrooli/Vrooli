"""Maintain hashes for the exact JSON artifacts embedded by API Library."""
import hashlib
import json
from pathlib import Path


ROOT = Path(__file__).resolve().parent
MANIFEST = ROOT / "snapshot-manifest.json"


def format_digest(raw):
    digest = hashlib.sha256(raw).hexdigest()
    return "sha256:" + "-".join(digest[index:index + 8] for index in range(0, 64, 8))


def record_snapshot(snapshot):
    snapshot = Path(snapshot)
    manifest = json.loads(MANIFEST.read_text()) if MANIFEST.exists() else {}
    manifest[snapshot.name] = format_digest(snapshot.read_bytes())
    MANIFEST.write_text(json.dumps(dict(sorted(manifest.items())), indent=2) + "\n")
