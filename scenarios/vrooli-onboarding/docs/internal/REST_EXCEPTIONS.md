# REST exceptions

Declare each REST route on its owning module. The [endpoint generator](../../api/cmd/gen-endpoints/main.go)
requires a recognized `RESTReason` and a transport and conformance for the
request, response and error. Use `none` for a missing body. Name the full
message type for ProtoJSON. Mark a client-specific format as `external_shape`.
Run `make endpoints` from the scenario directory to refresh the
[catalog](../../.vrooli/endpoints.json).

| Method | Path | RESTReason | Wire format | Owner |
|---|---|---|---|---|
| GET | `/health` | `ops_probe` | No body in the request. Probe clients receive a ProtoJSON `HealthResponse` or `ErrorEnvelope`. | health module |
| GET | `/api/v1/health` | `ops_probe` | Same probe at the client-facing address. | health module |
| GET | `/api/v1/library/icons/{app}` | `third_party_shape` | A browser image request has no body. It receives PNG bytes, an empty 304 on a cache hit or a plain text error. | [library module](../../api/handlers/library/module.go) |
| POST | `/api/v2/handoff` | `third_party_shape` | Bridge sends its own JSON envelope and receives a JSON selection or error. The adapter checks write access before reading the request. | [handoff adapter](../../api/handlers/handoff/rest.go) |
