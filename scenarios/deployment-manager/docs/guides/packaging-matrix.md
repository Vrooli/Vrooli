# Packaging matrix

This matrix describes the relationship between governance and target ramps. It
does not grant support to a scenario. Support is determined by the target plan
and evidence for that scenario.

| Ramp | Target | Current status | Owns |
| --- | --- | --- | --- |
| `scenario-to-desktop` | Deployment Tier 2 desktop | Implemented; claims are evidence-gated | Electron generation, packaging, desktop runtime, native journeys, publication handoff |
| `scenario-to-android` | Android | Private debug build and retained APK | APK and AAB production, integrity checks, device matrices |
| `scenario-to-ios` | iOS | Preview project and Apple readiness | Xcode project, host probes, separately authorized IPA export |
| `scenario-to-cloud` | Hosted website | Governed release and staging | Immutable source, server plan, rollout and verification |
| `scenario-to-plugin` | Agent runtimes (Agent Plugins, skill registries) | Implemented; external publication remains governance- and credential-gated | Plugin composition, skill/MCP conformance, supply-chain attestation, clean-room install rehearsal, channel distribution and revocation |
| Enterprise/appliance ramp | Deployment Tier 5 enterprise | Strategic framing | No current packager |

`scenario-to-plugin` is the one ramp whose target is not a deployment tier: it
delivers a capability to an agent runtime rather than to a machine. It emits
`protocol`-profile evidence rather than `visual`, so a recording is not part of
its release claim. See
[scenario-to-plugin](../scenarios/scenario-to-plugin.md).

`scenario-to-extension` is a registered scenario that presents itself as a
browser-extension ramp but is absent from this matrix and from the shared
delivery spine. Its ramp status is unsettled — it is listed here as a known gap
rather than as a supported target.

## Follow a private build

Choose **Deploy**, select desktop or mobile, edit the version and choose test devices. **Build** starts independent packaging tracks and a comprehensive Test Genie run. A selected device records an intended manual check. It stays unverified until an operator reports the result.

Select a track to see the producer and job reference. **Pause animation** freezes only the illustration. The server continues working if you return to the Street or close the tab. Reopen the run from Street activity. Cancellation requests stop desktop pipelines and detach streams whose owners cannot confirm cancellation. An unconfirmed job may still be running.

When packaging finishes, open **Inspect files**. A desktop file reference consists of the app, builder job and filename. The builder checks the requested target, staging location and current bytes before it serves the file to a permitted local session. Android identifies its retained APK and AAB pair by digest. **Download APK** retrieves only the verified APK. For each selected device, install that file, launch it and record the outcome. A failed check remains visible. Repeat with a new build to record a new check. [Independent channel verification](device-receipts.md) covers the public install and update journey.

**Review release** keeps failed or missing packages blocking and surfaces validation exceptions separately. A private build uses the local workspace. Its recorded Git revision identifies the starting HEAD, which can differ from uncommitted files. Production preparation rebuilds from a pinned source release.

## Build history and recovery

The authenticated Street API accepts a scenario, version, platforms and device selection at `POST /api/v1/builds`. An identical request for the same active plan returns that run. A conflicting active plan for the app returns HTTP 409. `GET /api/v1/builds` lists recent runs. `GET /api/v1/builds/{id}` returns the complete receipt. Append `/cancel` for a cancellation request, `/files/{platform}` to read a file or `/devices/{platform}` to post a human installation result with its device ID and SHA-256.

The server saves snapshots under the scenario state root in `builds/`. It resumes inspection of known desktop pipelines after restart. Interrupted work without a resumable receipt is marked unconfirmed. Check the producer history before retrying. A missing owner, stale device, skipped test or missing signing identity cannot produce a passing result.

## Desktop output shapes

| Shape | Contents | Runtime dependency |
| --- | --- | --- |
| External-server thin client | Electron shell and UI assets | Reachable Tier 1 scenario API |
| Bundled private runtime | UI, scenario services, runtime supervisor, and selected verified resource artifacts | No server for local capabilities; remote dependencies remain explicit |
| Shared provider | Desktop application plus broker-issued provider binding | Running Tier 1 or authenticated provider |
| Tier 2 peer | Not currently supported | A future authenticated peer protocol |

The desktop ramp must not promise a bundled API, offline mode, or secret
bootstrap unless the target plan selects those capabilities and the native
journey proves them.

When a scenario opts into Scenario Dependency Analyzer's
`include_program_bindings` DAG export, program-to-scenario evidence is emitted
with source `program-binding` (or `program-binding-file` when the live
program-runtime library is unavailable). The resulting bundle skeleton keeps
these relationships in `program_binding_peers`; ordinary `peers` remain the
manifest-declared compatibility surface.

## Common ramp contract

Every target ramp should eventually:

1. consume an immutable target plan;
2. apply the declared dependency and secret strategies;
3. produce target-specific artifacts and metadata;
4. run target-native validation;
5. emit redacted evidence tied to the source and artifacts;
6. ask deployment-manager for the release decision before publication.

For desktop details, use the [scenario-to-desktop overview](../../../scenario-to-desktop/docs/OVERVIEW.md),
[desktop workflow](../workflows/desktop-deployment.md), and [evidence contract](evidence-contract.md).
