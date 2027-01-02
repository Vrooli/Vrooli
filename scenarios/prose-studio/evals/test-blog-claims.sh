#!/usr/bin/env bash
# Exercise the whole blog runner offline, including the real Content Desk library.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/studio/evals"
ln -s "$here/../../content-desk" "$tmp/content-desk"
ln -s "$here/baselines" "$tmp/studio/evals/baselines"
cp "$here/run-blog.sh" "$tmp/studio/evals/"
jq '.mechanical_gates.blind_comparison_required=false | .samples.scenario=2 |
    .evidence_claims=["Operators record the run identifier"]' "$here/blog.primary.json" > "$tmp/studio/evals/blog.primary.json"

export API_BASE_URL=http://fixture CONTENT_DESK_API_BASE_URL=http://forbidden PROSE_STUDIO_EVAL_DIR="$tmp/results"
curl() {
  case "$*" in
    *http://fixture/api/v1/prose/documents*)
      if [[ -e "$PROSE_STUDIO_EVAL_DIR/seen" ]]; then
        echo '{"assembled_text":"A different topic."}'
      else
        touch "$PROSE_STUDIO_EVAL_DIR/seen"
        echo '{"assembled_text":"Café. Operators record the run identifier."}'
      fi ;;
    *http://fixture/api/v1/prose/*) echo '{}' ;;
    *) echo "$*" >> "$PROSE_STUDIO_EVAL_DIR/unexpected"; return 1 ;;
  esac
}
export -f curl
# The second document lacks the claim, so the run must fail and retain evidence.
if bash "$tmp/studio/evals/run-blog.sh" > "$tmp/report"; then exit 1; fi
[[ ! -e "$PROSE_STUDIO_EVAL_DIR/unexpected" ]]
[[ -s "$tmp/report" ]]
jq -e '.content_desk_draft_id == null and .gates.evidence_claim_coverage == false and
  (.claim_coverage | length) == 2 and .claim_coverage[0].allDeclaredCited and
  .claim_coverage[0].supportedSpans[0].Start == 7 and
  .claim_coverage[1].allDeclaredCited == false' "$tmp/report"
