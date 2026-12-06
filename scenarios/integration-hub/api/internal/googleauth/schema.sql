-- State and nonce are digests; the verifier lives in credential authority.
CREATE TABLE IF NOT EXISTS google_authorization_attempts (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  secret_ref TEXT NOT NULL,
  state_digest BLOB NOT NULL UNIQUE,
  nonce_digest BLOB NOT NULL,
  profile_digest BLOB NOT NULL,
  expires_at_ns INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('__ATTEMPT_PENDING__', '__ATTEMPT_CLAIMED__', '__ATTEMPT_EXPIRED__'))
);
