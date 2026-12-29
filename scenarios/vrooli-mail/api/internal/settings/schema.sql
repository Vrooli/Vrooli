CREATE TABLE IF NOT EXISTS mail_settings (
  singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
  revision INTEGER NOT NULL CHECK (revision > 0),
  allow_owner_agents_read INTEGER NOT NULL DEFAULT 0 CHECK (allow_owner_agents_read IN (0,1)),
  allow_owner_agents_draft INTEGER NOT NULL DEFAULT 0 CHECK (allow_owner_agents_draft IN (0,1)),
  read_expires_at_unix INTEGER NOT NULL DEFAULT 0,
  draft_expires_at_unix INTEGER NOT NULL DEFAULT 0,
  allow_owner_agents_read_codes INTEGER NOT NULL DEFAULT 0 CHECK (allow_owner_agents_read_codes IN (0,1)),
  read_codes_expires_at_unix INTEGER NOT NULL DEFAULT 0
);
