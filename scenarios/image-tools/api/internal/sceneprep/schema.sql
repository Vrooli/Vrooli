-- Immutable photographic preparation metadata; pixels/geometry stay in blobs.
CREATE TABLE IF NOT EXISTS prepared_photograph (
  owner_key TEXT NOT NULL,
  id TEXT NOT NULL,
  json TEXT NOT NULL,
  created_at_unix_ms INTEGER NOT NULL,
  PRIMARY KEY(owner_key, id)
);

-- Stable review request IDs make retries return the same immutable child.
CREATE TABLE IF NOT EXISTS photograph_review_operation (
  owner_key TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  request_sha256 TEXT NOT NULL,
  photograph_id TEXT NOT NULL,
  PRIMARY KEY(owner_key, operation_id)
);
