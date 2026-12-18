#!/usr/bin/env bash
set -euo pipefail

# Live short-form comparison for the human-voice lane.
#
# This script does not grade. It records paired outputs and the provider/model
# that actually served each side, so a run made before Prose access is visible
# as a fallback comparison rather than a Prose comparison. Run it again after
# access is granted and compare the recorded provider fields.
#
# Usage:
#   AI_GATEWAY_URL=http://localhost:<api-port> \
#     scenarios/prose-studio/evals/run-human-voice-compare.sh
#
# The gateway API port can be found with:
#   vrooli scenario port ai-gateway API_PORT

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
spec="$root/evals/human-voice.primary.json"
run_dir="${PROSE_STUDIO_EVAL_DIR:-$root/.vrooli/evals/runs}"
gateway="${AI_GATEWAY_URL:-}"
schema_file="$(mktemp)"
trap 'rm -f "$schema_file"' EXIT
printf '{"type":"string"}' > "$schema_file"
mkdir -p "$run_dir"
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
output="$run_dir/human-voice-$stamp.json"

if [[ -z "$gateway" ]]; then
  echo "AI_GATEWAY_URL is required (for example: http://localhost:\$(vrooli scenario port ai-gateway API_PORT))" >&2
  exit 2
fi

run_role() { # role prompt
  local role="$1" prompt="$2"
  AI_GATEWAY_URL="$gateway" ai-gateway inference run \
    --source "$prompt" \
    --schema "$schema_file" \
    --instruction "Write the finished short-form text the request asks for. Return only the text." \
    --role "$role" \
    --profile remote-only \
    --privacy-class internal \
    --privacy-provenance "prose-studio:human-voice-eval" \
    --max-output-tokens 700 \
    --json
}

rows='[]'
while read -r prompt_json; do
  id="$(jq -r '.id' <<<"$prompt_json")"
  kind="$(jq -r '.kind' <<<"$prompt_json")"
  prompt="$(jq -r '.prompt' <<<"$prompt_json")"
  echo "== $id ($kind) ==" >&2
  candidate="$(run_role write.human "$prompt")"
  control="$(run_role write.default "$prompt")"
  rows="$(jq -c \
    --arg id "$id" --arg kind "$kind" --arg prompt "$prompt" \
    --argjson candidate "$candidate" --argjson control "$control" \
    '. + [{id:$id,kind:$kind,prompt:$prompt,write_human:$candidate,write_default:$control}]' \
    <<<"$rows")"
  printf '  write.human: %s/%s\n' \
    "$(jq -r '.provider // "error"' <<<"$candidate")" \
    "$(jq -r '.model // ""' <<<"$candidate")" >&2
  printf '  write.default: %s/%s\n' \
    "$(jq -r '.provider // "error"' <<<"$control")" \
    "$(jq -r '.model // ""' <<<"$control")" >&2
done < <(jq -c '.prompts[]' "$spec")

jq -n \
  --arg run_id "$stamp" \
  --arg spec "$(jq -c '.' "$spec")" \
  --argjson rows "$rows" \
  '{run_id:$run_id, spec:($spec|fromjson), rows:$rows, caveat:"Recorded comparison only. Check each row provider: write.human served by prose is the Prose condition; openrouter, orcarouter, or ollama means the fallback was measured instead."}' \
  | tee "$output"
echo "evidence=$output" >&2
