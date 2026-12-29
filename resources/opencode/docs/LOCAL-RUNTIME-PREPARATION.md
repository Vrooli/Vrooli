# Local runtime preparation contract

This contract governs the user-visible transaction for preparing a local coding model in OpenCode. `resource-opencode local-model select` now dispatches the Ollama or llama.cpp owner adapter through one selection command. The llama.cpp adapter and managed-resource source path are under qualification; it is not a valid SenseNova serving path until the runtime pin supports the architecture and the owner journey passes live admission.

## Request and ownership

The caller submits a semantic coding role, a requested managed runtime, and bounded runtime preferences (initially one slot and 4096 context tokens). OpenCode owns the active model projection and one user-facing selection command. The managed runtime resource owns artifact acquisition, process lifecycle, endpoint identity and readiness. Platform capacity owns reservation/admission and observed placement. AI Gateway owns application routing. Agent Manager owns run permissions and must call the same OpenCode selection contract without widening those permissions.

Runtime selection is an explicit policy decision. It cannot be inferred from installed tags, endpoint health, or licensing-review rank. Keep factual license evidence attached to model/artifact metadata; the present personal-local choice does not use review status as an eligibility score. Commercial and redistribution checks remain separate contexts.

## Transaction

1. **Resolve** the semantic role and requested runtime to a pinned model identity, artifact digest, runtime recipe revision, context, and expected endpoint. Reject unknown roles, runtime mismatch, missing digest, or non-loopback endpoint for local-only.2. **Reserve and admit** the measured peak RAM/VRAM and required disk bytes with the platform capacity and disk owners. The resource must not start, pull, or render before admission. Return an owner-scoped reservation/claim receipt whose `expires_at` is present and beyond the bounded operation deadline plus cleanup margin both before and after capacity confirmation. A duplicate active request fails closed at the reservation owner; it must not start a second acquisition or mutate selection.
3. **Start/acquire** through the managed resource owner using the claim. Downloads write to staged paths and publish atomically. Cancellation, disconnect, duplicate request, process exit, and restart must reconcile to a durable lease; never overwrite the currently selected model.
4. **Prove readiness** beyond an HTTP health check: the managed process incarnation, runtime build digest, artifact digest, served model identity, and observed device/placement must match the admitted receipt. A healthy endpoint serving the wrong model is failure.
5. **Exercise capability** with a bounded chat, streaming response, and structured multi-turn tool call through the actual OpenCode-compatible caller route. Verify the returned model/runtime identity, not only non-empty output.
6. **Commit selection atomically** only after all prior stages pass. Preserve the old selection on every earlier failure and if the selection write fails. The resulting receipt records old/new selection and immutable runtime/artifact lineage.
7. **Settle capacity**: transfer an admitted reservation into active model residency only after successful readiness; otherwise release it in detached cleanup. Cleanup failure remains visible in the failure receipt. Restart reconciliation must distinguish resident from abandoned claims.

## Receipt minimum

A successful receipt contains request id/idempotency key, role, runtime id and build digest, model identity, artifact revision and SHA-256, context/slot count, reservation and capacity claim ids, requested/admitted bytes, process incarnation, loopback endpoint, actual placement, readiness/capability evidence, previous and selected OpenCode model, stage timestamps, and cleanup/handoff result. Failure receipts keep the old selection and identify whether the reservation was released, remains leased, or needs reconciliation.

## Existing implementation evidence and gap

`resources/opencode/cli/internal/localmodel/prepare.go` implements the incumbent Ollama sequence: policy resolution, Ollama capacity reserve/confirm, managed start with the claim, disk-admitted ensure, doctor, tool probe, chat smoke, reservation handoff, then OpenCode config commit. Its tests exercise cancellation cleanup, reservation mismatch/release, admission denial before pull, and readiness/tool/chat failures before selection. OpenCode config uses atomic writes and refuses selection of an unprojected Ollama model.

The shared preparation transaction now has a llama.cpp branch which resolves a pinned model and expected endpoint from `resource-llama-cpp-server`, reserves, starts the managed resource, confirms its shared claim, validates exact owner-reported identity, exercises local OpenAI-compatible streaming and a structured multi-turn tool call, then atomically projects/selects the provider. Its tests include a healthy scripted transaction, stale reservation, stale confirmed lease, duplicate conflict, and wrong served model preserving selection. The typed identity checks runtime/model digests, process incarnation, exact endpoint, placement, slots and context. `resource-llama-cpp-server` source provides an artifact import command, runtime/readiness contract, capacity commands and managed-service manifest; all CLI packages compile and pass unit tests from the `resources` module. This is source evidence only: no model import, service start, capacity claim, or live inference was run.

## Selecting an already-installed model

`local-model select --model <id>` is the second mode of the same selection
command for a model the host already serves. It verifies the installed inventory
and the current local-inference rights decision, then projects and selects the
model with no reservation, daemon start, or acquisition. This exists because a
failed capacity admission used to make the single provisioning path unusable on
a busy host, and because switching between installed models is a config
projection, not a provisioning transaction. The `--role` path remains the only
owner of anything that must be admitted, started, acquired, or capability-probed.
A failed admission no longer strands its reservation: the release path validates
the existing owner claim against what is actually resident instead of the full
unadmitted reservation, so a retry can start clean.

## Preparing a model for one session

`local-model prepare --role <role>` runs the Ollama transaction up to and
including the capability checks and stops before step 6: it selects nothing. Its
receipt names the model and the session's `model_source`. Agent Manager calls it
before a run and before a follow-up of the role `code.default.local`, refuses to
start when the receipt names another model than the run, and never sends such a
run elsewhere. llama.cpp still goes through `select`.

## Local agent projection

When an admitted local model is selected, the same config write projects the
`local-compact` agent profile declared in
`packages/cli-core/harnesscontract/contract.json` and sets
`default_agent: local`. The profile carries a compact prompt and only the tools
a local runner needs. On a 20k window, OpenCode's default prompt plus the full
tool set consumed about 17k tokens before the first turn; the compact profile
takes that to roughly 3.8k. Without this, automatic compaction fired after a
single turn and a prompt that exceeded the runner window made Ollama discard the
head of the prompt silently. Selecting a hosted model removes the managed agent
and restores OpenCode's normal prompt.

The profile is contract data, not a hand-written prompt in the config writer.
A local model must first pass the tool probe suite and its evidence must be
current; otherwise the projection refuses to make it the default or expose it
in the picker. Run `resource-opencode harness conformance` to verify the
projected config contains no patch agents and no unmeasured local model.

The current resource runs a resource-owned CLI supervisor (`runtime serve`) rather than the installed llama.cpp b12224 tool. Its source-level CPU build contract pins the PR head and requires a clean staged checkout plus shared disk admission (8 GiB peak, held to the host disk floor); `resource-llama-cpp-server runtime build --source <staged-checkout> --json` adds host-capacity admission and writes an exact binary receipt. The `runtime serve` command consumes that active receipt and refuses to start without it. No source was staged, build ran, or service started in this work; SenseNova compatibility therefore remains unverified in a real binary. LM21 model IDs are aligned to `sensenova-loop-9b-q4_k_m`, and OpenCode uses the resource-resolved loopback endpoint with `/v1` for its provider URL. Agent Manager's OpenCode codec advertises `llama-cpp/` and validates exact projection, locality and absence of a persisted API key, but a role-resolved Agent Manager run still does not invoke preparation. The runtime adapter lacks live admission/restart proof and the full user journey remains open. Ollaya is not an appropriate shortcut: its managed resource is the decision-model owner, and its public catalog is not a coding-runtime selector.

There was also no supported managed path to ingest a local GGUF into Ollama: legacy PRD/docs described `content add`, but that CLI verb did not exist. The Ollama owner now exposes `resource-ollama models import-gguf --file <path> --name <repo:tag> --sha256 <digest> --json`. It takes the managed lifecycle lock, admits a bounded peak with the shared disk-capacity owner, sends the verified bytes to Ollama's content-addressed blob endpoint, creates a fresh tag, and checks both the tag manifest's model-layer SHA-256/size and the live inventory's manifest digest. It refuses overwrites, preserves the source, and never edits role policy or active OpenCode selection. On failure it removes only a tag whose manifest proves it references this exact artifact; an unreferenced content-addressed blob may remain. This is a source-level owner path; no import has been run because live scope and fresh capacity admission are absent.

The OpenCode provider writer now has `PrepareLocalLlamaCPPContext` / `SelectLocalLlamaCPPModel`, which can atomically register and select one custom OpenAI-compatible model after a runtime owner proves readiness; it rejects non-loopback endpoints and preserves permissions and sibling providers. Agent Manager's OpenCode codec advertises `llama-cpp/` as a dynamic model prefix and validates that the exact model is projected under that custom provider with a loopback base URL and no persisted API key. This makes a prepared model override usable without changing Agent Manager's permissions, but does not yet invoke preparation: a role-resolved Agent Manager run still lacks the `resource-llama-cpp` owner and a shared pre-run preparation hook.

## Fault fixture expectations

The fixture list in `cli/internal/localmodel/testdata/preparation-faults.json` fixes expected transaction behavior for the next owner implementation. It is contract coverage, not evidence that every case is already implemented or exercised.

The installed `internal/tools/llama-cpp/tool.json` is a pinned official b12224 CPU bundle and remains a build precedent only; that release lacks the SenseNova architecture. The current resource-owned serve path requires a successful build receipt from the pinned PR source instead of launching b12224. The managed resource source now supplies model-store, capacity, build, readiness and lifecycle integration, but those source contracts do not prove that a real compiled binary serves the candidate.
