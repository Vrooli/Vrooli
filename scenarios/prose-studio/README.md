# Prose Studio

Prose Studio turns a brief into editable drafts, with a reusable situation library, reader inspection and document export.

## Write from a brief

Open the writing desk at the scenario UI root, or start with a sentence.

```bash
prose-studio write "Draft an email asking Ada to review the attached design by Friday" --local-only
prose-studio write status <run-id> --wait --json
prose-studio write preview "Pitch a website audit" --situation proposal --json
prose-studio write situations list --json
```

The desk and CLI use the same SQLite history and queue. A generation returns
a run ID immediately. Open History to resume tracking. Manual saves create
new entries. A preview can call the router when no situation is supplied.
Pass an explicit situation ID to preview without model inference. Only the operator can
authorize delivery outside this workflow.

For revisions, supply `--draft` with the current text and `--context` with
approved facts. The default two drafts offer different angles. Set
`--count 1` for a single draft. Use `--mode agent` to plan, draft and review
through the gateway. This is a bounded editorial workflow. Its only optional
research tool is Web Search. The `--research` setting sends the brief to
Web Search for cited L2 evidence. Keep private details in the draft and context.
Local-only mode rejects web research and pins all inference to the host.
Both modes save the request, resolved instructions, results and model receipts
locally. Use the legacy private ephemeral API when persistence is inappropriate.

[Writing desk operations](docs/guides/writing-desk.md) covers reusable
situations, sources, inspection, documents, training and verification.
The existing dashboard remains at `/overview`.

## Profile and document workflows

A
consumer supplies a versioned style and profile; every generation routes through
ai-gateway, returns a measured candidate set, records full provenance, and can
be converged into a section-composed document.

The core rules are intentional:

- reader-facing short-form prose defaults to the `write.human` lane, where
  Slashy's Prose model is the first candidate; long-form, non-English, and
  candidate-set work keep their existing routes;
- quality constraints are deterministic eligibility gates, not taste rankings;
- agent mode chooses by rarity above the floor, while human mode shows a spread;
- verbalized ordering hints are stored as uncalibrated round-local ordinals and
  are never read by selection;
- long-form variation happens at outline and section level, never whole-document;
- consumer-owned declaration files are authoritative projections with content
  hashes and explicit invalid/collision/unregistered states.

## Surfaces

- Go Connect-RPC API and JSON-compatible REST projections (`api/`)
- CLI verb parity with JSON output (`cli/`)
- React/Vite operator surfaces: Variation Board, Style Library, Document
  Workspace, Declaration Registry, and the phone-first Job Readiness workbench
  (`ui/`)
- shared deterministic metrics package (`packages/textmetrics`)

Start with [`docs/START-HERE.md`](docs/START-HERE.md), then read [`PRD.md`](PRD.md)
and [`DESIGN.md`](DESIGN.md). SQLite is the default persistence layer; all model
inference is delegated to ai-gateway and no model credential is stored here.
Prose is reached through ai-gateway's `write.human` role; its key lives in the
credential authority as `vrooli/prose:api-key` and is never read by this
scenario.

```bash
make setup
make start
make test
```

## What You Get

Every generation is a measured, comparable candidate set with resolved
profile instructions, model/token provenance, disclosure, and an append-only
session history. Styles and profiles can also arrive as consumer-owned
declaration files, so adding a new voice does not require integration code.

Job Readiness keeps openings and categories, a reusable evidence bank,
fact-linked resume variants with deterministic hostile review, and cover-letter
practice drafts in scenario-local SQLite. A public Remote OK feed runs on demand
alongside LinkedIn, Indeed, and Google Jobs search links and manual URL intake;
no provider credential is required. Review findings are checks for evidence linkage and role terms;
they cannot establish that a claim is true. The scenario never submits an
application.

## Documentation Map

- [`docs/START-HERE.md`](docs/START-HERE.md) — first vertical slice and validation
- [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) — system shape
- [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) — ownership boundaries
- [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md) — generation and document flows
- [`docs/internal/FOLLOW-UPS.md`](docs/internal/FOLLOW-UPS.md) — bounded P1/P2 work

## Customize Safely

Add styles, profiles, lexicon terms, and declaration records as data. Keep
sampler and selection kinds in the API so their invariants remain governed;
extend the proto first when adding a new transport operation. Never put model
credentials or vendor-specific logic in this scenario.
