-- Corpus tables — owned by internal/corpus/. Embedded by schema.go and applied
-- via database.EnsureSchemas at boot (api/main.go through the modules.AllSchemas
-- registry). Holds ONLY metadata: the audio bytes live in the blob store under
-- the git-ignored runtime data dir, addressed by blob_key. tags is a JSON text
-- array; created_at is an RFC3339Nano string matching the time.Time round-trip
-- in sqlite.go. Use CREATE TABLE IF NOT EXISTS so re-runs are no-ops.
CREATE TABLE IF NOT EXISTS corpus_clips (
  id             TEXT PRIMARY KEY,
  reference_text TEXT NOT NULL DEFAULT '',
  tags           TEXT NOT NULL DEFAULT '[]',
  duration_ms    INTEGER NOT NULL DEFAULT 0,
  sample_rate_hz INTEGER NOT NULL DEFAULT 0,
  format         TEXT NOT NULL DEFAULT '',
  blob_key       TEXT NOT NULL,
  source         TEXT NOT NULL DEFAULT 'free_form',
  corpus_revision TEXT NOT NULL DEFAULT '',
  license_reference TEXT NOT NULL DEFAULT '',
  speaker_pseudonym TEXT NOT NULL DEFAULT '',
  split          TEXT NOT NULL DEFAULT '',
  noise_condition TEXT NOT NULL DEFAULT '',
  snr_db         REAL NOT NULL DEFAULT 0,
  content_sha256 TEXT NOT NULL DEFAULT '',
  source_id      TEXT NOT NULL DEFAULT '',
  accent_group   TEXT NOT NULL DEFAULT '',
  manifest_transcript_sha256 TEXT NOT NULL DEFAULT '',
  lineage_manifest_sha256 TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_corpus_clips_created_at ON corpus_clips(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_corpus_clips_source_id ON corpus_clips(source_id) WHERE source_id != '';

-- Optional timed reference annotations are separate from the established clip
-- table so existing corpus DBs need no destructive rewrite. Contains metadata
-- only, never audio bytes.
CREATE TABLE IF NOT EXISTS corpus_timed_references (
  clip_id TEXT PRIMARY KEY REFERENCES corpus_clips(id) ON DELETE CASCADE,
  annotation_json TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- Transcript audit provenance is separate so pre-existing clips remain
-- explicitly unreviewed after schema upgrades.
CREATE TABLE IF NOT EXISTS corpus_reference_reviews (
  clip_id TEXT PRIMARY KEY REFERENCES corpus_clips(id) ON DELETE CASCADE,
  review_json TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- Speaker attribution receipts are separate from importer controlled timing
-- provenance. Existing rows remain unreviewed after schema upgrades.
CREATE TABLE IF NOT EXISTS corpus_attribution_reviews (
  clip_id TEXT PRIMARY KEY REFERENCES corpus_clips(id) ON DELETE CASCADE,
  review_json TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
