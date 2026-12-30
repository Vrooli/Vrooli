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
go run ./tools/seed-test-demo --db-path "$test_db"

# A browser routed to the personal database must fail this fixture assertion.
fixture_date="$(sqlite3 -batch -bail "$test_db" "SELECT min(date) FROM plan_occurrences WHERE workspace_id='nooch-daily' AND slot_name='dinner';")"
if [[ ! "$fixture_date" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
  printf '%s\n' 'The isolated demo must contain a dated dinner occurrence.' >&2
  exit 1
fi
planning_today="$(date -u +%F)"
fixture_date="$(sqlite3 -batch -bail "$test_db" "SELECT CASE WHEN '$fixture_date' > '$planning_today' THEN '$fixture_date' ELSE '$planning_today' END;")"
next_day="$(sqlite3 -batch -bail "$test_db" "SELECT date('$fixture_date', '+1 day');")"
second_day="$(sqlite3 -batch -bail "$test_db" "SELECT date('$fixture_date', '+2 days');")"
sqlite3 -batch -bail "$test_db" <<SQL
UPDATE recipe_revisions
SET name = 'Crispy tofu bowls (routed test fixture)'
WHERE workspace_id = 'nooch-daily' AND recipe_id = 'nooch-starter-nooch-daily-crispy-tofu-bowls' AND revision = 1;
UPDATE plan_occurrences
SET recipe_id = 'nooch-starter-nooch-daily-crispy-tofu-bowls',
    recipe_revision = 1,
    recipe_name = 'Crispy tofu bowls (routed test fixture)',
    reason = 'Phone rehearsal dinner from the isolated test fixture.'
WHERE workspace_id = 'nooch-daily' AND date = '$fixture_date' AND slot_name = 'dinner';
INSERT OR IGNORE INTO plan_occurrences (
  workspace_id, date, slot_name, recipe_id, recipe_revision, recipe_name,
  mode, quantity, household_quantity, reason
)
SELECT 'nooch-daily', '$fixture_date', 'dinner', 'nooch-starter-nooch-daily-crispy-tofu-bowls', 1,
  'Crispy tofu bowls (routed test fixture)', 'meal', '2', '2',
  'Phone rehearsal dinner from the isolated test fixture.';
INSERT INTO plan_occurrences (
  workspace_id, date, slot_name, mode, quantity, household_quantity,
  recipe_id, recipe_revision, recipe_name, reason
)
VALUES
  ('nooch-daily', '$next_day', 'lunch', 'fixed', '2', '2',
   'nooch-starter-nooch-daily-crispy-tofu-bowls', 1,
   'Crispy tofu bowls (routed test fixture)', 'Planned leftover from the isolated routed tofu dinner.'),
  ('nooch-daily', '$second_day', 'lunch', 'fixed', '2', '2',
   'nooch-starter-nooch-daily-crispy-tofu-bowls', 1,
   'Crispy tofu bowls (routed test fixture)', 'Planned leftover from the isolated routed tofu dinner.')
ON CONFLICT(workspace_id, date, slot_name) DO UPDATE SET
  mode = excluded.mode,
  quantity = excluded.quantity,
  household_quantity = excluded.household_quantity,
  recipe_id = excluded.recipe_id,
  recipe_revision = excluded.recipe_revision,
  recipe_name = excluded.recipe_name,
  reason = excluded.reason;
INSERT OR REPLACE INTO plan_leftover_links (
  workspace_id, date, slot_name, source_date, source_slot_name
)
VALUES
  ('nooch-daily', '$next_day', 'lunch', '$fixture_date', 'dinner'),
  ('nooch-daily', '$second_day', 'lunch', '$fixture_date', 'dinner');
SQL
linked_lunches="$(sqlite3 -batch -bail "$test_db" "SELECT COUNT(*) FROM plan_occurrences AS meal JOIN plan_leftover_links AS link USING (workspace_id, date, slot_name) WHERE meal.workspace_id='nooch-daily' AND meal.slot_name='lunch' AND meal.date IN ('$next_day', '$second_day') AND meal.recipe_id='nooch-starter-nooch-daily-crispy-tofu-bowls' AND meal.recipe_revision=1 AND link.source_date='$fixture_date' AND link.source_slot_name='dinner';")"
if [[ "$linked_lunches" != 2 ]]; then
  printf 'The isolated dinner must retain both matching leftover lunches; found %s.\n' "$linked_lunches" >&2
  exit 1
fi

# Keep a deterministic, active planned cook session for the short-yield recovery
# case. It is stored only in the routed Test Genie database.
planned_session="planned.${fixture_date}.64696e6e6572.short-yield"
sqlite3 -batch -bail "$test_db" <<SQL
INSERT INTO cooking_sessions (
  session_id, workspace_id, recipe_id, recipe_revision, method_id, scale,
  current_step_index, completed_steps_json, timers_json, status, actual_yield,
  yield_unit, version, started_at, updated_at, finished_at
)
SELECT '$planned_session', 'nooch-daily', 'nooch-starter-nooch-daily-crispy-tofu-bowls', 1,
  'stovetop', '2', 0, '[]', '[]', 'active', '', '', 1,
  strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), ''
WHERE EXISTS (SELECT 1 FROM plan_occurrences WHERE workspace_id='nooch-daily' AND date='$fixture_date'
  AND slot_name='dinner' AND recipe_id='nooch-starter-nooch-daily-crispy-tofu-bowls');
SQL
seeded_sessions="$(sqlite3 -batch -bail "$test_db" "SELECT COUNT(*) FROM cooking_sessions WHERE workspace_id='nooch-daily' AND session_id='$planned_session' AND status='active' AND scale='2';")"
if [[ "$seeded_sessions" != 1 ]]; then
  printf '%s\n' 'The isolated short-yield fixture must contain one active two-serving planned cook session.' >&2
  exit 1
fi
