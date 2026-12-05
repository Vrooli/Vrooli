# modelvariant

Engine-neutral contract for local model transformation.

```go
import "github.com/vrooli/vrooli/packages/modelvariant"
```

This package owns:

- the closed recipe vocabulary (`quantize`, `lora_sft`, `qlora_sft`,
  `abliterate`, `merge`, `export`, `distill`);
- dataset manifests, split-leakage checks, scrub facts, and rights pins;
- deterministic plans with a content digest;
- bounded engine argv construction (`llama-quantize`, `peft-sft`, `heretic`,
  `merge-export`);
- a durable, compare-and-swap job ledger;
- held-out evaluation gates;
- model-card rendering;
- input existence/size/digest verification.

Several subpackages own the surrounding work:

| Subpackage | Owns |
|---|---|
| `ingest` | source discovery and normalization for git history, Agent Manager transcripts and events, Prompt Manager skills, text corpora, and pinned command adapters |
| `datasetbuild` | normalization, dedup, PII/secret scrub, deterministic grouped splits, manifest + build report |
| `evalgen` | held-out suite generation from a pinned dataset split with deterministic local graders |
| `evalrun` | suite execution over OpenAI-compatible or command targets, local graders (including a deterministic slop rubric), per-case metrics, gate-ready result |
| `experiment` | controlled multi-arm comparison, comparable-arm checks, gate-based ranking, and a durable comparison receipt |
| `adaptercatalog` | promoted text-adapter records, base digest binding, and a closed per-target compatibility matrix |
| `variantcatalog` | promotion index, current-per-role tracking, rollback receipts, serving projection |
| `serving` | owner-specific policy planning (llama.cpp, Ollama, AI Gateway), artifact/inventory verification, CAS apply, and rollback |
| `studio` | read-only operator report over jobs, experiments, variants, serving plans, and pending repairs |
| `worker` | shared-root placement plus an authenticated HTTP coordinator, capability scheduler, remote agent, content-addressed blob exchange, and separate-root plan materialization |

`Qualify` adds a platform/GPU/toolchain preflight with typed issue codes. The
package owns no model runtime, trainer, downloader, credential, or serving route.
Those stay with resource owners, `packages/capacity`, and AI Gateway.

## Minimal use

```go
catalog := reviewedCatalog // a validated modelvariant.Catalog owned by the caller
plan, err := modelvariant.BuildPlan(modelvariant.BuildInput{
    JobID: "job-1", ExperimentID: "exp-1", ArmID: "arm-a", Role: "code.local",
    RecipeID: "lora-sft", Catalog: catalog,
    Base: base, Dataset: dataset, DatasetSplit: "train",
    Evaluation: evaluationPin, Output: output, Capacity: capacity,
    Rights: candidateRights,
})
store, err := modelvariant.NewFileStore("/path/to/ledger")
record, err := modelvariant.NewRecord(plan, time.Now().UTC())
err = store.Create(ctx, record)
err = store.Transition(ctx, "job-1", modelvariant.StatePlanned, modelvariant.StateAdmitted, "capacity granted", "", "", time.Now())
```

`Plan.Validate` and `BuildPlan` reject an output outside the admitted disk paths,
a missing dataset for training, split leakage, a missing adapter for merge, a
missing teacher for distillation, a held-out split equal to train, and incomplete
rights or tool pins.

## Design notes

- **Recipes are data, engines are code.** Adding a technique is a validated
  recipe; adding a tool family is a small `Engine` implementation.
- **Digests are deterministic.** `PlanDigest` clears `PlanSHA256`, marshals the
  plan, and hashes it. A tampered plan fails validation.
- **Transitions are CAS.** A stale writer gets `ErrConflict`; it never
  overwrites a newer state.
- **Rights are provider-neutral.** `RightsPin` mirrors the relevant
  `ai-provider-go/policy` facts without importing that module, so text, image,
  and audio owners can project it into their own vocabulary.
- **Files are verified before execution.** `VerifyPlanFiles(plan, false)` checks
  existence and byte length; `true` also rehashes large inputs. Rights receipts
  are always rehashed because they are small evidence files.
- **Coordination and data are separate.** The worker transport removes the need
  for a shared coordination directory: a coordinator schedules over HTTP and an
  agent claims the lease. `workers join --remote` also removes the shared data
  root: it fetches the plan and pinned inputs by digest, materializes a local
  plan with rewritten paths, runs the job, uploads the artifact to the
  coordinator's blob store, and posts a result manifest. The content digests are
  unchanged; only paths differ. A worker still needs the pinned toolchain
  executables on its own host.
- **Finite suites need case budgets.** `guardrail_cases` counts the cases where
  a candidate crossed a binary guardrail that the base did not. A 2% rate
  threshold on a 24-case suite is stricter than one case and is not meaningful.
- **Improvement is not adoption.** `evaluation.min_primary` is an absolute floor
  on the primary metric. It lets a gate reject a candidate that improved but is
  still below the role contract, instead of promoting it on delta alone.

## Tests

```bash
GOWORK=off go test ./packages/modelvariant -count=1
```

The resource that consumes this package is
[`resources/model-forge`](../../resources/model-forge/README.md).
