#!/usr/bin/env bats
# Read-only deployment checks. Exercise the running instance and the registered
# provider. The isolated server suite covers writes with temporary identities.

setup() {
  export VROOLI_LOCAL_REFRESH=0
  scenario="${BATS_TEST_DIRNAME}/.."
  provider="$(jq -ce '[.providers[] | select(.provider_id == "vrooli-onboarding.configuration")] |
    select(length == 1) | .[0]' "$scenario/.vrooli/search.json")"
  provider_id="$(jq -r .provider_id <<<"$provider")"
}

request_api() {
  local port path
  port="${API_PORT:-$(vrooli scenario port vrooli-onboarding API_PORT)}"
  [[ "$port" =~ ^[0-9]+$ ]] || return 1
  path="$(jq -er --arg id "$1" '.endpoints[] | select(.id == $id) | .path' "$scenario/.vrooli/endpoints.json")" || return 1
  shift
  curl --noproxy '*' --max-time 10 --fail --silent --show-error "http://127.0.0.1:$port$path" "$@"
}

@test "The running Onboarding API reports its health and protects its responses" {
  result="$(request_api health -D "$BATS_TEST_TMPDIR/headers")"
  jq -e '.status == "healthy"' <<<"$result"
  grep -iq '^X-Content-Type-Options: nosniff' "$BATS_TEST_TMPDIR/headers"
}

@test "The published Connect glossary accepts a question and rejects malformed input" {
  result="$(request_api glossary_search -H 'Content-Type: application/json' -d '{"query":"service.json"}')"
  jq -e '.entries[0].term == "service.json"' <<<"$result"
  run request_api glossary_search -H 'Content-Type: application/json' -d '{' -w '%{http_code}'
  [ "$status" -eq 22 ]
  [[ "$output" == *400 ]]
}

# [REQ:ONB-CONFIG-DISCOVERY]
@test "Search Hub has the active production provider and its current reviewed questions" {
  providers="$(search-hub providers list --type configuration --json)"
  jq -e --arg id "$provider_id" 'any(.providers[];
    .provider_id == $id and .lifecycle == "LIFECYCLE_PRODUCTION" and .state == "PROVIDER_STATE_ACTIVE")' <<<"$providers"
  suites="$(search-hub evals list --provider "$provider_id" --json)"
  jq -e --argjson p "$provider" '
    def labels: map([(.id // .case_id), .query, .expect_ids, .expect_within_top_k,
      .expect_no_strong_hit, .expect_max_score]) | sort;
    any(.suites[]; .provider_id == $p.provider_id and .state == "active"
      and .suite_id == ($p.tests.suite_id // ($p.provider_id + ".primary"))
      and (.cases | labels) == ($p.tests.cases | labels))' <<<"$suites"
}

# [REQ:ONB-CONFIG-DISCOVERY]
@test "Search Hub answers the reviewed questions with public screens from this build" {
  places="$scenario/api/internal/glossary/places.json"
  group="$(jq -er .provider_group <<<"$provider")"
  cases="$(jq -ce '.tests | select(
    ([.cases[] | select(.expect_ids | length > 0)] | length) >= .minimum.reviewed_positive
    and ([.cases[] | select(.expect_no_strong_hit)] | length) >= .minimum.negative
  ) | .cases[]' <<<"$provider")"
  while read -r example; do
    echo "Checking $(jq -r .id <<<"$example")"
    question="$(jq -er .query <<<"$example")"
    result="$(search-hub query "$question" --group "$group" --type configuration --json)"
    jq -e --arg id "$provider_id" --argjson c "$example" --slurpfile screens "$places" '
      [.groups[] | select(.provider_id == $id and (.error | not))] as $g |
      ($g[0].hits // []) as $hits |
      ($g | length) == 1 and (.corpora_searched | index($id) != null)
      and all($hits[]; . as $hit | any($screens[0][]; .id == $hit.id and .route == $hit.path
        and .title == $hit.title and .purpose == $hit.snippet))
      and if $c.expect_no_strong_hit then
        (any(.query_parts[]; .status == "STATUS_SEARCHED_EMPTY") or ($hits | length) > 0)
        and all($hits[]; (.score | type) == "number" and .score <= $c.expect_max_score)
      else
        any($hits[:$c.expect_within_top_k][]; .id as $hit | $c.expect_ids | index($hit) != null)
      end' <<<"$result" || return 1
  done <<<"$cases"
}
