-- Time requests (docs/operations/TIME-REQUESTS.md): an app asks for some of
-- the owner's time; the planner places it. One row per (app, external id).
CREATE TABLE IF NOT EXISTS time_requests (
  id TEXT PRIMARY KEY,
  app_id TEXT NOT NULL,
  external_id TEXT NOT NULL,
  source_revision TEXT NOT NULL,
  title TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  open_route TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  -- The request's own length; 0 uses the kind default.
  minutes INTEGER NOT NULL DEFAULT 0,
  earliest_date TEXT NOT NULL DEFAULT '',
  due_date TEXT NOT NULL DEFAULT '',
  preferred_json TEXT NOT NULL DEFAULT '[]',
  needs_me INTEGER NOT NULL,
  -- '' | auto | ask: what the app would like; the owner's policy wins.
  hint TEXT NOT NULL DEFAULT '',
  not_before INTEGER NOT NULL DEFAULT 0,
  not_after INTEGER NOT NULL DEFAULT 0,
  -- open | declined | withdrawn
  status TEXT NOT NULL CHECK(status IN ('open','declined','withdrawn')),
  -- The owner said yes to a request that asked first.
  approved INTEGER NOT NULL DEFAULT 0,
  -- The facts revision the work item was last synced from.
  synced_revision TEXT NOT NULL DEFAULT '',
  -- Where a request that does not need the owner was placed.
  placed_json TEXT NOT NULL DEFAULT '[]',
  outcome TEXT NOT NULL DEFAULT '',
  view_digest TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(app_id, external_id)
);
CREATE INDEX IF NOT EXISTS idx_time_requests_revision ON time_requests(app_id, revision);

-- One counter so every app's sync pull sees a total order of view changes.
CREATE TABLE IF NOT EXISTS time_request_counter (
  id TEXT PRIMARY KEY CHECK(id='default'),
  revision INTEGER NOT NULL
);

-- The owner's per-app choice (Settings > Apps): auto | ask | off.
CREATE TABLE IF NOT EXISTS request_app_policies (
  app_id TEXT PRIMARY KEY,
  policy TEXT NOT NULL CHECK(policy IN ('auto','ask','off')),
  updated_at TEXT NOT NULL
);
