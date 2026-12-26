#!/usr/bin/env bash
set -euo pipefail

: "${TEST_GENIE_TARGET_API_BASE:?Workflow Health must provide the target API URL}"
: "${TEST_GENIE_ROUTING_LEASE_ID:?Workflow Health routed lease is required}"
: "${TEST_GENIE_SCENARIO_DIR:?Workflow Health must provide the scenario directory}"

repo_root="${TEST_GENIE_REPO_ROOT:?Workflow Health must provide the repository root}"
cli_dir="$repo_root/scenarios/device-studio/cli"
state_root="${PLAYBOOKS_SEED_STATE_DIR:?Workflow Health must supply the private seed state directory}"
[[ "$state_root" == /* && "$state_root" == "${VROOLI_STORAGE_ROOT:-}" &&
   "${state_root##*/}" == "test-genie-playbooks-$TEST_GENIE_ROUTING_LEASE_ID" &&
   -d "$state_root" && ! -L "$state_root" ]] || { echo 'expected the exact private seed lease' >&2; exit 2; }
umask 077
tmp_dir="$(mktemp -d "$state_root/.device-studio.XXXXXX")"
trap 'rm -rf "$tmp_dir"' EXIT

(
  cd "$cli_dir"
  go build -mod=readonly -o "$tmp_dir/device-studio" .
)

export DEVICE_STUDIO_TEST_MODE=1
export DEVICE_STUDIO_TEST_LEASE_ID="$TEST_GENIE_ROUTING_LEASE_ID"
cli=("$tmp_dir/device-studio" --api-base "$TEST_GENIE_TARGET_API_BASE")
create_json="$tmp_dir/create.json"
list_before_json="$tmp_dir/list-before.json"
get_before_json="$tmp_dir/get-before.json"
rename_json="$tmp_dir/rename.json"
list_after_json="$tmp_dir/list-after.json"
get_after_json="$tmp_dir/get-after.json"
conflict_output="$tmp_dir/conflict.txt"

"${cli[@]}" projects create --name "E1 routed project" --json >"$create_json"
project_id="$(jq -er '.project.id' "$create_json")"
initial_revision="$(jq -er '.project.revision' "$create_json")"

"${cli[@]}" projects list --json >"$list_before_json"
jq -e --arg id "$project_id" 'any(.projects[]; .id == $id)' "$list_before_json" >/dev/null
"${cli[@]}" projects get "$project_id" --json >"$get_before_json"
jq -e --arg id "$project_id" --arg rev "$initial_revision" '.project.id == $id and (.project.revision | tostring) == $rev' "$get_before_json" >/dev/null

"${cli[@]}" projects rename "$project_id" --name "E1 routed project renamed" --expected-revision "$initial_revision" --json >"$rename_json"
current_revision="$(jq -er '.project.revision' "$rename_json")"
if "${cli[@]}" projects rename "$project_id" --name "E1 stale attempted rename" --expected-revision "$initial_revision" --json >"$tmp_dir/stale.json" 2>"$conflict_output"; then
  echo "stale rename unexpectedly succeeded" >&2
  exit 1
fi
if ! grep -Fq "expected revision $initial_revision, current revision $current_revision" "$conflict_output"; then
  echo "stale rename failed without the typed current revision detail:" >&2
  cat "$conflict_output" >&2
  exit 1
fi

"${cli[@]}" projects get "$project_id" --json >"$get_after_json"
jq -e --arg id "$project_id" --arg name "E1 routed project renamed" --arg rev "$current_revision" '.project.id == $id and .project.name == $name and (.project.revision | tostring) == $rev' "$get_after_json" >/dev/null
"${cli[@]}" projects list --json >"$list_after_json"
jq -e --arg id "$project_id" --arg name "E1 routed project renamed" 'any(.projects[]; .id == $id and .name == $name)' "$list_after_json" >/dev/null

state_path="$state_root/seed-state.json"
set -o noclobber
jq -n \
  --arg project_id "$project_id" \
  --arg project_name "E1 routed project renamed" \
  --argjson initial_revision "$initial_revision" \
  --argjson current_revision "$current_revision" \
  '{e1RoutedProject:{id:$project_id,name:$project_name,initialRevision:$initial_revision,currentRevision:$current_revision,listedBefore:true,openedBefore:true,staleConflictRejected:true,reopenedAfterRename:true,listedAfter:true}}' \
  >"$state_path"

echo "E1 routed project journey passed through the direct CLI with test-mode header; state recorded at $state_path"
