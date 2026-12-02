# Model evaluation phase

The AI Gateway owns the Test Genie `model-eval` phase identity. Its provider
reads the Ollama model-policy roles, the separate AI Gateway inference task-role
catalog, every distinct consumer scenario observed in the Gateway route ledger,
the complete ledger's selected effective runtime model identities, and Search
Hub's registered suites, fixed-denominator snapshots, and current provider-owned
corpus-validation receipts bound to the exact suite and denominator IDs. It counts
only reviewed caller-audit cases with linked Agent Manager source, Gateway
route/request, consumer scenario, capacity, and independent label evidence.
Policy roles, task roles, consumers, and observed runtime models are separately
reported. Policy roles, task roles, and consumers are independent coverage denominators. The
phase reports suite IDs and role/consumer counts without returning query or
prompt contents.

The readiness provider does not run inference or mutate suites. Missing or
invalid snapshots or validation receipts, underfilled policy roles, gateway task
roles or consumers, and the live-inference admission state are returned as
explicit blocking evidence. Corpus validation reports stale expected documents
without deleting them; the fixed-denominator grader keeps them in the recall
denominator as misses. A ready evidence inventory still waits for the separate
operator-routed LM2 inference admission before a model-evaluation run can execute.

Use the Gateway CLI for an inspection against the running provider:

```bash
ai-gateway validation validate --scenario ai-gateway --phase model-eval --json
```

This request leaves execution disabled. The Test Genie phase descriptor
requests execution, which remains subject to readiness and LM2 owner admission.

## Readiness report contract

The `native_detail.readiness` object uses schema version `1.0.0`. Its JSON keys
are stable, and list fields are emitted as empty arrays when no rows exist. A
consumer that needs to interpret the report must check `schema_version` before
using fields. `ready` is false if any required fixed retrieval denominator or
current corpus-validation receipt is missing or invalid, the 35-suite floor is
not met, or any declared policy role, Gateway task role, or observed consumer
has fewer than 20 independently reviewed cases. The output preserves exact
missing and invalid suite IDs so a failure cannot look like an empty score.
An empty policy-role, Gateway task-role, or consumer inventory is reported in
`missing_coverage_inventories` and also blocks readiness.

`caller_shape_coverage` groups accepted caller cases by the tuple
`(policy_role, task_role, consumer)`. `shape_id` is `caller-shape-v1-` followed
by the full lowercase SHA-256 of the compact JSON object
`{"version":"model-eval-caller-shape/v1","policy_role":"…","task_role":"…","consumer":"…"}`;
each tuple value is trimmed before encoding. The shape omits query, prompt,
source-event, and selected-model data, so it remains stable when caller text or
the evaluated model changes. `accepted_cases` counts distinct case IDs.
`case_ids` contains those exact IDs in lexical order, and `case_set_sha256` is
the SHA-256 produced by Search Hub's shared `CaseIDsDigest` over that ordered
list. `ModelEvalCallerShapeID` creates the tuple identity and
`ValidateCallerShapeCoverage` checks shape IDs, duplicate identities, ordered
case IDs, counts, and digests before Gateway publishes the report. Candidate evaluators can bind a case assignment to one caller shape
without receiving prompt text or deriving identities from a live query. The
three underlying coverage dimensions remain independently reported and gated;
shape rows do not replace those denominators. Test Genie transports the full
`native_detail.readiness` value as provider evidence; consumers must retain the
case list and digest together with the schema version.

Execution rights are a separate fail-closed gate. The owner batch refuses
before dispatch if current rights are denied or unknown, if its rights owner is
unavailable, or if the selected route/model identity changes. A readiness
schema row never implies rights approval or authorizes inference.

When Test Genie requests execution for this phase, AI Gateway delegates to the
Agent Manager owner endpoint. Agent Manager reads the current answer for the
exact LM2 decision, freezes up to 20 authenticated operator user-message
identities, re-reads each message before its sequential Gateway call, and
returns metadata only. It rejects a reused approval, changed scope, remote
route, denied or unknown rights, missing privacy proof, stale capacity, or
insufficient disk/artifact headroom. The production prompt/output privacy
verifier is intentionally fail-closed until transport, provider, and logging
sinks have a complete deployed non-persistence proof. A refused execution is
retained as a Test Genie terminal receipt and does not count as a model result.
