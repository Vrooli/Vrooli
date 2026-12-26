# Capability execution map

This page is a short navigation map for the current capability architecture. The
old phase-by-phase substrate proposal is retired; its planned manifest and
generated-surface work has landed. Use the owning documents below for the
current contracts.

| Concern | Owner | Contract |
|---|---|---|
| Operation identity, family, I/O, runtime engine, requirements, consent, and UI/CLI presentation | `api/internal/capability` | [`CAPABILITY-MANIFEST.md`](CAPABILITY-MANIFEST.md) |
| Model weights, supported operations, platform requirements, provenance, and enabled state | `api/internal/models` | [`../concepts/CAPABILITY-MODEL.md`](../concepts/CAPABILITY-MODEL.md) |
| Reusable execution pipelines and architecture compatibility | `api/internal/technique` | [`../reference/adapter-registry.md`](../reference/adapter-registry.md) |
| Model/provider selection and resolved execution plan | `api/internal/resolver` | [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) |
| Durable execution, scheduling, cancellation, and recovery | `api/internal/jobs`, `api/internal/ai`, and `api/internal/ops` | [`../concepts/FLOWS.md`](../concepts/FLOWS.md) |
| Ordered compound image workflows | `api/internal/looks` | [`../concepts/COMPOSITION.md`](../concepts/COMPOSITION.md) |

## Rules

- The capability manifests declare operations once. Runtime catalogs and UI/CLI
  surfaces are projections; do not add another operation registry.
- Models describe weights and hardware facts. Techniques describe executable
  pipelines. A model does not become runnable until a compatible technique and
  backend are ready.
- Resolution selects a concrete route before admission. Jobs own durable state;
  operation code does not create a second queue.
- A Look composes existing operations. Do not add a competing recipe graph.

For the product domains and their durable state, see
[`../concepts/DOMAINS.md`](../concepts/DOMAINS.md). For current sequencing and
remaining maturity work, see [`MATURATION-PLAN.md`](MATURATION-PLAN.md) and the
scenario's active [`PROBLEMS.md`](PROBLEMS.md) register.
