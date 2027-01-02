-- Runs, profiles, ratings, blind comparisons and evaluator receipts share one
-- owner and one operation/model identity. Only runs have timing and a result.
-- A repeated job or comparison replaces its own observation.
CREATE TABLE IF NOT EXISTS model_evidence (
  id INTEGER PRIMARY KEY,
  kind TEXT NOT NULL DEFAULT 'run' CHECK (kind IN ('run','sample','profile','rating','pick','quality')),
  owner_key TEXT NOT NULL DEFAULT 'personal-local-owner',
  operation TEXT NOT NULL,
  model_id TEXT NOT NULL DEFAULT '',
  job_id TEXT,
  recorded_at TEXT NOT NULL,
  backend TEXT NOT NULL DEFAULT '',
  tier TEXT NOT NULL DEFAULT '',
  lane TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT '',
  duration_ms INTEGER NOT NULL DEFAULT 0,
  queue_wait_ms INTEGER NOT NULL DEFAULT 0,
  fallback_used INTEGER NOT NULL DEFAULT 0,
  result_ref TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  failure_kind TEXT NOT NULL DEFAULT '',
  profile TEXT NOT NULL DEFAULT '',
  peak_memory_b INTEGER NOT NULL DEFAULT 0,
  device TEXT NOT NULL DEFAULT '',
  evidence TEXT NOT NULL DEFAULT '',
  score INTEGER CHECK (score BETWEEN 1 AND 5),
  note TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  UNIQUE(owner_key, kind, job_id)
);
CREATE INDEX IF NOT EXISTS model_history ON model_evidence(owner_key,operation,kind,model_id,recorded_at DESC);
CREATE INDEX IF NOT EXISTS use_by_model ON model_evidence(kind,model_id,state,recorded_at DESC);

-- Tables can be absent on first install. Freeze their old shapes here.
CREATE TABLE IF NOT EXISTS job_trace(job_id,operation,model_id,backend,tier,lane,state,duration_ms,queue_wait_ms,result_ref,error,failure_kind,recorded_at);
CREATE TABLE IF NOT EXISTS op_measure(operation,model_id,tier,state,duration_ms,queue_wait_ms,fallback_used,recorded_at);
CREATE TABLE IF NOT EXISTS job_rating(job_id,score,note,rated_by,rated_at,model_id,operation);
CREATE TABLE IF NOT EXISTS model_profile(operation,model_id,profile,status,duration_ms,peak_memory_b,device,evidence,recorded_at);

-- The completion hook wrote one measure and one trace. Match repeated identical
-- timings in order, carrying the sample-only fallback flag across to its run.
-- A sample without a corresponding trace still belongs in aggregate timings.
CREATE TEMP TABLE trace_rows AS
SELECT *, row_number() OVER (PARTITION BY operation,model_id,tier,state,duration_ms,queue_wait_ms ORDER BY recorded_at,rowid) AS occurrence
FROM job_trace;
CREATE TEMP TABLE sample_rows AS
SELECT *, row_number() OVER (PARTITION BY operation,model_id,tier,state,duration_ms,queue_wait_ms ORDER BY recorded_at,rowid) AS occurrence
FROM op_measure;
INSERT INTO model_evidence(kind,job_id,operation,model_id,backend,tier,lane,state,duration_ms,queue_wait_ms,fallback_used,result_ref,error,failure_kind,recorded_at)
SELECT 'run',job_id,operation,model_id,backend,tier,lane,state,duration_ms,queue_wait_ms,coalesce(fallback_used,0),result_ref,error,failure_kind,t.recorded_at
FROM trace_rows t LEFT JOIN sample_rows USING(operation,model_id,tier,state,duration_ms,queue_wait_ms,occurrence);
INSERT INTO model_evidence(kind,operation,model_id,tier,state,duration_ms,queue_wait_ms,fallback_used,recorded_at)
SELECT 'sample',operation,model_id,tier,state,duration_ms,queue_wait_ms,fallback_used,s.recorded_at
FROM sample_rows s LEFT JOIN trace_rows USING(operation,model_id,tier,state,duration_ms,queue_wait_ms,occurrence)
WHERE job_id IS NULL;
INSERT INTO model_evidence(kind,job_id,operation,model_id,score,note,actor,recorded_at)
SELECT 'rating',job_id,operation,model_id,score,note,rated_by,rated_at FROM job_rating;
INSERT INTO model_evidence(kind,operation,model_id,profile,state,duration_ms,peak_memory_b,device,evidence,recorded_at)
SELECT 'profile',operation,model_id,profile,status,duration_ms,peak_memory_b,device,evidence,recorded_at FROM model_profile;
DROP TABLE trace_rows;
DROP TABLE sample_rows;
DROP TABLE op_measure;
DROP TABLE job_trace;
DROP TABLE job_rating;
DROP TABLE model_profile;
