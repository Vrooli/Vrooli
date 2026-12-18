# Device Control journeys

Start with the outcome. Use **Devices** to connect, **Live** to drive or observe a screen, **Library** to prepare an automation, **Runs** to inspect evidence and **Schedules** to repeat reviewed work.

## Flow Inventory

| Goal | Owner | Evidence |
| --- | --- | --- |
| Browse and verify a page | [Browser agent access](../../api/browser/automation/agentaccess) | Bound session, current observation and action result |
| Let a person take over | [Surface service](../../api/internal/surfaces/module.go) | Acknowledgment of the change in control and a fresh view |
| Connect a computer or phone | [Native control](../../api/internal/control) | Authorized route, supported inputs and connection status |
| Turn a demonstration into a test | [Recordings](../../api/internal/recordings) and [Workbench](../../api/internal/workbench/recording.go) | Stopped timeline and editable draft |
| Check a release | [Run owner](../../api/internal/workbench/execute.go) | Reviewed revision, execution result, checks and omissions |
| Repeat a release check | [Schedules](../../api/internal/workbench/jobs.go) | Occurrence, selected job revision, decision and outcome |
| Buy a page check | [Verification](../../verification/README.md) and commerce | Bounded order, buyer-scoped results or an explicit fulfillment failure |

## Flow Details

### Open a browser and hand it back

Open the local UI directly. A verified agent can start a clean browser without
asking the operator to sign in. It can navigate a permitted page, read a
compact observation and act on current references. A stale target needs a new
observation. Check the destination before repeating any action that could have
taken effect.

For an existing signed-in account, ask the person to share a tab. The
[Chrome extension](../../extension) confirms the target. A cloud session, a
second tab and the whole desktop each have their own permissions. Keep private
input, password entry and account consent with the person.

1. Observe the current turn in Live or Web Console.
2. Choose **Take control**. Use the newly granted turn for input. A delayed
   action from the suspended run must be refused.
3. Complete the private step. A page refresh can reconnect the viewer.
4. Return control explicitly. Validate that the same suspended run and
   target are still eligible. Otherwise leave the session for the person.
5. Have the agent observe again and verify the result.

A stream can disconnect while the browser continues. Closing a viewer,
releasing control, revoking the grant and closing the browser have distinct
effects. See [browser access](../../skills/browser-agent-access/SKILL.md).

### Connect a device

Select an authorized device or boot a saved emulator. Rejoin a pending boot
using its identifier. An offline device keeps its identity. A replacement at
the same address needs verification. Where several transports belong to one
device, select a transport capable of the requested operation.

For local Linux, follow [desktop setup](../guides/portal-desktop-owner.md).
The owner checks the foreground login. The person selects the screen where
the compositor requires it. Input requires a current control turn and a fresh
frame. A separate computer uses the trusted Bridge route. A television with
remote keys can be useful without video.

### Resolve and operate a native target

Use [the operation reference](../reference/capabilities.md) to check for
gaps. The native executor can resolve intent against an eligible semantic
tree, a verified visual anchor or an approved vision request. Record the
method and uncertainty. Keep frame bytes and screen text out of diagnostics.
A failed lookup cannot authorize another target or a different inference
funding source.

For Android installation, bind the artifact, package identity, checksum,
transport, device lease and confirmation before changing application state.
Verify installation against package metadata and verify launch against the
foreground app. A successful transport response alone cannot prove either
postcondition. Preserve those checks when promoting a successful run.
See [the execution owner](../../api/internal/control/execution.go).

### Record and repair

Start recording explicitly. Review and stop the timeline before creating a
program. Opening the same browser timeline again returns its draft so a lost
reply cannot overwrite a repair. Imported events are untrusted authoring
input. Keep typed content private and replace omitted values with safe
parameters or a human checkpoint.

Distinguish a confirmed action from its visual explanation. A click animation
is presentation. A step showing an intended target needs independent evidence
that the outcome occurred. A missing or interrupted observation calls for
review before replay.

Native capture reports its source and effective frame rate where available.
Check the claimed motion class and actual decoded frames before relying on
the video. A low frame rate can support a static assertion while failing to
show a transition. A screenless transport can still leave an action history.

### Review a run

Select the saved revision, environment and checks. Preview resolves this
combination before confirmation. A manual run approval expires after five
minutes. Editing the request, selecting another surface or changing the
revision calls for a fresh review.

Use **Block** for evidence required to pass, **Report** for information and
**Off** to omit a check. Check console, network and accessibility at relevant
points in the journey. Interpret failures under deliberately offline conditions
separately from failures after reconnecting. Review measured clicks and
target travel separately from predicted pointing difficulty. An automated
accessibility scan leaves manual keyboard and assistive technology review
open. [Run checks](../../api/internal/workbench/check_policy.go) define
the supported limits.

A repository test remains in its scenario directory. Library references
preserve its identity. Workflow Health owns safe selection, mutation policy
and release evidence. Retain the original failed result when repairing a
draft and compare like environments when verifying the fix.

### Schedule reviewed work

1. Open **Schedules** and choose a device program, a browser program, a project workflow, a suite, a supported action or an Android goal. Use a reversible task with a known result. A goal can open a particular settings view or return to a launcher.
2. Choose hourly, daily or weekly timing, a named time zone, a run limit and a deadline. Review the upcoming occurrences. Saving a schedule leaves it paused.
3. Review the program version and target before activation. An edited project must be reviewed again. Duplicate ticks for the same occurrence do not authorize another execution.
4. Review each occurrence by default. A qualifying local observation can use a scoped [monitor approval](../../api/internal/workbench/job_monitor.go) for 7, 30 or 90 days. Approve only a fixed route of a local scenario and visibility checks on the named elements. Each check opens a fresh anonymous browser. A literal URL, account data, variables, query parameters or input actions require review on every occurrence. Pausing revokes the approval early.
5. Inspect the result in **Runs**. A missing permission, offline device or changed source needs a fresh decision. Check whether a previous action took effect before attempting a replacement.

[Earlier browser schedules](../../api/internal/workbench/job_archive.go) appear as history. Choose **Review as new** to inspect the current workflow. Old input values, approvals, due times and enabled flags cannot start a new run.

## State Machines

| Transition | What invalidates an earlier decision |
| --- | --- |
| Observed → controlled | Different surface, actor, expired lease or a newer turn |
| Controlled → input | Stale geometry, lost route, revoked permission or takeover |
| Recording → draft | Unknown source, interrupted sequence or private fields |
| Reviewed → running | Expired confirmation, changed plan or unavailable prerequisites |
| Running → verified | Missing observations, an unmet assertion or uncertain dispatch |
| Authorized order → delivered | Failed provisioning, missing required evidence or a different buyer |

## Production Shape

A runtime check can find a defect and still deliver what the buyer ordered.
Record a failed application verdict separately from an incomplete service.
Retry a lost reply with the same request identity. Preserve the original
receipt. The commercial worker has no entitlement to a personal browser,
a device lease or a private network. [Dedicated workers](../../verification/DEDICATED.md)
describe the deployment boundary.

## Cross-References

See [Architecture](ARCHITECTURE.md), [Data](DATA.md), [Operations](../operations/RUNBOOK.md)
and [current qualification gaps](../internal/PROBLEMS.md).
