# Testing

```bash
(cd api && GOWORK=off go test ./...)
(cd cli && GOWORK=off go test ./...)
```

The API tests use a fake forge shell script to assert exact argv, JSON proxying,
error diagnostics, health degradation, security headers, the dashboard asset,
the SSE progress proxy, the per-case drill-down proxy, lineage passthrough, and
the worker/pin-tools action vocabulary.
The CLI tests use `httptest` and cover report, health, actions, action, watch,
drilldown, errors, and base URL resolution. The graph and case-alignment logic
is covered in `packages/modelvariant/studio`; checkpoint discovery, toolchain
drift, worker leases, and paired statistics have their own package tests.

`vrooli scenario test model-studio` runs the full scenario suite; all phases
pass, with `proto` skipped.
