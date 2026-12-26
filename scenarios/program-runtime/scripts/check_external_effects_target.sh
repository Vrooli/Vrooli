#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != "effectful owner scenarios" ]]; then
  printf 'unknown external-effect target: %s\n' "${1:-}" >&2
  exit 2
fi

repo_root="$(cd "$(dirname "$0")/../../.." && pwd)"
cd "$repo_root/scenarios/scenario-to-cloud"
python3 -m unittest discover -s api/certification -p 'test_cd5_external_effect_program.py' -v
cd api
go test ./operations -run '^(TestEqualReplayReturnsSameOperationAndConflictOnDifferentInput|TestOwnerRestartAfterAdmissionAndDuringEachMutatingStep|TestLostReplyReadsReceiptBeforeReplaying|TestLostReplyWithoutReceiptOwnerRecordsUnknownEffect)$' -count=1 -v
go test ./qemusvc ./computemanager -run '^(TestCD5AcquireRequestsManagerOwnedTarget|TestReleaseDestroysExactComputeManagerInstance|TestGeneratedGetListAndDestroyCalls|TestQEMURequestRejectsMissingIdempotencyOrLifetime)$' -count=1 -v
go test ./operationsvc -run '^(TestGetTargetReceiptAuthorizesBeforeFreshRead|TestGetTargetReceiptRefusesBeforeReachWhenTargetGrantFails|TestConnectGetTargetReceiptReturnsFreshTargetIdentity)$' -count=1 -v
