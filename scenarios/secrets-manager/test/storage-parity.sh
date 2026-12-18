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
# The API and recovery packages initialize the same disposable schema.
if ! TEST_DATABASE_URL="postgres://postgres@${address}/postgres?sslmode=disable" go test -p=1 -count=1 -json ./... >"$events"; then
    cat "$events"
    exit 1
fi

jq -r -s -f "$repo_root/scripts/tests/require-go-test-passes.jq" --args \
    secrets-manager-api \
    TestSQLiteResourceDeclarationsHaveIndependentStorageIDs \
    TestPostgresResourceDeclarationsHaveIndependentStorageIDs \
    TestResourceValidationSummaryCountsEachDeclaredSecretOnce \
    TestSQLiteResourceUpdatesRollBackWhenReadbackFails \
    TestPostgresResourceUpdatesRollBackWhenReadbackFails \
    TestSQLiteAllowlistRouteLifecycle \
    TestPostgresAllowlistRouteLifecycle \
    TestSQLiteWatchlistStoresEncryptedValuesAndReturnsMetadata \
    TestPostgresWatchlistStoresEncryptedValuesAndReturnsMetadata \
    TestValidationReadsLegacyInventoryWithoutUnrelatedMetadata \
    TestPostgresResourceValidationSummaryCountsEachDeclaredSecretOnce \
    TestPostgresAuditEventsAreIdempotentAndIntegrityChecked \
    TestPostgresVaultSchemaRollsBackFailedAuditIndex \
    TestSQLiteVaultSchemaRollsBackFailedAuditIndex \
    TestPasswordManagerMemberRemovalRevokesProtectedRequests \
    TestVaultItemListAndExportBreakTimestampTiesByID \
    TestPostgresVaultItemListAndExportScope \
    TestPostgresAssuranceHasOneSuccessfulConsumer \
    TestAccessRequestIdempotencySurvivesManagerRestart \
    TestPostgresAccessRequestIdempotencySurvivesManagerRestart \
    TestPasswordManagerExpiredAccessRequestBecomesTerminal \
    TestPostgresExpiredAccessRequestBecomesTerminal \
    TestPostgresGrantListMatchesScopedRead \
    TestParentGrantRevocationClosesDelegatedBrowserAndBrokerHandles \
    TestPostgresParentGrantRevocationClosesDelegatedBrowserAndBrokerHandles \
    TestGrantRevocationRollsBackWhenBrokerWriteFails \
    TestPostgresItemCreateRetryWithForeignKeys \
    TestPostgresSecurityScanPersistencePreservesSummary \
    TestPostgresOverrideCopyKeepsDestinationScopeAndConflictMode \
    TestSQLiteOverrideCopyKeepsDestinationScopeAndConflictMode \
    TestSQLiteOverrideRouteLifecycle \
    TestPostgresOverrideRouteLifecycle \
    TestSQLiteOverrideStoreReplacementAndScope \
    TestPostgresOverrideStoreReplacementAndScope \
    TestSQLiteCampaignStoreRoundTrip \
    TestPostgresCampaignStoreRoundTrip \
    TestFileCampaignStoreRoundTrip \
    TestFileCampaignStorePreservesConcurrentWrites \
    TestFileCampaignStorePreservesUnreadableData \
    TestFileCampaignStoreRequiresRoutedTestRoot \
    TestPostgresCampaignIDMigrationPreservesExistingIDs \
    TestDesktopSchemaRepairsMissingStrategyIDs \
    TestDesktopDatabaseMigratesLegacyPrivateState \
    TestDesktopTierReadinessTreatsLegacyEmptyStrategiesAsBlocking \
    TestOrientationReportsUnavailableEvidence \
    TestDevelopmentVaultUsesIsolatedSQLite \
    TestSQLiteItemCreateRetryWithForeignKeys \
    TestSecurityScanPersistencePreservesSummaryAndRollsBackFindings \
    TestCleanupOrphans_WithOrphan \
    TestSQLiteCleanupOrphans \
    TestDeleteOverridesByID <"$events"
jq -r -s -f "$repo_root/scripts/tests/require-go-test-passes.jq" --args \
    secrets-manager-api/internal/vault/recovery/flow \
    TestSQLiteRecoveryEpochFormalReplay TestPostgresRecoveryEpochFormalReplay <"$events"
