#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" != "exact 14-day cohort" ]]; then
  printf 'unknown top-five cohort target: %s\n' "${1:-}" >&2
  exit 2
fi

repo_root="$(cd "$(dirname "$0")/../../.." && pwd)"
cd "$repo_root/scenarios/program-runtime/api"
go run ./cmd/pr3_top_five_readonly 2026-11-24T18:09:20Z 2026-12-08T18:09:20Z
