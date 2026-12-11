#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
  portfolio-audit)
    test_case='kernel/tests/test_transitive_real_library_schema.py::test_real_declared_schema_missing_refuses_before_child_or_binding_invocation'
    ;;
  "composed programs")
    test_case='kernel/tests/test_transitive_real_library_schema.py::test_real_task_schema_missing_refuses_before_task_or_child_effect'
    ;;
  *)
    printf 'unknown transitive schema target: %s\n' "${1:-}" >&2
    exit 2
    ;;
esac

cd "$(dirname "$0")/../"
python3 -m pytest -q "$test_case"
