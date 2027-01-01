#!/usr/bin/env bash
set -euo pipefail
umask 077

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ -z "${PROSE_NOVEL_SANDBOX:-}" ]]; then
  echo "PROSE_NOVEL_SANDBOX must name the explicit private acceptance sandbox" >&2
  exit 2
fi

# Verify the guard marker, ownership, permissions and absence of symlinks
# without creating or repairing anything.
sandbox="$(python3 "$script_dir/sandbox.py" verify "$PROSE_NOVEL_SANDBOX")"

echo "== status =="
if [[ -f "$sandbox/orchestration-status.json" ]]; then
  cat "$sandbox/orchestration-status.json"
else
  echo "no orchestration status yet"
fi
echo "== database =="
if [[ -f "$sandbox/studio.db" ]] && command -v sqlite3 >/dev/null 2>&1; then
  sqlite3 -readonly -header -column "$sandbox/studio.db" \
    "SELECT (SELECT COUNT(*) FROM desk_projects) AS projects, (SELECT COUNT(*) FROM desk_pieces WHERE trim(text)<>'') AS accepted, (SELECT COUNT(*) FROM desk_pieces) AS planned;"
  sqlite3 -readonly -header -column "$sandbox/studio.db" \
    "SELECT id, status, run_id FROM desk_requests WHERE status NOT IN ('applied','discarded') ORDER BY rowid DESC LIMIT 3;"
fi
echo "== private retries =="
if [[ -f "$sandbox/private-retries/index.jsonl" ]]; then
  wc -l < "$sandbox/private-retries/index.jsonl"
fi
echo "== process =="
pgrep -af 'novel-acceptance/orchestrate.py' || echo "orchestrator not running"
echo "== latest log =="
latest="$(ls -1t "$sandbox"/logs/orchestrate-*.log 2>/dev/null | head -1 || true)"
if [[ -n "$latest" ]]; then
  echo "$latest"
  tail -n 12 "$latest"
fi
