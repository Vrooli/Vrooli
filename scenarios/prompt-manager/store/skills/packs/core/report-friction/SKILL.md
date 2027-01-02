---
name: "report-friction"
description: "Universal writer skill for filing a friction observation — system-level capture-leak in tooling, runs, storage, or recurring workarounds. Writes a friction-inbox/<scope>/<slug> entry on the meta-optimization team for the friction-curator to drain and route to the appropriate scoped friction topic."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["skill","observability","friction-report","writer-skill"]
  writes_to: ["friction-inbox/*"]
  icon: "alert-triangle"
  status: "active"
  revision: 6
  createdAt: "2026-05-03T00:00:00Z"
  updatedAt: "2026-12-13T15:50:00Z"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager", "prompt-manager team"]
  origin:
    kind: "authored"
---
## Tools focus: Report Friction

Universal writer skill any agent on any team may invoke when they observe friction — something that was missing, broken, confusing, slow, undocumented, or harder than it should have been. The skill writes a structured entry to `team:meta-optimization`'s `topic:friction-inbox/<scope>/<slug>` topic; the `literal:meta-optimization/friction-curator` member drains the inbox, classifies the scope, and routes to the appropriate scoped friction topic owned by an existing meta-optimization sub-member.

This skill is **destination-coupled by design** — writer skills always are. The portability rule (`prose_topic_leak`) applies to classifier skills, not to writers. Friction reporting is a one-way producer pattern.

Use this skill when explicitly routing recurring process friction to meta-optimization.

Required reading:
- `docs/meta-optimization/taxonomies/friction-report/README.md` — scopes, severities, schemas, evidence rules, honesty flags. Read this before invoking; the taxonomy is the source of truth for valid input shape.

---

### **1. When to use this skill**

Use `report-friction` when you observe **structural friction** — a gap between what the system promised and what it delivered when you tried to use it:

- **Tool/CLI gap or confusion.** An existing command's behavior or flags were confusing, its output was non-actionable, or it returned a misleading shape. Scope: `toolchain`.
- **Run-loop or coordination friction.** A heartbeat stalled, a run looped on the same step, a coordination handoff went sideways, an extra heartbeat was needed where one should have sufficed. Scope: `run-execution`.
- **Storage-map or role-boundary confusion.** You weren't sure where to write a piece of information, or you wrote it and the wrong owner picked it up, or a role boundary between teams/members was ambiguous. Scope: `prompt-team-agent-storage`.
- **A workaround you keep applying.** You've used the same workaround across multiple heartbeats or runs because the underlying gap hasn't been fixed. Scope: `recurring-workaround`. Severity: `recurring`.
- **You're not sure where it fits but something is structurally wrong.** Use the `unknown` scope — the curator reclassifies during triage.

---

### **When NOT to use this skill**

Friction is *system-level capture-leak*. These adjacent signals look similar but route differently:

- **Broken code or scenario behavior** — code defects, regressions, prompt confusion, data-shape mismatches, unexpected errors. Capture the affected behavior and available evidence with `vrooli-memory remember`.
- **Disagreement with a decision, plan, or contract.** Raise a decision in the appropriate context (e.g., `decision-rejection-proposed` for stale decisions, `framework-update` for contract-level disputes). Disagreement is structural input, not observation.
- **A capability the system should have but doesn't.** Record the observed gap with `vrooli-memory remember`. The owning member may raise a `capability-work` decision after assessing the evidence. Capability gaps are commitments to build, not observations.
- **A fix you can apply right now in five minutes.** Just apply it. Filing friction for things you can fix yourself is overhead. The whole point is signal that the *system* should change.
- **Post-hoc deep analysis of a long conversation.** Use [`conversation-friction-analysis`](../conversation-friction-analysis/SKILL.md). That skill is for analytic decomposition with timeline, attribution, and scoring; `report-friction` is for in-flight observation.
- **One-off friction you ran into once.** Mention it in your handoff next time; do not file it in the inbox.

If the system-level friction is clear but its scope is not, file with `unknown` so the curator can reclassify it. If you cannot tell whether the signal is structural friction or a one-off/fixable issue, use a handoff instead of creating a friction report. Respect the per-heartbeat cap (§ 4 below).

---

### **2. Choose and describe the observation**

Read the friction taxonomy before filing. It owns the report schema, allowed
values, and evidence rules. Choose scope and severity from observed evidence;
use `unknown` when the scope is unclear. State the promised and observed
outcomes plainly, and include the context that lets the curator verify them.

The CLI validates report shape and mechanical constraints. It cannot verify
whether the declared reporter, recurrence, blocking state, or explanation is
true. Keep those claims honest. The curator may reclassify scope or severity.

---

### **3. Procedure**

1. **Choose the report content.** Use the taxonomy to decide whether the observation belongs in this inbox and to select scope and severity. The CLI rejects invalid report shape and unsupported values.

2. **Choose a short slug** that identifies the friction. The CLI checks kebab-case syntax and length. Examples: `cli-rejects-valid-uuid-input`, `heartbeat-loops-on-empty-handoff`, `decision-vs-knowledge-routing-unclear`.

3. **Prepare one UTF-8 JSON report file** that follows the complete report schema
   in the taxonomy. Include the attempt, observed outcome, and why it is friction.
   Use the most specific available context anchors. Do not include secrets. The
   declared reporter fields do not authenticate the writer or grant permission;
   runtime attribution is recorded separately.

4. **Invoke the qualified CLI.** Check the build identity if using a recently
   changed checkout; an installed wrapper can still run an older build.

   ```bash
   prompt-manager team friction-capture meta-optimization --report-file=/absolute/path/report.json
   ```

   The report-file route preserves the complete report. The CLI help owns its
   flags and the mutually exclusive legacy typed route.

5. **Confirm and retain the receipt.** Include the returned entry ID and
   `friction-inbox/<scope>/<slug>` in your handoff. The receiver intake command is:

   ```bash
   prompt-manager team knowledge-list meta-optimization --topic-prefix=friction-inbox/ --last=100
   ```

   Prefix discovery is distinct from curator execution; a disabled curator has
   not processed the report. Never file fictional actionable observations in the
   live inbox. Synthetic verification belongs only in the isolated fixture in
   `scenarios/prompt-manager/api/TESTING_GUIDE.md`.

---

### **4. Output expectations and caps**

The writer creates one knowledge entry on the meta-optimization team at
`topic:friction-inbox/<scope>/<slug>`. The CLI validates the report structure
and serializes the front matter. You are responsible for providing enough body
context for the curator to classify and route; the curator may still reclassify
or hand off an unclear report.

**Per-heartbeat cap (honor-system):** at most **3** friction-inbox entries per heartbeat per agent. If you observe more than 3 distinct friction signals, group related signals into a single `recurring-workaround`-scope entry that lists all the symptoms, rather than filing each separately. This keeps the inbox actionable and respects the curator's `dailyInboxDrainCap`.

You **must not**:

- Modify the friction entry after writing — let the curator handle reclassification, severity changes, and follow-ups via `route-to-another-topic` mirroring or by writing to the destination scoped topic on your behalf.
- Write multiple friction-inbox entries for one root cause — if three symptoms trace to one structural gap, file one entry.
- Skip the honesty flags — `repeats-existing-friction-topic` and `speculative-cause` are not embarrassing; they're load-bearing for the curator's triage and merge logic.
- Use this skill as a fix-it backlog — friction-curator routes; the destination scoped-topic owner (toolchain-validator, run-introspector, team-agent-optimizer, debt-curator) decides whether the friction becomes a backlog item or a `capability-work`.

---

### **5. Boundaries**

This skill writes; it does not read, classify, route, or resolve. The friction-curator drains and routes. The destination scoped-topic owner synthesizes patterns and proposes fixes via their existing work types. Each role has its own lane; this skill exists so producers don't need to know any of that — they just file what they observed.

Friction-curator is a **router, not an analyst**. Synthesis stays with debt-curator (who reads scoped friction topics for recurring patterns). Deep root-cause analysis stays with `conversation-friction-analysis` (post-hoc, not in-flight). The curator owns no work types; capability-works and other decisions are still raised by the destination scoped-topic owners after they drain the routed entries.

Capture defects in this skill with `vrooli-memory remember`, including the instruction and what happened when you followed it.

---

### **6. Troubleshooting & Edge Cases**

| Symptom | Move |
|---|---|
| The CLI reports an invalid report or field | Correct the report file using the taxonomy, then rerun the same command. |
| The CLI reports that the stable topic has different content | Read the existing topic and reconcile it. Do not choose a new slug to bypass the conflict. |
| The write outcome is uncertain | Read the same topic before retrying. Reuse the same file and slug; the writer route supports bounded serial retry, not concurrent exactly-once storage. |
| The reconciliation read is unavailable | Stop and retain an unresolved outcome. Do not repeat the write until the read succeeds. |
| A case may be older than the bounded reconciliation window | Stop and request owner reconciliation; the current reader scans at most 500 Source Ledger entries. |

---

### **7. Cross-references**

- `docs/meta-optimization/taxonomies/friction-report/README.md` — taxonomy (required reading).
- `docs/meta-optimization/README.md` — meta-optimization team's friction canon overview and cross-team flow diagram.
- `scenarios/vrooli-memory/README.md` — capture and recall defects and capability gaps.
- `scenarios/prompt-manager/store/skills/packs/core/conversation-friction-analysis/SKILL.md` — deeper post-hoc analysis skill; complementary, not a replacement for in-flight `report-friction`.
- `scenarios/prompt-manager/docs/internal/INTAKE_PIPELINE.md` — the inbox-router-drain pattern; friction-inbox uses deterministic-prefix routing (no separate classifier).
- `scenarios/prompt-manager/docs/internal/TOPICS_SCHEMA.md` § Universal-source intakes — the `source_team: "*"` semantics that make `friction-inbox/*` reachable from every team.
