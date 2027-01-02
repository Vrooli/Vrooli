CREATE TABLE IF NOT EXISTS provider_connections (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  display_name TEXT NOT NULL,
  source_kind TEXT NOT NULL,
  status TEXT NOT NULL,
  health_message TEXT NOT NULL DEFAULT '',
  read_only INTEGER NOT NULL DEFAULT 1,
  calendar_count INTEGER NOT NULL DEFAULT 0,
  imported_event_count INTEGER NOT NULL DEFAULT 0,
  busy_minutes INTEGER NOT NULL DEFAULT 0,
  revision INTEGER NOT NULL DEFAULT 1,
  last_sync_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_provider_connections_status ON provider_connections(status);

CREATE TABLE IF NOT EXISTS imported_events (
  id TEXT PRIMARY KEY,
  connection_id TEXT NOT NULL,
  remote_event_id TEXT NOT NULL,
  local_date TEXT NOT NULL,
  start_minutes INTEGER NOT NULL,
  duration_minutes INTEGER NOT NULL,
  title TEXT NOT NULL,
  busy INTEGER NOT NULL DEFAULT 1,
  status TEXT NOT NULL DEFAULT 'active',
  updated_at TEXT NOT NULL,
  -- Provider calendar this slice came from; one connection syncs N calendars.
  calendar_id TEXT NOT NULL DEFAULT '',
  -- Slices of one occurrence share this key (one per civil day it touches).
  occurrence_key TEXT NOT NULL DEFAULT '',
  all_day INTEGER NOT NULL DEFAULT 0,
  -- Owner-only details shown in the owner's own calendar (never shared).
  location TEXT NOT NULL DEFAULT '',
  link TEXT NOT NULL DEFAULT '',
  UNIQUE(connection_id, remote_event_id)
);
CREATE INDEX IF NOT EXISTS idx_imported_events_date ON imported_events(local_date, status, busy);
CREATE INDEX IF NOT EXISTS idx_imported_events_calendar_day ON imported_events(connection_id, local_date, status, busy);

CREATE TABLE IF NOT EXISTS provider_calendar_sync (
  connection_id TEXT NOT NULL REFERENCES provider_connections(id),
  calendar_id TEXT NOT NULL,
  query_scope TEXT NOT NULL,
  sync_token TEXT NOT NULL,
  window_start TEXT NOT NULL,
  window_end TEXT NOT NULL,
  PRIMARY KEY (connection_id, calendar_id, query_scope)
);

CREATE TABLE IF NOT EXISTS provider_calendar_events (
  connection_id TEXT NOT NULL REFERENCES provider_connections(id),
  calendar_id TEXT NOT NULL,
  occurrence_key TEXT NOT NULL,
  remote_id TEXT NOT NULL,
  payload TEXT NOT NULL,
  PRIMARY KEY (connection_id, calendar_id, occurrence_key),
  UNIQUE (connection_id, calendar_id, remote_id)
);

CREATE TABLE IF NOT EXISTS provider_refresh_clock (
  id TEXT PRIMARY KEY CHECK(id='google-calendar'),
  due_at INTEGER NOT NULL DEFAULT 0,
  failures INTEGER NOT NULL DEFAULT 0,
  lease_until INTEGER NOT NULL DEFAULT 0,
  lease_token TEXT NOT NULL DEFAULT ''
);

-- Calendars the last sync read under each connection. Each one is a
-- calendar source; shared calendars default to "just so I know".
CREATE TABLE IF NOT EXISTS provider_calendars (
  connection_id TEXT NOT NULL REFERENCES provider_connections(id),
  calendar_id TEXT NOT NULL,
  summary TEXT NOT NULL,
  access_role TEXT NOT NULL DEFAULT '',
  primary_calendar INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (connection_id, calendar_id)
);
