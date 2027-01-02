# Proposals and planned contracts

Open **Design proposals** in the Atlas menu. **New proposal** starts with a path. **Planned contracts** opens the existing scenario and protocol store. **Review providers** opens Connect, where you can propose a mapping without changing the plan. A link to a saved proposal includes its world and exact revision. The previous and next buttons move between revisions. A missing revision never falls back to the latest.

## Reviewing a change

Add paths one at a time. New files require expected absence. Existing files require the base digest and mode returned by ReadContent. Save a revision to retain both versions in the workspace. A subsequent edit creates a child revision. If another editor has moved the base, inspect the current text, refresh the base explicitly and review your changes again.

Select the files to review. Earlier dependencies must be selected too. Authored connections and decisions are one group. Atlas validates those changes together against the current world in a transaction it rolls back. A mixed dispatch repeats this check before its first repository effect. Atlas compiles the selected protocol overlay and checks text limits and JSON syntax. Check the actual effect, its rationale, the acceptance check and the remaining risks. **Review selection** pins the exact entries. A Plan Manager link takes the form `slug@full-content-hash`. Atlas stores the reference as supplied and does not treat it as approval.

| Change | Who can act | Observable result |
|---|---|---|
| Mapping or authored plan change | The local Atlas workspace through **Accept proposal** | One conditional world commit. Reopen Connect to inspect the recorded design. No observed dependency or provider behavior changes. |
| Markdown documentation | An independently verified installation owner explicitly confirming the selection, or an agent carrying exact operation authority | A conditional file installation with a retained original, installed digest and operation receipt. |
| Protocol source | The same owner plus authority for scoped generation | Source receipts and a separate generator receipt. The generator owns dependency closure, client output and descriptor refresh. |
| Skill, program, agent instructions, requirement or experience | The artifact's own publication workflow | Draft text and review only. Atlas refuses publication. |
| Mixed repository and authored changes | Publication authority for the whole selection | Repository effects go first. The world commit waits for all selected source and generator receipts. |

For program definitions use the canonical `scenarios/<scenario>/.vrooli/program-runtime/<name>.json` path. Atlas reads only the definition as text. It does not run code or register a new program. Skill drafts such as `scenarios/<scenario>/skills/<name>/SKILL.md` also stay outside live discovery.

A provider decision starts in Connect. Save the draft before requesting review. Atlas compares the proposed acceptance with the saved choice and its target, all displaced links and the current manifest and observation revision for every provider and successor. A changed observation blocks acceptance until the provider choice is refreshed and reviewed. Direct world edits cannot promote, demote or erase an accepted provider. Save a successor decision for retirement or replacement. A later loss of the inventory cannot block lookup of an already recorded commit.

Publication changes files in the configured Vrooli checkout. It cannot commit, push, deploy, run draft code, publish skills, approve mandates or buy services. This is a local workspace, without a qualified multi-user or hosted access boundary. The repository identity includes the local root. Restoring a revision elsewhere preserves read access but requires a new review there before publication.

The legacy planned-protocol endpoint carries only a mutable scenario slug. It checks compilation and refuses direct publication. Open **Planned contracts**, choose or create a scenario, save a source file, validate and create a proposal. During the review inspect the proposed `packages/proto/schemas` paths. Editing the planning store later does not update a saved proposal.

## Application and recovery

The signed-in owner confirms the exact reviewed selection. For agent requests, API Core must verify a current operation grant on `tech-tree-designer:proposal/<selectionDigest>` with the `tech-tree-designer:write` capability. The required operations are `proposal.publish` and, for protocols, `proposal.generate`. A wildcard alone is insufficient. Supply the grant ID as `grantRef`. The independent owner UI supplies `owner@<selectionDigest>` as the confirmation and verifies the signed-in owner separately. No request field grants authority. A Swarm development decision or plan link cannot substitute for a verified operation grant. Atlas neither creates nor launches Swarm work.

Atlas records intent before each owner operation. A response may show applied, partial, held, conflicted, recovering or cancelled. Inspect **Owner receipts** before taking another action.

- After a lost reply, **Reconcile receipts** only looks up the original operation. A confirmed effect stays applied. A pending or unknown outcome freezes dependent changes. If the owner cannot establish what happened, keep the pin and resolve the operation with its owner.
- A changed file, mode or world requires a new comparison. An unrelated file is outside the write set. Resolve an expired or revoked grant before requesting a new dispatch. A generator retry uses the existing source receipts.
- **Decline** closes the selection and preserves completed effects. To compensate, create and review a new proposal against the current base.
- Refresh observed evidence separately. A file receipt, compiled contract or accepted mapping cannot establish that an implementation fulfills a requirement.

## CLI and agent use

The UI and CLI use the same Connect service. To inspect a world, read a base, review a proposal and recover its exact text, use commands like the following. Supply the actual world, IDs and revisions from Atlas.

```sh
tech-tree-designer world list --json
tech-tree-designer proposal list learning --json
tech-tree-designer proposal read docs/handoff.md
tech-tree-designer proposal revise --from-file draft.json --json
tech-tree-designer proposal get seat-return --revision 1 --json
tech-tree-designer proposal read docs/handoff.md --id seat-return --revision 1
tech-tree-designer proposal select --from-file review.json --json
tech-tree-designer proposal apply --from-file action.json --json
```

The files contain strict protobuf JSON requests. For example, to propose a new file in revision 1 of the Learning systems world, when that path is absent, use this draft.

```json
{
  "id": "seat-return",
  "requestId": "seat-return-draft-1",
  "worldId": "learning",
  "worldRevision": 1,
  "title": "Keep keyboard control through a lost acknowledgement",
  "acceptance": "Verify that the old receipt retains control until a successor is confirmed.",
  "entries": [
    { "path": "docs/handoff.md", "text": "# Seat return\nKeep the prior receipt until the successor confirms.\n" }
  ]
}
```

Use `expectedRevision` when amending. Submit the complete scope. Omit an unchanged entry's text to reuse its parent bytes. Include `baseDigest` and `baseMode` for an existing file. `requires` names earlier paths. Each mutation needs a fresh request ID. Reuse an ID only for an exact retry.

A ReviewSelectionRequest includes `id`, `revision`, `requestId`, `manifestDigest`, `paths` and an optional `note`. An ApplySelectionRequest includes `id`, `revision`, `requestId`, `selectionDigest`, `action` and the applicable `grantRef`. Supported actions are `APPLICATION_ACTION_ACCEPT_MAPPING`, `APPLICATION_ACTION_DISPATCH`, `APPLICATION_ACTION_RECONCILE` and `APPLICATION_ACTION_CANCEL`. The canonical field definitions are in [review.proto](../../../../packages/proto/schemas/tech-tree-designer/v1/review/review.proto).

ReadContent returns at most 128 KiB per response. Continue with `--offset` set to the returned next offset and `--digest` set to the original digest. Proposal lists return 50 records at a time. Use `--cursor` to continue the original world directory. A proposal permits 200 entries, 2 MiB per text and 64 MiB combined proposed and base content. Existing pins remain retained under storage pressure. Back up the SQLite database consistently, including its journal. A restored database alone does not authorize replaying a prior dispatch.

## Evidence

The domain tests exercise a real SQLite world, interrupted acknowledgement recovery, immutable review, revision conflicts, mixed scopes, unsafe paths, expiring grants, owner receipts and scoped Proto generation in an isolated checkout. Fault-injection owners exercise failure boundaries. No remote publication, durable service-level guarantee, production grant issuance, generated-code compatibility or Swarm acceptance claim follows from these tests.
