-- The owner's choice of which task kinds get history-based estimate padding.
-- Multipliers are never stored: they are derived from finished work on read.
-- dismissed_offers_json maps a kind to the newest finished-task date the owner
-- had seen when they said "Not now"; the offer returns after a later one.
CREATE TABLE IF NOT EXISTS estimate_padding_settings (
  id TEXT PRIMARY KEY CHECK (id = 'workspace'),
  kinds_json TEXT NOT NULL DEFAULT '[]',
  dismissed_offers_json TEXT NOT NULL DEFAULT '{}',
  revision INTEGER NOT NULL CHECK (revision >= 1),
  updated_at TEXT NOT NULL
);
