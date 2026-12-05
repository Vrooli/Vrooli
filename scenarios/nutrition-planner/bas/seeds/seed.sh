#!/usr/bin/env bash
set -euo pipefail

if [[ ${TEST_GENIE_SEEDS:-} != 1 || -z ${VROOLI_STORAGE_ROOT:-} || -z ${PLAYBOOKS_SQLITE_PATH:-} ]]; then
  printf '%s\n' 'Nooch browser seeding requires an isolated Test Genie SQLite lease.' >&2
  exit 1
fi
test_root="$(realpath -e -- "$VROOLI_STORAGE_ROOT")"
test_db="$(realpath -m -- "$PLAYBOOKS_SQLITE_PATH")"
if [[ "$test_root" == / || "$test_db" != "$test_root/"* ]]; then
  printf '%s\n' 'The SQLite target must be inside the isolated storage root.' >&2
  exit 1
fi
export PLAYBOOKS_SQLITE_PATH="$test_db"
cd -- "${TEST_GENIE_SCENARIO_DIR:?}/api"
go run ./cmd/seed-test-demo --db-path "$test_db"

# A browser routed to the personal database must fail this fixture assertion.
sqlite3 -batch -bail "$test_db" <<'SQL'
UPDATE recipe_revisions
SET name = 'Crispy tofu bowls (routed test fixture)'
WHERE workspace_id = 'nooch-daily' AND recipe_id = 'nooch-starter-nooch-daily-crispy-tofu-bowls' AND revision = 1;
SQL
