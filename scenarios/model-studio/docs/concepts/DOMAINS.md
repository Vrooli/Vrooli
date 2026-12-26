# Domains

## Domain Inventory

| Domain | Primary Archetype | Responsibility | Owner | Studio surface | Source Paths |
|---|---|---|---|---|---|
| jobs | workflow | Show what ran, failed, or is waiting | `resources/model-forge` | jobs table and attention | `api/server.go`, `packages/modelvariant/studio/studio.go` |
| experiments | analysis | Compare arms on one base and held-out contract | `resources/model-forge` | experiments table, compare/promote | `packages/modelvariant/experiment/` |
| adapters | integration | Record base digest, target modules, and serving compatibility | `resources/model-forge` | adapter table, check/materialize | `packages/modelvariant/adaptercatalog/` |
| variants | registry | Track what role points at what | `resources/model-forge` | current roles and serving plans | `packages/modelvariant/variantcatalog/` |
| qualification | policy | Decide whether a recipe can run on this host | `resources/model-forge` | qualify action | `packages/modelvariant/qualification.go` |
| data-integrity | validator | Verify pinned dataset bytes and rights | `resources/model-forge` | verify dataset action | `packages/modelvariant/files.go` |
| workers | scheduler | Register hosts, dispatch jobs, and enforce assignment claims | `resources/model-forge` | workers and assignments tables | `packages/modelvariant/worker/` |
| toolchain | policy | Pin and re-verify exact executable bytes | `resources/model-forge` | pin-tools action | `packages/modelvariant/toolchain.go` |
| image-handoff | integration | Show image adapter handoffs and owner import receipts | `resources/model-forge` + `scenarios/image-tools` | image adapters table | `packages/modelvariant/studio/studio.go` |
| measurement | evidence | Project measured peak VRAM, wall time, throughput, and abliteration strength from durable receipts | `resources/model-forge` | jobs measured column | `packages/modelvariant/studio/studio.go` |

The studio does not own any domain. It presents the owner's facts and the
owner's command.
