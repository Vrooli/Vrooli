#!/usr/bin/env bash
set -euo pipefail

repo_root="${VROOLI_REPO_ROOT:-$(git -C "$(dirname "$0")/../../.." rev-parse --show-toplevel)}"
LAST_TEST_OUTPUT=""
stage="${1:-standalone}"
case "$stage" in
  pre|post|standalone) ;;
  *) echo "usage: $0 [pre|post|standalone]" >&2; exit 2 ;;
esac
cd "$repo_root"
echo "ST2_GUARD_STAGE=$stage"

run_expected_test() {
  local test_name="$1"
  shift
  local output
  if ! output="$("$@" 2>&1)"; then
    printf '%s\n' "$output"
    return 1
  fi
  LAST_TEST_OUTPUT="$output"
  printf '%s\n' "$output"
  if ! grep -Fq -- "--- PASS: $test_name" <<<"$output"; then
    echo "ST2_CANARY=unknown missing pass marker for $test_name (skipped or output changed)" >&2
    return 1
  fi
  if grep -Fq -- "--- SKIP: $test_name" <<<"$output"; then
    echo "ST2_CANARY=unknown required test skipped: $test_name" >&2
    return 1
  fi
}

skill_read_status=0
if skill_output="$(prompt-manager skill read adaptive-research --format markdown 2>&1)"; then
  if [[ "$skill_output" != *"## Adaptive research"* ]]; then
    echo "ST2_SKILL_READ=unknown expected skill heading absent" >&2
    skill_read_status=1
  else
    echo "ST2_SKILL_READ=PASS bytes=${#skill_output}"
  fi
else
  skill_exit=$?
  first_error="$(head -n 1 <<<"$skill_output")"
  echo "ST2_SKILL_READ=unknown exit=$skill_exit error=$first_error" >&2
  direct_skill="$repo_root/scenarios/research-desk/skills/adaptive-research/SKILL.md"
  if grep -Fq '## Adaptive research' "$direct_skill"; then
    echo "ST2_SKILL_READ_DIRECT=PASS source=$direct_skill (CLI remains unknown)"
  else
    echo "ST2_SKILL_READ_DIRECT=unknown source=$direct_skill" >&2
  fi
  skill_read_status=1
fi

run_expected_test TestSharedGrantPoolAcrossProductionProducers \
  bash -c 'cd "$1" && go test -timeout 120s -run "^TestSharedGrantPoolAcrossProductionProducers$" -count=1 -v ./internal/wiring' _ "$repo_root/scenarios/agent-manager/api"
run_expected_test TestFiniteDeliveryPromptSnapshot \
  bash -c 'cd "$1" && go test -timeout 120s ./internal/heartbeat -run "^(TestFiniteDeliveryPromptSnapshot|TestSeededWakePathCanary)$" -count=1 -v' _ "$repo_root/scenarios/prompt-manager/api"
run_expected_test TestStandingScorecardUsesLiveReachabilityAndReportsUnknowns \
  bash -c 'cd "$1" && go test -timeout 120s ./teams -run "^TestStandingScorecardUsesLiveReachabilityAndReportsUnknowns$" -count=1 -v' _ "$repo_root/scenarios/prompt-manager/cli"
for reachability in '"value": "true"' '"value": "false"' '"value": "unknown"'; do
  if ! grep -Fq -- "$reachability" <<<"$LAST_TEST_OUTPUT"; then
    echo "ST2_REACHABILITY=unknown missing seeded instrument value $reachability" >&2
    exit 1
  fi
done
echo "ST2_REACHABILITY=PASS seeded_fixture=true,false,unknown"
run_expected_test TestClientRejectsInvalidClaimsAndProviderOutage \
  bash -c 'cd "$1" && go test -timeout 120s ./owneridentity -run "^TestClientRejectsInvalidClaimsAndProviderOutage$" -count=1 -v' _ "$repo_root/packages/api-core"

python3 -I scenarios/research-desk/skills/research-coordination/scripts/test_scorecard.py
base_revision="${ST2_BASE_REVISION:-$(git -C "$repo_root" rev-parse HEAD)}"
after_revision="$(bash "$repo_root/scenarios/research-desk/scripts/st2-landing-git-snapshot.sh" \
  "$repo_root" "$base_revision" \
  "$repo_root/scenarios/research-desk/scripts/st2-landing-path-set.json")"
echo "ST2_GIT_RECEIPT before=$base_revision after=$after_revision pathset=scenarios/research-desk/scripts/st2-landing-path-set.json"
python3 -I scenarios/research-desk/skills/research-coordination/scripts/scorecard.py \
  --git-diff "$base_revision" "$after_revision" \
  --git-repo "$repo_root" \
  --git-paths scenarios/research-desk/scripts/st2-landing-path-set.json
python3 -I scenarios/research-desk/skills/research-coordination/scripts/scorecard.py \
  --changes scenarios/research-desk/skills/research-coordination/scripts/testdata/sw23-line-accounting-example-v1.json

if [[ "$skill_read_status" -ne 0 ]]; then
  echo "ST2_GUARD_RESULT=failed skill_read=unknown"
  exit 1
fi
echo "ST2_GUARD_RESULT=PASS"
