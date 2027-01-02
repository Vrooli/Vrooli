# Model Forge architecture

## The missing plane

Vrooli already has three model planes:

1. **Serving** — Ollama, Ollama's decision sibling Ollaya, llama.cpp, image/audio
   resources, and hosted providers.
2. **Policy** — `model-policy.json`, `packages/ai-provider-go`, and AI Gateway's
   role/provider catalog.
3. **Artifact lifecycle** — per-resource acquisition, installation, offload, and
   rights (image-tools is the most complete implementation).

A fourth plane was designed but never executed:

4. **Transformation** — train, abliterate, quantize, merge, export, distill,
   evaluate, promote, roll back.

`resources/ollama/cli/internal/variantjobs` already contains a strong lineage
contract for that plane: immutable plans, digest pins, dataset and held-out
identities, rights receipts, recovery requirements, and cleanup rules. Its
runner refuses because no stage authority or trainer is wired. Model Forge is
the owner-neutral implementation of the missing plane.

## Ownership

```
┌──────────────────────────────────────────────────────────────────────┐
│ packages/modelvariant                                                │
│ recipes · plans · source ingest · dataset build · eval generation    │
│ eval runner · job ledger · engines · gate · variant catalog · cards  │
└───────────────┬───────────────────────────────┬──────────────────────┘
                │                               │
      ┌─────────▼─────────┐           ┌─────────▼─────────┐
      │ resources/        │           │ serving owners    │
      │ model-forge       │           │ ollama · llama.cpp│
      │ CLI + ledger      │           │ ollaya · image    │
      │ engine preflight  │           │ audio · hosted    │
      └─────────┬─────────┘           └─────────┬─────────┘
                │                               │
      ┌─────────▼─────────┐           ┌─────────▼─────────┐
      │ pinned engines    │           │ AI Gateway        │
      │ llama-quantize    │           │ role routing      │
      │ peft-sft          │           │ catalog           │
      │ heretic           │           └───────────────────┘
      │ merge-export      │
      └───────────────────┘
```

| Fact | Owner |
|---|---|
| Recipe ID, kind, parameters, defaults, evaluation envelope | `packages/modelvariant` catalog |
| Source discovery and normalization | `packages/modelvariant/ingest` |
| Dataset construction, splitting, scrubbing | `packages/modelvariant/datasetbuild` |
| Plan identity and digest | `packages/modelvariant` |
| Held-out suite generation | `packages/modelvariant/evalgen` |
| Held-out evaluation execution and grading | `packages/modelvariant/evalrun` |
| Multi-arm experiment comparison | `packages/modelvariant/experiment` |
| Job state, events, progress, receipts | this resource's ledger |
| Promoted-variant index and rollback | `packages/modelvariant/variantcatalog` |
| Promoted text-adapter catalog and target compatibility | `packages/modelvariant/adaptercatalog` |
| Owner-specific serving policy planning | `packages/modelvariant/serving` |
| Read-only operator report and lineage graph | `packages/modelvariant/studio` |
| Interactive operator surface | `scenarios/model-studio` (delegates to this CLI) |
| Worker registration and placement | `packages/modelvariant/worker` |
| Engine argv and tool availability | `packages/modelvariant/engines.go` + engine env |
| Recipe platform/GPU/toolchain qualification | `packages/modelvariant.Qualify` |
| Process execution / GPU / checkpoint supervision | the pinned engine (owner integration) |
| Training/transform capacity estimate | `packages/modelvariant/capacity.go` |
| Host and disk admission | `packages/capacity`, called in-process by this resource's admission package |
| Base/dataset/adapter/teacher acquisition | the owning resource or storage policy |
| Serving role eligibility | the serving resource + AI Gateway |
| Rights decision | `packages/ai-provider-go/policy` with operator context |
| Retention and reclaim | Storage Manager + the owning resource |

Model Forge never becomes a second router, a second credential store, or a
second model registry. A promoted derivative becomes a normal model in its
serving resource's policy; AI Gateway can then route to it through the existing
candidate catalog.

## Data model

### Plan

A plan is immutable and content-addressed:

- job, experiment, arm, and role identity;
- recipe (kind, engine, bounded parameters);
- base artifact (model ID, source, immutable revision, files, rights);
- optional observed runtime identity;
- optional dataset pin (ID, revision, manifest digest, split, rights, files);
- optional teacher and adapter artifacts;
- held-out evaluation pin (suite, revision, case-manifest digest, grader, split,
  primary metric, guardrails);
- exact steps and tool pins;
- output target and capacity envelope;
- candidate and base rights, plus lineage;
- `plan_sha256`.

`ValidatePlan` rejects a tampered digest, an output outside the admitted disk
paths, a missing dataset for a training recipe, a missing adapter for a merge, a
missing teacher for distillation, a held-out split equal to the training split,
a tool named by a step but absent from the tool pins, and incomplete rights.

### Dataset

A dataset is an immutable manifest with named splits. Every file has a canonical
path, SHA-256, and exact byte length. A train split requires explicit
`pii_removed`, `secrets_removed`, `deduplicated`, and `license_reviewed` facts.
Identical file digests in different splits are rejected as leakage. The manifest
carries its own rights pin and provenance.

This is deliberately stricter than "point the trainer at a folder." A training
run without a held-out split, scrub facts, and rights evidence is not admitted.

### Job

A job binds a plan digest, an attempt, and an append-only event history. The
transition table is closed. Every transition is a compare-and-swap on the
observed state. Interruption is a first-class state with a retry path, not a
terminal failure. Results and evaluation records are attached only after the
artifact has been exported.

### Evaluation

A result names the suite, revision, case-manifest digest, split, grader
revision, base digest, candidate digest, and per-metric values for base and
candidate. The gate requires:

- the result's suite identity to match the plan;
- the base digest to match the planned base artifact;
- a distinct candidate digest;
- the primary metric to improve by at least the declared delta;
- guardrail metrics not to regress beyond their thresholds;
- known negative metrics (`refusal_rate`, `slop_rate`, latency, cost, …) to be
  treated as lower-is-better unless the policy explicitly says otherwise.

A passing gate is a recommendation, not a rights grant and not a serving
promotion.

## Source ingestion

`packages/modelvariant/ingest` is the adapter layer. It reads git history, Agent
Manager's documented durable run state or its events API, Prompt Manager's skill
library, text corpora, or a pinned command, and emits canonical JSONL rows. Each adapter assigns a stable
group (repository, run, directory, or command source) so the builder can split
without leakage.

The durable transcript is a runner stdout capture and may lack operator prompts.
The `agent_manager_events` adapter asks the Agent Manager CLI for the owner's
message events instead, skipping tool output and evidence-only rows.

Ingestion does not scrub or train. It records exactly what it read in
`ingest-report.json`, writes `rows.jsonl`, and can emit the exact
`dataset-spec.json` the builder consumes. `datasets ingest --build` runs both
stages in one command.

## Base acquisition

The plan contract only pins files that already exist. `tools/acquire_base.py`
is the operator-facing acquisition adapter that fills that gap without turning
the control plane into a downloader. It resolves a floating ref to a commit,
downloads the declared files, verifies every digest and byte, enforces a size
budget, and writes an `acquisition-receipt.json` plus `rights.json` inside the
snapshot. Those files are pinned by the plan like any other base file, so the
provenance and rights evidence travel with the weights.

Acquisition is still an owner decision: image-tools owns its image model
inventory, Ollama owns its model store, and serving resources own their own
imports. Model Forge acquires training bases and hands adapters back to the
owner that serves them.

## Dataset construction

`packages/modelvariant/datasetbuild` is a real data owner, not a folder copy. It:

- discovers files with include/exclude patterns and skips vendor/cache trees;
- normalizes JSONL/JSON rows;
- deduplicates by content (ignoring volatile ids);
- scans for PII and secrets and either rejects the build or redacts spans;
- assigns groups deterministically so a repository/task family cannot straddle
  train and held-out;
- writes split files, a validated `dataset.json`, and a build report.

The manifest's scrub facts are attestations, not vibes: a train split is refused
unless the operator explicitly reviewed the license and the builder handled PII
and secrets. The builder never silently drops a contaminated row.

## Suite generation

`packages/modelvariant/evalgen` turns a pinned split into a held-out suite. It
verifies every split file against its manifest pin, maps `messages` or
`prompt`/`response` rows into cases, derives suite and grader revisions from the
manifest digest and grader configuration, and refuses to emit an invalid suite.
The operator can override the fields and choose exact, contains, regex, numeric,
JSON Schema, or command grading.

## Evaluation execution

`packages/modelvariant/evalrun` executes a suite against a base and candidate.
It supports an OpenAI-compatible chat endpoint (Ollama, llama.cpp, AI Gateway) and
a pinned command target. Graders are deterministic: exact, contains, regex, JSON
Schema, numeric, or a command hook. It records per-case latency, token estimate,
refusal heuristic, and base/candidate pass rates, and emits the exact
`EvaluationResult` the gate consumes.

`decision` in the result means "the evaluation was valid", not "the candidate is
better". Improvement is the gate's decision.

## Autonomous admission

`jobs run --admit` admits in-process through `packages/capacity`. One
`Broker.Admit` grants the plan's VRAM, RAM, and CPU together or not at all (tier
`batch`, taking only free capacity unless `--allow-reclaim` is passed); then
`Broker.ReserveDiskJob` reserves the plan's write paths with this process as the
producer. If the disk is refused the capacity lease is released first. Both
record this process as their holder, so the trainer's GPU use is attributed to
the job and the claims are released if the process dies. The run records
`admission-receipt.json`, transitions `planned -> admitted`, and renews the
claims (`capacity.Maintain`) and the disk lease on one cadence for the job's
lifetime. Losing either cancels the engine; every exit samples the declared
paths, completes the disk lease with cleanup verified, releases the claims, and
closes the broker. An evaluated refusal (any non-grant verdict, or a disk
refusal) is a `*admission.UnavailableError`, distinct from a ledger failure.

### Run when the machine has room

Training is the host's heaviest deferrable work, so a job can wait for room
instead of failing on a refusal:

```bash
resource-model-forge jobs run --id J --defer [--start-now] [--by RFC3339|DURATION] [--after RFC3339|DURATION] [--run-estimate 45m]
```

`--defer` does not run the job. It submits it to the host queue in-process (the
call `vrooli capacity defer` makes; no subprocess) and prints the queue job id
(`model-forge:J`) and what the job waits for. The expected run time is `--run-estimate`, else the duration of the
job's previous attempt from its run receipt; with neither, `--defer` refuses,
because an unknown run time is not zero. The job must be planned or interrupted.
The queue starts it when the host has room and the hours ahead are expected to
be quiet, by running `jobs run --id J --admit --allow-reclaim --deferred`
(`--allow-reclaim` lets the deferred job step idle model servers down; the queue
entry is marked self-admitting, so the queue asks only whether the job may start
and the command takes its own claims). For an operator-selected start, add `--start-now` to `--defer`. The job stays in the supervised queue and waits for actual capacity and any maintenance window to clear. It skips the quiet forecast. This option conflicts with `--after`. Use the same flag with `jobs admit-check` to preview the decision. Omit it for background jobs.

`--deferred` is the mode that command uses. An interrupted job resumes from its
latest checkpoint without `--resume`, and a refused admission exits with status
75 (EX_TEMPFAIL) and the reason on stderr, so the queue holds the job for
another try without counting a failed attempt. Every other failure exits 1.

`jobs admit-check --id J [--run-estimate 45m]` claims nothing. It says what the
job would be admitted for (the plan's declared RAM, VRAM, CPU and disk peaks),
and, given a run time (the flag, else the previous attempt), what the host would
do with it queued now: start it, or hold it with the host's own reason (`notDue`,
`downtime`, `busyAhead`, `noRoom`). Without a run time there is no decision,
because the start rule weighs the hours the run touches. The default path
without `--admit` is still manual: an external scheduler may admit the job and
transition it to `admitted`. Model Forge does not implement a second admission
policy.

`plans estimate-capacity` derives a transparent RAM/VRAM/disk envelope from the
base artifact bytes and recipe parameters (base weights, adapter optimizer
state, activations, full-copy ablation, export staging). `admit-check` prints
that estimate beside the declared peaks and notes when the estimate is higher,
since admission takes the declared amounts. The estimate is labeled heuristic
and carries its assumptions; a measured receipt remains the only
promotion-grade number.

## Resumable attempts

The ledger already distinguishes `interrupted` from `failed`. `jobs resume`
discovers the newest `checkpoint-*` directory under the plan output, increments
the attempt, moves `interrupted -> admitted`, and passes an explicit
`--resume-from` argument to the trainer. A missing checkpoint is refused rather
than silently restarting from scratch. The run receipt records the attempt and
the exact checkpoint path.

## Toolchain pinning

`plans pin-tools` probes the plan's engines, hashes the exact executable bytes,
writes a `model-variant-toolchain-receipt/v1`, and produces a new plan whose
`tools` carry executable path, size, digest, and platform revision. Because
tool pins are part of plan identity, the plan digest is recomputed. `jobs run`
re-hashes every pinned tool before execution and refuses a changed executable;
`--require-pinned-tools` makes an unpinned plan an error. The run receipt keeps
the host toolchain receipt next to the artifact.

## Worker placement

`packages/modelvariant/worker` owns placement in two forms. The original form is
a shared-root ledger: workers register with a TTL, jobs are dispatched to a
worker, and `jobs run --worker` must claim the active assignment before it
touches the plan. The transport form adds an authenticated HTTP coordinator
(`workers serve`), capability scheduling (`workers schedule`), and a remote agent
(`workers join`) that heartbeats, claims, executes, and releases. Scheduling
matches required labels, GPU floor, platform, runtime-bundle digest, and an
optional pinned worker, then prefers the least-loaded match. Expired workers, expired assignments, wrong
workers, and released assignments are refused.

`workers join --remote` goes one step further: it fetches the plan, materializes
every pinned input into the worker's own root by digest, provisions pinned tool
executables from the coordinator blob store when the host has no matching
toolchain, rewrites input, output, and disk paths, recomputes the local plan
digest, sets the engine tool environment from the materialized pins, runs the
job, uploads the artifact to the coordinator's content-addressed `transfer/blobs`
store, and posts a result manifest. `workers collect` verifies and copies the artifact into the
coordinator root and marks the result collected. The source and local plan digests differ only because paths
changed; `work/remote/<job>/materialization.json` records both.

A completed remote run is written to a durable worker-side outbox before any
delivery attempt. `worker.FlushOutbox` re-uploads each artifact by digest, posts
the result manifest, and removes the entry only when both succeed. A coordinator
outage therefore leaves a replayable entry with its attempt count and last
error; `workers join` flushes pending entries before claiming new work, and
`workers outbox` / `workers flush-outbox` inspect and retry them. Entries are
scoped to the coordinator URL and never persist the bearer token.

`workers join --runtime-bundle` closes the training-runtime gap for a worker
with its own root. The coordinator publishes a `model-variant-runtime-bundle/v1`
(`python` version, packages, engines, optional `.tar.gz` archive, environment)
whose SHA-256 covers every field. The worker fetches the archive by digest,
re-verifies it, extracts only a relocatable tree (absolute or escaping links are
rejected), probes the interpreter version, verifies every declared package and
engine version through installed distribution metadata, writes a receipt with
the resolved environment, and advertises `runtime:<digest>`. Published bundles
land in the managed `<root>/runtimes/<digest>.json` catalog; `workers runtimes`
and the Model Studio report list them beside the workers that advertise them. Build the archive
with a relocatable environment (for example `python -m venv --copies`); the
worker refuses an archive whose links point outside its root. A plan's optional
`worker_runtime_sha256` is used as the scheduler requirement by default, so a
training job cannot land on a host that has not materialized its runtime.

The agent runs up to its declared slots concurrently. A slot is a scheduling
promise, not a memory guarantee: the job's local capacity admission still decides
whether the work can actually start, and a refused admission must be retried
rather than treated as a successful run.

This is not a distributed consensus system. The durable outbox makes worker
results replayable across a coordinator outage, but the coordinator ledger is
still a single owner, not a consensus system. The transport removes the shared
coordination directory, the shared artifact directory, the shared toolchain path,
and (for a training job) the preinstalled Python/engine requirement. Bounded
multi-job concurrency is operator-declared per worker.

Serving plans can also carry **companions** — owner files that must change with
the policy. The Ollama acceleration claim step is the first companion: plan,
verify, apply, and rollback all treat the policy and `resource.json` as one unit
with a before digest on each file.

## Progress and serving verification

`jobs watch` emits the append-only state events and a separate, bounded progress
stream; `jobs logs` tails the engine logs. `scenarios/model-studio` proxies the
watch stream as server-sent events.

`variants serve-verify` checks the exact preconditions an apply depends on: the
policy still matches its before digest, the candidate bytes and binding are
valid, the artifact pin still matches, and a backup directory exists for
rollback. It never writes, restarts, or routes.

## Experiments

`packages/modelvariant/experiment` groups jobs that share one base and one
held-out contract. Comparisons also carry paired per-case statistics: wins,
losses, ties, and a deterministic bootstrap confidence interval over the
per-case pass delta. The interval is advisory; the aggregate gate remains the
promotion decision. It refuses an arm whose plan names another experiment, uses a
different base digest, or grades a different suite. The dataset is allowed to
differ, so a data-trained LoRA and a training-free abliterate run can be compared
on the same held-out suite.

Comparison keeps only arms whose own gate passed, ranks by the primary metric's
direction, and writes `<data-root>/experiments/<id>.comparison.json` with a
stable content digest. `experiments promote` re-checks the winner's gate and then
uses the same promotion path as `variants promote`.

## Operator studio

`packages/modelvariant/studio` is a read-only projection over the ledger,
experiments, variant catalog, and serving-plan receipts. It produces text, JSON,
or a self-contained HTML dashboard and an attention list. It never mutates state;
the operator still runs the named command.

## Text adapters

An adapter is a delta bound to one base digest, not a model. `adaptercatalog`
records the base digest, target modules, rank, rights, and a closed target
compatibility matrix (`hot_load`, `derived_model`, `merge_required`,
`via_provider`, `unsupported`). Promotion registers it automatically when the
plan output kind is `adapter`.

`variants serve-plan` refuses an adapter projection: a policy points one role at
one model, while an adapter needs a derived model (Ollama `ADAPTER`), a launch
flag (llama.cpp `--lora`, vLLM `--enable-lora`), or a merge. `adapters
materialize` writes that owner-specific recipe and command. The catalog never
runs it, restarts a runtime, or calls the adapter ready.

## Engine qualification

`engines qualify --recipe ID` checks the recipe's declared platforms, GPU
requirement, and pinned toolchain before an operator attempts a real run. It
returns typed issue codes (`unsupported_platform`, `gpu_unavailable`,
`missing_tool`, `engine_unknown`, `engine_kind_mismatch`) with a remediation,
and exits non-zero unless `--allow-unqualified` is set. It is a preflight, not a
measured execution; admission and job receipts remain separate.

## Variant catalog

`packages/modelvariant/variantcatalog` is the durable promotion index. It records
the artifact, evaluation, plan digest, role, runtime targets, promotion time, and
previous variant. Promotion re-checks the gate; rollback restores the previous
variant and writes a rollback receipt. It writes a serving projection, never a
serving policy edit.

`packages/modelvariant/serving` turns that projection into a target-specific
candidate. Three adapters share the same before-digest CAS, private backup,
intent, receipt, and rollback:

- **llama.cpp** verifies the GGUF artifact and binds a model entry in
  `model-policy.json`.
- **Ollama** requires the exact live inventory digest from
  `resource-ollama models inventory`, clones the role's current model facts, and
  writes a complete rights and `runtime_identity` binding.
- **AI Gateway** inserts one provider candidate into a gateway role without
  reordering or removing the owner's existing candidates.

Applying requires the live policy to match the before-digest, validates the
target-specific candidate, writes a private backup, and installs atomically. The
same plan restores the backup. Restart, readiness, provider-catalog generation,
and traffic remain with the owning service.

## Recipe model

A recipe separates **what** from **how**:

- `kind` is the technique (`quantize`, `lora_sft`, `qlora_sft`,
  `image_lora_sft`, `abliterate`, `merge`, `export`, `distill`).
- `engine` is the pinned tool family (`llama-quantize`, `peft-sft`,
  `diffusers-lora`, `heretic`, `merge-export`).

`image_lora_sft` is a separate kind rather than a text LoRA with different
data. Its trainer reads images plus captions, targets UNet attention
projections, writes both PEFT and diffusers-format weights, and is evaluated by
a visual grader instead of a chat grader. The plan/ledger/gate/card machinery is
unchanged; only the engine, dataset shape, and evaluation differ.

This is why Heretic-style modification and LoRA training share one lifecycle:
both are recipes; their datasets, parameters, engines, and outputs differ. The
plan/ledger/gate/card machinery does not.

Adding a recipe is data plus validation, not a new subsystem. Adding an engine
is a small argv builder plus a tool probe, not a new job ledger.

A **task recipe** is a separate concept: an objective dataset and grader pair
that a transformation job is held out against. `docs/TASKS.md` records the
commit-file-risk task, its rubric, and why its held-out suite is balanced. The
plan pins the task's suite revision and case-manifest digest; the gate consumes
the result exactly as it does for any other recipe.

## Lineage and rights

The candidate rights record is built from the base, dataset, adapter, teacher,
recipe, and engine. A derivative therefore carries:

- its own rights receipt and classification;
- the exact base and dataset identities;
- the transform recipe and engine;
- the dataset manifest digest;
- the output artifact identity;
- obligations inherited from every input.

`packages/ai-provider-go/policy` already models `ArtifactRights.Lineage`,
`RuntimeArtifactIdentity`, and the `redistribute_derivative` use. A serving
owner can project the transformation plane's `RightsPin` into that vocabulary
without conflating the publisher's SHA with the runtime's digest.

## Heretic adoption

`p-e-w/heretic` was archived on 2026-11-28. It is AGPL-3.0, the same license as
Vrooli, so adopting its approach and adapting code is compatible. It is **not**
fine-tuning: it is training-free behavior modification (Arbitrary-Rank Ablation
or directional abliteration) driven by contrasting prompts, modifier/scorer
plugins, and a TPE optimizer. Its recipes map directly to the operator goals:

- `default` — refusal suppression;
- `noslop` — reduce filler and hedging;
- `nosyco` — reduce sycophancy;
- `terse` — shorten output;
- `emotions` / `nohumor` — other behavioral directions.

Model Forge adopts the *contract*, not the archived CLI/UX:

- the `abliterate` recipe kind and `heretic` engine;
- the named recipe config and score-target vocabulary;
- a reproduction manifest (`reproduce.json`-style) as part of the lineage;
- the requirement to re-evaluate general capability after steering.

Because upstream is archived, a production owner should pin or own a small
adapter, keep the algorithm provenance, and not depend on the upstream CLI's
interactive workflow. The output is a full modified model, which then follows
the normal export/quantize/serve/evaluate path.

## Relationship to existing work

- **Ollama `variantjobs`** is the direct ancestor. Model Forge generalizes its
  plan/ledger/receipt ideas and adds a recipe catalog, engine registry,
  dataset/rights validation, a gate, and a model card. A follow-up can make
  Ollama consume `packages/modelvariant` as one engine owner.
- **`llama-cpp-server`** already owns the quantizer, GGUF import, candidate
  serving, and runtime identity. Model Forge supplies the plan and ledger; the
  serving owner supplies the executable and identity receipt.
- **`image-tools`** already owns an adapter registry (LoRA, ControlNet,
  IP-Adapter), compatibility-by-architecture, install, offload, and verdicts.
  It is the model for consuming adapters. Model Forge is the model for producing
  them: `image-lora-sft` plans the same `peft-sft` job, emits a standard
  safetensors adapter, and projects it as an `image-tools` runtime target.
  image-tools still owns import, readiness, composition, and consent weight.
- **`ai-gateway`** owns role routing. A promoted derivative is registered in its
  serving resource's policy; Model Forge does not create a parallel route.
- **`packages/capacity`** owns admission. The plan declares peaks; a future owner
  integration converts them into RAM/VRAM/disk claims and records measurements.

## Non-goals

- A universal model schema across modalities.
- A second inference router or credential store.
- A bundled trainer, converter, or model downloader.
- Automatic promotion without a held-out result and rights record.
- Silent engine substitution when a tool is missing.
- Claims that a local-use evaluation establishes monetized or hosted rights.
