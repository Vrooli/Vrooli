#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
  healthy-empty)
    case_regex='^TestKernelOwnerTaskDoesNotReplayAcrossInterruptionBoundaries/healthy-empty$'
    ;;
  unavailable)
    case_regex='^TestKernelOwnerTaskDoesNotReplayAcrossInterruptionBoundaries/unavailable-before-effect$'
    ;;
  degraded/no_grant)
    case_regex='^TestKernelOwnerTaskDoesNotReplayAcrossInterruptionBoundaries/degraded-typed-refusal$'
    ;;
  malformed)
    case_regex='^TestKernelOwnerTaskDoesNotReplayAcrossInterruptionBoundaries/malformed-provider-response$'
    ;;
  "partial effect")
    case_regex='^TestKernelOwnerTaskDoesNotReplayAcrossInterruptionBoundaries/partial-effect-refusal$'
    ;;
  "interruption and reopen")
    case_regex='^TestKernelOwnerTaskDoesNotReplayAcrossInterruptionBoundaries/(before-start|after-start-before-effect|after-effect-before-complete|after-complete)$'
    ;;
  *)
    printf 'unknown native fault target: %s\n' "${1:-}" >&2
    exit 2
    ;;
esac

cd "$(dirname "$0")/../api"
go test ./handlers/tasks -run "$case_regex" -count=1
