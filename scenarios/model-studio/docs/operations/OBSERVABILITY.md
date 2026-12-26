# Observability

- `/health`: standard lifecycle envelope, including a `forge` dependency.
- `/api/health`: compact forge status for the dashboard.
- Logs: JSON `slog` lines for startup and one line per HTTP request.
- Action responses: command, output, stdout, stderr, and error.
- Dashboard: attention list and section counts.

There is no metrics endpoint; the scenario is a thin local console. Use the
resource's ledger and receipts for durable forensics.
