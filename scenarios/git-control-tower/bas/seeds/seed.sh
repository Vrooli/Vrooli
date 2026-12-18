#!/usr/bin/env bash
set -euo pipefail

# Test Genie installs the routed database before launching this script, and
# retires the lease-owned directory after browser execution.
python3 - <<'PY'
import hashlib
import os
from pathlib import Path
import sqlite3
import zlib

if os.environ.get("TEST_GENIE_SEEDS") != "1":
    raise SystemExit("A Test Genie seed session is required")
lease = os.environ["TEST_GENIE_ROUTING_LEASE_ID"]
root = Path(os.environ["VROOLI_STORAGE_ROOT"]).resolve(strict=True)
database = Path(os.environ["PLAYBOOKS_SQLITE_PATH"]).resolve(strict=True)
if not lease or root.name != f"test-genie-playbooks-{lease}" or not database.is_relative_to(root):
    raise SystemExit("The fixture requires a database in this run's leased root")

# No process invokes git. A single immutable empty-tree commit and synthetic
# changes give the real repository UI a stable branch and a scrollable list.
repo = root / "browser-workspace"
repo.mkdir(mode=0o700)
metadata = repo / ".git"
(metadata / "refs/heads").mkdir(parents=True)
(metadata / "objects").mkdir()
(metadata / "config").write_text("[core]\n\trepositoryformatversion = 0\n\tbare = false\n[user]\n\tname = Fixture\n\temail = fixture@example.invalid\n")
(metadata / "HEAD").write_text("ref: refs/heads/main\n")

def object_id(kind, content):
    data = f"{kind} {len(content)}\0".encode() + content
    oid = hashlib.sha1(data, usedforsecurity=False).hexdigest()
    path = metadata / "objects" / oid[:2] / oid[2:]
    path.parent.mkdir(exist_ok=True)
    path.write_bytes(zlib.compress(data))
    return oid

tree = object_id("tree", b"")
identity = "Browser fixture <fixture@example.invalid> 1700000000 +0000"
commit = object_id("commit", f"tree {tree}\nauthor {identity}\ncommitter {identity}\n\nBrowser fixture\n".encode())
(metadata / "refs/heads/main").write_text(commit + "\n")
for i in range(48):
    (repo / f"fixture-{i:02d}.txt").write_text(f"Browser fixture file {i}\n")

with sqlite3.connect(database.as_uri() + "?mode=rw", uri=True) as db:
    if db.execute("SELECT COUNT(*) FROM git_repos").fetchone()[0]:
        raise SystemExit("Refusing to overwrite a populated repository registry")
    # The browser RPC fixtures refer to the same repository identity.
    db.execute("INSERT INTO git_repos(id,path,name) VALUES (?,?,?)", (999, str(repo), "Browser fixture"))
    db.execute("INSERT INTO git_repo_state(key,value) VALUES ('active_repo_id',?)", ("999",))
PY
