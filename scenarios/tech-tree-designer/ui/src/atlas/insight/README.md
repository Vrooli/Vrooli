# Captures, decisions and contributor briefs

## Read the purpose of Atlas

Open **Guide** and choose **Why we are building Atlas**, or follow `?world=atlas#plan///knowledge/atlas-purpose` from the Atlas UI root. Read the operator’s goal and the Compass decision. Open the Web Studio source, then choose **Investigate** to see the checks for a new reader. Each of the seven questions has an alternative, an unknown and a condition for reconsidering it. The entry dates indicate when the summaries were curated. The observations describe the linked studies, including their limits. Neither a proposed connection nor a design decision authorizes execution.

The links open the local Web Studio work **Atlas living systems** on port 20420. On a different installation, locate the same work’s research page and use the chapter fragment from the link. The source records and checks remain available in Atlas without the preview service.

Fork the world before trying a different design. For example, edit **Shared understanding** in the fork and inspect **What changed**. The Compass decision now needs review because the scope behind it changed. New installations use `api/internal/atlas/direction.json` for this world. Restarting preserves edited worlds.

## Keep a thought and trace its history

**Capture a thought** from any view. Remove the suggested area to leave it unfiled. The original text is kept separately from interpretations. Import a UTF-8 document or conversation, paste an agent observation, or choose Voice and start dictation. Browser speech services may process audio remotely. Atlas stores the resulting text. When browser speech is unavailable, use keyboard dictation or paste a transcript.

**Understanding** shows the selected area or system. Choose **Add structure** on a thought, generate a draft if helpful and select related topics. Suggestions are local phrase matches, dependency lookups and editable prompts. Confirm them before relying on them. Earlier interpretations remain in **How it evolved**.

**Add evidence** with a source and optional expiry. A replacement keeps the earlier finding in history. **Decide** records the choice, rationale, trigger and optional review date. Record the actual result with **Add outcome**. Changes to the interpretation, evidence, outcome or linked context put a decision back in **What changed**. Expiry uses the UTC calendar and includes the last valid day. Read position is per world on this browser. Marking changes read leaves pending decisions visible.

Changes to a release, a prerequisite, its guard, a simulation or its reader checks can reopen decisions and make existing briefs read-only. For example, **Handoff Log** depends on **Turn Queue**, which depends on **Lease Broker**. Changing the Lease Broker guard affects all three. Editing **Bench Diagnostics** leaves that path intact even though it also uses Lease Broker. Open **What changed** to revisit the decision.

## Meaning of the map

| Measure | Reading |
| --- | --- |
| Knowledge gaps | Apps lacking current observations, outcomes and accepted mappings |
| Strategic importance | Highest assigned priority from 1 to 5 |
| Uncertainty | Open thoughts and decisions awaiting review |
| Contradictions | Thoughts with a current challenge |
| Research value | Sum of priorities on unsettled thoughts. Unscored thoughts are omitted. This ranks questions and carries no dollar estimate. |
| Staleness | Thoughts with expired evidence or decisions due for review |
| Formalization | Share of apps with an authored contract model that can run a normal request. This measures model coverage. Production behavior requires separate checks. |

Counts deduplicate a thought linked to several descendants. Unfiled thoughts remain visible at the root. An unassigned priority appears as unknown.

## Handoff and return

Choose **Investigate** on a thought or assign a path from Systems or Compare paths. Edit scope, limits and checks before claiming. Claim work for a person or agent and name a different reviewer. Revisions are checked against the world at save time. Claims represent declared ownership. Names and evidence are self-reported. A claim or review cannot authorize a build, outbound message or agent run.

For a comparison, Atlas retains the active shortlist and the inputs that priced each option. Restoring an archived competitor or its parent can change the winner. An affected work plan becomes read-only. Choose **Revisit decision** and compare the current shortlist before assigning work. Changes to default forecasts leave a comparison’s saved settings in place.

**Missing receipts → Save comparison + Investigate** stores a direct link from the question to the saved calculation. Even a different budget can change the best replacement order. Atlas replays the original comparison and checks the current shortlist before treating a decision or worksheet as current. A missing, unverifiable or outdated link sends the reader back to **Compare paths**. For older questions Atlas recognizes the comparison ID at the end of the generated reference. Decisions and briefs saved before that link was tracked require a fresh review.

A fork keeps **History** and accepted observations as read-only records from the original world. It cannot reuse an inherited claim or worksheet ticket. New entries record their order both within the step and across the plan. Older forked entries retain their step order and prerequisite order. The relative timing of independent tasks in those older entries cannot be recovered from a fork alone.

Use **Export brief** and inspect the preview. Only the open worksheet contains a return ticket. Exports exclude budget amounts, source references, prior tickets and private provider notes. They include hand-written scope, checks, identities and returned evidence. Remove sensitive text from those fields before sharing. The full world and its history remain visible to anyone with workspace access.

For an agent, return only the completed JSON `reply` object. In **Return evidence**, choose **Fill from reply** and check the results before saving. A failed check requires a correction. Releasing the claim or requesting changes invalidates the ticket. A successful review unlocks dependent tasks. Accepted investigation results appear on the original thought as inconclusive until their effect is assessed.

## Working with agents

An agent can read or add captures through the Atlas world CLI. Retrieve the chosen world and latest revision first.

```sh
tech-tree-designer world list --json
tech-tree-designer world load "$WORLD" --kind thought --json
tech-tree-designer world load "$WORLD" --kind evidence --query "$TOPIC" --json
```

For a new unfiled capture, write a JSON array such as the following to a local file. Give each record a fresh ID, retain the source text exactly and supply the actual observation time.

```json
[
  {
    "kind": "thought",
    "id": "example-seat-question",
    "data": {
      "id": "example-seat-question",
      "at": "2026-12-30T15:00:00Z",
      "source": "Agent",
      "body": "Can an expired lease cancel the next student’s session?",
      "by": "Lab planner",
      "reference": "lease-review.md"
    }
  }
]
```

```sh
tech-tree-designer world commit "$WORLD" --expected-revision "$REVISION" \
  --request-id "$REQUEST" --message "Capture a question" --from-file "$BATCH"
```

Reuse a request ID only for an exact retry. If the world has changed, reload and review before submitting new changes. The typed records in `records.ts` and event checks in `briefs.ts` define the UI interpretation of these documents. Workspace writes enforce revision consistency. Contributor identity, semantic checks and the structured review flow are local to this client. Use the worksheet for untrusted input and keep workspace write access limited to trusted operators.

## Verify the journeys

Run `pnpm exec vitest run src/atlas/insight` from the UI directory to exercise the component journeys, invalidation, stale tickets, failed checks and export boundaries.

With Atlas running and Python Playwright available, run these from the scenario directory. The first command reads the original starter at pointer, keyboard and touch widths. The second creates one durable fork of **Learning systems** revision 1. It checks capture, decision invalidation, a failed return, a stale ticket, correction, acceptance and persistence after reloading. Repeating the second command keeps a new fork each time. The script prints the fork URL. Set `CHROME` to choose a local Chromium executable.

```sh
python3 test/insight.py
python3 test/insight.py --exercise --width 390 --screenshots /tmp/atlas-handoff
```
