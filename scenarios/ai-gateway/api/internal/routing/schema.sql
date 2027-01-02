CREATE TABLE IF NOT EXISTS route_events (
  event_id TEXT PRIMARY KEY,
  request_id TEXT NOT NULL,
  scenario TEXT NOT NULL,
  operation TEXT NOT NULL,
  role TEXT NOT NULL,
  profile INTEGER NOT NULL,
  privacy_class INTEGER NOT NULL,
  privacy_provenance TEXT NOT NULL DEFAULT '',
  task_role TEXT NOT NULL DEFAULT '',
  selected_resource_role TEXT NOT NULL DEFAULT '',
  selected_provider TEXT NOT NULL,
  selected_locality TEXT NOT NULL,
  status TEXT NOT NULL,
  policy_reasons_json TEXT NOT NULL,
  failure_reasons_json TEXT NOT NULL,
  fallback_used INTEGER NOT NULL DEFAULT 0,
  -- Honest baseline: redaction defaults to false. The service always writes
  -- these columns explicitly from a real DETECT_PII pass; the DEFAULT only
  -- guards non-service writers and must not claim a redaction that never ran.
  prompt_redacted INTEGER NOT NULL DEFAULT 0,
  response_redacted INTEGER NOT NULL DEFAULT 0,
  latency_ms INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  breaker_state TEXT NOT NULL DEFAULT '',
  failure_class TEXT NOT NULL DEFAULT '',
  rejection_reason TEXT NOT NULL DEFAULT '',
  capacity_verdict TEXT NOT NULL DEFAULT '',
  capacity_claim_id TEXT NOT NULL DEFAULT '',
  capacity_required_bytes INTEGER NOT NULL DEFAULT 0,
  capacity_granted_bytes INTEGER NOT NULL DEFAULT 0,
  capacity_reclaim_required INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  cost_estimate REAL NOT NULL DEFAULT 0,
  selected_model TEXT NOT NULL DEFAULT '',
  selected_artifact_id TEXT NOT NULL DEFAULT '',
  selected_artifact_revision TEXT NOT NULL DEFAULT '',
  selected_artifact_digest_kind TEXT NOT NULL DEFAULT '',
  selected_artifact_digest TEXT NOT NULL DEFAULT '',
  image_count INTEGER NOT NULL DEFAULT 0,
  attachment_bytes INTEGER NOT NULL DEFAULT 0,
  attachment_sha256 TEXT NOT NULL DEFAULT '',
  attachments_redacted INTEGER NOT NULL DEFAULT 1,
  attachment_dimensions_json TEXT NOT NULL DEFAULT '[]',
  -- sampling_temperature is nullable because "the gateway sent no temperature"
  -- is a distinct, meaningful outcome from "the gateway sent 0". Recording it
  -- as 0 would make an omitted control indistinguishable from a deterministic
  -- one in every query that reads this column.
  sampling_temperature REAL,
  -- sampling_temperature_support is the selected role's policy declaration.
  -- Both columns are stored because neither is sufficient alone: a provider
  -- that accepts and silently ignores the control makes a sent value on its own
  -- a misleading record of the route's conditions.
  sampling_temperature_support TEXT NOT NULL DEFAULT '',
  preparation_duration_ns INTEGER NOT NULL DEFAULT 0,
  route_plan_duration_ns INTEGER NOT NULL DEFAULT 0,
  role_resolution_duration_ns INTEGER NOT NULL DEFAULT 0,
  eligibility_duration_ns INTEGER NOT NULL DEFAULT 0,
  capacity_admission_duration_ns INTEGER NOT NULL DEFAULT 0,
  provider_execution_duration_ns INTEGER NOT NULL DEFAULT 0,
  -- Provider-reported runtime and admission wait, the route's total wall time
  -- and the overhead outside provider work (see RouteEvidence). Zero means not
  -- observed; rows recorded before these columns existed read as zero.
  provider_runtime_duration_ns INTEGER NOT NULL DEFAULT 0,
  provider_admission_wait_ns INTEGER NOT NULL DEFAULT 0,
  total_duration_ns INTEGER NOT NULL DEFAULT 0,
  overhead_duration_ns INTEGER NOT NULL DEFAULT 0,
  -- The observed caller process scope (see RouteEvidence.caller). Empty only
  -- for rows recorded before the column existed or while identification of a
  -- just-written row is still finishing.
  caller TEXT NOT NULL DEFAULT '',
  resource_attempts_json TEXT NOT NULL DEFAULT '[]'
);

CREATE INDEX IF NOT EXISTS idx_route_events_created_at ON route_events(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_route_events_scenario ON route_events(scenario, created_at DESC);

CREATE TABLE IF NOT EXISTS provider_health (
  provider TEXT NOT NULL,
  role TEXT NOT NULL,
  kind INTEGER NOT NULL,
  state TEXT NOT NULL DEFAULT 'closed',
  consecutive_failures INTEGER NOT NULL DEFAULT 0,
  last_failure_class TEXT NOT NULL DEFAULT '',
  -- Observed provenance of the most recent failure. These are recorded only
  -- when the provider supplied them and are never synthesized from the
  -- breaker's cooldown, so a reader can distinguish an observed recovery
  -- window from a policy default.
  http_status INTEGER NOT NULL DEFAULT 0,
  retry_after TEXT NOT NULL DEFAULT '',
  reset_at TEXT NOT NULL DEFAULT '',
  failure_source TEXT NOT NULL DEFAULT '',
  last_success_at TEXT NOT NULL DEFAULT '',
  last_failure_at TEXT NOT NULL DEFAULT '',
  cooldown_until TEXT NOT NULL DEFAULT '',
  opened_at TEXT NOT NULL DEFAULT '',
  generation INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (provider, role, kind)
);

CREATE TABLE IF NOT EXISTS media_executions (
  execution_id TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  status INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  started_at TEXT NOT NULL DEFAULT '',
  completed_at TEXT NOT NULL DEFAULT '',
  request_json TEXT NOT NULL,
  route_evidence_json TEXT NOT NULL DEFAULT '',
  outputs_json TEXT NOT NULL DEFAULT '',
  actual_cost_usd REAL NOT NULL DEFAULT 0,
  actual_cost_known INTEGER NOT NULL DEFAULT 0,
  resolved_model TEXT NOT NULL DEFAULT '',
  seed TEXT NOT NULL DEFAULT '',
  warnings_json TEXT NOT NULL DEFAULT '',
  error_code TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_media_executions_created_at ON media_executions(created_at DESC);

-- Private provider-policy outcomes are keyed by LPBS operation id. The full
-- receipt and normalized request digest make retries idempotent without
-- creating a second policy or approval store.
CREATE TABLE IF NOT EXISTS private_provider_receipts (
  operation_id TEXT PRIMARY KEY,
  request_sha256 TEXT NOT NULL,
  receipt_json TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_private_provider_receipts_created_at ON private_provider_receipts(created_at DESC);

CREATE TABLE IF NOT EXISTS private_provider_plans (
  operation_id TEXT PRIMARY KEY,
  request_sha256 TEXT NOT NULL,
  plan_json TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_private_provider_plans_created_at ON private_provider_plans(created_at DESC);
