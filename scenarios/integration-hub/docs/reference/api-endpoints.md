# API endpoint reference

## Connect RPC

The generated `common.v1.integrations.ConnectionService` endpoint is registered from `packages/proto/schemas/common/v1/integrations.proto`. It exposes list/get, create, probe, refresh, rotate, bind/unbind, revoke, and delete. Requests use verified owner identity; mutations require an independent human. Generated Connect clients and protobuf definitions are authoritative for wire schemas.

## HTTP handlers

| Method | Path | Purpose | Boundary |
| --- | --- | --- | --- |
| GET | `/health` | Lifecycle readiness | Public readiness |
| POST | `/api/v1/integrations/provider-checks` | Fixed destination provider acceptance | Verified owner |
| GET, POST | `/api/v1/integrations/mcp-checks` | Read saved checks / explicitly check public MCP endpoint | Verified owner |
| POST | `/api/v1/integrations/bound-search` | One bounded search through saved binding | Verified owner and scope |
| GET, PUT | `/api/v1/integrations/google/client-profile` | Read/update non-secret OAuth profile metadata | Verified owner |
| POST, PUT | `/api/v1/integrations/google/client-secret` | Store a web client secret write-only in Credential Authority | Verified owner |
| POST | `/api/v1/integrations/google/oauth/start` | Begin owner-bound OAuth attempt | Verified owner |
| GET, POST | `/api/v1/integrations/google/oauth/candidate` | Inspect/select staged candidate | Verified owner |
| GET | `/api/v1/integrations/google/oauth/candidates` | List staged candidates | Verified owner |
| GET | `/api/v1/integrations/google/oauth/callback` | Validate OAuth response and stage candidate | Bound attempt |
| POST | `/api/v1/internal/mail/*` | Scoped Gmail operation brokers | Declared service identity and current owner binding |
| POST | `/api/v1/internal/mail-binding/resolve` | Resolve current Mail binding | Declared consumer service |
| POST | `/api/v1/internal/provider-account/resolve` | Resolve account credential reference | Declared consumer service |

Feature routes are versioned under `/api/v1`; the generated Connect service carries its version in the protobuf package. Never add a caller-selected provider URL or return secret material.
