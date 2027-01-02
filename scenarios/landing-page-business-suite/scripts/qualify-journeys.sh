#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 || -z "$1" ]]; then
  echo "usage: qualify-journeys.sh <private-output-directory>" >&2
  exit 2
fi

output_dir="$1"
mkdir -p "$output_dir"

# These tests intentionally skip without inputs. Require them before dispatch so
# a green producer receipt always includes the selected customer and desktop paths.
if [[ -z "${J10_NEXT_APPIMAGE:-}" || ! -f "${J10_NEXT_APPIMAGE}" ]]; then
  echo "J10_NEXT_APPIMAGE must name the generated desktop artifact for this candidate" >&2
  exit 2
fi
if [[ ! -x ui/node_modules/.bin/vite ]]; then
  echo "LPBS UI dependencies are not installed in the candidate workspace" >&2
  exit 2
fi

output_dir="$(cd "$output_dir" && pwd)"
ui_dist="$(mktemp -d "${TMPDIR:-/tmp}/lpbs-ui.XXXXXXXX")"
trap 'rm -r -- "$ui_dist"' EXIT
(
  cd ui
  # Test Genie already installed the frozen dependency graph. Invoke the
  # installed tools without Corepack bootstrapping from an empty sandbox home.
  node scripts/generate-selector-manifest.mjs --check
  node_modules/.bin/vite build --outDir "$ui_dist" --emptyOutDir
)
if [[ ! -s "$ui_dist/index.html" ]]; then
  echo "fresh LPBS candidate UI build did not produce index.html" >&2
  exit 1
fi
export VROOLI_AT7_BROWSER_UI_DIST="$ui_dist"
export VROOLI_J15_EVIDENCE="$output_dir/j15-evidence"
export LPBS_PS2_PHONE_RESULT="$output_dir/phone-result.json"
export LPBS_PS2_PHONE_SCREENSHOT="$output_dir/phone.png"
export VROOLI_LPBS_QUALIFICATION=1
export GOWORK=off
# Test Genie has already authenticated the source bundle containing this catalog.
export VROOLI_JOURNEY_PACKAGED_CATALOG_FILE="$(cd ../ai-gateway/api/internal/catalog && pwd)/providers.generated.json"
test -s "$VROOLI_JOURNEY_PACKAGED_CATALOG_FILE"

cat >"$output_dir/suite.json" <<'JSON'
{
  "suite": "landing-page-business-suite/journey-qualification",
  "candidateSourceIdentity": "Pinned and rechecked by Test Genie evidence production admission.",
  "desktopArtifactIdentity": "Test Genie retrieves the admitted Scenario to Desktop object with its candidate identity and digest. The received bytes are measured in producer-inputs.json.",
  "journeytest": {
    "command": "go test -tags=lpbs_qualification,journey ./journeytest",
    "selection": "All package tests except the separate managed-host restart. Isolated restart coverage is mandatory.",
    "managedRestartRequiredForHostClaims": "TestAC3_ManagedGatewayScenarioRestartRecoversPendingReceiptThroughFundedDoor",
    "required": [
      "TestAC2ProductionArtifactCatalogReachesLPBSCreditsChooser",
      "TestAC3_IsolatedGatewayProcessRestartRecoversPendingReceiptThroughFundedDoor",
      "TestJ2_StreamOutlastsTwoMinutes",
      "TestJ2_StreamOutlastsTenMinutes",
      "TestJoinedHostedDuplexCreditRecovery",
      "TestServiceOrderReactPhoneCheckoutBrowserJourney"
    ],
    "subprocessEntrypoints": [
      "TestHostedBatchRecoveryWorkerProcess", "TestJourneyDoorServer",
      "TestJourneyRecoveryServer", "TestWebsiteVerificationOrderServer"
    ],
    "separateEnvironments": [
      "TestHostedBatchReplicaLoad", "TestHostedBatchSustainedReplicaLoad",
      "TestInstalledVerificationPluginDiscovery", "TestInstalledWebsiteClient", "TestWebsiteVerificationExternalX402"
    ],
    "existingSpecializedTag": "journey"
  },
  "rootJourneySelection": [
    "TestAquilaPlusBrowserJourney",
    "TestScopedSubscriptionBrowserJourney",
    "TestScopedSubscriptionBundleUpgradeBrowserJourney",
    "TestScopedSubscriptionSecondAppBrowserJourney",
    "TestScopedSubscriptionSameIdentityWorkspaceBrowserJourney",
    "TestScopedSubscriptionAccountSwitchBrowserJourney",
    "TestCheckoutProviderCustomerRequiresSameCommercialAccount",
    "TestSensitiveAdminRouteInventoryUsesStepUp",
    "TestIntegration_Status_Active_Download_Allowed",
    "TestIntegration_Status_Canceled_Download_Denied",
    "TestPS2InputSpecificResultsSurviveReaderRestart",
    "TestCandidateDeliveryRoundTrip"
  ],
  "desktopDelivery": "Verifies manifest, redirect, downloaded candidate bytes and delivery events. Scenario to Desktop runs the separate two-version upgrade journey.",
  "assertions": "Owner-authored Go test assertions remain authoritative; any failing assertion fails this producer."
}
JSON
appimage_sha256="$(sha256sum "$J10_NEXT_APPIMAGE" | cut -d ' ' -f 1)"
cat >"$output_dir/producer-inputs.json" <<JSON
{
  "candidateSourceIdentity": "Test Genie pinned producer admission",
  "ui": "built from the admitted candidate source into this run's private scratch directory",
  "desktopAppImage": {
    "sha256": "$appimage_sha256"
  }
}
JSON

cd api
reporter="$(pwd)/../scripts/journey_evidence.py"
managed_test="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["journeytest"]["managedRestartRequiredForHostClaims"])' "$output_dir/suite.json")"
root_tests="$(python3 -c 'import json,sys; print("|".join(json.load(open(sys.argv[1]))["rootJourneySelection"]))' "$output_dir/suite.json")"

# Keep the admission decision closed on either failure, but also finish the
# independent browser and desktop checks so a single run explains both results.
failed=0
go test -json -tags=lpbs_qualification,journey ./journeytest \
  -skip "^($managed_test)$" -count=1 -timeout=70m 2>&1 | \
  python3 -u "$reporter" "$output_dir" journeytest || failed=1
go test -json -tags=integration,lpbs_rehearsal . \
  -run "^($root_tests)$" -count=1 -timeout=15m 2>&1 | \
  python3 -u "$reporter" "$output_dir" root-journeys || failed=1
exit "$failed"
