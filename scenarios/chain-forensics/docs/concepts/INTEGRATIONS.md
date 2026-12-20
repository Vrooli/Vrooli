# Integrations — Chain Forensics

## Purpose Of This Document

This guide distinguishes runtime chain readers from proposed sources and states
their configuration, limits, and failure behavior.

## Dependency Inventory

| Kind | Dependency | Contract |
|---|---|---|
| Vrooli resource | None | SQLite is in-process; no shared resource is declared. |
| Vrooli scenario | None | No scenario dependency is declared. |
| Third-party API | Public chain readers | Keyless, read-only HTTPS endpoints; details below. |

## Vrooli Resources

None are declared. The API uses scenario-owned SQLite and does not require a
shared database, queue, cache, or provider daemon.

## Scenario Dependencies

None are declared in `.vrooli/service.json`.

## Third-Party Services

| Service | Runtime use | Default endpoint | Status and limits |
|---|---|---|---|
| [mempool.space REST](https://mempool.space/docs/api/rest) | Bitcoin confirmed transaction and address-history reads | `https://mempool.space/api` | Integrated; bounded read-only requests, shared-endpoint pacing, cached captures, response provenance. No broadcast operation. |
| Public EVM JSON-RPC | Ethereum, Base, and Arbitrum transaction receipts and blocks; Ethereum and Base wallet snapshots | Ethereum: `https://ethereum-rpc.publicnode.com`; Base: `https://mainnet.base.org`; Arbitrum: `https://arb1.arbitrum.io/rpc` | Integrated; read-only methods, bounded requests, per-origin pacing and brief reorg-aware transaction caching. These endpoints do not provide indexed address history. |
| Solana JSON-RPC | Finalized transactions, signature pages, and SPL token-account reads | Transaction/token reads: `https://api.mainnet-beta.solana.com`; signature history: `https://api.mainnet.solana.com` | Integrated; finalized reads, bounded pages, per-origin pacing and cached captures. History gaps remain explicit. |
| Blockscout | None | None | Not integrated. There is no Blockscout client or configured endpoint; do not present it as an available source. |

EVM and Solana endpoint overrides are listed in
[reference/configuration.md](../reference/configuration.md). Overrides must be
HTTPS endpoints without embedded credentials, query strings, or fragments.
No provider credentials are configured or required by these readers.

Across and Wormhole correlations use published protocol documentation and
on-chain source/destination events; hosted tracker APIs are not required.
Pump-style parsing uses the [published Pump program documentation](https://github.com/pump-fun/pump-public-docs)
and transaction instructions. These sources describe protocol data; they do
not prove a wallet's real-world owner or intent.

Public endpoints are shared services without an availability guarantee. Their
current terms, limits, and reachability must be reviewed before promoting a new
adapter. No account creation, paid indexer, credential, transaction broadcast,
or upload of private case packets is part of this integration surface.

## Failure Modes

| Failure | Behavior |
|---|---|
| Provider timeout, HTTP error, or malformed response | The capture returns an error; the case is not merged with partial provider data. Existing case evidence remains available. |
| HTTP 429 with `Retry-After` | The shared origin limiter observes the cooldown. The failed request is not retried automatically. |
| Incomplete or unavailable chain history | Preserve known scan bounds and history gaps; do not imply complete address history from transaction-only JSON-RPC. |
| Recent EVM reorganization | Receipt and block hashes are checked together; a mismatch fails the capture for a later retry. |

## Cross-References

- [Configuration](../reference/configuration.md) — endpoint overrides and CLI setup.
- [DOMAINS.md](DOMAINS.md) — source acquisition and evidence boundaries.
- [ARCHITECTURE.md](ARCHITECTURE.md) — package and service ownership.
- [FLOWS.md](FLOWS.md) — capture and case-update order.
- [DATA.md](DATA.md) — retained provider provenance and completeness.
