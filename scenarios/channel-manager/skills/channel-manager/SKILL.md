---
name: "channel-manager"
description: "Plan social campaigns, prepare posts, review customer conversations, inspect attribution and operate platform identities and the approved action queue. Distinguish recorded evidence from external confirmation."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["channel", "identity", "warming", "queue", "manual-executor", "social-media", "accounts", "posts", "account-health"]
  status: "active"
  revision: 2
  createdAt: "2026-09-12T00:00:00Z"
  updatedAt: "2026-12-31T00:00:00Z"
  requires:
    scenarios: ["channel-manager"]
    commands: ["channel-manager channel"]
  origin:
    kind: "authored"
---

## Tools focus: Channel Manager

Start with the outcome the operator wants.

- **Prepare a launch** — inspect Today, Planner and Accounts in the campaign workspace. Follow the [first campaign guide](../../docs/START-HERE.md). Only exact owner approval reserves a manual handoff.
- **Review an interested customer** — use Inbox. Keep the original post and evidence together. A draft task gives no permission to contact anyone.
- **Inspect performance** — follow the [results contract](../../docs/reference/results.md). Match a checkout reference to its tagged visit. Report any missing evidence and keep unattributed orders separate.
- **Check an integration or payer** — use Settings. Verify the selected account with its owner. Never treat a balance or a healthy service as a grant.
- **Operate a managed account** — use Activity → Operator tools or the CLI below. Check [operator preflight](../../docs/operations/RUNBOOK.md#live-browser-execution-acceptance-operator-gated) before considering browser dispatch.

The [workspace API](../../docs/reference/api-endpoints.md) uses conditional saves. Preserve pending changes on conflict. A workspace edit cannot authorize a platform action. Avoid returning private workspace content in a diagnostic report.

Use `channel-manager channel <command>` for accounts and non-publication actions. Use `channel-manager release <command>` for publication. Check `release eligibility` with the exact identity, lane, action, format and route. Unknown or missing evidence keeps the route unavailable. After any interruption, use `release get` with the original release ID or admission key. Read [the recovery table](../../docs/operations/RUNBOOK.md#recover-a-release). Never repeat a send on the strength of a missing acknowledgement.

### Decision tree

```
I need to work an account
├─ Read what needs attention
│  ├─ identities, due actions, flags → channel-manager channel overview [S1]
│  └─ one identity's redacted history → channel-manager channel timeline <identity> [S1]
├─ Identity does not exist yet
│  └─ create with non-secret metadata and an environment reference → channel-manager channel create ... [S1]
├─ Change non-secret identity metadata or operator policy
│  └─ channel-manager channel edit ... [S1]
├─ Identity is finished
│  └─ retire without deleting audit history → channel-manager channel retire <identity> [S1]
├─ Advance a warming program
│  ├─ preconditions attested → channel-manager channel start <identity> --program <id> [S1]
│  └─ start refuses on preconditions → report the missing attestation; the CLI cannot record it [S0]
├─ Execute queued work
│  ├─ queue a manual platform action → channel-manager channel queue --identity <id> --kind <kind> [S1]
│  └─ record a completed manual action → channel-manager channel complete <action> [--evidence <ref>] [S1]
├─ Move a platform to browser execution (operator-gated)
│  ├─ no D-009 acceptance row → keep the work manual; do not assign or dispatch [S0]
│  ├─ accept the exposure → channel-manager channel assign-automation ... (operator decision) [S1]
│  └─ action is due and approved → channel-manager channel dispatch-browser <action-id> [S1]
├─ Record what happened
│  ├─ reach observation → channel-manager channel observe <identity> --value <n> [S1]
│  └─ post metric for a completed release → channel-manager channel metric <release> --sample-id <id> --metric <name> --value <n> [S1]
└─ Improve this scenario's instruments or skills
   └─ no improve skill is declared yet; read channel-manager docs/internal/PROBLEMS.md and file the gap [S0]
```

Prefer the `overview` read over assembling state from several identity reads; a
fresh agent that skips it re-derives due actions and flags inconsistently.

### What the readings mean

**A flag is a measurement, never a verdict.** A signal states a reach
observation against its baseline and carries the observations that raised it.
The only automatic effect is that the identity's queue is paused. Do not post
more, post less, or change niche in response, and never assert that an account
has been penalized. Platform penalties are unobservable.

**One queue per identity.** Warming, maintenance, and publishing share the same
cadence budget because platforms count actions per account. A release outranks
maintenance engagement; a deferred maintenance action stays queued with its
deferral recorded, and a miss is written to the observation log rather than
dropped. Do not open a second queue or raise a program's ceiling to fit more in.

**Eligibility fails closed.** The Content Desk seam returns a three-valued
result. `unknown` is not eligible; report it and name the missing identity or
attestation rather than releasing.

**Quarantine is terminal.** A failed warm is rebuilt, never resumed.
`quarantined → running` is an illegal transition.

**Attestations are recorded, not provisioned.** The scenario stores environment
references and cannot verify them. An unverifiable gate is still a gate.

**Secrets never cross the CLI.** `--credential-ref` is a credential-authority
reference, never a value. If a command asks you for a secret, stop: the fix is
an authority reference, not a literal.

### In-use settings

| Symptom | Move |
|---|---|
| The API is unreachable | Pass `--auto-start` or run `vrooli scenario start channel-manager` followed by `vrooli scenario wait channel-manager`. Never invoke the API binary directly. Journal which route fixed it. |
| A metric replay would double-count | Reuse the same `--sample-id`; a new id creates a second sample. Only the sample id is the retry guarantee. |
| A program asks for more actions than the platform allows | The platform descriptor clamps it at plan generation. Do not edit the program or descriptor to raise the ceiling; report it. |
| A flag paused an identity and you want to resume | Do not clear the flag. Report the measurement and its observations; an unresolved flag keeps the queue paused. |
| You want to move a platform to browser execution | The operator records a D-009 acceptance row per platform and action kind first. Until then, keep execution manual. |

### Troubleshooting & Edge Cases

| Situation | Response |
|---|---|
| `channel-manager` reports "API unreachable at ..." | Use the lifecycle start and wait commands above. |
| `start` refuses with an unsatisfied precondition | An environment attestation is missing. Record the environment reference first; do not bypass the gate. |
| An eligibility read returns `unknown` | Treat as not eligible. Do not release the draft; report the missing identity or attestation. |
| An identity is `quarantined` | Terminal. Rebuild a new identity; `quarantined → running` is illegal. |
| `dispatch-browser` is rejected | Keep the action on hold. Use `release recover-browser` for the original action ID. Never substitute a second workflow or manual send for an uncertain result. |
| A reading looks empty | Confirm the read succeeded and check its scope. No records can mean missing observations. |

### Promotion note

The `[S1]` leaves above are single commands whose `--help` already carries their
flags, so this skill names the decision and not the flag list. No
channel-manager program exists yet; the strongest promotion candidates are
`overview` and `metric`, but they stay leaves until a repeated join earns a
program.
