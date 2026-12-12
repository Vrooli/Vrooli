# Roles, Profiles, And Policies

AI Gateway separates concepts that are currently easy to blur:

- **Role**: what kind of model capability the caller needs.
- **Profile**: how AI Gateway should route across providers.
- **Policy**: the provider/resource-specific mapping and constraints
  that make a role executable.

## Current Inventory

The generated [capability catalog](capability-catalog.md) is the current
inventory of the profile vocabulary, gateway-owned roles, registered provider
resources, and every dispatchable role candidate. It is derived from
`config/profile-catalog.json`, `config/inference-role-catalog.json`, and
`api/internal/providers`, and `make verify-gateway-catalog` fails when the
committed page is stale.

This page remains the ownership and policy rationale. When the generated tables
and the prose below disagree about *inventory*, the generated tables win; when
they disagree about *why* a boundary exists, this page owns the explanation.
Verify the profile loop with the API vocabulary tests rather than copying the
generated rows back into prose.

## Ownership

| Layer | Owner | Examples | Source Of Truth |
|---|---|---|---|
| Provider model catalog | Resource | `llama3.2`, hosted provider slugs, context windows, embedding dimensions. | `resource-ollama`, `resource-openrouter`, `resource-orcarouter`, `resource-abliteration`, `resource-subq` policy/model commands. |
| Role mapping | Resource | `chat.default`, `summarize.default`, `embedding.default`. | Resource `model-policy.json` and resource policy CLI. |
| Routing profile | AI Gateway | `local-first`, `privacy-sensitive`, `cheap-first`. | AI Gateway routing policy. |
| Typed inference role | AI Gateway | `classify.fast`, `extract.structured`, `write.default`, schema subset, sampling stance, provider fallback order. | `config/inference-role-catalog.json`; candidates resolve through resource policy CLIs. |
| Decision role | AI Gateway | `decide.fast`, `decide.accurate` (`kind: "decision"`): decision-model candidate order and the choice-only `classify.fast` fallback. No sampling. `decide.candidates` holds every model under evaluation and is reachable only by pinning one (`pin_resource_role`). | `config/inference-role-catalog.json`; `ollaya` candidates resolve through `resource-ollaya policy resolve`, which also owns hosted credentials. See [decisions.md](decisions.md). |
| Caller request | Scenario caller | "summarize this", "extract JSON", "embed these chunks". | Gateway API/CLI contract. |

AI Gateway should display resource role policies and route through them,
but should not edit them as its primary storage path. Resource policy
changes belong in resource scenario work.

### Multimodal input

`GatewayRequest.attachments` adds input modalities to the existing request
kind; it does not create a parallel vision operation. The gateway requires
the selected resource role to declare every required input modality (for
example, text plus image) and rejects a mismatch with `capability_mismatch`
before invoking a provider. `RunRequest` additionally accepts ordered
`turns`; turns are request-scoped and the gateway stores no conversation
identifier or history. Route evidence retains only a hash, byte count, image
count, dimensions, and redaction flags.

## Baseline Roles

The generated [capability catalog](capability-catalog.md#roles) is the current
list of gateway-owned roles and their candidate order. The table below is the
planning baseline for logical resource roles, including roles the gateway does
not route to yet.

The gateway should understand these logical roles even when a specific
provider does not support every role yet:

| Role | Purpose | Ollama Status | OpenRouter Status | Notes |
|---|---|---|---|---|
| `chat.small` | Low-cost/simple chat. | existing | existing | Useful default for short interactions. |
| `chat.default` | General chat/generation. | existing | existing | Primary general-purpose role. |
| `chat.quality` | Higher-quality hosted reasoning/chat. | not expected locally initially | existing | May route remote-only/quality-first. OrcaRouter is an additional hosted candidate. |
| `summarize.default` | Summarization. | existing | existing | Common scenario utility. |
| `classify.routing` | Classification/routing decisions. | existing | existing | Should be cheap and reliable. |
| `extract.structured` | JSON/structured extraction. | should be added | existing | User explicitly wants this added for Ollama. |
| `locate.visual` | Visual grounding. | local-first | hosted fallback | Returns canonical bounds and caller-owned confidence. |
| `embedding.default` | General embeddings. | existing | investigate/add if supported | OpenRouter support must be verified in resource-openrouter first. |
| `rerank.llm_fallback` | LLM fallback reranking. | existing | existing | Not the same as a dedicated reranker. |
| `code.default` / `code.local` | Code assistance. | local/hosted split | existing hosted | Gateway may normalize caller intent later. OrcaRouter is an additional hosted candidate. |
| `agent.tools` | Tool-using agent model. | not local initially | existing | Likely hosted-only until local support exists. |

Status should be read from resource policies at runtime. This table is
a planning baseline, not an executable model catalog.

Typed inference is the narrower execution contract layered on top of those
provider roles. Its gateway-owned catalog selects `classify.fast`,
`extract.structured`, `judge.default`, `locate.visual`, `author.generator`,
`write.default`, and `write.diverse`, orders local and hosted candidates,
and records the resolved provider/model in every response. The catalog does not
edit resource policy or treat schema descriptions as caller instructions. The
current local structured-extraction candidate deliberately uses Ollama's
existing `chat.default` policy role until the resource exposes a dedicated
extraction role; the gateway still enforces the JSON Schema subset locally.

Browser callers use the `browser.locate`, `browser.decide`, `browser.plan`, and
`browser.extract` roles in the same catalog and provider walk. `browser.locate`
shares the attachment, coordinate-normalization, and confidence contract with
`locate.visual`; `browser.decide` is a typed decision role over the existing
`decide.fast` providers; plan and extraction requests supply their action-world
model or output schema and Gateway validates the returned value. These roles
do not mint consent or funding authority: source, signed session, privacy grant,
provider credentials, reserve, and settlement remain with their existing
owners. In particular, a role or local failure does not authorize a remote
fallback. Browser realism and detection claims require MB7's dated sampled
corpus; this catalog makes no undetectability promise.

The production `Decide` request currently has no verified Agent Manager/BAS
session-binding input. Therefore `browser.decide` fails closed with
`NO_ELIGIBLE_ROUTE` before provider dispatch until an existing owner supplies
that binding. Catalog presence is not route availability. Generic decision
roles such as `decide.fast` are unchanged. The current `Run` path checks the
shape of caller-supplied root/session correlators, but does not authenticate
them; do not treat that check as run or session authority.

Browser decision candidates are filtered against the caller-selected AI source
before their provider is resolved or invoked. The `ai-gateway` enum adapter
may proceed because its nested typed inference call receives the same source
context and applies the normal source policy. A browser decision whose only
candidates are excluded returns the same `NO_ELIGIBLE_ROUTE` error.

For `browser.*` requests, a source/profile walk that reaches no provider
dispatch returns `INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE`, with a stable
construct and caller guidance to select an available source or ask the account
owner to enable a route. The response states that Gateway dispatched no model
inference and did not change funding. A failure after provider dispatch stays
`UNAVAILABLE` (or an accounting recovery result); callers must not reinterpret
it as permission to retry through another funding source. Adapters should
preserve this same typed result alongside provider/model and usage fields when
they implement the shared inference contract.

## Sampling

Sampling is declared at two layers, and the split is the point: the gateway
catalog declares *intent* (what this role should do and whether a caller may
change it), and resource policy declares *capability* (whether the provider
behind the role will actually apply the control).

### Role-declared stance

Each gateway inference role may declare:

```json
"sampling": { "temperature": 0.0, "overridable": false }
```

`overridable` defaults to false. A role is deterministic unless its author
deliberately opened it, so adding a role never accidentally admits caller
sampling.

| Role | Stance | Why |
|---|---|---|
| `classify.fast` | `0.0`, closed | identical sources must classify identically |
| `extract.structured` | `0.0`, closed | same |
| `judge.default` | `0.0`, closed | a judge that drifts is not a judge |
| `locate.visual` | `0.0`, closed | bounds must be reproducible |
| `author.generator` | `0.2`, open | every generator is validated before storage, so variety costs a rejection rather than a bad artifact |
| `write.default` | `0.9`, open | prose wants variety; the experimental sweep needs per-call control |
| `write.diverse` | `1.0`, open | same, and the candidate-set lane pins temperature per call |

### Declared provider support

Resource roles declare, per parameter, how their provider treats an explicit
control:

| Value | Meaning |
|---|---|
| `honored` | the provider applies the value |
| `ignored` | the provider accepts the field and silently discards it |
| `rejected` | the provider fails the request when the field is present |
| `unknown` | not established; treated as `ignored` |

**These are declarations, never probes.** There are three real states and only
one is detectable at runtime: a rejection surfaces as an error, but a provider
that accepts a control and silently discards it is indistinguishable at the call
site from one that honours it. A probe would report success and be wrong. Two
live examples make this concrete rather than theoretical: Anthropic's newest
models reject sampling parameters with a 400, while Gemini 3.x accepts
`temperature` and documents that it ignores it.

Declare from first-party provider documentation. An aggregator's
`supported_parameters` metadata is not evidence — it is known to contradict
upstream vendors' own migration guidance.

### Precedence

Resolved once, per candidate, in `ResourceRepository.Run`:

| Caller | Role | Result |
|---|---|---|
| sets temperature | `overridable: true` | caller's value, but only on a candidate declaring `honored`; any other candidate is skipped and the walk continues |
| sets temperature | closed | `INVALID_REQUEST`, construct `sampling.temperature` |
| sends nothing | declares temperature | role's value, sent to every candidate except one declaring `rejected`, which **omits** it and still serves the request |
| sends nothing | declares nothing | nothing sent; the resource role's own policy default applies |

Rows 1 and 3 draw the line in different places, and the difference is the whole
design.

A caller-supplied control is a **promise**, so only `honored` keeps it.
`ignored` fails that promise exactly as thoroughly as `rejected` does — the only
difference is whether the failure is visible — so both refuse the candidate, and
an exhausted walk refuses by name rather than returning output that quietly
ignored the caller. That is the same rule the schema gate follows when it
declines to degrade a rejected schema into unconstrained generation.

A role-declared default is a **preference**, and the question there is not "will
this be honoured" but "will sending it break the call". Only `rejected` breaks
it. So `ignored` and `unknown` are still sent: harmless where the provider
discards the value, and correct where an undeclared provider turns out to honour
it. This is what treating `unknown` as best-effort means — try it, rather than
silently drop the role's stated intent. It also keeps a deterministic role
deterministic against a resource whose declaration has not shipped yet.

Row 2 is `INVALID_REQUEST` rather than `UNSUPPORTED_SAMPLING` because the two
failures need different fixes: a role that forbids overrides is a request defect
the caller can correct, while provider incapacity is not something any request
change would repair.

### What the response reports

`RunResponse.applied` and `ExecuteRouteResponse.applied` carry
`temperature_sent`, `temperature_support`, `max_output_tokens_effective`, and
`max_output_tokens_source`. There is deliberately **no single "applied
temperature" field**: for a provider that accepts and silently ignores the
control, such a field would have to lie in exactly the case the caller most
needs the truth. A caller comparing two candidate sets must treat differing
support states as differing conditions even when `temperature_sent` matches.

`max_output_tokens_source` distinguishes `request`, `role_policy`, and
`none_imposed`. The last is a real statement, not a gap: it means the gateway
sent no cap at all, and the provider's own default applies unobserved. The
gateway never guesses at a cap it did not impose.

The routing path additionally persists `sampling_temperature` and
`sampling_temperature_support` on route evidence. `sampling_temperature` is
nullable so an omitted control stays distinguishable from a deterministic `0`.

### `locate.visual` coordinate contract

The role returns this provider-neutral value shape:

```json
{
  "found": true,
  "bounds": [0.10, 0.20, 0.40, 0.80],
  "confidence": 0.73
}
```

`bounds` is always four finite floats in canonical `[0,1]` space, ordered as
`[left, top, right, bottom]` relative to the submitted image. `confidence` is
returned unchanged in `[0,1]`; the gateway does not apply a threshold because
the caller owns the consequence of accepting a weak grounding result.

Resources declare the model response convention in `policy resolve` output
through `coordinate_convention`. The gateway currently accepts
`normalized_1000` (coordinates relative to a 0-to-1000 square) and
`absolute_pixels` (pixels in the submitted image). Conversion is selected from
that declaration, never guessed from numeric range. The gateway requires
positive attachment dimensions and rejects unknown conventions or converted
bounds outside the image, so callers never need provider-specific coordinates.

## Recommended Gateway Profiles

The generated [capability catalog](capability-catalog.md#profiles) is the
current profile inventory, including display keys. The table below explains the
routing intent behind each profile.

| Profile | Provider Preference | Fallback | Hard Blocks |
|---|---|---|---|
| `local-only` | Ollama only. | none | hosted providers. |
| `local-first` | Ollama first. | OpenRouter only if constraints permit. | confidential and secret content stays local; no explicit remote-approval contract exists yet. |
| `remote-only` | OpenRouter only. | none | local providers. |
| `quality-first` | Highest quality viable role. | lower quality only if caller allows. | routes that violate privacy/cost. |
| `cheap-first` | Lowest cost viable role. | next cheapest viable route. | routes that violate role/capability needs. |
| `privacy-sensitive` | Local providers. | none. | confidential and secret content cannot route to hosted providers. |

Privacy classes are hard routing constraints across every profile: `confidential`
and `secret` requests are local-only. Remote-only, quality-first, and cheap-first
requests with either class are rejected before execution. Local-first and
privacy-sensitive requests may proceed only on local candidates; capacity
rejection fails closed. `privacy_provenance` records a non-sensitive source
identifier but does not grant remote consent. A future remote approval flow must
be explicit, user-visible, and represented in the shared Gateway contract before
callers can route confidential material remotely.

Profiles should be deterministic and previewable. If routes tie, the
route preview must say what tie-breaker was used.

### Capacity-Aware Local Eligibility

Before a local candidate is admitted, AI Gateway asks the platform capacity
broker (in-process through the shared capacity ledger, never direct GPU/RAM
probing) whether the declared footprint fits, when the request declares one.
The gateway only asks: it holds no capacity claim of its own, because it does
not load models. The footprint is an explicit request
metadata constraint (`metadata.required_vram_bytes`, also `local_vram_bytes` /
`required_bytes`); it is never inferred from model names. Requests without a
declared footprint are not capacity-gated.

The broker returns a stable verdict recorded on the route candidate and route
evidence:

| Verdict | Meaning | Effect on local candidate |
|---|---|---|
| `fit` | The footprint is already held by the serving resource's resident claim, or the broker would admit it from free capacity. | Eligible. |
| `unknown_capacity` | Broker unavailable/errored, or no footprint was declared. | With no declared footprint, capacity is not gated. With a declared footprint, the local candidate is rejected until admission is verified. |
| `reclaim_required` | Would fit only once idle claims step down, enforcement is on, and the request set `capacity_allow_reclaim`. | Eligible. Nothing is reclaimed at planning; reclaim happens when the resource loads the model. |
| `insufficient_capacity` | Broker would refuse the footprint: not enough free capacity, the pool is under pressure, or it could not be sensed. A request that does not set `capacity_allow_reclaim` takes free capacity only. | Rejected. |
| `advisory_reclaim_unavailable` | Would fit only by reclaiming, but enforcement is advisory, so no reclaim will happen. | Rejected (treated as unavailable to avoid OOM). |

Planning decides capacity once per local candidate and execution reuses the
answer; neither takes a claim. For a candidate the gateway:

1. Looks for the serving resource's resident claim. The resource is named by
   its command (`resource-ollama` is the resource `ollama`), which is also the
   owner of its claim in the ledger. A live VRAM claim at least as large as the
   footprint means the model is loaded and already counted in the host's
   observed VRAM, so the route is `fit` and the evidence carries that claim id
   as `capacity_claim_id`.
2. Otherwise asks the broker for a dry run (`Broker.Probe`). It plans and
   decides the footprint exactly as admission would, and records nothing,
   counts nothing in the usage record and reclaims nothing. A grant from free
   capacity is `fit` with an empty `capacity_claim_id`.

Asking for a model that is loaded as if it were new would count it twice: its
VRAM is in the observed use and a gateway claim would add the footprint again,
which refused routes the host could serve. When the resource loads an unloaded
model it admits and claims it itself, so a route that fit at planning can still
be refused then; that surfaces as a provider failure on the walk, not as a
gateway capacity claim. `capacity_allow_reclaim=true` therefore reclaims
nothing when the route is planned. It lets a footprint that needs idle claims
to step down count as eligible (`reclaim_required`, enforcement on), and the
step-down happens when the resource loads the model.

A declared footprint must pass planning for a local route to be selected, so
an unavailable or erroring broker is `unknown_capacity` and rejects the local
candidate.

Profile behavior when a local candidate is rejected for capacity:

- `local-only` fails closed (no remote fallback exists).
- `local-first` / `cheap-first` fall back only when the request's privacy class
  permits remote routing (public or internal).
- `privacy-sensitive` / confidential / secret requests fail closed — they never
  route remote merely because local capacity is constrained.

A rejected local candidate keeps the capacity verdict that rejected it, and a plan that falls back to another route records why the local one was passed over in its policy reasons, which route evidence persists. Capacity
verdicts feed analytics (the `route_events.capacity_rejections` measure) but
are policy filters only — never hidden route scoring.

## Resource Alignment Recommendations

1. Add Ollama `extract.structured` as a resource role if it can be backed by
   a local model that reliably emits JSON; until then the gateway catalog uses
   the existing `chat.default` role as its local extraction candidate.
2. Investigate OpenRouter embeddings in `resource-openrouter` before
   adding `embedding.default`; confirm endpoint support, response shape,
   dimensions, pricing, and policy command behavior.
3. Keep role names mostly shared across Ollama and OpenRouter. A role
   can be unsupported by a provider, but callers should not need
   provider-specific role names for common AI tasks.
4. Treat provider-specific roles as exceptions with clear names and
   documentation.
5. Add policy drift checks that compare resource README role tables to
   JSON/CLI policy output so stale docs are visible.

## Phase 3 Runtime Inventory

On the full server AI Gateway reads resource policy through the resource CLIs:

- `resource-ollama policy roles --json`
- `resource-orcarouter policy roles --json`
- `resource-abliteration policy roles --json`
- `resource-openrouter policy roles --json`

Packaged inference reads the credential-free projection of those same canonical
policies, generated by `make provider-catalog`; its HTTP adapters require neither
the repository nor resource CLIs. Provider keys remain in the credential authority.

The inventory API returns normalized provider, role, capabilities,
locality, status, and policy schema version. It intentionally omits
concrete model slugs, provider URLs, and credentials. The smoke API runs
the same bounded commands and classifies missing binaries, non-zero
exits, malformed JSON, timeouts, and empty role inventories.

Current resource alignment observed for this phase:

- Ollama has `embedding.default`; it does not yet expose a dedicated
  `extract.structured` resource role. Gateway typed inference therefore uses
  `chat.default` for its local extraction candidate and keeps the role name
  provider-neutral.
- OpenRouter has `extract.structured`; `embedding.default` is still a
  resource-policy investigation before gateway routing can use it.

## Caller Contract Examples

Good:

```json
{
  "operation": "extract",
  "role": "extract.structured",
  "profile": "local-first",
  "constraints": {
    "structuredOutput": true,
    "privacy": "normal"
  }
}
```

Bad:

```json
{
  "provider": "ollama",
  "baseUrl": "http://localhost:11434",
  "model": "llama3.2:3b"
}
```

The first request lets AI Gateway and resources evolve. The second
couples the scenario to a host, provider, and concrete model.

## Explicit-hosted research

`research.unrestricted` and its `.flash` and `.large` variants are
explicit-only roles served by `resource-abliteration`. They are never default or
fallback candidates. Selecting one is the caller's deliberate signal; the
provider credential and the operator's dependency declaration still gate the
call. `.flash` uses `abliterated-model-large-flash` (1M context, image input,
$1/$2 per 1M). `.large` uses `abliterated-model-large-v2` (1M context, text
only, $3/$5). `chat.uncensored` remains the local-only unrestricted role and is
unchanged.
