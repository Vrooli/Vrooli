# Training recovery and manuscript audit routing

Prose Studio registers reviewed recovery and manuscript audit routes once in the
canonical lists: `api/internal/models/catalog.go` (`Routes`) and
`api/handlers/studio/module.go` (`Endpoints`). Package `init()` blocks must not
append route descriptors because initialization order then controls whether a
route is mounted and documented.

## Authenticated routes

| Method and path | Owner on this computer | Wrong method | Verified agent token |
| --- | --- | --- | --- |
| `GET /api/v1/models/jobs/{job}/resume` | Allowed; missing job returns `404` before any Forge call. | `405` | `403`, owner boundary before the handler. |
| `POST /api/v1/models/jobs/{job}/resume` | Allowed; reviewed resume runs only when every recovery check passes. | `405` | `403`, owner boundary before the handler. |
| `POST /api/v1/studio/manuscript/audit` | Allowed locally with the configured gateway; stores nothing. | `405` | `403 permission_denied`; no gateway call. |

Local use without agent headers is the installation-owner path. Requests that
carry `X-Agent-Identity-Token` or `X-Agent-Operation-Token` are refused even
when another scope is present. The regression tests in
`api/handlers/studio/route_authorization_test.go` mount the production server
router with an isolated SQLite schema and an injectable local gateway; they
perform no external action.

## Model Forge command guard

A reviewed resume is queued as the deferred command
`jobs run --id JOB --defer --run-estimate DURATION --verify-digests` with the
reviewed timing flags. The closed Model Forge argument guard accepts that exact
form and rejects a direct `jobs resume --id` call, `--resume`, and unreviewed
flags such as `--force` or `--yes`. See
`TestForgeArgvReviewedDeferredResumeIsClosed` in
`api/internal/models/command_guard_test.go`.

The API requires the explicit checkpoint and timing confirmation, current plan
SHA-256, run estimate, reclaim consent and timing choice before queueing the
deferred resume. The review record and retry bound prevent an unreviewed or
repeated queue action.
