# Open qualification work

Record the observable gap, its owner and what would close it. Keep secrets, captured screens, machine identifiers and buyer data in the private receipt. Earlier experiments live in [the research archive](goal/device-control-maturity/archive/) and repository history.

## Entries

### 2026-12-17 — Placement inventory and remote transport

Placement resolves a declared substrate requirement against a Bridge-backed inventory: `NodeRegistryService.ListNodes` supplies fleet nodes, and the projection maps the node's operating system, online state, and any substrate the node agent reported ready (`SubstrateObservations` in the Bridge agent, capability id `substrate`). The local host and the node agent probe the same facts through the shared `hostruntime` package, including `windows-whpx` (via `WHvGetCapability`) on Windows, `linux-kvm` / `android-container` / `wine` on Linux and `macos-host` on macOS.

A non-desktop transport now runs over the lane. A device reachable only through a trusted node routes its state read and its screenshot/recording capture to the host node through the Bridge dispatch gate (D-033), fetching produced artifacts back from Bridge by reference. What remains: the Android isolated guest still gates on the virtualization provider's own `android_kvm_unavailable` reason rather than declaring `linux-kvm` / `windows-whpx` for placement to resolve (a `resource-android-sdk` change), and actuation/flow still run in-process against a remote device because the node's `device actuate` requires a lease valid on the node (D-034: the node verifies a dispatched lease against Bridge's reach record). Owner: Device Control with Bridge; closure needs a substrate-declared guest path and the node-verified lease path that unblocks remote actuation.

### 2026-12-17 — Commercial admission

A local check and a synthetic purchase establish that the result can be delivered. They leave live-value reconciliation, deployment trust, provider billing and real public egress isolation unverified. Keep [hosted admission](../../verification/RELEASE.md) closed until Compute Manager, the worker, Commerce and Treasury agree on the approved deployment, exact limits and customer recovery path. A failed application can still be a delivered evaluation. A worker that never starts cannot.

### 2026-12-17 — Real accounts and devices

A private Chrome fixture can prove tab sharing, expiry, extension restart and denial. Only an explicitly shared test tab can prove the installed extension on an operator’s machine. Credentials, provider consent and account selection stay with the person. Exercise [reconnect](../guides/connecting-a-device.md) with a disposable profile before involving a personal account.

The Android emulator, a simulated Apple target and Linux test displays leave gaps in physical coverage. Verify a signed companion on the approved macOS login, native Windows controls, the intended physical Android and iOS hardware, and an authorized television or speaker. A receiver key pinned when selected can prove continuity on reconnect. It cannot attest the manufacturer or establish that the initial choice was correct. Exercise the affected transport, screen state and immediate revocation on each actual target.

### 2026-12-17 — Inference and specialist checks

Keep AI-assisted evaluation optional. Compare against a held-out task set with expected results, time, failure classifications, human interventions and measured cost before advertising measured task success. Confirm the signed principal, credit authority and provider route for each paid inference path. An absent evaluator must remain visible in the report. A required check cannot silently become advisory. See [integrations](../concepts/INTEGRATIONS.md).

### 2026-12-17 — Recovery and retained evidence

The original local migration found pre-existing missing files and separately hosted project roots. Record unavailable evidence explicitly. Preserve quarantined historical usage deliveries for accounting review without replaying them. Verify each installation with the [recovery procedure](../operations/RECOVERY.md), including a retained start. A new backup cannot recreate an absent original.

### 2026-12-17 — Release coverage

Use [targeted acceptance](TESTING.md) and [the performance procedure](PERFORMANCE.md) to classify failures. A successful Linux package, a single long reconnect and a local emulator journey do not establish fleet-wide latency or availability. Retain the operating system, driver and target, number of samples, environment and measured result with each claim.

## Prevent regression

Add a focused reproduction to the owning [boundary](SEAMS.md). Close an item when the next consumer can observe the corrected result. Record that change in [progress](PROGRESS.md) and revise the [decision log](DECISIONS.md) when the responsibility changes.
