# Private voice promotion safety and Forge command guard

This operation covers the boundary between a qualified local adapter and one
private draft voice. Promotion is human-authorized, private-only and
fail-closed. It never installs weights, edits an owner policy, restarts a
runtime, routes traffic or invokes an unreviewed Forge command.

## Consent and owner authority

`POST /api/v1/models/jobs/{id}/promote` requires all of:

- an eligible frozen comparison where every required reading passed and facts
  were confirmed;
- the exact confirmation string `I reviewed this voice and authorize private use`;
- active snapshot rights, a matching plan/manifest digest and a current gate;
- a verified single local Ollama route with no hosted fallback; and
- the operator enabling private serving with `PROSE_STUDIO_SERVING=on`.

A missing, altered or whitespace-padded confirmation returns 409 before any
Forge catalog or adapter command runs. There is no automatic promotion and no
environment switch that authorizes promotion for the caller. Legacy global
policy controls (`PROSE_STUDIO_SERVING_POLICY`,
`PROSE_STUDIO_SERVING_TARGET`, `PROSE_STUDIO_SERVING_RESOURCE_POLICY`) are
ignored and must not be set for promotion.

## Reviewed Forge command guard

The canonical `forgeArgv` in `api/internal/models/models.go` dispatches the
`variants` and `adapters` groups to a narrow typed validator. It allows only:

| Group and action | Required flags | Optional flags |
| --- | --- | --- |
| `adapters check` | `--id`, `--target` (`ollama` only) | `--json`, `--root` |
| `adapters materialize` | `--id`, `--target` (`ollama` only), `--base-model`, `--out` | `--model-id`, `--json`, `--root` |
| `variants promote` | `--job`, `--role` | `--id`, `--json`, `--root` |
| `variants rollback` | `--role`, `--reason` | `--json`, `--root` |

The validator rejects unknown actions and any `serve-plan`, `serve-verify`,
`serve-apply` or `serve-rollback` command. It also rejects unknown or duplicate
flags, missing required flags, positional arguments, non-Ollama targets,
relative paths, control characters, non-UTF-8 text, values beginning with a
dash and oversized values. Comments or reason text are passed as single argv
values to the fixed executable `resource-model-forge`; no shell is used and
there is no alternate serving runner or runtime mutation of the Forge allowlist.

These rules keep private promotion from modifying `resources/ollama/model-policy.json`
or an AI Gateway role catalog. Forge's own `serve-plan` would also refuse an
adapter projection: a promoted LoRA/DoRA/LoHa/IA3 adapter must be materialized
as a derived model by the serving owner, not projected as a model policy.

## Promotion order and rollback

The operation verifies the live route, held-out canary, rights, dataset digest
and gate first. It then runs `adapters check` and `adapters materialize` before
`variants promote`, so adapter or recipe failures cannot leave a partially
promoted catalog entry. After `variants promote`, Studio records and re-reads
the private voice receipt.

If receipt persistence or the final re-read fails, Studio calls `variants
rollback --role prose.private.JOB`. The rollback must return a different,
existing variant for the same role. Any Forge error, unreadable response, empty
current variant, mismatched role or unchanged failed variant fails closed: no
usable voice receipt remains, and attach refuses the job.

Forge cannot roll back a first-ever role because it has no previous variant.
When that happens Studio stores no voice receipt and reports that the operator
must quarantine the private role and remove the failed catalog entry manually.
Studio does not edit a global policy backup for this case.

## Verify without touching a real host

From `scenarios/prose-studio/api`:

```sh
go test -count=1 ./internal/models -run 'TestForgeArgvServing|TestForgeCommandServing|TestPromote|TestPrivatePromotionHasNoHiddenGlobalPolicySideEffects|TestPromotionConsent'
```

The tests are hermetic: they use a temporary Forge root, a fake Forge runner
and an isolated local gateway fixture. They cover forged argv, missing or
altered consent, pre-promotion adapter failures, persistence-triggered catalog
rollback, empty/unusable rollback replies and first-ever role refusal. No real
model invocation, GPU, dataset transfer, install or external action occurs.

If a failed promotion reports unconfirmed rollback, inspect the private role
with `resource-model-forge variants current --role prose.private.JOB --json`
and quarantine that role before retrying. Do not reuse the old confirmation.
