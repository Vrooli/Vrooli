# Architecture — Source Ledger

## Boundary

Source Ledger owns the general ledger engine: journal, forest, facets, recall,
policy, vector, inference, and federation. `vrooli-memory` owns harness
adapters, native capture, prompt blocks, projections, and imports. The
consumer calls this service through generated contracts after cutover.

```mermaid
graph LR
  H[Harness adapters and projections] --> VM[vrooli-memory harness]
  VM -->|scope-aware Connect| SL[Source Ledger]
  SL --> J[Journal authority]
  J --> F[Rebuildable forest]
  J --> R[Scoped recall]
  P[Scope policy] --> F
  P --> R
  P --> X[Federation providers]
  X --> SH[search-hub]
```

## Invariants

- The journal is append-only. SQL triggers and high-water marks fail closed.
- Scope is explicit at every journal, recall, forest, and facet boundary.
- The forest is a cache. Rebuild and compaction never delete journal rows.
- Facet names and retention labels are data. Engine packages remain pure and
  do not hard-code a vocabulary.
- Provider failures are visible and bounded. They do not convert durable
  journal writes into transient successes or silent data loss.
- A search-hub provider identifies its scope and never returns another scope's
  corpus as an unlabeled duplicate.

## Dependency Direction

The composition root wires policy, journal, facets, forest, recall, and
federation. Domains depend on interfaces, not on handlers or UI. Connect
handlers translate transport errors at the boundary. The CLI and UI use the
generated contract rather than literal REST paths.

## Extraction Boundary

Phase 12 defined this contract-first scenario. Phase 13 fixed the wire
boundary and migration rules: the journal, recall, forest, facets, rules, and
scopes services are authored under `packages/proto/schemas/source-ledger/v1/`,
and every request is scope-aware. Phase 14 completed the behavior-preserving
engine move and wired the source-ledger composition root. Phase 15 migrates
the corpus. Phase 16 cuts `vrooli-memory` over to this service.

The migration boundary is deliberately two-sided. `source-ledger` owns the
engine and one authoritative ledger database; `vrooli-memory` keeps harness
adapters, native capture, prompt blocks, projections, and imports. The
consumer resolves this scenario once at startup and uses generated Connect
clients. There is no consumer-side read replica.

## Architecture Maturity

The contract is at the moved-engine stage: source-ledger owns the copied
engine packages and generated Connect handlers, while `vrooli-memory` retains
its copies until corpus cutover proves the new authority path.

## Contracts And Data Flow

The contract flows from scoped requests through policy into journal, forest,
recall, and facets boundaries; transport adapters remain at the edge. Scope
registry requests carry the registry scope explicitly, while the `Scope`
resource carries the vocabulary and budget for the target ledger.


This document defines the Source Ledger boundary and the invariants that
later extraction phases must preserve.

## Scenario Shape

Source Ledger is a lifecycle-managed Go service with a reusable CLI, a React
operator surface, and generated transport contracts.

## System Boundaries

The journal and derived engine domains belong here; harness adapters remain in
`vrooli-memory`.

## Shared Infrastructure

SQLite, generated proto types, lifecycle health, and governed dependency seams
are shared infrastructure rather than ledger domains.

## Extension Rules

Add domain behavior behind generated contracts and explicit scope parameters;
do not introduce facet names into engine code.

## Intentional Deviations

Capabilities remains a REST operational probe without a scenario-local proto;
the moved ledger RPCs are generated Connect surfaces. Federation registration
is still a later provider-adoption surface rather than a source-ledger runtime
module in this phase.

## Documentation Architecture

PRD and requirements define intent; concept docs define ownership and flows;
internal docs record decisions and test seams; reference docs describe APIs.

## Cross-References

- [`DOMAINS.md`](DOMAINS.md)
- [`FLOWS.md`](FLOWS.md)
- [`DATA.md`](DATA.md)
- [`INTEGRATIONS.md`](INTEGRATIONS.md)
- [`../internal/SEAMS.md`](../internal/SEAMS.md)
- [`../internal/TESTING.md`](../internal/TESTING.md)

## Corpus access and release

Personal corpora are open by default. With `VROOLI_MEMORY_TEAM_ACCESS=true`,
the OS-private ingress supplies the installation owner and network ingress
verifies each human or delegated agent before checking the corpus snapshot. A browser request forwarded by a loopback reverse proxy
arrives through network ingress. The local browser handoff carries its own
short-lived authorization for personal content reads and appends.

```mermaid
flowchart LR
    OS["OS-private connection"] --> Owner["Installation owner"]
    TCP["Shared network connection"] --> Identity["Verified caller"]
    Owner --> Scope["Authorize one corpus and operation"]
    Identity --> Scope
    ACL["Current access revision"] --> Scope
    Scope --> Query["Bounded recall or exact lookup"]
    Journal["Immutable scoped journal"] --> Query
    Forest["Rebuildable summaries"] --> Query
    Trust["Current scoped source-trust revision"] --> Query
    Query --> Fence["Recheck access and trust before release"]
    ACL --> Fence
    Trust --> Fence
    Fence --> Result["Content, citations and revision"]
```

Access snapshots are immutable, scoped SQLite records. Existing corpora
without a snapshot inherit personal mode and remain private. A team policy
names its tenant, verified owner, exact principals, operation permissions and
validity deadline. An agent needs both its own corpus grant and a live Agent
Manager operation grant for the requested effect and one exact
`source-ledger:corpus/<scope>` target. Each
team corpus keeps one tenant for its lifetime.

Network requests cannot replace corpus access snapshots. On the private
ingress the operator replaces a complete snapshot using the previous revision,
which deduplicates concurrent edits. Access and source-trust revisions travel
in an opaque response header. Read consumers that assemble another response
can recheck the original operation and revision with `ScopesService.GetPolicy`.
Content-bearing responses carry `Cache-Control: no-store`. Grant expiry is
checked at admission and again at the response boundary. Each process reads
the same authoritative database on request. A revision committed before that
last check can invalidate the response immediately. Content already delivered
to a client remains in that client's custody.

## Source attribution and trust

An observation records its verified submitter separately from its claimed
publisher, original author, artifact URI and version, optional SHA-256, and
evidence-chain ID. Past entries keep their existing attribution. A missing
source reference or submitter remains unknown. The verified submitter ID
incorporates the identity provider, issuer, realm, actor kind and subject.

Trust decisions apply within a corpus. Each immutable decision records its
reviewer, reason, time, target and revision. A target can name a publisher,
an artifact URI with an optional version, an evidence chain, or one immutable
entry. A dispute lowers the ranking of the evidence and its dependent
summaries. Quarantine excludes the evidence from ordinary lookup and removes
affected summaries atomically by following backlinks. The next compaction
pass can rebuild from eligible frontier nodes. Recall and wake include
direct input IDs for summaries. Zoom opens those inputs. New compaction
summaries validate citations for every generated claim and preserve a
separately attributed claim from each input. Invalid output yields bounded,
labeled source excerpts. The renderer binds citations to actual forest edges.
The source text remains available to verify what a citation supports. Known
copies sharing an evidence-chain ID occupy one result in recall and wake.

An imported claim cannot earn a ranking boost by naming a trusted publisher.
Positive source, artifact and chain decisions apply to direct observations
whose source ID matches the verified publisher principal. A reviewer can
accept a specific imported entry after checking its provenance. Matching quarantine
decisions take precedence over disputes and acceptance.

The journal commands use the same corpus permissions as the API. A caller
with audit permission can inspect the current trust revision and quarantined
observations. A corpus manager can append a decision using that revision.

```bash
source-ledger journal list-trust --scope team-research
source-ledger journal set-trust quarantined --scope team-research \
  --artifact-uri urn:certificate:supplier --artifact-version 2026-11 \
  --reason "Issuer withdrew certificate" --expected-revision 4
source-ledger journal get ENTRY_ID --scope team-research --audit --json
```
