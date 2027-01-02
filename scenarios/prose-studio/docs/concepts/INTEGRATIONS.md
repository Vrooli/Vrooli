# Integrations — Prose Studio

## Locate a dependency

Use this inventory to locate the owner when a source, provider or handback is unavailable. Check [Settings](../guides/settings.md) before requesting access.

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | API, all persistence-backed domains | resolved by `api-core/storage` from the scenario id | API reports unhealthy if unreachable. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile targets | Scenario is started through lifecycle commands only. |
| ai-gateway | scenario | yes | `generation` | Typed inference `Run`; roles `write.default`, `write.diverse`, and the human-voice lane `write.human` | Generation refuses with a named error; every read path stays available. |
| Prose API (Slashy) | third-party model provider, reached only through ai-gateway | no | `generation` via `write.human` | `resources/prose` owns the OpenAI-compatible endpoint, model policy, and `vrooli/prose:api-key`; ai-gateway owns routing. Prose is the default for reader-facing English short-form prose, not long-form, non-English, tools, or extraction. | Missing key or no Prose access skips the Prose candidate; the `write.human` walk continues to its general hosted and local fallbacks. Prose Studio never reads the key or provider response directly. |
| Consumer declaration files | filesystem | no | `declarations` | `.vrooli/prose-studio/*.json` in a consuming scenario | A malformed file registers `invalid` with its parse error; the service still starts. |
| Job-board search links | third-party websites | no | `job-readiness` | Built-in LinkedIn, Indeed and Google Jobs URL templates; optional `PROSE_STUDIO_JOB_SOURCES` JSON config uses `{query}` templates. | Outbound links do not require API credentials; manually saved openings stay readable when providers are unavailable. |
| Remote OK public jobs feed | third-party API | no | `job-readiness` | Read-only JSON feed at `https://remoteok.com/api`; only the operator-entered query terms are sent as tags. Each listing links to its original post. | The provider has a 3-second bound and returns its own error; manual intake and the three link-out sources still work. |
| Employer job-board feeds | third-party API | no | `job-readiness` | `PROSE_STUDIO_ATS_BOARDS` adds public Ashby, Greenhouse, or Lever boards to the existing discovery sources. No credential is required. | Each wired provider returns its own error; other sources still return results. |

## Application document contract (v1)

`ProseStudioService.GenerateApplicationDocument` accepts only `cover_letter` and
`short_answer`. The caller supplies confirmed fact/listing source literals,
opaque confirmation receipt references, and an instruction. Prose Studio routes
inference through an explicitly local-only profile using `private_ephemeral`
generation. The response is draft-only JSON
with each sentence mapped to source IDs. Missing, unconfirmed, duplicate, or
unsupported source references and malformed/provider-failed output are refused
without persisting the prompt, sources, or generated text. Source references
establish traceability only; Career Desk remains responsible for truth checks,
review receipts, and deciding whether any sentence is supported. This contract
does not submit or send documents. Real inputs remain gated on J1-confirmed
facts and Career Desk's confirmed-source contract.

## Vrooli Resources

Prose Studio declares **no external Vrooli resource**, and that is a decision
rather than a scaffold default. Every record it owns — styles, profiles,
sessions, candidates, documents, declarations — is scenario-local and read
almost exclusively by this scenario. Nothing needs cross-scenario transactional
storage, a vector index, or a queue: candidate sets are small and bounded, the
convergence graph is append-only, and federated reachability is served by
registering with `search-hub` rather than by sharing a datastore.

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| SQLite (embedded) | in-use | All domain data is scenario-local, small, and append-only. | Never expected to change. |
| Postgres | not-applicable | No cross-scenario transactional need. | A second writer needs the same rows. |
| Qdrant / vector store | deferred | Semantic diversity is a P2 metric; the P0 tier is lexical and deterministic. | Embedding-based diversity is promoted from P2, *and* an embedding surface exists through ai-gateway. |
| Redis / queue | not-applicable | Generation is synchronous and bounded per request; long-form is section-at-a-time. | Batch document generation becomes a real workload. |
| Vault / secrets | not-applicable | This scenario holds no credential of any kind; all inference routes through ai-gateway, which owns provider credentials. | Never — holding a provider credential here would be an architectural error. |

## Scenario Dependencies

| Scenario | Status | Reason | Contract |
|---|---|---|---|
| ai-gateway | required | The only inference path. This scenario names no model, holds no credential, and calls no vendor directly, which is also what makes its metering Class A for free. | `InferenceService.Run` with `schema_json`; roles `write.default` (quality lane), `write.diverse` (candidate-set lane), and `write.human` (human-voice short-form lane, Prose first). **The roles named by a profile and request-level sampling control must exist before that profile's generation slice.** |
| Prose API (Slashy) | optional provider behind ai-gateway | Provides human-voice short-form prose for the `write.human` lane. It is not a second inference path: the key and policy belong to `resources/prose`, and routing belongs to ai-gateway. | `POST https://api.slashy.com/v1/chat/completions`, model `echo`, OpenAI-compatible text-only chat with `response_format`; 262,144-token context; no tools, images, audio, or `n > 1`. The `prose-studio/human-voice` profile declares `INTERNAL` sensitivity; profiles that omit `privacy_class` keep the scenario's `CONFIDENTIAL` default. | Prose is skipped when its key, access, or credit is unavailable; the role falls back to its general hosted and local prose candidates. Confidential remote content still requires AI Gateway's per-user consent grant; the default human-voice profile does not weaken that gate for other profiles. |
| content-desk | optional | Owns campaign drafts, revisions and review authority. Prose Studio checks the chosen revision before opening a private copy. | A writer can [return clean edits](../operations/DESK.md#return-edits-to-the-original-draft) to the unchanged draft. Publication remains with Content Desk. |
| search-hub | optional | Federated retrieval of styles and committed documents. | Provider registration; degradation is loss of federated reach, never loss of local function. |
| react-component-library | build-time | UI primitives are adopted rather than hand-rolled. | Component adoption; no runtime coupling. |
| scenario-dependency-analyzer | governance | Every third-party package is found and installed through it. No raw package manager, no hand-edited governance JSON. | `deps approved search`, `deps install`. |
| vrooli-events | automatic | Run correlation through the shared event bus. | `packages/api-core/eventbus`; no scenario-local analysis stack. |
| brand-manager | optional | A style record may carry a brand reference. That is the entire coupling; this scenario owns prose voice and never visual identity. | Reference resolution only. |
| program-runtime | consumer | A program should reach generation as a bounded typed operation returning a handle, so candidate sets never materialise into an agent's context. | Manifest-bound governed binding. |

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| None. | not-applicable | Model providers are reached exclusively through ai-gateway, which owns provider selection, credentials, locality, and metering. A direct provider call from this scenario would bypass the boundary ai-gateway's own conformance phase exists to enforce. | n/a |

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite | `PingContext` error | `/health` returns unhealthy dependency status. | health handler tests |
| ai-gateway unavailable | transport error or typed `INFERENCE_ERROR_CODE_UNAVAILABLE` | Generation refuses with a named error naming the role; styles, profiles, declarations, and every committed document stay readable. Never a partial candidate set presented as complete. | generation service tests with a stubbed gateway seam |
| ai-gateway schema rejection | `INFERENCE_ERROR_CODE_UNSUPPORTED_SCHEMA` | Surfaced verbatim with the offending construct named; the profile is reported infeasible rather than silently retried with a weaker schema. | generation service tests |
| Context window exceeded | gateway context refusal | Treated as **advisory about token counts, never recorded as a measured fact**. The static feasibility check should have refused the profile earlier; a refusal reaching here is a bug in that check, not a normal path. | feasibility tests, documents domain |
| Silent local truncation | none — this is the danger | Until ai-gateway sets a context ceiling on the local provider, prompt overflow truncates without erroring and the warning never reaches this scenario. Local-model measurements are therefore **not trustworthy** and must not be reported as acceptance evidence. | tracked as a gateway prerequisite, not maskable here |
| Declaration file malformed | parse error at scan | Registers `invalid` carrying the error; startup is never blocked; generation against it refuses by name. | declarations tests |
| Declaration key collision | two files claim one key | Both raise `declaration_key_collision` naming both paths. Never resolved last-writer-wins. | declarations tests |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
