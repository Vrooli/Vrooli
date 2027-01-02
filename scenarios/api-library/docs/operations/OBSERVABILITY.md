# Observability

The API `/health` endpoint is the lifecycle readiness signal. Structured logs should identify source, refresh outcome, elapsed time, and safe error category without recording credentials or full untrusted payloads. Monitor source freshness, failed refreshes, PostgreSQL availability, and optional vector-service availability separately.
