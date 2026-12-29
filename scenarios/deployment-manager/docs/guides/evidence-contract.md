# Shared evidence contract

Ramps produce evidence; deployment-manager governs it. The wire contract is
defined in `packages/proto/schemas/common/v1/evidence.proto` and ingested by
the deployment-manager `EvidenceService`.

A producer reports one `TargetVerdict` for a target and an exact source
commit. The verdict identifies the ramp, platform, OS, device kind, run, and
disposition. `EvidenceRef` identifies producer-owned artifacts by producer,
artifact ID, checksum, kind, and size. The governance plane stores this
metadata and reference only; it never proxies or stores artifact bytes.

## Producer manifest lifecycle

Before mapping to `TargetVerdict`, scenario-to-desktop emits its versioned
producer manifest (`schema_version: 1`). The manifest has one terminal state and
cannot skip a required gate:

```text
created -> protocol_ready -> visual_launched -> journey_passed
        -> capture_integrity_passed -> artifacts_persisted
        -> governance_reported -> passed
```

`failed`, `degraded`, and `unavailable` are terminal non-pass states. The
`protocol` profile requires only protocol readiness; `visual` additionally
requires visual launch, semantic journey, capture integrity, and artifact
persistence; `release_visual` also requires governance reporting. A protocol
or compile-only result therefore cannot serialize as a visual pass.

Each manifest records the run, target, runner and target OS, artifact digest,
gate dispositions, and producer-owned artifact metadata. Recordings must carry
an immutable reference, absolute local operator path when available, checksum,
size, dimensions, duration, container, codec, creation time, and a useful-frame
result. These fields are validated before a verdict is reported. Deployment-
manager receives only the resulting references and never the MP4 or screenshot
bytes.

## Producer example

scenario-to-desktop runs its smoke-test journey, writes the recording and
screenshots to its capture store, and maps the result to the shared contract:

```text
Target:      ramp=scenario-to-desktop, platform=desktop, os=linux
Device kind: host
Disposition: PASSED or FAILED
Run ID:      smoke-<id>
Refs:        capture:<id> and screenshots, each with checksum and size
Detail:      ordered journey steps and named degraded reason, if any
```

The producer then calls `EvidenceService.ReportTargetVerdict`. If the
governance service is unreachable, the producer reports the failure to its
caller; it does not convert the run into an implicit pass.

The Bridge cross-OS adapter follows the same rule. Its current per-OS result
contains execution identity but no producer-owned artifact locator and
checksum, so the adapter refuses to map a Bridge success to a passed verdict.
A Bridge gate can satisfy release evidence only after its owner supplies a
retrievable, checksum-bearing reference.

## Degraded journeys

A journey that cannot interact with a real application window is a failed
disposition with a named reason such as `xdotool_unavailable`,
`window_manager_not_started`, or `no_visible_window`. The evidence review
surface shows that reason and the ordered steps, while the recording link
continues to resolve through the producer's artifact route.

## Review and release

The release gate matches required targets and evidence by profile and exact
commit. Every required target must have a passed verdict and a human approval;
missing, failed, or stale evidence keeps the gate closed.

## Reading a saved release

Open **Versions** and select the release. Its dossier supplies the release,
review, current health, platform checks and receipts from one read. **Readiness
checks** returns to that profile and opens its review when the release names
one. **Prepare another release** opens the build tools without starting a
build. A link ending in `?prepare=1` opens those tools directly.

The `operation_id` on `ReleaseView` belongs to the same release and profile.
Older records can have no operation. A conflicting operation in a link
disables its actions. Queued and running operations refresh every three
seconds while the page is visible. On completion the page reads the dossier
again. After a lost response, **Refresh** reads the saved state without
repeating the request.

**Check downloads** records the expected and observed versions and the
SHA-512 result for each supported website download. A mismatch can mark
the release as failed. An installed client's relaunch has its own receipt.
A publication receipt alone cannot prove the updated app opened.

For cloud releases, **Check service health** asks Scenario to Cloud for a fresh
sample of the saved deployment. The CLI equivalent is
`deployment-manager releases observe-cloud-health <operation_id>`. Compare the
sample time and serving bundle with the original release. A rollback or later
deployment can change that bundle. The result stays separate from the release
verdict, journey evidence and recovery decision. If the owner cannot supply a
new sample, the page keeps the original check labeled with its release time.

Use **Resume verification** for interrupted checks. If Test Genie already
issued a receipt, use **Check saved journey**. An authorized operator can
look up that exact receipt even after the original approval expires. Check
again if the journey is still running. A confirmed failure opens recovery
for a human decision. For a standalone cloud release, a pass can finish
publication only while the original approval and evidence remain current.
Starting a new journey also requires current approval.

If Test Genie ended the run without a usable observation, the journey stays
**unverified**. Inspect the recorded run outcome and reason. When approval
lapsed before the request was sent, the operation shows that the check never
started. Either case lets a release decision maker open **End this release
without promotion** and hold **Close without promotion**. Deployment Manager
confirms the exact serving bundle and records the decision. No rollback
starts. The next reviewed build can compare against the confirmed server.

A missing reply does not prove the check never started. A pending run,
lost acknowledgment or conflicting receipt must be reconciled before closure.

If the journey passed and evidence changed, open **If the review evidence
changed** in cloud activity or the release details. A release decision maker
can hold **Close without promotion**. Deployment Manager checks the serving
bundle, saves both evidence digests and marks the publication attempt failed.
This leaves the deployment unchanged and releases the profile for a new
reviewed build. Inspect **Closure decision and serving bundle** for the
recorded observation. Only an exact matching cloud preview can use this
build as a baseline for the next comparison. A rollback still needs separate
approval from Scenario to Cloud.

The cloud activity panel keeps a different deployment’s operation visible
and offers to select that deployment before enabling actions. A first
server order interrupted before enrollment can resume on its staging profile.
A renewal review records proposed terms and leaves the server expiry unchanged.

If **Scenario to Cloud needs input**, open the deployment and supply the
requested input directly to Scenario to Cloud under the original request
key shown in activity. Return to cloud activity and hold **Resume this
operation** to follow the same request. If the owner canceled it, inspect
the deployment for any changes before preparing a new release. Cancellation
does not retire a server.

If approval expires after enrollment, check whether Deployment Manager
confirmed that no deployment request was sent. Open **Server and lease**
and hold **Cancel and retire** to release that unused server. This can
delete server data. Confirm retirement before ordering again. If dispatch
is uncertain, reconcile the saved deployment with Scenario to Cloud first.

If a staging lease expired or someone already retired the server in Compute
Manager, open the original order in activity. Choose **Check server order**
first if the purchase reply was lost. Hold **Import retirement receipt** to
record that the rental ended. Deployment Manager checks the original purchase,
price, server and retirement with Compute Manager. It checks any unresolved
deployment against its saved request in Scenario to Cloud. If the owner
cannot confirm the outcome, the order stays open.

Importing a receipt sends no shutdown request. It preserves the original
failure, records who confirmed the decision and prevents further deployment
or recovery on that server. An expired server cannot prove a healthy
deployment. No promotion occurs. When no live staging server remains, use
**Prepare another staging order** for a fresh review.

If this build went live without a rollback target, choose **Inspect deployment**
to check it in Scenario to Cloud. A release decision maker can hold **Close
without promotion**. Deployment Manager checks the exact serving bundle again
and saves the decision alongside the failed verification. The server stays
unchanged. This also clears a stalled recovery lookup for that direct activation.
Prepare a fix and review it against the current deployment.

For a governed rollback, **Inspect failed deployment** opens Scenario to Cloud.
Open **Publication and failure evidence** for the review, current bundle and
previous release.
Check the schema and migrations independently. A rollback replaces the
bundle and leaves the current data in place. Stop if compatibility is uncertain.

After confirming compatibility, copy the **Rollback preview** command into an
authorized terminal. The Scenario to Cloud CLI returns a preview only. Compare
the current bundle, deployment, review and last good release. Save
`receipt.preview_ref`. Any separately approved rollback must keep the same
deployment, request key, review, release digest, expected bundle checksum
and data compatibility with that preview reference. Deployment Manager
cannot authorize a rollback. **Check recovery** looks up that exact operation
and records its result. Compare the original and recovered journeys separately.

## Preparing a readiness review

For a signed build, choose **Audience** and **Payment model** for this release.
A private staging check may exercise a commercial product. Declare the model
being reviewed even when the audience is internal. Expand **declarations from
the build** to inspect the signed target and the app’s declarations at that
commit. A missing declaration needs an explicit answer. Refreshing a page
restores draft choices in this tab. The saved evaluation also records which
checks applied to that exact candidate and destination.

`GetReviewScope` checks the finalized intent, current profile, signer, target
and policy. The service reads the local Git objects for the signed commit,
so uncommitted edits cannot change applicability. A local history missing the
signed commit needs to be restored. `PrepareReview` checks the same inputs
again. A conflicting caller declaration is rejected. A declared feature,
meter or enforcement path still needs its own owner observation.

To see the same facts and earlier declarations from the CLI, use the identity
of the signed candidate. This command only reads the scope. Include every
target from the review in the same invocation.

```bash
deployment-manager readiness-reviews scope "$APP" "$PROFILE_ID" "$COMMIT" \
  "$ARTIFACT_DIGEST" "$CHANNEL" "$TARGET" --candidate-id "$CANDIDATE_ID" \
  --destination-revision-id "$DESTINATION_REVISION_ID" \
  --authorization-epoch "$AUTHORIZATION_EPOCH"
```

Use **Open this readiness review** to see what remains. Record independent
checks and confirm goal completion there. Refreshing reads the saved
evaluation. Preparing again collects new evidence and clears prior approval.
Approval requires complete current evidence and any active waivers. A cloud
order or update also checks the exact destination and preview before starting.

## Windows installer evidence

Use a desktop profile with one x64 NSIS target and one row for each
installation scope you intend to offer. Keep the exact target ID, such as
`win-x64`, from the source intent through release. A current-user test
cannot cover an all-users installation. The private build remains available
without signing, staging or publication.

Read the profile's exact requirements with
`deployment-manager approvals platforms get "$PROFILE_ID" --targets`.
An authorized deployment operator can add requirements on a desktop
profile with `approvals platforms set` and `--targets-json`. The value is
a JSON array. The following declaration asks for both scopes.

```json
[
  {"ramp":"scenario-to-desktop","platform":"desktop","os":"windows","device_kind":1,"delivery_target_id":"win-x64","architecture":"amd64","format":"nsis","installation_scope":"current-user"},
  {"ramp":"scenario-to-desktop","platform":"desktop","os":"windows","device_kind":1,"delivery_target_id":"win-x64","architecture":"amd64","format":"nsis","installation_scope":"all-users"}
]
```

The CLI first checks that the existing Approvals service can read exact
targets. Older services only recognize platform lists. Use matching CLI
and API versions. The service keeps earlier platform and other ramp
requirements. A changed target or missing existing scope fails. Read the
profile again to see the full effective set before preparing the candidate.
Adding requirements confers no signing or staging permission.

For a release, the publisher must select a Windows certificate store identity
and timestamp service. The source commit must include the publisher's
scenario-local license text. Check the declaration and the installer notice
against that file. The native signing owner verifies the final installer,
uninstaller and bundled executables. Rebuilding changes the object under
review and requires new evidence.

| Question | Evidence to inspect |
| --- | --- |
| Which package did the release owner retain? | The signed candidate records the source commit, installer size and SHA-256, signer, signature and the digest of every installed file with its logical name and size. |
| Did the package pass inspection? | Test Genie retrieves that object from custody, checks the declared services and complete file inventory, and retains a package inspection report for `desktop-package-qualified`. |
| Did the application work? | Inspect the target matrix for a measured workflow run and its assertions. A launch trace proves only the launch. The Windows `platform-delivery-proven` check also requires a native report for each declared scope, including visibility, saved work, recovery, replacement and removal. |
| Can this update replace the current offer? | Check the exact predecessor in the approved review, the active website revision, both signed package digests, a strictly newer installer version and the selected audience. A first release can demonstrate same-version repair. Opening the website still requires an existing verified offer. |
| Did an installed client recover? | Check the desktop service receipt against both publications. The predecessor executable SHA-256, successor installer SHA-256, download SHA-512 and installed file inventory describe different measurements. Saved and reopened task hashes must match. The public update feed cannot confirm recovery. |

The candidate builder and release stager use separate service identities.
Staging requires the subject
`deployment-manager-scenario-to-desktop-release-stager`, audience
`scenario-authenticator:scenario-to-desktop` and scope
`scenario-to-desktop:release-staging:write`. These names describe receiver
checks. No grant follows from a profile declaration or from a successful
local test. Keep service credentials outside the customer application.

## Checks that need an independent owner

Look at the **build and destination** in the review before following up. Compare
the scenario, profile, commit, artifact, channel and destination with the
release you intend to change. Keep the original receipt ID when checking an
interrupted qualification. A result for a different run cannot clear it.

| Check | Evidence needed | Current limit |
| --- | --- | --- |
| Database upgrade | Storage Manager must inspect the resolved predecessor and verify either that no migration is necessary or that the full migration preserves data and matches a fresh install. | The upgrade verifier is not connected. With a comparable predecessor this check blocks release and cannot be waived. A migration hygiene report cannot clear it. |
| Compatibility | Compare the deployed predecessor with the candidate across APIs, configuration, events, persisted data and supported clients. | The comparison service is not configured. Collect the comparison and resolve material differences before requesting independent review. |
| Monitoring | The target owner must report current health, readiness, logs, metrics, alerts and attribution for this destination. | The automatic check reads a registered cloud deployment. A new server request or a desktop package alone cannot supply that observation. |

Only confirmed absence of a predecessor establishes a first release. Missing
history leaves the comparison unresolved. Keep these checks visible until
their owners supply current evidence or the recorded policy permits an
authorized exception. A package download or a local rehearsal cannot certify
public availability.
