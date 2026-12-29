# Working on Tunnel Manager

## Initialization Protocol

Start with the [quickstart](QUICKSTART.md). Compare `tunnel-manager routes list`, `tunnel-manager exposure leases` and `tunnel-manager access audit` before investigating a discrepancy in **Your apps**. A saved route, a lease and a sign-in check answer different questions.

## Architecture Rules

- [Domains](concepts/DOMAINS.md) own state and behavior. The [UI](concepts/UI-ARCHITECTURE.md), CLI and Web Console call the owning operations.
- Keep time and access decisions in the broker. The browser can explain a deadline and validate input, but the server decides what it will accept.
- Treat configuration, reachability and authorization as separate evidence. Never translate an unavailable check into permission to publish.
- Review the [experience contract](../experience/index.json) and [requirements](../requirements/README.md) for the change. Follow [Testing](internal/TESTING.md) for evidence.

## Replacing The Example Domain

The original template example has already been removed. For a new operation, follow the real path from [wire contract](../../../packages/proto/schemas/tunnel-manager/v1/) through the handler into the owning domain. Check [seams](internal/SEAMS.md) before adding an adapter.
