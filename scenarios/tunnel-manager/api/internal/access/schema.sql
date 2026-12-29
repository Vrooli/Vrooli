-- What the access check has to remember across a restart. Times are RFC3339Nano
-- strings.

-- Access applications kept whole, policies included, before one is removed
-- (kind 'removed') and while the wildcard is in order (kind 'wildcard').
CREATE TABLE IF NOT EXISTS access_saved_applications (
  id             TEXT PRIMARY KEY,
  kind           TEXT NOT NULL,
  application_id TEXT NOT NULL,
  name           TEXT NOT NULL,
  address        TEXT NOT NULL,
  body           TEXT NOT NULL,
  reason         TEXT NOT NULL,
  saved_at       TEXT NOT NULL,
  restored_at    TEXT NOT NULL DEFAULT ''
);

-- What was seen at an address that isn't in order: since when it has been
-- proven open, since when it couldn't be checked, and what the person was
-- already told about it.
CREATE TABLE IF NOT EXISTS access_watch (
  hostname      TEXT PRIMARY KEY,
  open_since    TEXT NOT NULL DEFAULT '',
  open_last     TEXT NOT NULL DEFAULT '',
  unknown_since TEXT NOT NULL DEFAULT '',
  told          TEXT NOT NULL DEFAULT ''
);

-- Addresses taken off the tunnel. The route's own switch is not touched.
CREATE TABLE IF NOT EXISTS access_closures (
  hostname    TEXT PRIMARY KEY,
  reason      TEXT NOT NULL,
  comes_back  TEXT NOT NULL,
  closed_at   TEXT NOT NULL,
  tries       INTEGER NOT NULL DEFAULT 0,
  next_try_at TEXT NOT NULL DEFAULT ''
);

-- Addresses a person declared open to everyone.
CREATE TABLE IF NOT EXISTS access_declarations (
  hostname    TEXT PRIMARY KEY,
  reason      TEXT NOT NULL,
  declared_by TEXT NOT NULL,
  declared_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS access_events (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  at       TEXT NOT NULL,
  hostname TEXT NOT NULL,
  text     TEXT NOT NULL,
  step     TEXT NOT NULL DEFAULT ''
);

-- Notices to the person that Notification Hub hasn't accepted yet.
CREATE TABLE IF NOT EXISTS access_notices (
  id         TEXT PRIMARY KEY,
  title      TEXT NOT NULL,
  body       TEXT NOT NULL,
  urgency    TEXT NOT NULL,
  created_at TEXT NOT NULL
);
