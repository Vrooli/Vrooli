#!/usr/bin/env bash
set -euo pipefail
umask 077

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
scenario_dir="$(cd "$script_dir/../.." && pwd)"

if [[ -z "${AI_GATEWAY_URL:-}" ]]; then
  echo "AI_GATEWAY_URL must point at the local loopback AI Gateway" >&2
  exit 2
fi

if [[ -z "${PROSE_NOVEL_SANDBOX:-}" ]]; then
  echo "PROSE_NOVEL_SANDBOX must name an explicit private disposable sandbox directory" >&2
  exit 2
fi

sandbox="$(python3 "$script_dir/sandbox.py" ensure "$PROSE_NOVEL_SANDBOX")"
install -d -m 0700 "$sandbox/bin" "$sandbox/logs"

cli="${PROSE_MANUSCRIPT_CLI:-}"
if [[ -z "$cli" ]]; then
  cli="$sandbox/bin/prose-studio"
  echo "Building prose-studio CLI into $cli"
  (cd "$scenario_dir/cli" && go build -o "$cli" .)
fi

timeout="${PROSE_NOVEL_GO_TIMEOUT:-12h}"
cd "$scenario_dir/api"
PROSE_NOVEL_ACCEPTANCE=1 \
PROSE_NOVEL_SANDBOX="$sandbox" \
PROSE_MANUSCRIPT_CLI="$cli" \
  go test -count=1 -v -timeout "$timeout" ./handlers/studio -run '^TestNovelAcceptanceLive$'
