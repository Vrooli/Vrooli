# Problems — Prose Studio

Persistent register of known issues, tech debt, and deferred work
specific to **this** scenario. Future agents read this file to avoid
re-discovering the same constraint.

This file ships empty in newly generated scenarios. Append entries as
they appear.

## What belongs here

- **Known bugs** that are real but not yet worth fixing
- **Tech debt** — workarounds that need a real fix later
- **Deferred work** — features descoped from a phase, with the reason
- **Architecture drift** — code/docs/tests that no longer line up with
  the intended capability map or boundary model
- **Constraints discovered the hard way** that aren't visible from
  the code (e.g., "this resource needs warm-up before the first call;
  see commit X")

## What does NOT belong here

- **Generic template issues** — those go in
  [`../guides/troubleshooting.md`](../guides/troubleshooting.md)
- **Open feature requests** — track those in PRD operational targets
- **Code comments** — if the constraint is local to one file, a
  comment there is more discoverable
- **Test failures** — fix them, don't document them

## Entry template

Use this shape so entries are scannable. Append newest at the bottom.

```markdown
### YYYY-MM-DD — short title

**Symptom:** What goes wrong, observable from outside the system.

**Root cause:** What actually causes it (or "unknown" if not yet diagnosed).

**Workaround:** What to do today to keep moving.

**Real fix:** What needs to happen for this entry to be deleted.

**Owner:** Who should drive the fix (or "unassigned").

**Refs:** Code paths, related issues, prior commits.
```

## Entries

### 2026-12-03 — Prose access is waitlisted

**Symptom:** `write.human` resolves to its general hosted fallback
(OpenRouter) instead of Prose, because `vrooli/prose:api-key` is not
provisioned. The human-voice profile still generates, so this is degraded
rather than broken.

**Root cause:** Slashy is rolling Prose access out in batches and the operator
is still on the waitlist. No key can be provisioned yet.

**Workaround:** Keep the Prose-first candidate order; AI Gateway skips the
unconfigured Prose candidate and continues the walk. Run
`evals/run-human-voice-compare.sh` to record the fallback comparison and its
provider fields.

**Real fix:** Provision `vrooli/prose:api-key` through the credential authority,
restart AI Gateway if its process environment predates the value, then run the
live comparison and record whether Prose wins the short-form pairs. Do not
claim Prose is the measured default until that run exists.

**Owner:** operator (access) and Prose Studio maintainer (qualification).

**Refs:** `resources/prose`, ai-gateway `write.human`, `evals/human-voice.primary.json`.

## Architecture Drift

Use this section for deferred findings from `architecture-lenses`.
Do not create a standalone architecture-audit report unless the work is
a migration handoff with a planned retirement path back into
`ARCHITECTURE.md`, `SEAMS.md`, or this file.

| Area | Drift | Maturity Impact | Real Fix |
|---|---|---|---|
| _None yet._ |  |  |  |

## Cross-references

- [`PROGRESS.md`](PROGRESS.md) — lifecycle log (forward-looking)
- [`SEAMS.md`](SEAMS.md) — boundary registry (load-bearing for tests)
- [`TESTING.md`](TESTING.md) — test patterns
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — generic-template issues
