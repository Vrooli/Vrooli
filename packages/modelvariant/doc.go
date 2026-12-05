// Package modelvariant is the engine-neutral contract for local model
// transformation: quantization, adapter training (LoRA/QLoRA), training-free
// behavior modification (abliteration), merge/export, and distillation.
//
// The package owns identity, validation, planning, deterministic digests, a
// durable job ledger, resumable attempts, toolchain receipts and pinning,
// engine argv construction, evaluation gates, and model-card rendering. Source
// ingestion, dataset building, suite generation, variant catalog, worker
// placement, and owner-specific serving-policy planning live in subpackages. It
// deliberately does not own any model runtime or training toolchain. A resource
// (currently resources/model-forge) supplies the pinned executable, host/disk
// admission, and process supervision.
//
// Boundaries:
//
//   - A serving resource owns inference, model stores, role policy, and
//     activation. `serving` only produces and applies an explicitly supplied
//     policy plan.
//   - This package owns transform plans, lineage, recipes, datasets, and jobs.
//   - A transform resource owns the pinned engine binaries and execution.
//   - AI Gateway owns cross-provider routing; it never reads these records.
//   - packages/capacity owns host and disk admission; model-forge's admission
//     client is a thin owner adapter over the supported capacity CLI.
//
// The package is intentionally provider-neutral. It does not import the AI
// provider policy module, so it can be consumed by text, image, audio, and
// future modality owners without a dependency cycle. Rights are expressed as a
// provider-neutral RightsPin; owners adapt it to their own policy vocabulary.
package modelvariant
