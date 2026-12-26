#!/usr/bin/env bash
set -euo pipefail

scenario_root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
repo_root=$(cd -- "$scenario_root/../.." && pwd)
events=$(mktemp)
container=
cleanup() {
    if [[ -n "$container" ]]; then
        docker stop "$container" >/dev/null
    fi
    rm -f -- "$events"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

container=$(docker run --pull never --rm -d -e POSTGRES_HOST_AUTH_METHOD=trust \
    -p 127.0.0.1::5432 postgres:16-alpine)
for attempt in {1..30}; do
    if docker exec "$container" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then
        break
    fi
    sleep 1
done
docker exec "$container" pg_isready -h 127.0.0.1 -U postgres
address=$(docker port "$container" 5432/tcp)

cd "$scenario_root/api"
# Run both backends against disposable state. A skip or renamed test is a failure.
api_tests=(
    TestSQLiteManifestInventoryIDsAreIndependent
    TestEmptyManifestDoesNotRetrySeed
    TestPostgresManifestInventoryIDsAreIndependent
    TestDesktopDatabaseProvidesPrivatePortableSecretMetadata
    TestDesktopDatabaseMigratesLegacyPrivateState
    TestPostgresVaultSchemaRollsBackFailedAuditIndex
    TestPasswordManagerPersistsEncryptedItemsInSQLite
    TestAccessRequestIdempotencySurvivesManagerRestart
    TestJobDecisionIsAtomicAndResumesAfterRestart
    TestJobLoginAndHumanSteps
    TestPostgresJobLoginAndHumanSteps
    TestPostgresDailyKeyCap
    TestCheckupPasswordAgeSurvivesEditsAndMigration
    TestLockedWorkspaceHidesNamedFeedsAndKeepsEmergencyControls
    TestEveryoneOutWorksWhileLocked
    TestRetiredSecurityAndDeploymentSurfacesAreAbsent
)
recovery_tests=(TestSQLiteRecoveryEpochFormalReplay TestPostgresRecoveryEpochFormalReplay)
pattern=$(IFS='|'; echo "${api_tests[*]}|${recovery_tests[*]}")
if ! TEST_DATABASE_URL="postgres://postgres@${address}/postgres?sslmode=disable" \
    go test -p=1 -count=1 -json -run "^($pattern)$" . ./internal/vault/recovery/flow >"$events"; then
    cat "$events"
    exit 1
fi
require_passes() {
    jq -r -s --argjson reject_any_skip true -f "$repo_root/scripts/tests/require-go-test-passes.jq" --args "$@" <"$events"
}
require_passes secrets-manager-api "${api_tests[@]}"
require_passes secrets-manager-api/internal/vault/recovery/flow "${recovery_tests[@]}"
