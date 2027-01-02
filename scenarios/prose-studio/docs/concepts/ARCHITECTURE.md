# Architecture — Prose Studio

## Service ownership

Trace a saved draft, proposed edit or training job from its client to the service responsible for the result.

## Scenario Shape

The React shell in `ui/src/v5` serves Library, piece editing, Training and Settings. The route table in `ui/src/app/routes.tsx` also opens earlier sessions and source-specific tools. CLI handlers in `cli/domains` expose these operations.

## System Boundaries

Prose Studio owns working text, history and private feedback. Linked work retains its source ID and version. The original owner decides whether to accept a return and controls publication. One installation holds one private library.

## Contracts And Data Flow

The studio HTTP handlers in `api/handlers/studio` coordinate imports, searches, conditional saves, revision requests and training. The typed Prose service retains profiles, measured candidates, sessions and document assembly. A revision proposal stays linked to its base while the writer keeps typing.

## Shared Infrastructure

SQLite holds desk state. AI Gateway resolves writing roles. Model Forge owns submitted training jobs. The integration owner determines which connections and permissions are available. Check the [service declaration](../../.vrooli/service.json) for runtime dependencies.

## Extension Rules

Add generation and review policy in the owning API domain. Bind the HTTP or typed contract to both clients. Test retries against a changed generation and explicit recovery from a lost response.

## Architecture Maturity

The [storage rehearsal](../operations/DESK.md) checks backfill, rollback and restore on isolated copies. A local rehearsal makes no claim about external billing, provider readiness or production data.

## Intentional Deviations

Library projects reference immutable draft origins alongside the existing session graph. This preserves independent drafts and allows recovery without rewriting old runs. Revisit the projection only with a verified migration and restore path.

## Documentation Architecture

See [ownership](DOMAINS.md), [workflows](FLOWS.md), [storage](DATA.md), [dependencies](INTEGRATIONS.md), [seams](../internal/SEAMS.md) and [validation](../internal/TESTING.md).

## Cross-References

See [decisions](../internal/DECISIONS.md), [UI structure](UI-ARCHITECTURE.md) and the [runtime contract](../../../../docs/architecture/the-declared-scenario.md).
