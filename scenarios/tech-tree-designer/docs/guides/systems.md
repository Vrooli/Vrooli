# Plan and test an application in Systems

## Read a dependency

Fork the **Learning systems** world and choose **Systems → Planned**. This lets you save a run without changing the example. Turn Queue needs Lease Broker, while Web Console and Agent Manager are candidates for reuse. Solid arrows require builds. Dashed arrows point from an inventory entry to a proposed consumer. Choosing a provider opens its evidence. Choosing a release follows its dependencies. On a phone, the graph shows the immediate neighbors and the cost includes the full chain. Switch to **List** to compare every release by name.

Open Instructor Desk. The estimate is **19 weeks and $45,000** for one team. Handoff Log already requires Turn Queue. Atlas charges once for each app, including the shared Lease Broker.

Select **Edit dependencies** and check Badge Office. The preview changes to **27 weeks and $80,000**. At the example budget of $63,000 that is $17,000 over. Cancel to discard the edit. Save in your fork to explore **Compare paths** with Instructor Desk as a requirement. A disabled checkbox marks a dependency that would create a cycle. To detach an archived dependency, uncheck it or restore the app in Plan.

## Start from a provider

In **Inventory**, find Device Control by name or slug. Select **Declared** for manifests or **Go imports** for import evidence. Use **All links** to inspect both. A missing scan is different from a recorded zero. The selected app sits at the top of the ring. Mint links lead in, orange links lead out. When one app both declares and imports another, **All links** lists two links and the graph counts one direct neighbor. Each numbered bar corresponds to a directory row. Use Tab and Enter or choose a row directly. The graph shows up to 33 direct neighbors per page and fills remaining positions with context.

Open **Trace impact** for one shortest path from each dependent to the selection, then inspect related plan targets. The app inspector also shows source revision, warnings and the Portal address when available. Opening an app in Portal may wake it. Viewing the graph does not run owner operations.

Use **Plan with this app** to attach a provider to an existing app or create one under a capability. Atlas writes the placement and release together. Use **Choose target** to match a provider to an existing placement in [Connect](connect.md).

A new release starts with four weeks of placeholder effort and an unknown build cost. **Set cost** opens the assumptions. Enter zero only if a free build is an explicit assumption. A subtotal such as **≥ $28,000** includes known estimates and leaves the full cost open. **Edit value & cost** lets you revise those assumptions. Removing a release keeps its app on the map. Edit any dependent releases first.

## Reproduce a failure

1. Open Turn Queue and select **Simulate app**. Set **When evidence is missing** to **Continue anyway**, leave the receipt confirmed and run the transfer. The normal request passes.
2. Open Instructor Desk and choose **Check contracts**. Turn Queue now reports a counterexample. A missing receipt allowed the transfer. **Export check** saves the private inputs and results.
3. Return to the sketch. Choose **Hold the request** and **Receipt lost**. Repeat the transfer and confirm it is held. Check the release again.
4. To model retries, choose **Reservation**. Supply a provider, matching required and offered fields, and a sample JSON request. Begin with two units, reserve one and inject a duplicate. Acting again spends twice. Deduplication replays the receipt once. With only one unit, capacity alone can mask this defect.

The rule is a description. Set the missing-evidence and retry policies to change behavior. **Save contract** preserves a draft. Running also saves the condition and outcome, which the API replays before accepting the record. A change to the contract, its placement, a prerequisite or relevant provider evidence can mark the previous result stale. The scope check runs the normal request, missing evidence, an outage, a lost acknowledgement and duplicate delivery separately for each app. A passing sketch describes the modeled state transitions. It cannot certify the live provider, end-to-end compatibility, demand or deployment safety.

## Read a result

| Result | What to do next |
| --- | --- |
| Held | Inspect the trace. The request stopped without a write. Check that a healthy request still succeeds. |
| Counterexample | Inspect the write count, change the guard or retry policy and replay the failing condition. |
| Blocked | Compare required and supplied fields, example types and starting capacity. |
| Retest | Open the current sketch. Review changes to its dependencies and rerun it against this world. |
| Recheck or Conflict | Inspect the current provider and recorded assignment in Connect. |
| Mock only | Review the five modeled outcomes and ask the owner for independent verification. |

Use **Export check** to inspect the release, prerequisite order, modeled requests, events and issues as JSON. Treat sample inputs as world data. Keep credentials and private records out of examples. The file records `executionAuthorized: false` and grants no permissions.

[Compare paths](STRATEGY.md) uses the saved releases and budget assumptions. It does not infer technical feasibility from the sketches.
