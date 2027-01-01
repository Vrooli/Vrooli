#!/usr/bin/env bash
# Local-only seller, journal and publisher replay. All financial records are
# synthetic. No live API, authentication, signing or publication is performed.
set -euo pipefail
umask 077
# Always use disposable test containers, even in a terminal configured for CI.
unset TEST_DATABASE_URL
if [[ $# -lt 1 || $# -gt 2 || -z "$1" || ( $# -eq 2 && "$2" != --browser ) ]]; then
  echo "Usage: rehearse-placements.sh NEW_PRIVATE_DIRECTORY [--browser]" >&2
  exit 2
fi

root="$(cd "$(dirname "$0")/../../.." && pwd)"
mkdir -- "$1" || { echo "Use a new directory to protect prior evidence." >&2; exit 2; }
output="$(cd "$1" && pwd)"
site="$root/scenarios/landing-page-business-suite"
publisher="$root/scenarios/channel-manager"
journal="$root/scenarios/money-ledger"
export GOMAXPROCS="${GOMAXPROCS:-4}"

check() {
  local name="$1" owner="$2"
  shift 2
  echo "Checking $name"
  if ! (cd "$owner" && "$@") >"$output/$name.log" 2>&1; then
    echo "Check failed. Inspect $output/$name.log" >&2
    return 1
  fi
}

check contracts "$root/packages/proto" go test -count=1 ./contracts/placement ./contracts/moneyledger
check journal "$journal/api" env MONEY_LEDGER_PRIVATE_REPLAY="$output" go test -count=1 -v ./internal/ledger -run '^TestSettlementJournalReplay$'
test -s "$output/journal.json"
check checkout "$site/api" go test -count=1 -v ./internal/commerce -run '^TestCheckoutPlacementSurvivesRetryAndRefusal$'
check seller "$site/api" env LPBS_PRIVATE_REPLAY="$output" go test -count=1 -v . -run '^Test(RetainedPlacementRevenue|PublishedPlacementEvidence|RehearseSettlementBoundary|PlacementReaderAuthority)$'
test -s "$output/report.json"
test -s "$output/late.json"
check publisher "$publisher/api" env CHANNEL_MANAGER_PLACEMENT_FIXTURE="$output/report.json" \
  CHANNEL_MANAGER_PRIVATE_COMPARISON="$output" go test -count=1 -v ./internal/channelmanager ./handlers/channelmanager \
  -run '^Test(PersistPrivatePlacementFixture|ReadPrivatePlacementFixture|SelectFrozenPlacementAndSaveComparison|FetchPlacementReport)$'
test -s "$output/comparison.json"
test -s "$output/latest.json"
check tasks "$root/scenarios/web-console/api" go test -count=1 -v . -run '^TestOptionalReviewedTaskComparison$'

if [[ "${2:-}" == --browser ]]; then
  check activity "$root/scenarios/web-console/api" env WEB_CONSOLE_TASK_BROWSER="$output/activity" \
    go test -count=1 -v . -run '^TestReviewedTaskBrowser$'
  check seller-ui "$site/ui" node_modules/.bin/vite build --outDir "$output/seller-ui"
  check buyer "$site/api" env LPBS_PLACEMENT_BROWSER="$output/browser" LPBS_BROWSER_DIST="$output/seller-ui" \
    go test -count=1 -v . -run '^TestPlacementBrowser$'
  test -s "$output/browser/report.json"
  check browser-reader "$publisher/api" env CHANNEL_MANAGER_PLACEMENT_FIXTURE="$output/browser/report.json" \
    go test -count=1 -v ./handlers/channelmanager -run '^TestReadPrivatePlacementFixture$'
  test -s "$output/browser/conversion.json"
  check purchase-reader "$publisher/api" env CHANNEL_MANAGER_PLACEMENT_FIXTURE="$output/browser/conversion.json" \
    go test -count=1 -v ./handlers/channelmanager -run '^TestReadPrivatePlacementFixture$'
  check publisher-ui "$publisher/ui" node_modules/.bin/vite build --outDir "$output/publisher-ui"
  check comparison "$publisher/ui" python3 scripts/replay_site_comparison.py "$output" "$output/publisher-ui"
fi
echo "Isolated rehearsal complete. Evidence in $output"
