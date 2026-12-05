CREATE TABLE IF NOT EXISTS work_session_policies (
  work_item_id TEXT PRIMARY KEY REFERENCES work_items(id) ON DELETE CASCADE,
  revision INTEGER NOT NULL CHECK(revision > 0),
  enabled INTEGER NOT NULL CHECK(enabled IN (0, 1)),
  allow_split INTEGER NOT NULL CHECK(allow_split IN (0, 1)),
  minimum_minutes INTEGER NOT NULL,
  preferred_minutes INTEGER NOT NULL,
  maximum_minutes INTEGER NOT NULL,
  setup_minutes INTEGER NOT NULL,
  allow_short_final INTEGER NOT NULL CHECK(allow_short_final IN (0, 1)),
  CHECK (
    (enabled = 0 AND allow_split = 0 AND minimum_minutes = 0 AND preferred_minutes = 0
      AND maximum_minutes = 0 AND setup_minutes = 0 AND allow_short_final = 0) OR
    (enabled = 1 AND minimum_minutes BETWEEN 1 AND 480 AND preferred_minutes BETWEEN minimum_minutes AND 480
      AND (maximum_minutes = 0 OR maximum_minutes BETWEEN preferred_minutes AND 480)
      AND setup_minutes BETWEEN 0 AND 120)
  )
);
