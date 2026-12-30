# Device Control desktop companion

## Open a linked computer

In Device Control, select a computer in **Devices → Desktops**. To add one,
choose **Connect → Desktop display → Another computer**.
In Web Console, open **Desktop** on the paired computer. A readiness check
requires no screen capture. Confirm sharing with the paired user before
selecting **Start companion**. Viewing and input are separate actions.

## What setup owns

The Device Control companion is the user-session component of the
`device-control-desktop` managed service. Bridge owns authenticated delivery,
activation and readiness. The local account owns screen permission. Seeing
**Online** only confirms the Bridge connection.

| Computer | How the helper becomes available |
| --- | --- |
| Windows x64 | A verified full setup with the matching signed companion offers **Desktop availability** in Onboarding. The minimal look-only connection cannot enable it. |
| Linux | Local setup can install the user socket for GNOME or KDE Wayland when Device Control is selected. X11 has a separate [Linux setup](#linux-desktop-companion). |
| macOS | Select `--desktop-companion` during Bridge onboarding or configure a [desktop link](../../../vrooli-bridge/docs/operations/RUNBOOK.md#macos-desktop-activation). Review Screen Recording and Accessibility for the paired account. |

### Windows

Start the installed companion through Bridge in the paired Windows account,
signed in without elevation. **Don't allow** is the default. Closing the
prompt or pressing Esc grants nothing. **Allow this session only** ends
when the helper closes. **Always allow for this pairing** remembers the
current account's choice for the main screen. A different controller key,
node ID or Windows account requires a new approval.

Remembering the choice does not install a service or open a desktop. The
helper still has to start in the signed-in session and answer a readiness
check over the private local connection. An approved, reachable helper can
offer main-screen viewing and input. The operator opens a session separately.

If the helper does not answer, check the status with
`vrooli-bridge companion inspect <node-id> --json`. A stopped process, an
unapproved session and a failure to open the private listener have distinct
status codes on current builds. Older agents can report only
`companion_probe_failed`. That result cannot identify a pending prompt.
On the laptop, `device-control-companion.exe --preflight` checks the native
desktop without opening a session. It does not verify the Bridge connection,
saved choice or private listener.

**Stop sharing** clears the remembered choice. To revoke locally, close the
companion and run `device-control-companion.exe --forget-sharing`.
Closing the window alone ends the current session and retains the choice.

## macOS and minimouse qualification

This check requires the Mac owner's explicit approval for the named node,
account and display. Use an empty test login with a disposable window that
changes color on a button click or Enter. Keep personal screens, accounts and
clipboard data out of the check. If the node is offline or the user has not
shared the display, leave it untouched.

1. Confirm that the Bridge node is online and has a verified control-plane
   pin. Follow the [Bridge activation instructions](../../../vrooli-bridge/docs/operations/RUNBOOK.md#macos-desktop-activation)
   to inspect the companion, verify the native build and activate it only
   after consent. Use the target's active GUI user and display `main`.
   The Bridge agent and companion communicate over the same user's private
   socket. The agent's presence-only mode needs an explicit desktop opt-in.
2. For a linked Mac at the login window, follow [remote sign-in](../../docs/guides/portal-desktop-owner.md#when-a-screen-locks). Only the owner should submit a password. Verify cancellation and refusal without automatic retries. Hold the native stream unavailable and confirm the temporary viewer remains usable. Restore the native stream and confirm that a live frame replaces Screen Sharing. A status response or an empty form alone cannot establish that sign-in worked.
   In Web Console open **Settings → Devices → approved Mac → Details → Desktop**.
   Inspect readiness before starting a viewer. This preflight checks session,
   display, permission and encoder availability without capturing pixels or
   reading clipboard content. The Mac user handles Screen Recording and
   Accessibility prompts locally. The LaunchAgent searches `/opt/homebrew/bin`
   and `/usr/local/bin` for FFmpeg with libvpx VP8 support.
3. On the shared test display, attach as an observer. Confirm that the viewer
   shows the test window and that input requires control. Check HTTPS frames
   and, only on an approved peer route, WebRTC. Take control, click the test
   button and press Enter. Check that each action changes the displayed color
   once. Measure from user action to visible change for each transport.
4. Pause the preview before sensitive input. Confirm that viewers stop seeing
   fresh content. Release control and confirm the released lease cannot send
   input. Close the viewer and reconnect with a new session. Have the Mac
   owner lock the test session and confirm that capture and input stop.
   After unlock, check the selected monitor and acquire fresh control.
5. Close the session and inspect readiness. If this was a temporary activation,
   obtain consent to revoke it and check the typed receipt. Removal is a
   separate owner decision. Keep only versions, timings, result codes and
   redacted session references.

The Linux qualification covers the private signed Bridge route, isolated X11
capture, authorization and revocation, virtual WebRTC, independently decoded
VP8 and portable Darwin builds. Native Apple SDK linkage, ScreenCaptureKit,
TCC permission prompts, Retina scaling and real Mac latency require the opt-in
hardware check above.

## Linux desktop companion

For a Wayland login, build the Linux companion and install it from the desktop
account with `install-linux --wayland <binary> active-user gnome` (or `kde`).
The host control plane must include `vrooli host desktop-session
--wayland-user-peer`; GStreamer needs `pipewiresrc`, `videoconvert`,
`videoscale`, and `fdsink`, and VP8 encoding needs FFmpeg with libvpx. The
desktop portal asks the user to authorize the selected monitor and input.

Normal project setup checks these media capabilities in a local GNOME or KDE
Wayland login. On apt, dnf and pacman systems it can repair missing packages
through an already running setup privilege worker. Otherwise setup lists
unverified requirements and continues without requesting elevation.

Run `make -C scenarios/device-control companion-portability` to compile Linux,
Windows and macOS entry points without installing them. This checks build
compatibility only. Darwin capture requires a native CGO build. Windows
capture requires an active, unlocked, unelevated user session.

Readiness, capture and service activation never request a new Wayland grant.
Choose Open in the full desktop viewer to request sharing and approve
any compositor dialog. Browser extension sessions do not use this path.
On the first connection, select a monitor. For control, enable **Allow
Remote Interaction**. If GNOME offers **Remember This Selection**, keep
it checked for reuse and choose **Share**. On RemoteDesktop v2, the standard
active-user service and the locally enrolled Studio helper each request
their own permission until revoked. The desktop
decides whether to allow it. Revoke sharing in the desktop's permission
settings. The helper rotates the one-use restore token in the desktop user's Vrooli
credential store after a successful screen and control grant. A view-only
selection leaves the next control request free to ask. The helper separates grants by
signing key and authenticated actor. A local Studio turn stays separate
from a Portal account even when the installation supports both. Bridge receives no token.

Set `VROOLI_DESKTOP_REMEMBER_SHARING=0` in the companion service environment
to limit new requests to the running login. A locked or unavailable store
also falls back to the current session. The portal may ask again.

Each grant is bound to the active login; a changed login closes the old grant
before a new one can be admitted. Clipboard transfer is unavailable. Wayland
capture uses manual preview privacy: pause the preview before opening a
protected field. Run `ops/desktop-companion/check-gnome` to exercise real GNOME and
PipeWire in a nested login. It tests cancellation, viewing, input, release
and reconnection with no second chooser for the companion and Studio.
Run `ops/desktop-companion/check-gnome --owner` to exercise a Portal-ready
installation. This uses a disposable GNOME keyring and the signed local
helper. It opens one preview and two control sessions with one chooser.
Physical devices, other portal versions and KDE require separate checks.
The current pointer mapping requires the portal's optional logical stream
`size`; a portal that omits it cannot yet provide this companion's video and
input session, even if screen sharing was approved.
The source candidate supports lease-bound browser pointer lock and relative
mouse input on Wayland. The viewer and companion must both include that
contract; first-person game camera control has not yet been qualified live.

The companion binds an explicitly selected local X11 display and verifies its
logind session through the Vrooli host inventory before observing or applying
input. Its user service is socket activated and accepts local calls at a
mode-0600 Unix socket. Bridge remains the remote authorization boundary.

Build with `GOOS=linux make -C scenarios/device-control companion-build`.
Run `install-linux` from the desktop account with the resulting executable,
the numeric display, the existing private Xauthority path, and either the
exact logind session ID or `active-user`. The latter resolves the current
graphical login for the same UID and still checks that its X server is the
approved display. It supports a replacement logind ID after logout or reboot.
If the display number or authority path changes, re-run installation with the
new values. A locked or inactive session refuses access.

When the Bridge agent runs in presence-only posture, opt in to the exact
desktop protocol with `VROOLI_BRIDGE_DESKTOP_COMPANION=1` in its user service
environment. This leaves general scenario requests, shell jobs and
provisioning restricted. The agent must have a verified control-plane pin.

Use **Web Console → Settings → Devices → approved computer → Details → Desktop**.
The Linux companion offers same-origin HTTPS frames for phone or tunnel
connections and WebRTC for networks with a viable peer route. Device Control
owns the session, input lease, and frame lifecycle in both cases. The
on-screen typing field sends printable ASCII to the focused desktop field and
clears after submit. X11 offers clipboard transfer only when the desktop
grants that capability and the browser permits the requested action.
Wayland does not offer clipboard transfer.

### Check the desktop session

1. Use an explicitly shared test login and a blank window that visibly
   responds to a click. Open **View only** and confirm that a click has no
   effect. Select **Done**, then **Open with WebRTC** on the same display.
2. Wait for the first live image. Web Console sends the offer before its
   network candidates. The companion starts capture when the peer connects.
   A displayed round-trip time measures network transport. Measure input
   response separately from pointer release to the first changed pixels.
3. In **More desktop options**, choose **Pause desktop capture** before
   private entry. Check that the preview disappears. Resume, then choose
   **Release control**. Observe mode must ignore clicks. Choose **Take
   control** to obtain a fresh lease.
4. Lock the test login while viewing. The companion retires the session
   and releases held keys. The viewer removes the previous image when
   the data channel closes. Unlock locally and choose **Reconnect**.
   A revoked lease requires closing the session and opening a new one.
   Check the selected display and control status before continuing.
5. Select **Done**. If cleanup is pending, retry closing that same session
   before starting another. A new controller remains blocked until the
   companion can confirm that held input was released.

Inspect with `systemctl --user status vrooli-desktop-companion.socket
vrooli-desktop-companion.service`. To withdraw access, stop the service and
disable its socket. A fresh connection after restart requires a new lease.

### Verify the live Wayland login

From the repository root on an unlocked Wayland desktop, check that the CLI
on the companion's PATH supports the login probe. Both lines must describe
the same active local login with fresh observation times.

```sh
printf 'check\ncheck\n' | vrooli host desktop-session --session-id active-user --wayland-user-peer --stdio --json
(cd scenarios/device-control/api && DEVICE_CONTROL_TEST_WAYLAND_LOGIN=1 go test -count=1 -v ./internal/desktopcompanion -run '^TestLiveWaylandLoginProbe$')
```

An unknown flag means the installed host CLI and the companion disagree.
To check a checkout without replacing the shared host bundle, build
`go build -o "$stage/vrooli" ./cmd/vrooli` in a private temporary directory
created with `stage=$(mktemp -d)` and prepend that directory to PATH for the
test. The probe reads host facts only. Screen sharing and input still require
the compositor grant and the appropriate desktop session authority.

The private Device Control helper also checks the exact login from its
bootstrap against the active Wayland peer. The helper requires a numeric or
otherwise exact logind ID. The companion's dynamic `active-user` selector is
not a valid helper binding. To verify acceptance, mismatch rejection and probe
cleanup, run the following from the repository root with your current login
ID and compositor (`gnome` or `kde`).

```sh
(cd scenarios/device-control/api && DEVICE_CONTROL_TEST_WAYLAND_SESSION="$XDG_SESSION_ID" DEVICE_CONTROL_TEST_WAYLAND_BACKEND=gnome go test -count=1 -v ./internal/native/wayland -run '^TestLiveWaylandHelperLoginBinding$')
```

If your shell lacks XDG_SESSION_ID, use the graphical session ID from
`loginctl list-sessions`. An empty test session ID skips the live check.
