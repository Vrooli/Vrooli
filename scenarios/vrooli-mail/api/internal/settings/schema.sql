CREATE TABLE IF NOT EXISTS mail_settings (
  singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
  revision INTEGER NOT NULL CHECK (revision > 0),
  allow_owner_agents_read INTEGER NOT NULL CHECK (allow_owner_agents_read IN (0,1)),
  allow_owner_agents_draft INTEGER NOT NULL CHECK (allow_owner_agents_draft IN (0,1))
);
