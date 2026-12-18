# Outreach schema

- `schema-v4.sql` is the canonical SQLite schema for `scenarios/content-desk/outreach/outreach.db` (schema version 4).
- `scenarios/content-desk/scripts/outreach_store.py` loads this file with idempotent `CREATE TABLE IF NOT EXISTS` statements, applies additive legacy column migrations (`_migrate` for older v1–v3 databases), and records `schema_migrations` rows.
- Schema lineage:
  - v1 — campaigns, leads, sequences/versions, suppressions, conversation state, events, audit, approvals, deliveries, response drafts, outcomes, meta.
  - v2 — qualification gate-evidence ledger + campaigns.qualification_json.
  - v3 — approvals.kind/response_draft_id for reply packets.
  - v4 — experiments and experiment_assignments.
- Verify with `python3 scenarios/content-desk/scripts/outreach.py doctor`; do not hand-edit a live DB. Use `outreach.py db init && db sync` for a fresh rebuild from the tracked registry.
