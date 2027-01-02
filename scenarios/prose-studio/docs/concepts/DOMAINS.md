# Domains — Prose Studio

## Product ownership

This is the ownership map for the governed prose capability. Product records
are data; sampler and selection *kinds* remain closed algorithms because their
invariants are enforced in code.

## Domain Inventory

| Domain | Responsibility | Purpose | Owns Data | Primary Archetype | Secondary Traits | Source Paths |
|---|---|---|---|---|---|---|
| desk | Library, feedback and history | Keep edits recoverable | Projects, pieces, proposals, decisions | service | validation, mutation | `api/internal/prose/desk_schema.go`, `ui/src/v5/library`, `ui/src/v5/editor` |
| training | Collect, check and compare writing sets | Review private voices | Sample sets, permissions, job references | orchestration | validation, query | `api/internal/models`, `ui/src/v5/training` |
| `styles` | Versioned voices and extends resolution | Define reusable writing style | Styles and conformance spans | service | validation, mutation | `api/internal/prose/voice.go`, `api/internal/prose/profiles.go`, `api/internal/prose/conformance.go`, `packages/proto/schemas/prose-studio` |
| `profiles` | Sampler, constraints, policy, budgets, roles, context policy | Resolve generation policy | Profiles and registry kinds | service | validation, mutation | `api/internal/prose/profiles.go`, `api/internal/prose/records.go`, `packages/proto/schemas/prose-studio` |
| `generation` | Gateway calls, rounds, candidates, provenance, disclosure, cost | Produce auditable candidate sets | Rounds and candidates | orchestration | provider, mutation | `api/internal/prose/generation.go`, `api/internal/prose/gateway.go`, `api/internal/prose/sampling.go`, `api/handlers/prose` |
| `measurement` | Deterministic text metrics, pairwise matrix, set basis | Measure outputs without model taste | Metric payloads | validation | aggregation, scoring | `packages/textmetrics`, `api/internal/prose/conformance.go` |
| `selection` | Eligibility gates, rarity/coverage policies, selection events | Keep quality gates separate from choice | Selection events | classification | validation, scoring | `api/internal/prose/selection.go` |
| `sessions` | Append-only round graph and convergence verbs | Manage pin/reject/reroll/refine/commit/abandon | Sessions and rounds | orchestration | mutation, validation | `api/internal/prose/sessions.go`, `api/handlers/prose` |
| `declarations` | Consumer file scan, hashes, collisions, lifecycle states | Register file-authoritative consumers | Declaration projections | validation | mutation, query | `api/internal/prose/declarations.go`, `.vrooli/prose-studio` |
| `documents` | Outline candidates, section sessions, bounded context, assembly | Compose converged sections into documents | Documents and sections | composition-root | orchestration, aggregation | `api/internal/prose/documents.go`, `api/internal/prose/outline.go`, `api/internal/prose/sections.go`, `api/internal/prose/section_plan.go`, `api/internal/prose/section_context.go`, `api/internal/prose/assembly.go` |
| `job-readiness` | Opening intake/search links, editable categories, reusable evidence facts, role-specific resume and cover-letter drafts, deterministic hostile review | Prepare private, fact-linked application materials without submitting applications | Openings, facts, resume variants, cover letters | service | query, validation | `api/internal/jobs`, `api/handlers/jobs`, `ui/src/pages/JobReadinessPage.tsx` |
| studio | Route writing requests, pin voice and skill versions, collect research and job evidence, mount the workbench APIs | Coordinate draft, revision and recovery runs | Situations, run snapshots and drafts | orchestration | orchestration, query | `api/internal/prose`, `api/handlers/studio`, `cli/domains/studio.go`, `ui/src/pages/WritingStudioPage.tsx` |
| formats | Read Word and PDF, render files and compare extracted text | Preserve editable text and expose reading order | Transient document bytes | service | validation | `api/internal/formats`, `ui/src/features/formats`, `cli/domains/documents.go` |
| inspection | Review visible text, compare a résumé with an opening and request consent for external checks | Explain potential reader concerns | Analysis results for the supplied text | validation | scoring | `api/internal/inspection`, `ui/src/features/inspection` |
| models | List writing roles, prepare corpora and preview or submit reviewed training jobs | Connect local writing to Model Forge | Role definitions and job references | provider | validation | `api/internal/models`, `ui/src/features/models` |

The studio handler mounts the format, inspection and model routes. The writing
coordinator uses job readiness for the selected opening, evidence and claim
checks. It checks requested roles against the model catalog. The smaller
domains above name their own files inside the shared Go package. Model Forge
owns datasets, training plans and job execution.

The generation pipeline follows this order.

```text
textmetrics -> styles -> profiles -> generation -> selection -> sessions -> documents
                         ^
                         declarations
```

No domain calls a model vendor. Inference crosses the ai-gateway seam only.
Book assembly returns ordered text and structure for document-manager.
The workbench formats service renders editable drafts to Word and PDF.

Job readiness is an independent writing workflow. It does not require
ai-gateway or a job-board credential: manual role intake and built-in search
links work without either. Remote OK is an optional read-only JSON feed whose
query terms are sent only when the operator runs a search; failures are isolated
from the manual path. Resume review is a deterministic evidence and role-term
check, never a claim that the truth of a statement has been verified. The UI
keeps external application submission under the operator's control. Generated
materials can be checked against named acceptance criteria — local AI-text
detection plus employment-gap, ATS/HR-style parse, used-fact source tracking,
one-company and stale-posting checks — through `POST /api/v1/jobs/acceptance`,
or as a paired résumé + cover letter through `POST /api/v1/jobs/packet/acceptance`.
An uncalibrated detector prior is always advisory and never decides acceptance.


This document keeps ownership, source paths, and surface responsibilities
explicit as the governed prose capability grows.

## Domain Details

Styles and profiles are versioned data; generation and measurement produce
auditable candidate records; sessions own convergence; documents own assembly.
Declarations are consumer-owned inputs and never override file authority.

## Shared Concepts

Every generated candidate carries deterministic measurements, provenance, a
machine-generated disclosure, and the effective context and sampling inputs.
The governed generation API and CLI share a Connect contract. Workbench
commands use the studio HTTP routes, including multipart document imports.

## Deferred Domains

Axis-space planning, acceptance calibration, and richer outline generation are
tracked as bounded P1/P2 follow-ups rather than implied implementation.

## Non-Domains

Model vendor clients, editorial taste, consumer claims, and host remediation
remain outside Prose Studio ownership.

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries and contracts
- [`FLOWS.md`](FLOWS.md) — lifecycle and convergence behavior
- [`DATA.md`](DATA.md) — persisted records and authority rules
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — injectable boundaries
