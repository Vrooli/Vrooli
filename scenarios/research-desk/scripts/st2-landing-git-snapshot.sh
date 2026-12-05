#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 3 ]]; then
  echo "usage: $0 REPO_ROOT BEFORE_REV PATH_SET_JSON" >&2
  exit 2
fi
repo_root="$1"
before="$2"
path_set="$3"
tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/st2-git-receipt.XXXXXX")"
trap 'rm -rf "$tmp_dir"' EXIT
index_file="$tmp_dir/index"
pathspec_file="$tmp_dir/pathspecs"
python3 - "$path_set" "$pathspec_file" <<'PY'
import json, pathlib, sys
source = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
if source.get("schema") != "vrooli.sw23.git-path-set/1":
    raise SystemExit("unsupported SW23 Git path-set schema")
paths=[]
for boundary in source.get("boundaries", []):
    for item in boundary.get("paths", []):
        if not isinstance(item, str) or not item or item.startswith("/") or ".." in item.split("/") or "\\" in item:
            raise SystemExit(f"invalid repository path: {item!r}")
        paths.append(item)
if len(paths) != len(set(paths)) or not paths:
    raise SystemExit("path set must be nonempty and paths unique")
pathlib.Path(sys.argv[2]).write_bytes(b"\0".join(path.encode() for path in paths)+b"\0")
PY
GIT_INDEX_FILE="$index_file" git -C "$repo_root" read-tree "$before"
GIT_INDEX_FILE="$index_file" git -C "$repo_root" add -A --pathspec-from-file="$pathspec_file" --pathspec-file-nul
tree="$(GIT_INDEX_FILE="$index_file" git -C "$repo_root" write-tree)"
after="$(GIT_AUTHOR_NAME='SW23 local receipt' GIT_AUTHOR_EMAIL='sw23-receipt@localhost' GIT_COMMITTER_NAME='SW23 local receipt' GIT_COMMITTER_EMAIL='sw23-receipt@localhost' git -C "$repo_root" -c commit.gpgsign=false commit-tree "$tree" -p "$before" -m 'SW23 guarded landing working-tree snapshot')"
printf '%s\n' "$after"
