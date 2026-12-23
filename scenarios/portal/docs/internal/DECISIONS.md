# Decisions — Portal

## Private LAN TLS on the single UI gateway — 2026-12-15

The secure-context requirement for TV microphone capture is met on the existing
lifecycle `UI_PORT` without exposing a new listener or turning off certificate
validation. The UI gateway binds HTTPS per non-loopback IPv4 address and plain
HTTP only on loopback for host health checks/local owner components. Portal
owns a private LAN CA and a short-lived server leaf under scenario data; the
leaf rotates to match current LAN addresses while the CA public certificate is
bundled as an Android trust anchor. Private keys never enter the repository or
the APK. The TV client automatically upgrades its saved private-LAN HTTP
fallback by probing `https://` on the same authority, then falls back to DNS-SD.
This follows the earlier trusted-HTTPS gateway direction without adding a
reverse proxy, global certificate bypass, public exposure, or host firewall
changes.

The TV remote microphone audio is not exposed to a third-party app at all: the
Google TV Remote service delivers its decoded stream only to the preinstalled
assistant through the signature|privileged
`android.permission.BIND_TV_REMOTE_SERVICE` bridge, and the TV's own
`android.hardware.microphone` feature is false. Verified on the physical TV: the
system `RecognitionService` captured `BUILTIN_AUDIO_ROUTE` (silent), and the
system voice input does not listen while Portal holds the assistant component
because the remote mic button keeps routing back to Portal. Portal therefore
cannot receive the remote microphone, reports silence honestly instead of faking
capture, and leaves the remote-mic assistant button with Google Assistant. It
still uses standard WebView capture and Audio Tools streaming STT/TTS for any
real input device (USB/host microphone). No privileged Google remote service
binding or signature permission bypass is added.

The remote's raw microphone stream is reachable in principle — it is the Google
ATVV (Android TV Voice-over-BLE) protocol, service
`ab5e0001-5a21-4f05-bc7d-af01f617b664` with an IMA/DVI ADPCM 16 kHz audio notify
characteristic — and several non-Android projects capture it (b0o/ATVVoice,
mi-remote-mapper, mi-ao, remote-buddy-windows). Android deliberately closes that
route to third-party apps: AOSP `GattService` hard-codes the ATVV service UUID as
a restricted service and requires `android.permission.BLUETOOTH_PRIVILEGED`
(signature|privileged) for notification registration, descriptor writes and
characteristic read/write on its handles. Verified on the physical TV: an
independent Portal GATT client connected to the paired remote and discovered the
ATVV service, but the Bluetooth stack rejected every
`registerForNotification`/`writeDescriptor` with "permission check failed!". A
privileged/rooted install would be the only way to consume it, which this locked
production build (`ro.debuggable=0`, `release-keys`, verified-boot green, no
su/Magisk) does not allow. No privileged install or GATT restriction bypass is
added.

## Typed control-plane inventory and same-origin voice — 2026-12-15

Portal API owns the application catalogue and lifecycle through the typed
Connect `ScenarioControlPlaneService` client rather than spawning the Vrooli
CLI. This keeps one failure boundary at the root API: a down root API is a
typed upstream failure, not a hidden subprocess parse error, and warm catalogue
requests avoid process-start cost. Discovery advertisements stay hints on the
default-route private interface; authentication remains the configured Portal
origin/origin checks.

The TV shell polls the existing catalogue with bounded backoff while resumed,
keeps the saved catalogue during reconnects and only reports errors after
repeated failures, so brief root-API or Wi-Fi interruptions do not replace the
Home screen with a false "not connected" state. `available` and `stopped` are
both non-running runtime states in Portal UI; start/restart/stop stay owned by
the authenticated Portal API lifecycle and the native shell only requests the
same action when its secure signed-in connection is ready. On the plain HTTP
fallback, native shows the HTTPS prerequisite instead of attempting an
unauthenticated or insecure start.

Portal speech uses the same-origin `/api/v1/portal/voice` Connect proxy to
Audio Tools TTS and playback-event recording, so TV and browser clients do not
need a build-time Audio Tools URL or cross-origin credentials. The proxy is
authorized by the existing Portal voice auth mode; it does not bypass Audio
Tools ownership.

## TV voice overlay ownership — 2026-12-14

Implement the Portal TV voice overlay in Portal's existing owners: the native
`android-tv` shell owns `KEYCODE_VOICE_ASSIST` routing, the transparent WebView
surface, runtime audio permission and Back/Escape lifecycle; Portal's React UI
owns the hold-to-talk overlay, floating chat sidebar and use of the existing
`portalVoice`/Audio Tools STT/TTS path; Portal's chat APIs remain the
conversation owner. The native shell must not duplicate chat or voice UI in
Java, and Device Control remains verification-only rather than a launcher
runtime dependency. The overlay requires the exact configured HTTPS Portal
origin because WebView audio capture needs a secure context; HTTP fallback
leaves stock Assistant behavior. Do not add Compose, Rive or a new scenario for
this surface. `KEYCODE_VOICE_ASSIST` delivery and remote-mic availability on
the physical TV remain an explicit hardware gate; no Assistant-role or
accessibility key-filter change is implied.

The overlay WebView declares `MODIFY_AUDIO_SETTINGS` alongside `RECORD_AUDIO`
because the physical TV could not select an input device without it. A soft
microphone warning during an active capture must not end the held listening
surface; the overlay stays in hold and reports that warning in the sidebar after
release. Debug voice deep links deliver their down/up gesture before any
dismissal so the debug route matches the physical key lifecycle. Portal's
context-image resolver returns no images for legacy messages that have no
context attachments; messages with attachments still require an authenticated
account. No physical speech qualification is claimed from successful microphone
track acquisition alone.

The app WebView that opens a scenario grants audio capture through
`WebViewAudioPermissionPolicy` — only `RESOURCE_AUDIO_CAPTURE`, only to the exact
HTTPS origin of the document the shell loaded, with a runtime `RECORD_AUDIO`
request and every other resource and origin denied. Android's default
`WebChromeClient` denies `getUserMedia`, so without this an owner's own voice
control could not capture a microphone. Embedded owner documents are also served
with `allow="microphone"` so the same capability survives an iframe host. This
adds no camera, geolocation, Bluetooth, role or device-policy permission.

Portal's TV voice overlay is the WebView capture path: the assistant button
routes to it only while Portal holds the assistant component, and it reports the
TV's silent built-in input honestly. Because the platform delivers the remote
microphone only to Google's assistant, the operator leaves the assistant button
with Google Assistant when the remote microphone is required. Portal never binds
`BIND_TV_REMOTE_SERVICE`, never fakes audio, and still uses standard WebView
capture and Audio Tools streaming STT/TTS for a real input device.

The operator's physical remote assistant button sends Hisense/MediaTek IR key
`4355` (`KEYCODE_IR_VOICE`) before Bluetooth pairing and triggers the system
AutoPair hint; after pairing it sends standard `KEYCODE_VOICE_ASSIST` (`219`).
Android routes `219` through the default assistant role before app key dispatch
and `4355` through Portal's own key dispatch. Portal handles `4355` while a
Portal surface is active, keeps the Voice remote pairing flow in
`Settings > Portal > Voice remote`, and handles `219` through the exported
`VoiceAssistActivity` (`android.intent.action.ASSIST`) trampoline. That
trampoline opens `MainActivity` in the transparent voice overlay; the overlay
starts a hold and uses VAD plus a bounded release because the system consumes
the matching key-up edge.

Android TV disables the generic `ROLE_ASSISTANT` request UI (`RequestRoleActivity`
reports "Role is not requestable"), its Default apps -> Digital assistant app
path crashes because `android.settings.VOICE_INPUT_SETTINGS` has no handler,
and the specific `DefaultAppActivity` requires `MANAGE_ROLE_HOLDERS`. Vrooli
setup therefore assigns the role with
`adb shell cmd role add-role-holder --user 0 android.app.role.ASSISTANT <package>`.
The Portal `Assistant button` setting defaults on. Turning it off disables
Portal's own `VoiceAssistActivity` component, which makes RoleManager fall back
to the default Google Assistant role automatically and restores native `219`
handling (verified); turning it on re-enables Portal's component and requires
Vrooli setup to reassign the role. Portal never changes another app's role,
requests an accessibility key filter (the Home override service keeps
`canRequestFilterKeyEvents="false"`), changes device policy, or scans Bluetooth
devices; `BLUETOOTH_ADMIN` remains maxSdkVersion 30 only for the exported
accessory pairing launch. System AutoPair's pairing hint is superseded by the
operator's completed pairing and the launcher-owned Voice remote flow.

## Native interaction and unified libraries — 2026-10-23

The operator replaces separate All apps/Favorites/TV-ready modes with one list
per library: favorites alphabetically, then other apps alphabetically. Preserve
Home's favorite-first recency ordering. Use the same corner-star asset on both
card types, and omit TV-control qualification labels from cards. Search and
actual stopped/offline state remain meaningful.

Returning to the launcher means returning to the last selected page. Android
Home intents and restored focus must not select Home implicitly. Remote
Left/Right selects adjacent tabs directly; the Home tab explicitly selects Home.
Retain page views across switches, prepare cold pages during idle time, and
perform installed-app/network work off the input thread. One centered native
opening overlay covers route resolution and WebView startup. Physical Home
routing still uses the existing override; it gains no permissions. Evidence and
the retained rejected focus approaches are in android-tv/README.md.

## Approved staged direct access and host ownership — 2026-10-22

After the visual explanation, the operator approved direct LAN access through
project setup, then discovery/reconnection and trusted HTTPS. The pending-choice
language in the earlier research records is historical. The successful localhost
preview used temporary ADB reverse; daily operation must work independently.

The control plane now owns an optional parameterized local-service safeguard and
closed broker action family. Installed policy selects a device IP/interface and
scenario UI listener; callers supply only the binding ID. The broker derives the
live port and validates the running owner rather than accepting arbitrary ports.
IP admission is not authenticated device pairing. Portal continues to own its
catalogue, gateway and connection policy. No root/network repair moves into the
launcher or Device Control.

Full setup preview exposed unrelated pending host work, so a focused
`vrooli setup broker` operation reuses the existing project setup elevation
child. It updates only broker/policy artifacts and preserves other setup state.
Administrator authentication must occur in an operator terminal. The automated
attempt failed at that boundary before applying host rules; no replacement
authorization grant or plaintext password channel is introduced.

## Favorite-first refinement and setup boundary — 2026-10-22

The operator superseded recent-first Home ordering: favorites precede all other
shortcuts, with recency applied independently within each group. Keep the bounded
strip and both library destinations. Remove duplicate page headings and control
instructions. Settings uses a category rail and detail pane; address changes
belong in a focused dialog. Daily22 implements this scoped refinement without
changing Home override capabilities.

The operator rejected one-off elevated firewall commands. They were never
applied and are superseded. Host admission must follow project setup and the
control-plane safeguard/broker model; machine-specific values belong in typed
operator configuration. Portal and Device Control do not own host repair.
Research confirms that safeguards can already be declared by scenarios/resources
and consume validated operator-state parameters. Existing Bridge and cloud-edge
firewall identities are not substitutes for local-service admission.

The historical recommendation was trusted HTTPS on Portal's existing gateway with
setup-managed scoped admission, certificate lifecycle and home hostname
resolution. A shared stable ingress is an alternative when broader demand
justifies it. These networking choices, pairing/authentication and travel fallback
were later approved as staged work; see the current ownership decision above.
Certificate lifecycle, pairing and authenticated travel remain unqualified.
The comparison, exact owner paths and acceptance conditions are in
[`../../android-tv/README.md`](../../android-tv/README.md#portal-host-setup-research--historical-proposal).

## Daily launcher convenience and route discovery — 2026-10-22

Extend the operator-approved Horizon interface with native long-press app
options, persistent favorite stars, focus-selected tabs and icon input cards.
Android owns app-info/force-stop and uninstall confirmation. The launcher does
not gain shell privileges, device-admin privileges or new accessibility powers.
Keep the native source visible despite the root executable-name ignore rule.

Portal owns the local gateway and DNS-SD projection of its current UI port;
reuse `mdns-go`, the existing application catalogue and shared child proxy.
Android NSD supplies bounded endpoint hints. Validate the protocol before route
promotion, preserve navigation focus during refresh, and never switch an open
experience's route. Same hostname and successful TLS/catalogue verification
support automatic HTTPS port updates; DNS-SD alone is not host authentication.

The operator explicitly preferred HTTPS with the simpler LAN approach as a
fallback. Accordingly, daily21 adds an opt-in RFC1918 IPv4 HTTP route with
visible unencrypted labeling. This supersedes the earlier daily HTTPS-only
implementation constraint; it does not supersede HTTPS preference or the
prohibition on automatic downgrade after certificate/authentication failures.
Native origin validation and WebView subresource policy bound cleartext use.
HTTP cannot establish cryptographic host identity or browser voice readiness.

Direct TLS uses configured certificate/key files in the existing UI listener;
partial or broken TLS configuration fails closed. Certificate issuance, DNS,
firewall administration and general scenario LAN admission remain host/control-
plane concerns. The fresh physical LAN timeout is retained; no host firewall
implementation, root credential, permanent ADB route or VPN lives in Portal.

This document records durable decisions and tradeoffs future agents
should not accidentally relitigate.


Use this document when a choice:

- affects multiple files or future agents,
- rejects a plausible alternative,
- changes architecture, deployment, data, security, monetization, or
  testing direction,
- needs a revisit trigger.

Routine implementation log entries belong in [`PROGRESS.md`](PROGRESS.md).
Known unresolved issues belong in [`PROBLEMS.md`](PROBLEMS.md).

## Decision Log

| Date | Decision | Context | Consequences | Revisit Trigger |
|---|---|---|---|---|
| 2026-07-05 | Use the generated `react-vite` scenario documentation contract. | Scenario scaffold was generated from the template. | Docs start with stubs and maturity metadata in `docs/manifest.json`. | Revisit when scenario adopts a different template or doc contract. |

## Superseded Decisions

| Date | Superseded Decision | Replacement | Details |
|---|---|---|---|
| None yet. | n/a | n/a | Add when a durable decision is replaced. |

## Cross-References

- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system decisions
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved drift and debt
- [`PROGRESS.md`](PROGRESS.md) — completed work history

## TV home-first route direction — 2026-10-22

The operator requires direct home access by default and a saved secure-domain
fallback for travel. Separate connection routes from Portal capability profiles.
Use a paired host identity, a bounded home probe, and visible remote sign-in;
do not equate a private IP/SSID/HTTP 200 with home identity or replay writes on
another route. TV localhost is a development reverse endpoint, not the host's
ordinary network address.

Reuse `api-base`'s existing `createScenarioProxyHost` in Portal's UI gateway
for selected application pages, assets, APIs and sockets. App Monitor supplies
an existing integration precedent but was not running in this investigation.
Do not create a private proxy in Device Control or another launcher repository.
Gateway route context must be canonical across API URL resolution and clients;
current native origin validation and sibling-port resolution do not yet cover
proxy base paths or two-label `.local` hosts. Prefer trusted local HTTPS for
browser voice; split DNS is an optional ingress decision, not implemented here.

This is a recorded design direction, not delivered auto-fallback. Revisit after
local gateway/TLS, authentication, native route selection and repeatable physical
qualification pass. Preserve local navigation failures and microphone/Assistant
unknowns. Research evidence is recorded in the existing Drive experiments tab.

## Native TV preview and application gateway — 2026-10-22

Deliver the selected Horizon design as ordinary Android Views in Portal's
existing android-tv source. Native theme, focus/navigation state and bounded
artwork loading are separate classes; one WebView exists only for the selected
experience. Keep stock Home and Assistant selected. The build and device owners
remain Scenario to Android and Device Control. No extra repository, Compose
migration, Device Control product UI or daily ADB dependency is introduced.

Project product names and applied icons from existing scenario declarations;
retain scenario IDs as control identities. Suppress explicitly marked template
artwork. Nooch currently has a wordmark and placeholder public PNGs, with no
approved mark located in Brand Manager; the TV uses a wordmark rather than
presenting the gray placeholder as branding. The operator explicitly accepted
this wordmark for now in the active conversation. Brand Manager remains the owner
for a real approved Nooch mark. Aquila reuses its existing applied asset.

Native clients opt into relative gateway URLs through ApplicationCatalogService;
other callers retain direct URL behavior. Portal mounts api-base's shared host
proxy for child HTML, assets, APIs and sockets. Child browser routers must use
the injected primary proxy path as basename. Nooch's localized routing repair
keeps the direct phone route intact. Shared HTML injection must decode upstream
compression and remove stale content encoding, length and byte validators;
streamed and cached gzip/deflate/Brotli regressions now enforce that contract.

Favorites initially seed Aquila and Nooch, while preserving explicitly saved
preferences, including an empty list. All apps is an exploratory inventory;
none acquires a TV-ready label from runtime availability or one page render.
Home-first automatic route selection, paired identity, local TLS and authenticated
travel remain separate implementation gates. Revisit this architecture only
when measured TV feedback identifies a boundary this design cannot support.


## Optional daily Home override and evidence boundaries — 2026-10-22

Use the operator-approved daily-only accessibility route while retaining stock
Google TV, Setup Wizard and Assistant. Preserve the exact prior Home component;
route only its activity event, retaining one transient stock-visible boolean
from window metadata. Never retrieve screen nodes/text, filter keys or perform
gestures. Requested permission, live binding, effective Home and package-manager
default are distinct states. Pause persists before opening stock and stops the
foreground lifetime. New-boot and wake handling are bounded; normal same-boot
reconnection must not hijack another app. No polling host watchdog.

On Android11, never declare or dynamically add an accessibility package filter
that later needs clearing: the platform accumulates it. Gate paused event delivery
with eventTypes instead. Verify the compiled resource and actual policy in the
existing native build owner. Keep launcher behavior/status in Portal, generic
read-only target-scoped observations and actuation in Device Control, and stable
signed immutable channels in Scenario to Android. A passing Home or standby check
cannot establish reboot persistence; the daily17 reboot failure remains open.
