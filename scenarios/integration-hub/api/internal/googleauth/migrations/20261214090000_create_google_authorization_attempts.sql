-- Google OAuth attempt metadata only. The live verifier secret is stored in
-- Credential Authority; this table contains only digests and an opaque ref.
-- +goose Up
CREATE TABLE IF NOT EXISTS google_authorization_attempts (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  secret_ref TEXT NOT NULL,
  state_digest BLOB NOT NULL UNIQUE,
  nonce_digest BLOB NOT NULL,
  profile_digest BLOB NOT NULL,
  expires_at_ns INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending', 'claimed', 'expired'))
);
