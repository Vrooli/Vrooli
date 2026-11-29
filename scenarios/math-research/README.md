# Math Research

Math Research registers a source and its Lean statement, records bounded attempts, and independently checks proof terms. A verified receipt binds the target, proof, Lean release, Mathlib commit, verifier source, and axioms. The first research result is [Written on the Wall II Conjecture 268](examples/wowii-268/statement.md).

## Local setup

Use Linux with Bubblewrap and working unprivileged user namespaces. Vrooli documents the [Bubblewrap host safeguard](../../docs/configuration/host/safeguards.md#native-bubblewrap-namespaces).

```bash
vrooli resource install mathlib
resource-mathlib profile inspect --json
vrooli scenario start math-research
```

The Mathlib resource provisions the pinned toolchain and cache. The verifier uses a fresh filesystem and network namespace for each check. It gives Lean read-only access to the pinned imports and verifier inputs and clears inherited environment variables.

## Verify or replay

From the scenario directory:

```bash
math-research problem register wowii-268 \
  --source-url 'https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/' \
  --statement examples/wowii-268/statement.md \
  --target examples/wowii-268/Target.lean --json

math-research proof check wowii-268 --proof examples/wowii-268/Proof.lean --json
math-research proof replay wowii-268 RECEIPT_ID --json
```

Registration pins the original target bytes under the problem ID. The target supplies its imports, definitions, and `MathResearchTarget.Goal`. The prover supplies a single Lean term, typically a `by` block. The checker elaborates the term against the pinned goal, replays the candidate module in Lean's kernel, and audits the replayed theorem in a fresh process. It accepts `propext`, `Classical.choice`, and `Quot.sound`. Review the correspondence between the Lean goal and the source statement before reporting a result.

## Ownership

| Component | Responsibility |
| --- | --- |
| Mathlib and elan | Install the pinned Lean and Lake release and maintain a reusable Mathlib cache. |
| Math Research | Store source statements, exact targets, attempts, and replayable proof receipts. Serve the CLI and Connect operations. |
| Program Runtime | Run `math-research.prove` with a declared budget and a stable attempt ID. |
| Agent Manager and Workspace Sandbox | Run the scenario's prover in a protected draft workspace and return a proof term or a checkpoint. |
| Lean and leanchecker | Elaborate a proof and replay kernel declarations independently of the prover's workspace. |

Use the same attempt ID to retrieve an existing result. Continue a saved checkpoint with a new ID:

```bash
program-runtime library run math-research.prove \
  --input problem_id=wowii-268 --input attempt_id=first --json

program-runtime library run math-research.prove \
  --input problem_id=wowii-268 --input attempt_id=second --input resume_from=first --json
```

A delegated attempt uses Agent Manager's configured runner and admission policy. Inspect the declaration with `agent-manager declarations plan --scenario math-research`. A verified local owner can activate it with `agent-manager declarations reconcile-scenario --scenario math-research --local-owner`. If Program Runtime started before Math Research's CLI manifest was available, its binding registry needs a normal restart to discover the two new attempt commands. The [proof-research skill](skills/math-research-proof-research/SKILL.md) covers source checks, decomposition, and handoff.

If the bounded wait returns a pending execution ID, use it to inspect the existing Agent Manager run. Collection follows the original Program Runtime session's authority. A finished checkpoint can seed a new attempt from another session.

The checker is for locally reviewed targets and proof terms. Public submissions require a separate publication decision and review.

## Test the live checker

```bash
cd api
MATH_RESEARCH_TEST_RESOURCE=resource-mathlib go test -count=1 -v ./internal/verify
```

This runs the isolated verifier with the installed Mathlib profile. It checks the full conjecture, a known proof, and negative cases that plant an unfinished term, a proof of a weaker proposition, and an extra axiom.

For Test Genie, run `vrooli scenario test math-research unit business --wait` for the headless scenario's unit and business checks. The full fleet preset also selects browser phases whose UI requirement cannot be met here. The live checker command above exercises the Linux sandbox and pinned resource directly.
