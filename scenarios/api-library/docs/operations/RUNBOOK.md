# Runbook

Check `vrooli scenario status api-library --json`, then inspect API and UI health endpoints and scenario logs. For catalog failures, identify the source adapter and its last refresh result. Restart through `vrooli scenario restart api-library`, then run `vrooli scenario wait api-library` once. Escalate PostgreSQL failures to the resource owner; do not delete catalog state to clear a refresh fault.
