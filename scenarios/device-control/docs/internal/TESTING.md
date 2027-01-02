# Device Control testing

Start with the [test authoring standard](/docs/testing/UNIT-TEST-AUTHORING.md) and [execution guidance](/docs/TESTING.md). Use focused checks for the contract being changed. Test Genie owns scenario suites. The [shared recipes](/scenarios/template-manager/docs/internal/TESTING-RECIPES.md) cover API, UI, CLI, cancellation and workflow replay.

Commands below start in `scenarios/device-control` unless a platform section says otherwise.

## Behavior and workflow fixtures

The [Gherkin cases](../../api/internal/control/features/) use [a fresh world per scenario](../../api/internal/control/features_test.go). Add a case for a user-visible transition and its recovery. Use Go tests for transport details and fixtures with clocks, processes or credentials. The program runtime has an isolated [workflow contract test](../../.vrooli/program-runtime/tests/test_workflows.py).

```bash
(cd api && go test -mod=readonly ./internal/control -run '^TestFeatures$' -v)
python3 -I .vrooli/program-runtime/tests/test_workflows.py
```

## Desktop acceptance

Use the smallest check that reaches the changed path. A compile check proves build compatibility. A fixture proves behavior at its tested boundary. A physical target needs an approved test login and a recorded observation on that specific platform.

| Check | Evidence required |
|---|---|
| [Studio setup](../../api/internal/surfaces/desktop_setup_test.go) and [desktop confirmation](../../api/internal/desktophelper/prompt_linux_test.go) | A direct local browser can check an eligible login without a grant. Only the person’s confirmation creates an owner. A decline, invalid login, changed pin, remote proxy or agent creates nothing. |
| [Signed local owner](../../api/internal/control/desktop_proxy_test.go) | No observation on inventory reads, one exclusion lease, explicit consent, sanitized refusals, fresh frame revision for input, clean disconnection |
| [Reviewed desktop turn](../../api/internal/control/desktop_agent_linux_test.go) | The exact approving tab stays live. A competing viewer, reused frame, wrong turn or device credential cannot authorize input. Takeover cancels a waiting effect. Revoke, expiry, lock and disconnect release the turn. |
| [Studio](../../ui/src/live/control.test.tsx) and [stream watcher](../../ui/src/live/connection.test.ts) | One deliberate request per portal prompt, no automatic fallback on denial, input blocked until fresh pixels, release after a late claim |
| [Transport](../../api/internal/desktopwebrtc/session_test.go) | Separate observer and controller authority, stale epochs rejected, held input released, closure drains pending work |
| [Native backend](../../api/internal/native/host/input_test.go) | Motion causes no click, one click posts down and up, command text travels through standard input, revocation discards pending capture |

```bash
(cd api && go test -mod=readonly -race ./internal/control ./internal/sessions ./handlers/deviceworkspace \
  -run '^Test(DesktopOwnerProxyKeepsGrantInternalAndReleasesLease|DesktopSharing.*|LocalDesktopAdmissionSharesDeviceExclusionAndRevocation)$')
(cd ui && pnpm exec vitest run src/live/control.test.tsx src/live/connection.test.ts)
```

### Passwordless Linux setup

Run these checks against private fixtures. The X11 test needs Xvfb, Zenity and xdotool as an unprivileged user. It creates the only authenticated display the test can use and verifies both dismissal and approval. Only the host login facts are simulated. The compositor test uses its own D-Bus daemon. Check the verbose output for skips before reporting either result.

```bash
(cd api && go test -mod=readonly -v ./internal/desktophelper ./internal/native/wayland ./internal/surfaces \
  -run '^Test(LocalEnrollment.*|SetupBindsJustOneCompositorAndRejectsOwnerChanges|DesktopSetupOnlyAcceptsIndependentLocalStudio)$')
(cd ui && pnpm exec vitest run server.test.js src/devices/Connections.test.tsx -t desktop)
```

For an opt-in check on a disposable Linux account, follow [Connect this computer](../guides/portal-desktop-owner.md#connect-this-computer-in-studio). First decline the question and verify the desktop stays disconnected. Request again and leave the confirmation visible for at least 16 seconds. Confirm before 30 seconds, verify **Open desktop** appears and check that no frames arrive before opening. Release control and close the view before signing out.

For portability only, use `make companion-portability`. Its Darwin builds omit the Apple SDK bindings. Keep real equipment offline until the owner chooses a target and authorizes its use.

### Desktop agent handoff

Use an unprivileged Linux test host with Xvfb. The signed helper fixture creates a private display and synthetic login. The approval result and assignment are local fixtures. The separate native prompt and GNOME checks verify the actual dialogs. No model or hardware is required.

```bash
(cd api && go test -mod=readonly -race -count=1 -v ./internal/control ./internal/desktophelper ./internal/sessions \
  -run '^Test(DesktopAgentRequiresConsentAndOneObservedFramePerEffect|ReadRegistrationUsesCurrentEpochAndRefusesStoppedGeneration|SignedDesktopTransferCannotReplaceSharedScreen)$')
(cd cli && go test -mod=readonly ./domains/control -run '^TestWorkspaceAgentDesktop')
(cd ../agent-manager/api && go test -mod=readonly ./internal/handlers ./internal/orchestration \
  -run '^TestDeviceTarget(GrantForNormalWebConsoleLauncherAttachment|AuthorityUsesCurrentWorkspaceRunAndExactReceipt)$')
```

### Isolated GNOME Wayland

Use `--setup` for the native enrollment prompt with Zenity. It declines once, approves once, and verifies that approval creates only a private Studio owner. Use `--handoff` for a separate native approval of a synthetic run after one compositor screen selection. The signed helper must continue the same stream through a primary click and Enter, observe both color changes and reject the former controller after takeover. The default command tests screen sharing and input separately.

```bash
ops/desktop-companion/check-gnome --setup
ops/desktop-companion/check-gnome --handoff
ops/desktop-companion/check-gnome
```

This [launcher](../../ops/desktop-companion/check-gnome) runs a private GNOME Shell, D-Bus, PipeWire, WirePlumber, GTK window and Xvfb under Bubblewrap. It excludes the host home, desktop sockets, hardware and network. The login check uses a fixture. The chooser, capture and input use the compositor. Never execute its internal commands separately against an existing display.

Use an unprivileged Linux host with private user namespaces, GNOME Shell 46, the GNOME XDG desktop portal, `dbus-daemon`, `gdbus`, PipeWire, WirePlumber, GStreamer with PipeWire support, `xvfb-run`, `xauth`, `xdotool`, Mesa software rendering and Python 3 with GTK 4 introspection. The fixture uses a fixed 800 × 600 nested display and GNOME 46 chooser positions. Treat a different chooser layout as an environment mismatch and inspect only the isolated fixture.

All five phases of the default check must pass. Cancellation produces no frame. Observation rejects input. A request for control with view-only permission fails. The authorized companion captures a visible color change after one click and another after Enter. The helper backend independently captures the click. The first-frame measurement includes the simulated wait for the chooser. Later measurements end at the received frame, before any browser renderer.

### Approved GNOME or KDE login

Run only in a graphical terminal of the disposable test account. Use the installed host CLI and Python 3. The [preflight script](../../ops/desktop-companion/check-wayland) rejects another session or compositor. Choose the matching command.

```bash
ops/desktop-companion/check-wayland "$XDG_SESSION_ID" gnome
# On KDE Plasma
ops/desktop-companion/check-wayland "$XDG_SESSION_ID" kde
```

The check builds the companion and helper from this checkout. It verifies the login and a private temporary discovery RPC. It cannot grant input or start sharing. The expected state is `permission_required` with `wayland_portal_consent_required` and both capture and input false. An active portal must advertise monitor sources, pointer and keyboard. A dormant service may still require activation on open. Distinguish `wayland_session_inactive` from `wayland_portal_unavailable`. Check the active login first, then the portal backend and PipeWire.

To qualify the installed path, follow [signed owner setup](../guides/portal-desktop-owner.md) for Studio or the [Bridge companion instructions](../../ops/desktop-companion/README.md#linux-desktop-companion) for Web Console. Run the [operator checks](#operator-checks) on each compositor. Passing the isolated GNOME fixture leaves a real KDE chooser and logind binding unverified.

### macOS and minimouse

Use the approved Mac locally. An unavailable or unshared Mac remains untested. The first command uses synthetic fixtures, builds with CGO and checks the Mach-O framework links and digest. It requires Go, Xcode Command Line Tools and an Apple SDK with ScreenCaptureKit.

```bash
ops/desktop-companion/check-macos
```

With the local owner's permission, use the **installed executable** for preflight. macOS permissions apply to that process. The check reports readiness without opening a listener, capturing pixels, reading clipboard contents or triggering a permission request.

```bash
ops/desktop-companion/check-macos --preflight "$HOME/.vrooli/bin/device-control-companion"
```

Run preflight from the approved GUI login. [Quartz reports the caller's session](https://developer.apple.com/documentation/coregraphics/cgsessioncopycurrentdictionary%28%29).
For a remote check use `vrooli-bridge companion inspect "$NODE_ID"`. It asks
the installed GUI LaunchAgent over the paired user's private socket. The
Bridge app can remain online while the console is at the login screen.

| Report | Next local check |
|---|---|
| `native_build_required` | Rebuild natively with the Apple SDK and CGO |
| `no_aqua_session`, `mac_console_inactive` | Use [Sign in to Mac](../guides/portal-desktop-owner.md#when-a-screen-locks) on an eligible desktop link or sign in locally |
| `mac_console_mismatch` | Switch back to the paired Mac account |
| `mac_console_unverified` | Check that the companion runs as the paired user and retry inspection |
| `mac_session_unverified` | Check the paired GUI session and restart its companion |
| `screen_locked` | Use the paired Mac’s Apple Screen Sharing session or unlock locally |
| `no_display`, `display_size_unsupported` | Connect or wake the main display, or reduce its resolution if its size is unsupported |
| `screen_recording_required`, `accessibility_required` | Let the Mac owner decide each permission in System Settings for that companion |
| `vp8_encoder_unavailable` | Verify FFmpeg has libvpx and is on the LaunchAgent path |

Follow [Bridge activation](../../../vrooli-bridge/docs/operations/RUNBOOK.md#macos-desktop-activation) only with explicit authorization for that registered, pinned node. A presence-only node needs the separate desktop opt-in. Keep general jobs disabled. Use display `main`, then verify Retina coordinates, HTTPS frames and, on an approved peer route, WebRTC. Include the operator checks below. A readiness report alone cannot verify ScreenCaptureKit output or Quartz input.

### Windows UI Automation

Windows has a local UI Automation fixture. Its companion preflight returns `windows_transport_unavailable`. A remote Windows viewer remains unqualified. To prepare a portable x64 fixture on a build machine, compile the [Windows-only test](../../api/internal/native/host/uia_windows_test.go) without running it.

```bash
stage=$(mktemp -d)
(cd api && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -mod=readonly -c \
  -o "$stage/device-control-uia.test.exe" ./internal/native/host)
sha256sum "$stage/device-control-uia.test.exe"
```

On an approved **disposable Windows desktop**, compare `Get-FileHash .\device-control-uia.test.exe` with the recorded SHA-256 before proceeding. Use a fresh PowerShell terminal with the fixture in the current directory. The test starts and closes its own WinForms process. It restricts UI Automation to that process, refuses an incorrect PID, excludes a synthetic password control and reads back quoted Unicode.

```powershell
$env:DEVICE_CONTROL_TEST_UIA = '1'
try {
    & .\device-control-uia.test.exe -test.v -test.run '^TestWindowsUIALiveEditor$'
    if ($LASTEXITCODE -ne 0) { throw 'UI Automation check failed' }
} finally {
    Remove-Item Env:DEVICE_CONTROL_TEST_UIA
}
```

Confirm the named test printed `PASS`. A skipped fixture provides no native evidence. Remove only the disposable test executable after use. Leave system PowerShell policy unchanged.

### Operator checks

1. Open [test-window.html](../../ops/desktop-companion/test-window.html) as a local file in a fresh, account-free browser on the disposable display. Close every other window. The fixture makes no network requests.
2. On Wayland cancel once, verify capture stops without a repeat prompt, then explicitly choose a view-only grant. Confirm the viewer cannot send input. On the Mac, verify observation before requesting control.
3. Take control with the local owner's consent. Sharing may need a new local confirmation. Move over the button and confirm both counters stay at zero. Click once for green and `Clicks 1`. Press Enter for orange and `Enter 1`. Reload to reset.
4. Record time to first visible frame separately from time between each input and its visible color change. State whether timing ends at received pixels or rendered pixels. Never use a command acknowledgment as the end time.
5. Release control, close and reopen. Verify the old controller cannot send input. Revoke sharing or lock the test login and verify fresh frames stop. Recheck permission before reconnecting. Close the fixture and retire only the sessions that were started for this check.
6. Keep versions, transport, applied grant, elapsed times, result codes and cleanup outcome. Exclude screen contents, account identifiers, clipboard contents and private socket paths.

Select a [user journey](../concepts/FLOWS.md) and prove both its success and the refusal that protects the next resource. Exercise the actual entry point, including a fresh local visit when changing the workspace.
