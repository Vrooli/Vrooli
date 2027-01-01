-- Stripe event inbox: retain only identifiers and normalized status, never
-- arbitrary provider payloads or customer PII. A matching event ID is idempotent;
-- reuse with a changed payload digest is rejected by the application.
CREATE TABLE IF NOT EXISTS stripe_webhook_events (
  stripe_event_id TEXT PRIMARY KEY,
  livemode BOOLEAN NOT NULL,
  event_type TEXT NOT NULL,
  stripe_object_id TEXT NOT NULL DEFAULT '',
  payload_sha256 CHAR(64) NOT NULL,
  py1_test_run_id TEXT,
  py1_test_outcome TEXT,
  status TEXT NOT NULL DEFAULT 'received' CHECK (status IN ('received','processing','processed','retryable_failed')),
  claim_token TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  first_seen_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_seen_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  processed_at TIMESTAMP,
  failure_code TEXT
);
CREATE INDEX IF NOT EXISTS idx_stripe_webhook_events_outcome
  ON stripe_webhook_events(py1_test_run_id, py1_test_outcome, status);
CREATE INDEX IF NOT EXISTS idx_stripe_webhook_events_object
  ON stripe_webhook_events(stripe_object_id, livemode, event_type);

-- Retain only normalized facts from a verified notification. The receipt
-- stays the mode and processing authority, including on retry.
CREATE TABLE IF NOT EXISTS stripe_checkout_payment_evidence (
  stripe_event_id TEXT PRIMARY KEY REFERENCES stripe_webhook_events(stripe_event_id),
  amount_minor BIGINT NOT NULL CHECK (amount_minor > 0),
  currency CHAR(3) NOT NULL,
  payment_intent_id TEXT
);

-- The original charge's processing fee, separate from refunds and payouts.
-- A transaction and payment may each contribute to only one checkout per mode.
CREATE TABLE IF NOT EXISTS stripe_checkout_fees (
  session_id TEXT NOT NULL,
  livemode BOOLEAN NOT NULL,
  payment_intent_id TEXT NOT NULL,
  transaction_id TEXT NOT NULL,
  currency CHAR(3) NOT NULL,
  amount_minor BIGINT NOT NULL CHECK (amount_minor > 0),
  fee_minor BIGINT NOT NULL CHECK (fee_minor BETWEEN 0 AND amount_minor),
  charge_id TEXT,
  PRIMARY KEY (session_id,livemode),
  UNIQUE (transaction_id,livemode),
  UNIQUE (payment_intent_id,livemode)
);

-- Cross-process retry schedule for missing fees. Claims expire even if the
-- process exits during a provider read. Customer access never waits on it.
CREATE TABLE IF NOT EXISTS stripe_checkout_fee_checks (
  session_id TEXT NOT NULL,
  livemode BOOLEAN NOT NULL,
  attempts INTEGER NOT NULL CHECK (attempts > 0),
  next_check TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (session_id, livemode)
);

-- A paid cycle invoice is distinct from an initial checkout or a plan change.
CREATE TABLE IF NOT EXISTS stripe_cycle_payment_evidence (
  stripe_event_id TEXT PRIMARY KEY REFERENCES stripe_webhook_events(stripe_event_id),
  subscription_id TEXT NOT NULL,
  amount_minor BIGINT NOT NULL CHECK (amount_minor > 0),
  currency CHAR(3) NOT NULL,
  paid_at TIMESTAMP NOT NULL
);

-- A verified observation, never a posting request. Raw provider objects,
-- customer identity and campaign details do not belong in this projection.
CREATE TABLE IF NOT EXISTS stripe_reconciled_balances (
  account_id TEXT NOT NULL,
  livemode BOOLEAN NOT NULL,
  currency CHAR(3) NOT NULL,
  since TIMESTAMPTZ NOT NULL,
  through TIMESTAMPTZ NOT NULL CHECK (through > since),
  reference TEXT NOT NULL,
  source_digest CHAR(64) NOT NULL,
  journal_digest CHAR(64) NOT NULL,
  movements JSONB NOT NULL,
  PRIMARY KEY (account_id, livemode, currency, through),
  UNIQUE (source_digest),
  UNIQUE (account_id, livemode, reference)
);

CREATE TABLE IF NOT EXISTS stripe_reconciled_checkouts (
  session_id TEXT NOT NULL,
  livemode BOOLEAN NOT NULL,
  through TIMESTAMPTZ NOT NULL,
  source_digest CHAR(64) NOT NULL REFERENCES stripe_reconciled_balances(source_digest),
  payment_intent_id TEXT NOT NULL,
  transaction_id TEXT NOT NULL,
  charge_id TEXT NOT NULL,
  currency CHAR(3) NOT NULL,
  gross_minor BIGINT NOT NULL CHECK (gross_minor > 0),
  fee_minor BIGINT NOT NULL CHECK (fee_minor BETWEEN 0 AND gross_minor),
  subscription_id TEXT,
  settlement JSONB NOT NULL,
  PRIMARY KEY (session_id, livemode, through)
);
