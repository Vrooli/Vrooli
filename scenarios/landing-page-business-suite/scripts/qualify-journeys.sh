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

ui_dist="$output_dir/lpbs-ui-dist"
(
  cd ui
  pnpm selector:check
  pnpm exec vite build --outDir "$ui_dist" --emptyOutDir
)
if [[ ! -s "$ui_dist/index.html" ]]; then
  echo "fresh LPBS candidate UI build did not produce index.html" >&2
  exit 1
fi
export VROOLI_AT7_BROWSER_UI_DIST="$ui_dist"
export VROOLI_J15_EVIDENCE="$output_dir/j15-evidence"
export VROOLI_LPBS_QUALIFICATION=1

cat >"$output_dir/suite.json" <<'JSON'
{
  "suite": "landing-page-business-suite/journey-qualification",
  "candidateSourceIdentity": "Pinned and rechecked by Test Genie evidence production admission.",
  "desktopArtifactIdentity": "J10_NEXT_APPIMAGE must be generated from this exact candidate source; Test Genie does not establish that provenance. Its SHA-256 is recorded in producer-inputs.json.",
  "journeytest": {
    "command": "go test -tags=lpbs_qualification,journey ./journeytest",
    "selection": "entire package",
    "existingSpecializedTag": "journey"
  },
  "rootJourneySelection": [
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
    "TestDesktopUpdateJourneyServer"
  ],
  "assertions": "Owner-authored Go test assertions remain authoritative; any failing assertion fails this producer."
}
JSON
appimage_sha256="$(sha256sum "$J10_NEXT_APPIMAGE" | cut -d ' ' -f 1)"
cat >"$output_dir/producer-inputs.json" <<JSON
{
  "candidateSourceIdentity": "Test Genie pinned producer admission",
  "ui": "built from the admitted candidate source into this run's private output directory",
  "desktopAppImage": {
    "sha256": "$appimage_sha256"
  }
}
JSON

cd api
go test -json -tags=lpbs_qualification,journey ./journeytest \
  -count=1 -timeout=70m 2>&1 | tee "$output_dir/journeytest.jsonl"
go test -json -tags=integration,lpbs_rehearsal ./... \
  -run '^(TestScopedSubscriptionBrowserJourney|TestScopedSubscriptionBundleUpgradeBrowserJourney|TestScopedSubscriptionSecondAppBrowserJourney|TestScopedSubscriptionSameIdentityWorkspaceBrowserJourney|TestScopedSubscriptionAccountSwitchBrowserJourney|TestCheckoutProviderCustomerRequiresSameCommercialAccount|TestSensitiveAdminRouteInventoryUsesStepUp|TestIntegration_Status_(Active_Download_Allowed|Canceled_Download_Denied)|TestPS2InputSpecificResultsSurviveReaderRestart|TestDesktopUpdateJourneyServer)$' \
  -count=1 -timeout=15m 2>&1 | tee "$output_dir/root-journeys.jsonl"
