# Error classification and recovery

## Shared contract

Preserve a failed request's intended effect and keep the last confirmed state visible. Never expose SQL errors, credentials or raw provider responses in a browser message.

## Scenario details

HTTP `403` calls for an access check. HTTP `404` can mean an unavailable project. HTTP `409` requires a fresh revision and renewed review. HTTP `422` identifies an invalid domain input. When a dispatched write loses its response, reconcile with the owner before retrying. A missing browser observation remains unresolved. See [troubleshooting](../guides/troubleshooting.md).
