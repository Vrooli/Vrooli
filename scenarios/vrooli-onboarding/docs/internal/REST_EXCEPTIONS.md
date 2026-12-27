# REST exceptions

Every route that is not listed here is a generated Connect procedure. A check
refuses a route without a row and one of the four `RESTReason` values.

| Method | Path | RESTReason | Why | Owner |
|---|---|---|---|---|
| GET | `/health` | `ops_probe` | Lifecycle probes, load balancers, and curl need a dependency free operational probe. | health module |
| GET | `/api/v1/health` | `ops_probe` | The same probe on the address that clients use. | health module |
| GET | `/api/v1/library/icons/{app}` | `third_party_shape` | A browser loads an app's own picture in an `<img>`, which cannot call Connect. | library module |
| POST | `/api/v2/handoff` | `third_party_shape` | Bridge posts plain JSON from a computer that has no generated client yet. | handoff module |
