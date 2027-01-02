CREATE TABLE IF NOT EXISTS supplement_schedules (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  current_revision INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS supplement_schedule_revisions (
  schedule_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  workspace_id TEXT NOT NULL,
  product_revision_id TEXT NOT NULL,
  dose TEXT NOT NULL,
  dose_unit TEXT NOT NULL,
  weekdays_json TEXT NOT NULL,
  local_times_json TEXT NOT NULL DEFAULT '[]',
  start_date TEXT NOT NULL,
  end_date TEXT NOT NULL DEFAULT '',
  paused INTEGER NOT NULL,
  confirmed INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(schedule_id, revision),
  FOREIGN KEY(schedule_id) REFERENCES supplement_schedules(id)
);
CREATE INDEX IF NOT EXISTS idx_supplement_schedules_workspace ON supplement_schedules(workspace_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS supplement_intakes (
  workspace_id TEXT NOT NULL,
  intake_id TEXT NOT NULL,
  local_date TEXT NOT NULL,
  product_revision_id TEXT NOT NULL,
  quantity TEXT NOT NULL,
  unit TEXT NOT NULL,
  schedule_id TEXT NOT NULL,
  schedule_revision INTEGER NOT NULL,
  scheduled_local_time TEXT NOT NULL,
  correction_of TEXT NOT NULL,
  recorded_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, intake_id)
);
CREATE INDEX IF NOT EXISTS idx_supplement_intakes_date ON supplement_intakes(workspace_id, local_date);
CREATE UNIQUE INDEX IF NOT EXISTS idx_supplement_intakes_occurrence ON supplement_intakes(workspace_id, schedule_id, local_date, scheduled_local_time)
  WHERE schedule_id <> '' AND correction_of = '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_supplement_intakes_correction ON supplement_intakes(workspace_id, correction_of)
  WHERE correction_of <> '';
