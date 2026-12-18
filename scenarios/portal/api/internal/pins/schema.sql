CREATE TABLE IF NOT EXISTS application_pins (
  owner TEXT NOT NULL,
  scenario TEXT NOT NULL,
  pinned_at TEXT NOT NULL,
  PRIMARY KEY (owner, scenario)
);

CREATE INDEX IF NOT EXISTS idx_application_pins_owner_order
  ON application_pins(owner, pinned_at DESC, scenario);
