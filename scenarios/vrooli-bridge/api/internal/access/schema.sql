-- What this computer asked of others. One question for each computer and level is
-- open at a time, so nobody can be flooded.
CREATE TABLE IF NOT EXISTS access_asks (
  id          TEXT PRIMARY KEY,
  node_id     TEXT NOT NULL,
  level       TEXT NOT NULL,
  -- 1 while it waits for an answer.
  open        INTEGER NOT NULL DEFAULT 1,
  detail_json TEXT NOT NULL,
  asked_at    TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_access_asks_open ON access_asks(node_id, level) WHERE open = 1;
CREATE INDEX IF NOT EXISTS idx_access_asks_node ON access_asks(node_id, asked_at DESC);
