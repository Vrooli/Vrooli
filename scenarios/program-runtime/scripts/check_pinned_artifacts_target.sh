#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != "program-runtime library" ]]; then
  printf 'unknown pinned-artifact target: %s\n' "${1:-}" >&2
  exit 2
fi

cd "$(dirname "$0")/../api"
go test ./handlers/library -run '^TestDeclaredRunCarriesPinnedHelperContractToRealKernel$' -count=1
go test ./internal/library -run '^TestDeclaredArtifactSurvivesSourceChangeAndRepositoryRestart$' -count=1
go test ./internal/programs -run '^TestProgramLeaseScopeClosesOnEveryTerminalResult$' -count=1
go test ./internal/bindings -run '^TestProgramLeaseScopeKeepsCalledDependencyHeldUntilTerminal$' -count=1
