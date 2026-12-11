#!/usr/bin/env bash
set -euo pipefail
tool_dir="$(cd "$(dirname "$0")" && pwd)"
renderer=render.py
peak_mib=512
if [[ ${1:-} == --long-form ]]; then
  renderer=render_longform.py
  peak_mib=1024
  shift
fi
if (( $# < 3 )); then
  echo "usage: $0 [--long-form] EPISODE.json VOICE_DIR OUTPUT_DIR [render options]" >&2
  exit 2
fi
metadata="$(mktemp -d)"
take="$(realpath -m "$3")"
python3 -s - "$metadata/request.json" "$take" "$$" "$peak_mib" <<'PY'
import json, sys, uuid
from pathlib import Path
request, take, pid, peak_mib = sys.argv[1:]
start = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[19]
Path(request).write_text(json.dumps({
    "owner_id": "motion-desk",
    "job_id": f"motion-desk-{uuid.uuid4().hex}",
    "process_id": int(pid),
    "process_start": start,
    "paths": [{"path": take, "role": "animated-explainer", "peak_bytes": int(peak_mib) * 1024**2}],
}))
PY
vrooli capacity disk-reserve --request-file "$metadata/request.json" --lease-file "$metadata/lease"
trap 'vrooli capacity disk-complete --lease-file "$metadata/lease" --cleanup-verified && rm -f "$metadata/lease" "$metadata/request.json" && rmdir "$metadata"' EXIT
PYTHONDONTWRITEBYTECODE=1 python3 -s "$tool_dir/$renderer" "$@"
