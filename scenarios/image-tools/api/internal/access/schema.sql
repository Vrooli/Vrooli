-- Guest mode survives refresh, a new browser and a server restart. There is
-- no home account or persistent credential when the owner ends Guest view.
CREATE TABLE IF NOT EXISTS guest_lock (
  owner_key TEXT PRIMARY KEY,
  salt BLOB NOT NULL,
  verifier BLOB NOT NULL,
  failures INTEGER NOT NULL DEFAULT 0,
  retry_after INTEGER NOT NULL DEFAULT 0
);
