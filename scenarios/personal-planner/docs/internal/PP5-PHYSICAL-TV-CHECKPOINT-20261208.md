# PP5 physical TV checkpoint — 2026-12-08

This is a partial physical acceptance receipt, not PP5 completion. The canonical mission requires actual launcher, remote, connected gamepad, voice/manual fallback, focus return, and measured startup/input response. Prior R1 and T01–T36 targets remain in force.

## Authorized route and actual launcher

The operator explicitly answered **Connect** for reversible TV and Moto G7 checks. Device Control relation-confirm resolved the observed Hisense Cast and ADB transports into canonical device `android-tv:smarttv-4k-3bc013548481e743aa769f04a9a9ba0b._googlecast._tcp.local`. No pairing, consent prompt, install, account entry, or Planner mutation was performed.

Using a Device Control exclusive lease and the TV Remote mDNS transport, navigation went from the native launcher Home tab to **Vrooli**, then to **Personal Planner**. Device Control `screen --operation ready` reported the foreground package `com.vrooli.portal.tv.home`, screen on, and unlocked at 2026-12-08 05:08:07 UTC. Device Control screenshot evidence `91b56814-7d9d-40ce-a9bc-6441f43b78dc` showed the real Today surface with the date and actionable Today content, and no sign-in prompt. The Home-to-app launch center input was audited at 05:08:00.058 UTC; foreground verification arrived about 7.8 seconds later. This misses the predeclared 3.5-second initial useful-read target based on the available state observation. It is not a frame-presentation measurement. The evidence capture path adds substantial command overhead, and the current receipt does not isolate app-render time.

Launcher navigation and TV tab/app focus inputs were accepted by the Remote mDNS transport and audited as successful. Individual device calls took roughly 3.8–4.0 seconds end to end, so this route does not establish the predeclared <=2-second D-pad-to-RPC bound. The TV input and screenshot workflows cannot run concurrently: screenshot capture failed while a remote lease was held, then passed after that lease was explicitly released. This sequencing and bridge overhead need to be accounted for in a more efficient measurement harness.

## Evidence and remaining acceptance

- Native launcher Vrooli catalog and selected Personal Planner tile: Device Control screenshot evidence `5527411f-1cb5-45b0-97db-b77b9d49c712` and `1ffcacab-7d89-4850-acb2-b0e11859beb0`.
- Opened Today, no separate sign-in: Device Control screenshot evidence `91b56814-7d9d-40ce-a9bc-6441f43b78dc`; foreground package verified by `screen --operation ready`.
- Home tab after remote focus handoff: Device Control screenshot evidence `69179953-4e02-4bea-a497-1c676d4494e4`.
- Launcher baseline: screenshot evidence `6ffd4905-6949-4ad1-b004-13be588f2344`.

Connected gamepad, voice, manual text entry on TV, focus/return, repeat-open latency, cold process startup, and task RPC response are still unmeasured. The actual launcher status described its connection as “Home LAN · unencrypted fallback · Connected”; this is a material transport condition for the TV route and should be resolved or explicitly accepted by the owning release gate. Moto G7 remains available for reversible testing under the operator’s standing-access request, but was not exercised in this checkpoint.

## Remote navigation and return

The physical D-pad path is usable across surfaces: DPAD_DOWN + Enter opened Plan from Today, and DPAD_UP + Enter returned to Today; Device Control then verified the Planner foreground package, screen on and unlocked. Plan screenshot evidence is `99f288ae-28e8-4857-af35-494e397d9944`. The subsequent return was verified by device-reported state; a final Today screenshot was not taken.

Measured end-to-end Device Control `actuate` call time (CLI dispatch through response) was 3.8–4.4 seconds per D-pad key on this run. This includes host/API/transport overhead and is not a UI render or app RPC measurement. It is above the 2-second input target; the call’s audited dispatch time alone does not prove when the app handled the event. The device accepted each key and the resulting Plan screen was visible in evidence.

## Current boundary

This confirms useful initial Today without sign-in, launcher navigation, and remote D-pad navigation/return. It does not prove the target latency, gamepad, voice, text-entry fallback, physical panel response time, or privacy/security acceptance. The TV launcher explicitly displayed “Home LAN · unencrypted fallback · Connected”; no credentials or on-screen consent were entered. No fresh package-process cold-start or repeated-open baseline was taken.

## Manual entry capability check

A Device Control accessibility snapshot exposed Planner's Search heading and an editable `android.widget.EditText`, but did not mark that field focused. Before sending any text, the TV input route returned `run_failed: device observation is stale`. A fresh inventory showed all three transports available, but a subsequent lease was already held/draining; it was released without dispatch. Thus the existence of an accessible search field is evidenced, while remote text entry, keyboard fallback and query behavior remain unverified. No search query or planning data was changed. This sequence is another recovery/lease-friction case to retain in PP5.

## Device Control input inventory

The TV's live state query at 05:18:37 UTC still reported the Planner package in foreground, screen on and unlocked. The state schema exposed no connected-controller field, and the Android TV Remote profile advertises digital buttons only, up to eight simultaneous buttons; it explicitly says analog axes need an authorized controller bridge. Therefore a connected gamepad has not been proven by the current Device Control route. Voice input likewise has no exposed/proven path in this run; no pairing or voice consent was attempted.

## Source-level latency lead

The measured 3.8–4.4-second direct D-pad request includes a likely Device Control connection setup cost. In the current source, `ActuateDevice` selects a fresh effect strategy for each API operation (`scenarios/device-control/api/internal/control/actuation.go` and `routing.go`); an observed Android TV Remote strategy is a new clone with no established client. Its first `Actuate` loads the pairing certificate, creates a wire client, performs the TLS/protocol session setup, and waits up to the input registration delay before sending the key (`scenarios/device-control/api/strategy/androidtvremote/androidtvremote.go`, `wire.go`). `ActuateDevice` does not call that strategy's `Close` method after dispatch. This is a source-backed latency/resource-lifecycle lead, not yet a measured breakdown or a verified repair. Any reuse change must preserve current endpoint binding, lease authorization, pairing revocation, connection health, and close/release behavior.

## Lease-scoped remote connection regression — 2026-12-08

The current shared Device Control work adds TV Remote adapter reuse only for a
still-held lease, keyed by the current pairing material and observed endpoint.
Its targeted route integration test passed with local-loopback execution:

```sh
GOTOOLCHAIN=go1.26.11 GOCACHE=/tmp/pp-device-control-cache GOTMPDIR=/tmp \
  go test ./internal/control -run '^TestPinnedRemoteDirectActuationUsesCurrentLeasedEndpoint$' -count=1
```

The test proves two remote key commands use the same negotiated connection,
the pinned current endpoint is used without rediscovery, and release closes the
connection. A separate network-free regression passed for adapter closure on
release, kill, and expiry. These are source/integration-fixture results; they
do not yet establish physical input latency improvement. Device Control's live
runtime still fails served-artifact identity validation, and no device command
was sent in this follow-up.

## Follow-up access-policy and lifecycle checkpoint

The versioned `.vrooli/device-test-access-policy.json` now declares Moto G7 stable ID `android-6affcac615a281a2` as a testing-purpose device. It skips a repeated Connect/Defer question for read-only inspection and reversible UI testing; pairing or OS consent, destructive changes, and high-load testing still require separate authorization. The JSON validates against `.vrooli/schemas/device-test-access-policy.schema.json` with AJV.

Physical verification could not resume on this follow-up. The supported `vrooli scenario restart device-control --force` path was attempted twice after the earlier lifecycle failure; each start reached healthy HTTP readiness, then failed runtime identity validation. In both cases the served API reported `sha256:59a91c9886ba9361cea813ba19ec671cedc178afd879add34045770d8e74378f`, while lifecycle expected `sha256:c507a2bbb29efcbfbf23eb4222d59563a154e5ab83d41d9a6682e4a1747a033f`. `vrooli scenario freshness device-control --json` independently reports the API artifact stale on `embedded_source_identity`. Device Control ended stopped after the failed restart, so no inventory read or physical input was attempted in this follow-up.

## Current-source lifecycle and physical launcher retest — 2026-12-08

The shared Vrooli lifecycle source fix now preserves the full component catalog
when building a narrowed per-component item. This prevents unrelated generated
outputs (such as the UI's `dist-live`) from being treated as authored build
inputs. Regression `TestPerComponentBuildIdentityRetainsAllGeneratedOutputs`
passed, and Device Control was started and restarted through the current
workspace source. The served API and lifecycle now agree on
`sha256:c507a2bbb29efcbfbf23eb4222d59563a154e5ab83d41d9a6682e4a1747a033f`;
the restart also reopened the drained admission fence. Device Control inventory
and physical reads then worked.

On the authorized TV, `screen --operation ready --home` verified screen on,
unlocked and native launcher foreground. Screenshot evidence
`501c071b-ec23-4f58-ab0c-07a94103eeea` shows the launcher Vrooli catalog with
the Personal Planner tile selected, but also says “Portal is unavailable. Try
again later. Showing saved apps.” One authorized `DPAD_CENTER` over the TV
Remote mDNS transport was accepted (audit
`2612e460-ed51-4059-8468-8ca1bfa6e5ba`, lease
`e73e5385-cd05-4551-867d-8b064c440d42`). The next screenshot,
`063c2b11-a3eb-4bf2-aa7f-80a94103eeea`, displays “Couldn't open this app.” This
is a current failure of saved-tile launch, despite the earlier successful Today
journey; the earlier receipt remains historical proof only. Device Control
`ready --home` restored the TV to `com.google.android.apps.tv.launcherx`,
screen on and unlocked. It does not establish panel output independently.

The current acceptance result is therefore mixed: the lifecycle identity defect
is repaired and the TV route is accessible, but the real launcher currently
cannot serve/open the saved Planner app. Investigate Portal availability and
the tile's launch target before counting `pp5-portal-launch` as passed. Gamepad,
voice, text entry, task journey and repeated latency targets remain open.

Follow-up diagnosis found host Portal (`portal`, API 17476/UI 24965) and Planner
(API 17604/UI 20003) both running and healthy under lifecycle identity checks.
TV launcher bounded `app-status` readback identified installed Portal TV
version 0.4.21 and its current UI page, but does not expose the configured
Portal origin or an application-resolve result. It therefore does not prove
that the TV can reach that origin. The current failure should be traced through
TV-to-Portal endpoint reachability and Portal's `ResolveApplication` result
before changing Planner UI. The read-only app-status audit is
`ad85c64d-a308-4212-b48c-579a159b6d1a`; its lease was released. The TV remains
restored to native Home.

## Portal settings inspection and transport recovery

The TV launcher was foregrounded with Device Control's confirmed but
reversible `focus` operation (audit `b50136f3-55c8-4c41-af30-b1a277b551c6`).
Its saved Vrooli catalogue showed the Portal unavailable message again, and
the Personal Planner card remained present with “availability unknown.” The
bounded app-status projection does not expose the configured Portal address.
Navigation toward the visible Connection control confirmed the app grid scrolls
between that control and the persistent bottom bar, but the Device Control
observation went stale before the connection panel could be opened. No address,
credential, or connection policy was changed.

At that point Device Control described the TV's mDNS observation as stale and
the one-call screenshot and screen-ready routes briefly had no available
transport. `device-control device list --json` refreshed the inventory and
restored the TV's wireless and mDNS transports; `screen --operation ready
--home` then verified native launcher foreground, screen on, and unlocked.
This is a recoverable observation-staleness case. The TV-to-Portal configured
origin and resolved Planner URL remain unverified, as does a fresh Portal
Connection panel read.

## Portal inventory dependency repair and Today retest — 2026-12-08

The Portal TV address read from Settings was `http://192.168.1.173:24965`, with
the Home LAN HTTP fallback enabled. The route from this host to the TV uses
`192.168.1.173`, so the configured address was current. A read-only catalogue
RPC to the same origin failed with `application inventory unavailable` because
Portal's catalog client could not connect to `127.0.0.1:8092`. The root Vrooli
API was stopped; both Portal and Planner scenario processes had separately
reported healthy, which did not cover this project API dependency.

Started the managed root API through the supported workspace command:

```sh
GOCACHE=/tmp/pp-vrooli-current-cache GOTMPDIR=/tmp \
  go run ./cmd/vrooli develop --scenarios none --onboarding none --sudo-mode skip
```

It reported API healthy on port 8092 and explicitly skipped orchestrator start.
The same read-only catalogue RPC then returned 137 applications and
`personal-planner: running`. Device Control closed and cold-launched Portal TV
version 0.4.21; Android's launch measurement reported `TotalTime: 2163` ms for
the Portal activity (not the Planner first-useful-frame target). The TV then
showed `Home LAN · unencrypted fallback · Connected`; its prior unavailable
message was gone and catalogue availability was live. Screenshot evidence is
`a26a2308-d807-4276-b774-3c746c049121`.

From the Vrooli library, a physical remote D-pad selected the Personal Planner
tile and opened it. The physical screenshot `95fe9787-85bb-455e-b03e-56de9912810e`
shows Planner's Today surface and no separate sign-in prompt. It also includes
existing private workspace content; no content was copied into this receipt.
This establishes the actual launcher-to-Today route after restoring the
missing host API dependency. The entry, fixture-backed input journey, gamepad,
voice/manual fallback, focus/return, repeated cold/warm useful-frame latency,
and task RPC timing are still open. The TV remains on Today; all Device Control
leases were released.

The TV's saved-library focus also exposed a navigation limitation: after cold
reopen, D-pad Up from the selected first-row tile did not reach the search
field, even after repeated key events. The fixed footer Refresh control was
below a long catalogue. The catalogue refreshed on activity recreation, but a
remote user should be able to reach search/Refresh and recover stale state
without restarting the app. This belongs to the Portal TV navigation boundary
and remains a follow-up alongside the still-unqualified unencrypted Home LAN
transport.

The PP5 portal-launch target now has a current manual pass: the user's selected
real TV, native Vrooli library, selected Personal Planner tile, and resulting
Today surface are visible in physical screenshot
`95fe9787-85bb-455e-b03e-56de9912810e`; the initial and recovery states are
linked above. The result applies only to `pp5-portal-launch` on
`hisense-google-tv`. Existing private Today content is intentionally omitted.

## Portal library focus correction — source verification only

The first-row library cards now link D-pad Up to the existing search field, so
search is directly reachable from every visible top-row result. The focus edge
uses a generated view ID so Android's focus graph can address the search field,
and is applied through a small dependency-free `CatalogueFocusPolicy`; the
`CatalogueWindowTest` owner verification now covers empty results, a partial
row, a full row, and zero columns. Direct JDK 17 compilation and execution of
`CatalogueWindowTest` passed:

```text
PASS: full catalogue traversal, bounded batches, empty/filter results and deep focus restoration
```

This is source-level verification only. The Android owner build and physical
focus retest remain open. Starting `scenario-to-android` pulled a broad stale
dependency tree and hit lifecycle operation timeouts; canceling that start
triggered a concurrent-map-write panic in the lifecycle runner. No TV app was
installed or updated. Reattempt through the owner build after the shared
scenario lifecycle path is stable, then verify first-row Up reaches Find on the
physical library. The TV remains on Planner Today from the accepted launcher
journey; no task content is recorded here.

## Device Control `--home` capture repair

During a later reversible launcher check, `device-control device screenshot
"<TV>" --home` returned a flow validation error because capture encoded the
Home navigation as `home-set` without a package target or expected prior
launcher value. That operation changes the device's default launcher; it is
not the documented one-shot navigation behavior. The capture flow now sends a
leased `HOME` key step requiring input capability, then captures and restores
the initial screen state as before. Regression
`TestCaptureHomeNavigatesWithoutChangingDefaultLauncher` passes with the
focused control package checks.

The physical retry exposed a related identity edge. The TV's existing ADB
serial claim caused onboarding to coalesce the verified `192.168.1.158:5555`
route directly into its canonical TV record, but the follow-up attach step
incorrectly required a separate same-host candidate between two identical
canonical IDs and returned a false error. `AttachNetworkTransport` now treats
that same-ID outcome as already attached only when the persisted ADB transport
state and serial claim match. Regression coverage includes both a standalone
onboarded identity and an ADB endpoint coalesced into an existing Cast TV
identity. Both focused Device Control tests pass.

Device Control was restarted through the supported lifecycle and reported
healthy on source build identity
`sha256:39f3b1e7e60157a2712481bed917b651baac0855a647fdc3727d64e468439ed5`.
The fixed `device screenshot "<TV>" --home` route then passed and saved
launcher evidence `f370c577-66f7-46e7-b807-97ad91c38b12` at
`/tmp/pp5-home-capture-final.png`. It shows native Google TV Home. A subsequent
Device Control state read verified the display remains on, unlocked, and at
`com.google.android.apps.tv.launcherx`, matching the original state. This
verifies the repaired Home capture and serial-coalesced ADB route. It does not
add a new Planner launch, gamepad, voice, text-entry, focus-return, or latency
result.

## Current physical Apps-tab input check

With a 180-second exclusive Device Control lease, remote Right moved through
the native Home, Live, and Apps tabs; Center opened Apps, Down entered the app
row, and ten bounded Right presses traversed installed apps. A retained
Apps-catalog screenshot is evidence `f72cc75c-cda3-4879-b6f3-bb7d31c9539f`;
the later app-row frame is `69e4c652-3654-4690-8564-860d77fb1b1e`. This confirms
the physical D-pad route and that input effects are visible in retained frames.
Device Control recorded capture request-to-persisted-evidence at 2883 ms and
3421 ms for those observations; these are capture-pipeline timings, not
input-to-pixel or Planner render measurements. The run stopped at the native
Apps catalog before launching Portal or Planner. A final Home key returned the
TV to `com.google.android.apps.tv.launcherx`, on and unlocked; the lease was
released.

## Current launcher-to-Today and remote focus check

The TV Remote launch of `com.vrooli.portal.tv.home` restored a prior `agi`
workspace view instead of opening the Vrooli catalog. One physical Back input
returned to the catalog and showed the Personal Planner tile next to the
focused Rigel tile (retained frame `0a3a3dbf-c592-442a-afb6-2318309b329f`).
One Left focused Personal Planner; Center opened it. The resulting retained
frame `490f944a-761f-4752-bb15-3b3b7039d935` shows the real Today screen and an
existing paused-focus recovery surface. No sign-in prompt appeared. Personal
task details in the frame are intentionally not transcribed here.

Arrow-only focus exploration then showed a visible focus ring on Today in the
sidebar (`7cd4d784-d1a3-4ac9-948e-f0c54ea24db1`); Right moved first to the
sidebar-collapse control (`e2cd1e99-040a-4ba0-a58f-0ea53770a13d`), then to
Quick capture (`8478e7a0-40b8-4b33-b0e0-ee5b05bba08d`), and Down to the
appearance toggle (`482c9028-c907-4ff2-964d-b27118ced804`). This proves visible
remote focus and traversal along that portion of the page, while exposing the
extra steps and non-linear spatial traversal needed to reach the main action
area. No control was activated. The lease was released with Today still open.

Continuing the path, Down from the appearance toggle visibly focused the
`Capture task` action (frame `a57a6068-74e1-456a-9934-8f4c83284fb6`). A Left
input intended to check the adjacent `Resume focus` control did not dispatch:
Device Control's transport stalled until the lease expired. The subsequent
session inventory was empty and state readback still reported the Portal app
foreground, screen on and unlocked. Resume-focus reachability and return from
the task-action row remain unverified; no action was selected.

The Today screenshot was captured at 14:56:55 UTC after the Center audit at
14:56:42 UTC, but that gap includes the manual capture delay. It does not
measure time to first useful frame or input-to-pixel response. The earlier
measured startup observation and predeclared latency targets remain the
authoritative performance evidence until a synchronized measurement is run.

## Cross-axis focus failure and shared scorer correction

A later fresh-lease retry successfully dispatched Left from `Capture task`.
Retained frame `d493d135-8dd8-434b-860f-73e82f58e468` shows focus on the Plan
sidebar link, skipping the nearby `Resume focus` recovery action. This is a
confirmed directional-scoring failure, distinct from the earlier expired
lease.

The shared `@vrooli/iframe-bridge` scorer weighted cross-axis displacement at
2x, allowing a distant aligned link to beat a geometrically nearer diagonal
action. It now uses straight-line distance. The focused shared package suite
passed all 110 tests, including a regression for this nearest-diagonal case
and the ragged-grid alignment case. The Planner TV bundle has not yet been
rebuilt and retested on the physical screen; this receipt therefore records a
source-level correction, not completed physical focus acceptance. No action
was activated and no Planner data changed.

## Rebuilt launcher retest and geometry-specific regression — 2026-12-08

The Personal Planner production UI build completed, and the supported scenario
restart replaced the running instance with healthy UI/API services. Device
Control cold-closed and relaunched the TV Portal app without clearing app data.
The real Vrooli catalog showed the Personal Planner tile (frame
`c99ea3ee-87b4-42ab-8818-f63d78287f14`); opening the tile returned to Today with
no separate sign-in (`b743e3fa-cde2-4745-a7cf-d4a48bd0f14b`).

The retest exposed that the prior exploratory arrow sequence had not verified
focus on the top-right `Capture task` header before sending Left. Several
arrows moved focus to other visible Today controls and scrolled the page, so
those Left results are not valid confirmation of the header-to-recovery
transition. To make the source check match the observed failure, the shared
spatial navigation suite now has a 1920×1080 fixture with the measured header,
sidebar and `Resume focus` rectangles. It specifically proves that Left from
the header chooses the nearer recovery button instead of the far, row-aligned
Plan link. The full iframe-bridge suite passed 111 tests.

Physical confirmation of that exact header-to-Resume transition remains open;
the rebuilt UI did reach Today from the actual launcher, and remote focus
visibly traversed the page. No task action was activated and no planning data
was changed. Device Control reports no live lease after the repeated release
check.
