# Turn a brief into an ambitious research mission

Use this when the operator names a part of the project and an outcome, even “get it production ready.” This is preparation. Use the existing [commission flow](../SKILL.md#commission-a-window) when the operator authorizes execution.

## Discover the destination (R1, R3, R8)

Find the owning code and actual entry points, callers, contracts, operational evidence and prior research. Reuse the canonical topic when the outcome fits. Read its mission, model, decisions and current work before revising it. Preserve live ownership, history and prior intent, and append the new brief verbatim with its source. Resolve a vague target from context when possible and state consequential assumptions. Ask only when a material choice of direction or authority remains unresolved.

For an existing topic, name the workstreams, decisions and dated evidence that change the new mission. Compare retained claims with current checks and actual outputs. State what to advance, reopen, retire or leave with another owner and why. Treat a topic name match as a lead. Treat a missing or failed evidence route as unknown and continue through source and retained records.

Trace representative user journeys and failure paths across their full ownership boundary. In addition to explicit asks, propose several consequential improvements the operator omitted. For each, name the observed behavior, uncovered contract or evidence gap, the user consequence, and what would prove a material improvement. Rank by outcome leverage, risk and cost of learning. Use these as lenses for discovery, not as a fixed backlog:

- Behavior and correctness across state transitions, concurrency, retries, cancellation, recovery and existing data.
- Simplicity of ownership, sources of truth, standard abstractions and duplicate paths.
- Whole-journey latency and throughput, resource usage, freshness and work a user can continue while waiting.
- Operability through meaningful failure categories, actionable signals and recovery that has been exercised.
- Other domain-specific constraints that determine whether the outcome works in practice.

## Make the mission executable (R2, R4, R6)

Use the [mission contract](mission.md) and [research model](../../../docs/concepts/MODEL.md). Keep operator intent, outcome and boundaries in the mission. Give each selected dimension a baseline, target, evidence source and workstream with a showcase. Mark unmeasured baselines unknown and give the owner a first measurement. Set steep targets from baselines, relevant benchmarks or user needs. Treat percentage reductions as hypotheses. Prefer removing a patch's cause through a cleaner, idiomatic topology, migrating callers and retiring the old path. Measure net change across the whole boundary and guard behavior, usability and performance against regressions. Put shared decisions in data where that gives them a clear owner and makes them queryable and checkable.

Formalize the behaviors that determine success. For stateful flows, trace states, transitions, invariants and failure handling to executable checks at the actual entry points. Choose the lightest representation that can catch drift. Use stronger model checking or proofs where consequential path interactions warrant it and connect their assumptions to implementation evidence. Preserve the operator's safety constraints in every proving ground and handoff. Exercise representative cases and planted faults or missing evidence so the gates demonstrably reject false success. If a canary passes when it should fail, repair the gate and retest before relying on it.

Choose the workstream shape per the model. For a climb, freeze a meaningful baseline or reference and use a calibrated independent judge. For reach, make the target conditions executable. Use answer for decisions that need evidence and run for sustained outcomes. Borrow the mechanism from the niche-book-production topic where applicable, including independent judgment, measured cost and loop time, and exact-version evidence. Define how a run measures progress, compares the next candidate, retains the best verified result, and responds when signals go stale, pace stalls or a route fails. Keep evidence and next moves in the topic home so another owner can resume. Use the supported model checks and record the actual results. Mark any unexercised gate or unavailable evidence explicitly.

When the outcome depends on optimization, write down the variables, units, hard constraints, ranked preferences and comparison baseline. Prove feasibility and detect infeasibility using representative inputs and independent checks. Keep live evidence, uncertainty and unsupported cases visible. Size showcases to the promised outcome. A capability meant for everyday use needs repeated, realistic end-to-end demonstrations, including updates, awkward inputs and recovery. A design-quality goal needs blind comparison of complete journeys and states, including responsive and accessibility behavior. A poor existing result needs a concrete diagnosis, a materially stronger reference bar, and a fresh producer or holdout that can expose overfitting.

For every dimension limited by quality or by professional knowledge, audit the reference intelligence behind it. The dimension needs two things. First, acquired exemplars of the best real work in its lane, each with a local copy a critic can cite by page or timestamp. Second, a distilled corpus of the methods leading practitioners use, registered in `references.corpora`. If either is missing, thin, unacquired or stale, the first workstream acquires and distills it with `prompt-manager skill read reference-intelligence`. Someone other than the maker then freezes a tier from it. Download freely; rights are decided per use, never at download. Give reference refresh an owner and a next round; the trigger is the corpus stale signal. Prove that a fresh producer and an independent judge can apply the material to a held-out brief. Use quality, delivery cost and reuse evidence to choose the next improvement.

## Audit and hand off (R3, R5, R7)

Run the existing architect, challenger and ambition review from [review briefs](../templates/review-briefs.md). Ask the reviewers to account for every stated aim and inferred priority, challenge easy proxies, look for a larger simplifying move, and identify any finish line a weak implementation could pass. Revise and recheck with evidence when rejected. Report any review that could not run as pending.

Return the topic path, the audit result and one paste-ready goal in the operator's voice. Carry the snippet's stance and the operator's strongest applicable phrasing verbatim into the goal itself. Preserve exact URLs, named exemplars, quantities, real-world showcases, constraints and qualifications in the goal as well as the mission. For a brief that inherits another brief's standards, spell out what those standards mean at this target's actual entry points. Compare the resulting goal and mission with every source clause. Fix omissions before handoff, including implied end-to-end capabilities that a list of feature checks could miss. Keep inferred priorities identifiable in the setup and ground them in inspected evidence or label them as hypotheses.

The goal must work on its own in a fresh session. State the intended end state, the ambition, what a person should be able to do, and what would count as proof. Reference the mission home for detailed thresholds and checkpoints. Work directly in the shared workspace. Inspect overlap when it affects the change. Continue through unrelated edits and compatible work in the same files. Improve shared contracts when the outcome calls for it. Carry the change through callers and checks, reconcile overlapping edits so useful work survives, and keep independent work moving. Use authorized evidence routes and record substitutions. If the topic is already commissioned, distinguish the human-readable goal from its supported launch or steering artifact.

For a dry run, use read-only discovery and return the goal and proposed setup with the same fidelity. Name the existing topic or candidate home, the evidence inspected, the first proving ground, and checks and reviews still pending. Perform no topic, task or commission writes.

| Trap | Why it fails | Better |
|---|---|---|
| A stock production checklist | It misses the target's high-leverage seams | Derive priorities from journeys, contracts and evidence |
| A deletion quota or a green dashboard | Either can improve while the actual outcome regresses | Guard the whole boundary and prove detectors catch bad results |
| Importing another topic's targets | Its proxies and thresholds reflect a different outcome | Reuse its evidence and feedback mechanisms where they fit |
| Taste from first principles | The output matches the model's prior, not the trade's best | Acquire and distill what the best practitioners made before setting the bar (`reference-intelligence`) |
