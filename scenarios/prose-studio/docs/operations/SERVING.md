# Private serving verification and rollback

Prose Studio keeps private serving behind an explicit, manual promotion. This
runbook describes the exact owner boundaries Studio checks before it stores a
private voice receipt and how revocation and restoration are handled. Studio
never installs a base model, creates an Ollama tag, restarts AI Gateway, edits
an owner model policy or gateway catalog, or promotes a model automatically.
See [private promotion safety](SERVING-PROMOTION.md) for the command guard,
consent and precise failure behavior.

## Preconditions owned by the serving owner

1. Train and evaluate a local adapter. The held-out gate and every required
   reading must pass; a tie, rejection or changed fact keeps the current writer.
2. Install the exact base model and build the derived Ollama model from the
   adapter following `resources/model-forge/docs/ADAPTERS.md`. The recipe is
   produced by `resource-model-forge adapters materialize --id JOB --target
   ollama --base-model BASE --model-id DERIVED`.
3. Expose the dedicated `prose.private.JOB` role through one local Ollama
   binding in AI Gateway, with no hosted fallback. Enable private serving for
   this installation with `PROSE_STUDIO_SERVING=on`.

The confirmation phrase `I reviewed this voice and authorize private use` is
required for every promotion, including CLI callers. Nothing in this flow
changes `write.human` or another ordinary writing role.

## What Studio verifies on promotion

`POST /api/v1/models/jobs/{id}/promote` performs these checks before storing a
`training_voices` receipt:

1. The private role has exactly one available local Ollama route whose model
   name matches the derived route.
2. The job plan pins the current plan digest and evaluation manifest digest; the
   frozen comparison suite still has the same digest and the gate still passes.
3. The snapshot has active rights, the Forge dataset still verifies, and the
   exported artifact file still hashes to the evaluated candidate digest.
4. Every held-out case (at least two) is sent through AI Gateway with the
   confidential, local-only profile. Each response must match the evaluated
   candidate exactly and carry the expected provider and model. The stored
   `canarySha256` binds all case IDs and source/candidate digests; a single
   mismatched case rejects promotion.
5. Before changing the catalog, `adapters check` must report a ready Ollama
   `derived_model` adapter for this job and digest, and `adapters materialize`
   must produce a recipe under the private work directory whose base, base
   digest, adapter path, adapter digest, Modelfile digest and `ollama create`
   command all match the verified route model. The recipe digest is stored in
   the receipt.
6. Forge `variants promote` records the private catalog entry.
7. The voice receipt is written only while the same snapshot remains active and
   is re-read through the same validation path before promotion succeeds.

## Private-only boundary

Private promotion never generates, verifies or applies a global Ollama policy
or AI Gateway catalog plan. The earlier `PROSE_STUDIO_SERVING_POLICY` and
related target/resource-policy controls were removed: they were hidden global
side effects, and Forge `variants serve-plan` refuses adapter projections
because a LoRA/DoRA/LoHa/IA3 adapter is not a servable model. The serving owner
installs the derived model, route and policy manually using the adapter
materialization recipe.

The canonical `forgeArgv` guard validates only the reviewed serving operations
`adapters check`, `adapters materialize`, `variants promote` and `variants
rollback`. Other serving-policy commands and forged flags or paths are rejected
before Forge starts. There is no separate serving executable path or runtime
mutation of the command allowlist.

## Failed promotion and rollback

If receipt persistence or the final voice re-read fails after `variants
promote`, Studio deletes any partial receipt and calls `variants rollback
--role prose.private.JOB` to restore the previous private catalog pointer. A
rollback receipt must name a different existing variant for the same role; an
error, unreadable reply, empty current variant or the failed variant itself
fails closed with no usable voice receipt.

Forge refuses rollback when the role had no previous variant (a first-ever
promotion). Studio cannot invent one. In that case no voice receipt is stored
and the error tells the operator to quarantine the private role and remove the
failed catalog entry explicitly. Draft bindings keep their existing text and
prior binding until a new receipt is complete.

## Using, detaching, rolling back and revocation

- `PUT /drafts/{piece}/voice` attaches an exact job + receipt only after the
  receipt, artifact, plan, materialized recipe, active rights and private route
  all verify again. It never edits draft text.
- `DELETE /drafts/{piece}/voice` detaches. A revoked or invalid prior voice is
  not retained as restorable; the previous binding is kept only while it still
  verifies.
- `POST /drafts/{piece}/voice/rollback` restores the prior job only when its
  exact prior receipt, active snapshot, artifact and route still verify. It
  refuses revoked, corrupted or mismatched prior voices with 409.
- Withdrawing a sample revokes its snapshots. Receipts from that lineage stop
  verifying immediately, so attach, read, verify and rollback all fail closed
  until the operator re-reviews and explicitly promotes a new authorized voice.

## Operational checks and limits

- Focused regression command from `scenarios/prose-studio/api`:
  `go test -count=1 ./internal/models -run 'TestPrivate|TestCanary|TestPromote|TestMultiCase|TestGuarded|TestDetach|TestForgeArgvServing|TestForgeCommandServing'`
- Materialized recipes are written under the private Forge work tree at
  `work/prose-studio/JOB/serving/recipe`.
- Studio cannot create the derived Ollama model or edit AI Gateway routing; if
  the route or proof is missing, promotion stays unavailable with a 409 reason.
- Forge's `variants rollback` restores a prior variant and refuses to invent one
  when the role had no previous variant. The operator must quarantine a
  first-ever role and remove the failed catalog entry explicitly; no global
  policy backup is modified by Studio.
