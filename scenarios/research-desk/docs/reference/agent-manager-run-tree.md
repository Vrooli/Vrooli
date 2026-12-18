# Agent Manager run tree reads

Research Desk exposes two separate reads for a commission:

- `research-desk run-tree <commission-id>` reads the current all-time hierarchy.
- `research-desk supervision-hierarchy <commission-id>` reads the exact complete hierarchy, then each exact managed actor's Research Desk episodes and bounded Agent Manager effort in one operator-readable report. It shows the Agent Manager parent relation separately from the retained Research Desk role, episode/mode, cumulative dwell and effort coverage. Actor homes are not opened when root identity is missing, the tree is truncated, or an actor ID has ambiguous lineage. Missing actor ledgers and failed episode effort reads remain explicit unknown/partial rows.
- `research-desk run-tree-window <commission-id> --from <UTC> --to <UTC>` reads additive active effort over the half-open interval `[from,to)`. The CLI requires explicit UTC RFC 3339 timestamps; windows must be positive and no longer than 90 days.
- `research-desk supervision-episode-effort <commission-id> <episode-id>` reads the commission ledger used by native roots and legacy episodes.
- `research-desk supervision-episode-effort <commission-id> <episode-id> --actor-run-id <canonical-run-id>` selects one managed actor home, including the managed commission root. The selector is the exact canonical Agent Manager UUID; Research Desk validates the complete commission tree before reading the actor ledger. New managed episodes require this selector.
- `ActivityService.GetManagedChildResult` reads one exact managed child result when the child is a unique member of the commission's complete exact-root tree and its binding matches exactly one declaration on its direct parent.

```sh
research-desk supervision-episode-effort mission-42 legacy-episode-7
research-desk supervision-episode-effort mission-42 nested-episode-2 --actor-run-id 123e4567-e89b-12d3-a456-426614174000
```

Both reads use only the launch record's exact retained managed run ID or exact Web Console session/thread pair. Missing selectors, no matches and ambiguous native matches remain unresolved. The bounded response preserves Agent Manager's per-run coverage, freshness, unknown values, reasons and truncation. Missing effort stays absent; partial values remain marked partial. See [Agent Manager effort supervision](../../../agent-manager/docs/reference/effort-supervision.md) for source semantics.

The general interval read reports runtime effort without episode attribution. With no actor selector, the episode command reads one exact episode from the commission ledger. With `--actor-run-id`, it reads `<ResearchDir>/actors/<run-uuid>/supervision.jsonl`, including for a managed commission root. It then requires an exact retained actor and commission match and proves unique membership (or exact root identity) through the complete commission tree before requesting the bounded actor-effort window. Missing, nonmember, mismatched, ambiguous or truncated lineage remains unknown/unverified. A retained `subject_run_id` contributes direct-report effort only when the exact run is an immediate child in the acting supervisor's actor-root tree. Descendant effort is context and is not credited to the episode mode. Legacy episodes without an exact retained launch binding remain unknown. Agent Manager's `usage_mode_*` fields describe the model/provider usage profile, not Research Desk's `optimize`, `monitor`, `recover` or `calibrate` mode.

The child-result query takes `commission_id`, `child_run_id`, and `contract_id`. The `research-desk.child-result/v2` structured envelope carries the exact frozen contract revision SHA-256, workstream, a bounded set of named gate/target pairs, each known required-result dimension's output artifact reference/hash, output artifact references/hashes, and gate-receipt references/hashes. The Desk checks the envelope against the exact parent declaration bytes and their SHA-256. It reads the exact child run only after proving the tree root belongs to the commission and the child has unique membership under the declared direct parent. Version 1 path-like artifact references remain readable for retained results, but are never promoted to verified artifact evidence.

The structured value has this shape (all three evidence lists are explicit arrays, including when empty):

```json
{
  "schema": "research-desk.child-result/v2",
  "contract_revision_sha256": "<64 lowercase hex characters>",
  "workstream": "stream-id",
  "partition": [{"check_id": "gate-id", "target": "target-name"}],
  "dimension_artifacts": [{"dimension_id": "dimension-id", "ref": "agent-manager-artifact:94089746-e6da-4974-bf3e-b9c46b1905cb", "sha256": "<64 lowercase hex characters>"}],
  "artifacts": [{"ref": "agent-manager-artifact:94089746-e6da-4974-bf3e-b9c46b1905cb", "sha256": "<64 lowercase hex characters>"}],
  "gate_receipts": [{"check_id": "gate-id", "target": "target-name", "ref": "<absolute Research Model topic/model/receipts/check-gate-id-target-name-stamp.json path>", "sha256": "<64 lowercase hex characters>"}]
}
```

For a managed child that must submit file evidence, first register each exact file while the child run is active:

```sh
agent-manager run artifact ./result.json --type validation --json
```

Copy the returned `artifact_id` into `agent-manager-artifact:<artifact_id>` and the returned `sha256` into both the matching `dimension_artifacts` entry and `artifacts`. Return the complete v2 object as the child's structured result. The producer derives run ownership from the verified active run identity; it accepts no caller-selected run ID. The producer limit and authorization contract are documented in [Agent Manager run artifacts](../../../agent-manager/docs/reference/run-artifacts.md). A successful upload proves storage and integrity metadata only; Research Desk separately verifies the exact child-run binding and byte digest.

For each managed workstream, the frozen parent contract also carries the exact report JSON Schema, its SHA-256, and a fixed `result-schemas/<topic>--<workstream>.schema.json` path in the commission packet. The manager must pass that file with the matching `--parent-contract-id` and `--result-schema-file` when creating the child, and include the exact path and report protocol in the child prompt. Research Desk checks Agent Manager's retained `Structured.SchemaDigest` against the frozen digest before parsing the value. A mismatch is invalid; absent digest or a legacy contract with no schema binding is unknown. The JSON Schema pins report version and assignment identity plus shape; the Desk parser remains the owner of exact dimension and gate/target semantics.

A Research Model dimension may explicitly select the `research-desk.landing` v1 owner with a topic, workstream and role. Contract freezing resolves that selector through the canonical `LANDING.json` and pins the role path, verifier path/digest and rule digest. Managed packet construction includes the exact verifier target and refuses a conflicting override; the child prompt names the canonical role file and requires registration of those same bytes. The query joins the Agent Manager integrity result for the exact child run to that canonical role file, requires the landing receipt to name the queried commission, and executes the pinned landing verifier. `dimension_evidence_verifications` reports evidence state separately from its `landing_result` (`passed` or `failed`). Aggregate conformance is verified only when every required dimension is bound and passes; a verified failure remains failed; unsupported or missing evidence remains unknown.

`report_valid=true` means only that the versioned envelope and assignment identity are well formed. For v2, each artifact ref is an Agent Manager artifact UUID scoped to the exact child run. The Agent Manager owner recomputes the stored payload digest (bounded to 64 MiB per artifact), checks that the artifact belongs to that run, and returns per-ref state, reason, observed digest, and size. Missing or unreadable artifacts and oversized payloads remain unknown; wrong-run bindings or digest contradictions are invalid. `artifact_evidence_state=verified` establishes exact-run byte integrity only. A pinned landing owner can establish its bound role rule; that result does not imply broader quality or research progress. Version 1 refs remain unverified.

Research Desk sends each gate ref to the Research Model owner in `model_checks.py`; it resolves only an absolute, non-symlink file in the topic's canonical `model/receipts/`, checks the submitted byte hash, the exact frozen revision/check/target/method, and the latest persisted canonical reading. `gate_receipt_verifications` returns state, reason, measured time and pass/fail per exact ref. `gate_evidence_state=verified` means the report's declared partition has complete valid receipt coverage; it does not mean the gate passed, the receipt is fresh relative to the child, or that any progress occurred. Research Model has no general max-age policy for these checks. Missing, superseded, changed-input or unsupported receipts remain unknown. Dimension conformance is independent of gate evidence and stays unknown without a frozen owner rule. No child assertion or result receipt is credited as research progress.

```sh
curl http://localhost:${API_PORT}/vrooli.research_desk.v1.activity.ActivityService/GetManagedChildResult \
  -H 'Content-Type: application/json' \
  -d '{"commission_id":"mission-42","child_run_id":"123e4567-e89b-12d3-a456-426614174000","contract_id":"research:topic:stream"}'
```

These routes are verified in source. The live Research Desk service still runs an older build and does not yet serve the windowed endpoints. No deployment or restart is implied by this source change.
