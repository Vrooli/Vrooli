CREATE TABLE IF NOT EXISTS calendar_allocations (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  local_date TEXT NOT NULL,
  start_minutes INTEGER NOT NULL,
  duration_minutes INTEGER NOT NULL,
  state TEXT NOT NULL DEFAULT 'accepted',
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_calendar_allocations_date ON calendar_allocations(local_date, start_minutes);

CREATE TABLE IF NOT EXISTS calendar_schedule_state (
  id TEXT PRIMARY KEY,
  revision INTEGER NOT NULL DEFAULT 1
);
INSERT OR IGNORE INTO calendar_schedule_state (id, revision) VALUES ('default', 1);

-- Native events preserve civil all-day ranges separately from timed instants.
-- range_start/range_end are derived local civil bounds used only for overlap
-- queries; end is exclusive for both event kinds.
CREATE TABLE IF NOT EXISTS calendar_events (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  subject TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  -- Where the event happens; empty for events without a place.
  location TEXT NOT NULL DEFAULT '',
  availability TEXT NOT NULL,
  timezone TEXT NOT NULL,
  all_day INTEGER NOT NULL,
  start_date TEXT NOT NULL DEFAULT '',
  end_date_exclusive TEXT NOT NULL DEFAULT '',
  start_at TEXT NOT NULL DEFAULT '',
  end_at TEXT NOT NULL DEFAULT '',
  range_start TEXT NOT NULL,
  range_end TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  provider_calendar_id TEXT NOT NULL DEFAULT '',
  provider_event_id TEXT NOT NULL DEFAULT '',
  occurrence_id TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_calendar_events_range ON calendar_events(range_start, range_end);
CREATE UNIQUE INDEX IF NOT EXISTS idx_calendar_events_provider_identity
  ON calendar_events(provider, provider_calendar_id, provider_event_id, occurrence_id)
  WHERE provider_event_id <> '';
CREATE TABLE IF NOT EXISTS calendar_event_commands (
  idempotency_key TEXT PRIMARY KEY,
  fingerprint TEXT NOT NULL,
  event_id TEXT NOT NULL REFERENCES calendar_events(id),
  created_at TEXT NOT NULL
);
-- Ownership is recorded only for events created after this additive relation
-- exists. Existing calendar_events rows intentionally remain unowned.
CREATE TABLE IF NOT EXISTS calendar_event_owners (
  event_id TEXT PRIMARY KEY REFERENCES calendar_events(id),
  owner_subject TEXT NOT NULL CHECK (owner_subject <> '')
);
CREATE INDEX IF NOT EXISTS idx_calendar_event_owners_subject ON calendar_event_owners(owner_subject, event_id);

-- Verifiable meal handoffs keep their original source even when calendar content moves.
CREATE TABLE IF NOT EXISTS calendar_event_meal_origins (
  event_id TEXT PRIMARY KEY REFERENCES calendar_events(id),
  origin_json TEXT NOT NULL
);

-- Nutrition Planner's v1 contract is separate from the legacy meal-block
-- payload so new event kinds do not change the existing caller's shape.
CREATE TABLE IF NOT EXISTS calendar_event_nutrition_origins (
  event_id TEXT PRIMARY KEY REFERENCES calendar_events(id),
  event_kind TEXT NOT NULL CHECK(event_kind IN ('meal','prep','cook','shopping','fast')),
  origin_json TEXT NOT NULL
);

-- A canceled event keeps its command and source identity for safe reconciliation.
CREATE TABLE IF NOT EXISTS calendar_event_cancellations (
  event_id TEXT PRIMARY KEY REFERENCES calendar_events(id)
);

CREATE TABLE IF NOT EXISTS placement_proposals (
  id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  local_date TEXT NOT NULL,
  start_minutes INTEGER NOT NULL,
  duration_minutes INTEGER NOT NULL,
  state TEXT NOT NULL,
  reason TEXT NOT NULL,
  base_revision INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  applied_allocation_id TEXT NOT NULL DEFAULT '',
  applied_idempotency_key TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_placement_proposals_created ON placement_proposals(created_at);

CREATE TABLE IF NOT EXISTS schedule_proposals (
  id TEXT PRIMARY KEY,
  local_date TEXT NOT NULL,
  start_minutes INTEGER NOT NULL,
  state TEXT NOT NULL,
  reason TEXT NOT NULL,
  base_revision INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  applied_idempotency_key TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS schedule_proposal_placements (
  id TEXT PRIMARY KEY,
  proposal_id TEXT NOT NULL REFERENCES schedule_proposals(id),
  work_item_id TEXT NOT NULL,
  title TEXT NOT NULL,
  local_date TEXT NOT NULL,
  start_minutes INTEGER NOT NULL,
  duration_minutes INTEGER NOT NULL,
  state TEXT NOT NULL,
  reason TEXT NOT NULL,
  applied_allocation_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_schedule_proposal_placements_proposal ON schedule_proposal_placements(proposal_id);
CREATE TABLE IF NOT EXISTS schedule_proposal_setup (
  placement_id TEXT PRIMARY KEY REFERENCES schedule_proposal_placements(id) ON DELETE CASCADE,
  setup_minutes INTEGER NOT NULL CHECK (setup_minutes > 0)
);
CREATE TABLE IF NOT EXISTS calendar_proposal_policy_revisions (
  proposal_id TEXT NOT NULL,
  work_item_id TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK (revision > 0),
  PRIMARY KEY (proposal_id, work_item_id)
);

-- A carry-forward preserves the original accepted promise as history while
-- making exactly one new accepted placement. The source key makes retries
-- idempotent and keeps one planning demand from becoming two active blocks.
CREATE TABLE IF NOT EXISTS allocation_carry_forwards (
  source_allocation_id TEXT PRIMARY KEY,
  carried_allocation_id TEXT NOT NULL UNIQUE,
  target_local_date TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_allocation_carry_forwards_target ON allocation_carry_forwards(target_local_date);

CREATE TABLE IF NOT EXISTS reschedule_history (
  id TEXT PRIMARY KEY,
  allocation_id TEXT NOT NULL,
  from_date TEXT NOT NULL,
  to_date TEXT NOT NULL,
  reason_code TEXT NOT NULL,
  rescheduled_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_reschedule_history_allocation ON reschedule_history(allocation_id, rescheduled_at DESC);

CREATE TABLE IF NOT EXISTS routines (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  kind TEXT NOT NULL,
  timezone TEXT NOT NULL,
  start_date TEXT NOT NULL,
  end_date TEXT NOT NULL DEFAULT '',
  weekdays TEXT NOT NULL DEFAULT '',
  start_minute INTEGER NOT NULL,
  duration_minutes INTEGER NOT NULL,
  frequency_per_week INTEGER NOT NULL DEFAULT 1,
  revision INTEGER NOT NULL DEFAULT 1,
  active INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_routines_dates ON routines(start_date, end_date, active);
CREATE TABLE IF NOT EXISTS routine_occurrence_overrides (
  routine_id TEXT NOT NULL,
  local_date TEXT NOT NULL,
  status TEXT NOT NULL,
  revision INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (routine_id, local_date)
);
CREATE INDEX IF NOT EXISTS idx_routine_overrides_date ON routine_occurrence_overrides(local_date, status);
-- Single-use undo for a routine delete; the routine row itself is kept.
CREATE TABLE IF NOT EXISTS calendar_routine_delete_undos (
  token TEXT PRIMARY KEY,
  routine_id TEXT NOT NULL,
  deleted_revision INTEGER NOT NULL CHECK(deleted_revision >= 1),
  created_at TEXT NOT NULL,
  used_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS routine_occurrence_reschedules (
  routine_id TEXT NOT NULL,
  local_date TEXT NOT NULL,
  start_minute INTEGER NOT NULL,
  revision INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (routine_id, local_date)
);

-- Older allocations are timed with no setup and revision 1 until edited.
CREATE TABLE IF NOT EXISTS calendar_allocation_details (
  allocation_id TEXT PRIMARY KEY REFERENCES calendar_allocations(id),
  setup_minutes INTEGER NOT NULL CHECK(setup_minutes >= 0),
  revision INTEGER NOT NULL CHECK(revision >= 1),
  parent_allocation_id TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS calendar_allocation_locks (
  allocation_id TEXT PRIMARY KEY REFERENCES calendar_allocations(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS calendar_schedule_commands (
  operation TEXT NOT NULL,
  target_id TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  request_json TEXT NOT NULL,
  response_json TEXT NOT NULL,
  PRIMARY KEY(operation, target_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS idx_calendar_allocations_work ON calendar_allocations(work_item_id, state);

CREATE TABLE IF NOT EXISTS calendar_proposal_undos (
  proposal_id TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS calendar_allocation_move_proposals (
  id TEXT PRIMARY KEY,
  allocation_id TEXT NOT NULL,
  source_revision INTEGER NOT NULL,
  base_schedule_revision INTEGER NOT NULL,
  before_date TEXT NOT NULL,
  before_start_minutes INTEGER NOT NULL,
  after_date TEXT NOT NULL,
  after_start_minutes INTEGER NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('feasible','blocked','applied','undone')),
  reason TEXT NOT NULL DEFAULT '',
  applied_revision INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS calendar_proposal_inputs (
  proposal_id TEXT NOT NULL,
  work_item_id TEXT NOT NULL,
  available_minutes INTEGER NOT NULL,
  demand_known INTEGER NOT NULL,
  PRIMARY KEY(proposal_id,work_item_id)
);

CREATE TABLE IF NOT EXISTS calendar_proposal_days (
  proposal_id TEXT PRIMARY KEY,
  constraint_digest TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS calendar_schedule_proposal_days (
  proposal_id TEXT NOT NULL REFERENCES schedule_proposals(id) ON DELETE CASCADE,
  local_date TEXT NOT NULL,
  constraint_digest TEXT NOT NULL,
  PRIMARY KEY(proposal_id, local_date)
);

-- The owner's choices for a calendar source. Sources themselves are derived
-- from Planner, connected calendars and the app registry on every read.
-- An empty kind or colour keeps the derived default.
CREATE TABLE IF NOT EXISTS calendar_source_settings (
  source_id TEXT PRIMARY KEY CHECK(source_id <> ''),
  kind TEXT NOT NULL DEFAULT '' CHECK(kind IN ('','me','fyi')),
  color_token TEXT NOT NULL DEFAULT '',
  muted INTEGER NOT NULL DEFAULT 0 CHECK(muted IN (0,1)),
  revision INTEGER NOT NULL CHECK(revision >= 1),
  updated_at TEXT NOT NULL
);

-- Flexible work (internal/placement). A block is flexible while its accepted
-- allocation still sits exactly where the placer put it: an owner move pins
-- it simply by leaving this row behind. UnpinAllocation writes the row anew.
CREATE TABLE IF NOT EXISTS calendar_flexible_blocks (
  allocation_id TEXT PRIMARY KEY,
  work_item_id TEXT NOT NULL,
  local_date TEXT NOT NULL,
  start_minutes INTEGER NOT NULL,
  duration_minutes INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_calendar_flexible_blocks_work ON calendar_flexible_blocks(work_item_id);
-- How the placer last fared with each flexible work item: placed | late | unplaced.
CREATE TABLE IF NOT EXISTS calendar_flexible_work (
  work_item_id TEXT PRIMARY KEY,
  outcome TEXT NOT NULL CHECK(outcome IN ('placed','late','unplaced')),
  due_date TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);
-- The placer's own bookkeeping: whose workspace this is (background passes
-- have no caller), what its inputs looked like and when it last ran.
CREATE TABLE IF NOT EXISTS calendar_placement_state (
  id TEXT PRIMARY KEY CHECK(id='default'),
  owner_subject TEXT NOT NULL DEFAULT '',
  fingerprint TEXT NOT NULL DEFAULT '',
  placed_day TEXT NOT NULL DEFAULT '',
  placed_at TEXT NOT NULL DEFAULT ''
);
