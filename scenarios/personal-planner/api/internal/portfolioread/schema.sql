CREATE TABLE IF NOT EXISTS portfolio_read_snapshot (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  producer TEXT NOT NULL,
  version INTEGER NOT NULL,
  revision TEXT NOT NULL,
  observed_at TEXT NOT NULL,
  fresh_until TEXT NOT NULL,
  completeness TEXT NOT NULL,
  date_semantics TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS portfolio_read_items (
  ref TEXT PRIMARY KEY,
  item_json TEXT NOT NULL,
  accepted INTEGER NOT NULL DEFAULT 0 CHECK (accepted IN (0, 1)),
  present INTEGER NOT NULL DEFAULT 1 CHECK (present IN (0, 1))
);

CREATE TABLE IF NOT EXISTS portfolio_read_acceptances (
  ref TEXT PRIMARY KEY REFERENCES portfolio_read_items(ref),
  accepted_item_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS portfolio_schedule_state (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  last_good_json TEXT,
  last_observed_json TEXT,
  observation_json TEXT NOT NULL DEFAULT '{}'
);
