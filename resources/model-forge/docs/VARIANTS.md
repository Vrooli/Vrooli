# Variants and rollback

The variant catalog is the durable record of what was promoted, for which role,
with which artifact and evaluation, and what it replaced.

It is the management surface. It does not route traffic or activate a model. A
promotion writes a receipt and a serving projection; the serving owner applies it
through its normal review path. An operator may explicitly generate, apply, and
roll back an owner policy plan (llama.cpp, Ollama, or the AI Gateway role
catalog), but that is still a reviewed owner surface, not automatic activation.

## Promotion

```bash
resource-model-forge variants promote --job job-1
```

Promotion requires:

- the job is `qualified`;
- the job has an exported artifact and a held-out evaluation;
- the evaluation still passes the plan's gate (re-checked at promotion time);
- the role is explicit or comes from the plan.

The catalog records the artifact pin, evaluation, runtime targets, plan digest,
promotion time, and the previous variant for the role.

## Serving projection

Promotion writes:

```
<catalog-root>/serving/<role>.json
```

with the artifact files, runtime targets, evaluation, plan digest, and the
promotion receipt. This is a handoff, not an authorization. The serving resource
still owns model identity, policy, and activation.

## Rollback

```bash
resource-model-forge variants rollback --role code.local --reason "quality regression"
```

Rollback restores the variant the current one replaced, marks the current one
`rolled_back`, appends a rollback receipt, and rewrites the serving projection.
Rolling back again fails when there is no earlier variant; it never invents one.

## Serving policy plans

The projection is the generic handoff. `variants serve-plan` turns the current
variant into an owner-specific candidate. Every target shares the same CAS
apply, private backup, intent, receipt, and rollback behavior.

### llama.cpp

```bash
resource-model-forge variants serve-plan \
  --role code.local \
  --target llama-cpp \
  --policy /path/to/model-policy.json \
  --out /path/to/serving-plan \
  --resident-bytes 12884901888
```

It verifies the GGUF artifact's size and digest, refuses to replace an unknown
model entry, preserves unrelated policy fields, records the before/candidate
digests, and writes:

- `serving-plan.json`
- `<role>-policy.candidate.json`
- a rollback path for the private backup

### Ollama

Ollama policy is stricter: a local model entry must bind the exact live
inventory digest. The plan therefore refuses unless the target tag is installed
and resolvable by the Ollama owner.

```bash
resource-model-forge variants serve-plan \
  --role code.local \
  --target ollama \
  --policy /path/to/resources/ollama/model-policy.json \
  --model-id model-forge/code-local:lora-7 \
  --out /path/to/serving-plan \
  --observed-at 2026-12-04
```

The default resolver runs `resource-ollama models inventory --json`; pin an
alternate owner build with `MODEL_FORGE_OLLAMA_CLI`. The candidate:

- clones the role's current model entry (or `--base-model`) so family,
  capabilities, modalities, and estimates stay coherent;
- adds the variant as a new model with the exact digest, rights, evidence,
  lineage, and `runtime_identity`;
- adds `model_forge` to the policy's provenance vocabulary;
- points the role at the new tag and removes it from that role's fallbacks;
- preserves every unrelated field and model entry.

Pass measured `--disk-gb`, `--ram-gb`, and `--vram-gb` when known. The plan warns
when estimates were inherited from the base entry. Use `--create-role` with
`--base-model` for a new role; without it, a missing role is refused.

### AI Gateway

AI Gateway owns candidate order. The adapter only adds one reviewed candidate;
it never removes or reorders existing ones.

```bash
resource-model-forge variants serve-plan \
  --role code.local \
  --target ai-gateway \
  --policy /path/to/scenarios/ai-gateway/config/inference-role-catalog.json \
  --gateway-role chat.default \
  --provider ollama \
  --resource-role code.local \
  --resource-policy /path/to/resources/ollama/model-policy.json \
  --position 1 \
  --out /path/to/serving-plan
```

`--position` is an explicit insertion index; omit it to append. When
`--resource-policy` is supplied, the plan verifies that the provider role exists
and records its current model. The adapter does not activate the gateway or
rerun provider-catalog generation; the gateway owner still reloads and verifies.

### Text adapters

A promoted LoRA/DoRA/LoHa/IA3 is an adapter, not a model. `variants serve-plan`
refuses it with the target-specific reason and points at `adapters
materialize`. The adapter catalog records the exact base digest, target modules,
rank, rights, and a closed compatibility matrix. See
[ADAPTERS.md](ADAPTERS.md).

The short version:

- Ollama needs a derived model (`Modelfile ADAPTER` plus `ollama create`);
- llama.cpp hot-loads a GGUF adapter with `--lora`, and a safetensors adapter
  must be converted or merged;
- vLLM hot-loads safetensors LoRA with `--enable-lora`;
- AI Gateway routes to a provider role and never loads adapter weights;
- image-tools owns image adapters through `variants adapter-manifest`.

### Image adapters

A promoted image LoRA is served by `image-tools`, not by a text policy file.
`variants adapter-manifest` verifies the safetensors file and writes the exact
import handoff:

```bash
resource-model-forge variants adapter-manifest \
  --role image.character \
  --architecture sd15 \
  --id character-lora \
  --out /path/to/image-adapter-handoff
```

It writes `image-adapter-handoff.json` with the artifact pin, rights, adapter
id/kind/architecture, default scale range, the exact
`image-tools adapters import-bundle ...` command, and the unproven state. The
adapter is `ready: false` and `enabled: false`: image-tools still owns import,
architecture compatibility, consent weight, readiness, and composition.

`image-tools adapters import-bundle` verifies the handoff schema, rights,
architecture, artifact size and SHA-256, and rejects a bundle that claims
`ready: true`. It then delegates to the owner's import flow and writes an
immutable import receipt next to the bundle. The handoff never attests
commercial rights; only the operator may add `--attest-commercial-rights`.

### Apply and rollback

```bash
resource-model-forge variants serve-verify --plan /path/to/serving-plan/serving-plan.json
resource-model-forge variants serve-apply --plan /path/to/serving-plan/serving-plan.json
resource-model-forge variants serve-rollback --plan /path/to/serving-plan/serving-plan.json
```

Apply requires the live policy to still match the plan's before-digest, writes a
private backup, validates the candidate's target-specific invariants, and
installs it atomically. It writes an intent before the change and a receipt
after. Rollback requires the policy to still be the candidate, restores the
backup bytes, and writes a rollback receipt. Neither command restarts or reloads
the runtime, and neither routes traffic. The serving owner still owns activation,
readiness, and policy review.

## Commands

```bash
resource-model-forge variants list
resource-model-forge variants show <variant-id>
resource-model-forge variants current --role code.local
resource-model-forge variants promote --job <job-id> [--role ROLE] [--id ID]
resource-model-forge variants rollback --role ROLE --reason TEXT
resource-model-forge variants serve-plan --role ROLE --target TARGET --policy PATH [--out DIR]
resource-model-forge variants serve-verify --plan PATH
resource-model-forge variants serve-apply --plan PATH
resource-model-forge variants serve-rollback --plan PATH
resource-model-forge variants adapter-manifest --role ROLE --architecture ARCH [--out DIR]
```

## Non-goals

- It does not download, delete, or move weights.
- It does not restart, reload, or route traffic to a serving runtime.
- It does not change a policy path the operator did not explicitly supply, and
  it never removes an existing model, fallback, or gateway candidate.
- It does not claim that a local-use evaluation grants monetized or hosted rights.
- It does not promote an unqualified or re-failed job.
