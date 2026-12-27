# What each part owns

## Pictures

An asset connects an original with its locations. A picture records decisions about that asset or a new creation. Joining albums changes membership only. A selected version can change while the original stays intact.

## Tools and makers

A tool says what the person wants. A maker supplies a way to do it. Change the maker to change local requirements, expected time, price or applicable licence. A saved tool packages steps with questions to ask on the next use.

## Execution

A recipe identifies reusable work. A job records an attempt. A revision keeps the person's choices. A decision records whether an action can proceed and which obligations apply. Treating these identifiers as interchangeable loses information when an edit changes, a job restarts or the audience changes.

## Ownership

The owner controls the library and its guest restrictions. Other apps state their intended use. A model or an input may impose restrictions even when the person owns the picture. See [permissions](../reference/permissions.md).

## Domain Inventory

[Architecture Cartographer](../../../architecture-cartographer/docs/reference/domains-contract.md) matches a directory and the files beneath it when its path ends in a slash. Keep each new package with its owner. A shared table or an import does not transfer responsibility for a decision.

| Domain | Responsibility | Primary Archetype | Source Paths |
|---|---|---|---|
| Library | Manage originals, sources, albums, search, backup and retention. | service | `api/internal/library/`, `api/internal/storage/`, `api/internal/cleanup/`, `api/internal/photocategories/`, `api/handlers/api/library/`, `cli/domains/library/` |
| Pictures | Bind input revisions, evaluate step dependencies, reuse pixels and commit changes. | orchestration | `api/internal/steps/`, `api/handlers/steps/`, `api/handlers/api/recipes/`, `api/handlers/looks/`, `cli/domains/looks/`, `core/Steps.lean`, `core/Vectors.lean` |
| Tools | Publish operation IDs, parameters, presets, maker bindings and examples. | query | `api/internal/capability/`, `api/internal/opid/`, `api/internal/opparams/`, `api/internal/paramschema/`, `api/handlers/catalog/`, `cli/domains/tools/`, `api/cmd/gen-capability/`, `cli/internal/catalog/`, `cli/internal/opid/`, `api/outside_callers_test.go` |
| Operations | Transform pictures and clips, render print assets and prepare photographic scenes. | mutation | `api/internal/ops/`, `api/internal/treatments/`, `api/internal/video/`, `api/internal/sceneprep/`, `api/internal/meshbundle/`, `api/handlers/ops/`, `api/handlers/preparation/`, `cli/domains/ops/`, `cli/domains/video/`, `cli/domains/preparation/` |
| Analysis | Inspect and compare images, rate output quality and select regions. | classification | `api/internal/analysis/`, `api/internal/diff/`, `api/internal/quality/`, `api/internal/selection/`, `api/internal/posemap/`, `api/handlers/analysis/`, `api/handlers/diff/`, `api/handlers/quality/`, `api/handlers/selection/`, `cli/domains/analyze/`, `cli/domains/diff/`, `cli/domains/quality/`, `cli/domains/selection/` |
| Decisions | Evaluate consent, rights, review and release conditions. Hold refused results for review. | classification | `api/internal/safety/`, `api/internal/quarantine/`, `api/handlers/safety/`, `cli/domains/safety/`, `api/decision_wiring.go`, `api/decision_wiring_test.go`, `core/Rules.lean` |
| Jobs | Admit and schedule work, reserve costs, publish progress, cancel and retain receipts. | orchestration | `api/internal/jobactivity/`, `api/internal/jobrunner/`, `api/internal/jobs/`, `api/internal/capacity/`, `api/handlers/jobs/`, `cli/domains/jobs/`, `api/job_drain.go`, `api/job_drain_test.go`, `cli/internal/jobstate/` |
| Installation | Identify callers, check guest access and verify household licenses on this installation. | service | `api/internal/access/`, `api/internal/entitlement/`, `api/handlers/health/`, `cli/domains/settings/`, `api/access_contract_test.go`, `api/main_e2e_test.go`, `cli/internal/actor/` |
| Models | Prepare local runtimes and backend tools, acquire models and adapters, verify readiness and reclaim storage. | orchestration | `api/internal/models/`, `api/internal/hosttool/`, `api/internal/adapters/`, `api/internal/catalogstate/`, `api/internal/modelstorage/`, `api/internal/modelenv/`, `api/internal/modelstray/`, `api/internal/provision/`, `api/internal/pydeps/`, `api/internal/smoke/`, `api/internal/fetch/`, `api/internal/hfmeta/`, `api/internal/platformmatrix/`, `api/handlers/models/`, `api/handlers/adapters/`, `api/handlers/api/strays/`, `cli/domains/adapters/`, `cli/domains/models/`, `api/cmd/platform-matrix/`, `api/cmd/desktop-catalog/` |
| Inference | Select a backend and technique, prepare inputs and run local or external inference. | orchestration | `api/internal/ai/`, `api/internal/aigateway/`, `api/internal/backends/`, `api/internal/resolver/`, `api/internal/technique/`, `api/internal/sidecar/`, `api/handlers/ai/`, `cli/domains/ai/`, `cli/domains/backends/` |
| Evidence | Compare trials, timings and ratings to estimate cost and rank eligible options. | scoring | `api/internal/evidence/`, `api/internal/measures/`, `api/internal/verdicts/`, `api/handlers/api/evidence/`, `api/handlers/api/measures/`, `cli/domains/measures/`, `api/job_measures.go`, `cli/internal/verdictfmt/` |
| Presentation | Show the library, Studio, Make, Toolkit and settings. Exercise their journeys across layouts. | service | `ui/src/`, `scripts/browser/`, `bas/cases/` |

## Non-Domains

- `api/main.go` wires the application.
- `api/internal/server/` opens listeners and registers transports.
- `api/internal/module/` defines how features attach to the server.
- `api/internal/modules/` registers feature implementations.
- `api/internal/middleware/` handles shared request processing.
- `api/internal/httpx/` translates HTTP requests and responses.
- `api/internal/database/` opens and manages the local database.
- `api/internal/bootscratch/` manages temporary files from startup.
- `api/internal/capabilities/` reads host hardware facts.
- `api/internal/diskpolicy/` describes reservations to the host capacity broker.
- `api/internal/colorutil/` supplies color conversions.
- `api/internal/imageformats/` recognizes media formats.
- `api/internal/percepthash/` computes image fingerprints.
- `api/internal/disktest/` provides disk fixtures.
- `api/internal/testutil/` provides API fixtures.
- `cli/domains/domains.go` assembles the command groups.
- `cli/domains/domains_test.go` checks command registration.
- `cli/domains/manifest_parity_test.go` compares registration with the manifest.
- `cli/internal/cmdmerge/` composes command groups.
- `cli/internal/media/` reads and writes media at the terminal.
- `cli/internal/rpc/` carries client requests.
- `cli/internal/testutil/` provides terminal fixtures.

See [architecture](ARCHITECTURE.md), [flows](FLOWS.md), [data](DATA.md) and [test boundaries](../internal/SEAMS.md).
