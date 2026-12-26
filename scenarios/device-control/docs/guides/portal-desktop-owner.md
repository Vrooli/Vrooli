# Connect a desktop

## Open a linked computer

Choose a computer in **Devices → Desktops** or open **Desktop** on the same machine in Web Console. The first screen checks readiness without opening your display. **Online** means Bridge can reach the computer. Someone may still need to sign in.

- **Waiting for sign-in** — on a linked Mac, choose **Sign in to Mac**. Other computers need an active login. Leave the panel open. It checks every 12 seconds while visible and when you return. **Check now** inside the monitor checks immediately.
- **Screen access needed** — on a Mac, allow the companion under **Privacy & Security → Screen & System Audio Recording**. **Accessibility** controls input separately. Your Mac may ask you to reopen the companion.
- **Setup needed** — start the companion for the linked login. See the [desktop companion guide](../../ops/desktop-companion/README.md) for platform checks and how to stop sharing.
- **Reachable** — choose **View only** or **Open with control**. You can release control and continue watching.

To add a computer, choose **Connect → Desktop display → Another computer**. Pair by code if you are at both machines. Use **SSH** for a supported computer you already administer. Review the machine and account before linking. The [Bridge guide](../../../vrooli-bridge/docs/operations/RUNBOOK.md#macos-desktop-activation) covers managed connections and upgrades.

### When a screen locks

On a linked Mac, choose **Sign in to Mac**. Check the account shown. Enter the password that unlocks that Mac and choose **Sign in**. Take your time typing. The connection to Apple starts when you submit the form. If the linked account has changed, the form clears before it sends anything to Apple.

Finish any remaining steps in the Mac window. You can use **Keyboard** on a phone. The window stays open for up to five minutes. Choose **End session** to close it.

If desktop control is ready, the viewer switches when the first frame arrives. If that fails, keep using Screen Sharing and choose **Retry desktop**. Ending a connection leaves the Mac in its current login state.

- **Allow this account** means Screen Sharing excludes the linked account. Ask the Mac owner to review **System Settings → General → Sharing → Screen Sharing → Allow access for**. See [Apple’s guide](https://support.apple.com/guide/mac-help/turn-screen-sharing-on-or-off-mh11848/mac).
- **Apple Screen Sharing declined this sign-in** means the Mac refused the request. Group membership alone cannot explain why. Pause before trying again. Choose **Check last sign-in** to check the most recent local refusal from the past 30 minutes without sending a password. The Mac compares the account names locally. A hidden or absent record leaves the cause unknown. No automatic retry takes place.
- If the Mac reports a different name, check the linked account with the computer owner. A matching name confirms only which account reached the Mac. Keep the form and account details private.
- **Check Mac permissions** appears when the Mac reports Remote Management settings. Open **System Settings → General → Sharing** on the Mac. Choose the info button beside **Remote Management**. Review **Observe** and **Control** for the linked user with the Mac owner. Leave unrelated accounts and the separate VNC password option alone. [Apple explains these permissions](https://support.apple.com/en-mt/guide/remote-desktop/apdfab787da/mac).
- A view-only setting or missing direct permission may explain a refusal. Access can also come from a group or a managed profile. When the app cannot confirm control, it leaves the cause open. Checking settings never retries a password or changes permissions.
- A temporary lock, required password change or account restriction comes from the Mac’s directory service. Resolve the indicated issue with the account owner before signing in again.
- **The connection closed** means the Mac did not confirm the result. Recheck the desktop before starting another session.
- If the Mac pauses sign-in, wait for it to allow attempts again. Never send a password or a screenshot of the form to an agent.
- **Check now** only checks readiness. The Mac must be running Bridge and Apple Screen Sharing. A startup disk waiting for FileVault unlock cannot run the Bridge helper.

For a physical Android phone, choose **Wake and unlock** if configured. The Android unlock profile applies only to that device. Windows and Linux need an active desktop session. Use an isolated browser or emulator for unattended work.

## Connect this computer in Studio

Use Device Control on the Linux computer whose desktop you want to share. The standard local service supports GNOME or KDE Plasma on Wayland and local X11. No terminal, account or password is needed for Studio.

1. Open the local Device Control address in a browser on the computer. Open **Devices**, choose **Connect** or **Connect a device**, then **Desktop display**.
2. Choose **This computer**. The automatic check verifies the active, unlocked login and the display server. It does not read the screen, send input, create a grant or link an account.
3. Review the detected desktop. Choose **Connect this desktop** or **Resume setup**. Confirm the native **Device Control** question on that computer within 30 seconds. Cancel any request you did not initiate.
4. Choose **Open desktop** when ready. X11 starts viewing when opened. On Wayland choose **Request screen sharing**. If Linux asks, select a monitor. For control in GNOME, turn on **Allow Remote Interaction**. If **Remember This Selection** appears above it, leave it checked for repeat use. Choose **Share**. Select **Take control** in Studio to send input.
5. Release control and close the view when finished. Cancelling the chooser, switching away or changing turns clears the live view. Studio requires a new frame before accepting input.

The local helper waits for setup, then connects during the same service lifetime. A private file at `$XDG_RUNTIME_DIR/vrooli-desktop-owner/owner.json` binds the current Linux login. Setup will never overwrite a different login, a Portal account pin or another deployment. The check and confirmation must come from the local Studio browser. A remote connection, agent, test instance or standalone package without this helper cannot enroll a desktop.

### Skip the next Linux chooser

The local Studio helper and the Bridge companion ask the desktop to remember your choice separately. Grant each only the access you want. GNOME can remember a monitor when you allow interaction and keep **Remember This Selection** checked. The local user and a linked Portal account have separate choices, even when they use the same Linux login. Closing a turn still releases the keyboard and mouse.

If the checkbox is missing, you can share for this turn. Enabling account linking in Portal should not hide the option. If Linux asks again, check that you are using the same account and that the desktop credential store is available. A view-only answer, a new Studio owner, an unavailable store, a revoked grant or a portal without persistent permission support can require another choice. Revoke the choice in the desktop’s permission settings. Running setup as root cannot answer the desktop chooser.

### Share one short desktop turn with a Web Console run

A local Studio desktop can be shared with a specific running Web Console agent. The person at the computer makes the decision. This option requires the standard Studio setup above. A Portal account, remote session or forwarded browser cannot approve a turn.

1. Close private windows and notifications. The run can see the **entire selected screen**. Ask the run to request your local desktop. A request alone gives it no screen or input access.
2. Open the desktop in Studio, take control and verify the live picture. On Wayland choose the intended screen and allow remote interaction. Stop recording before sharing.
3. Select **Review request**. Match the full run ID with the conversation. Choose **Review on this computer** and confirm the separate desktop question. If anything looks wrong, cancel. The question defaults to cancel.
4. Keep this Live tab visible and watch the pointer and key indicators. The run can click the primary button, use arrows, Escape and Enter for up to 60 seconds. It cannot type text, paste, drag or run a recorded desktop sequence through this turn.
5. Choose **Take control** before entering passwords, granting consent or handling an account decision. Closing or hiding the approving view, locking the login, losing the selected display or ending the assignment stops the turn. Another viewing tab cannot extend it. Returning control to the agent requires a fresh request and review.

The run requests access with `device-control agent attach host-desktop --json`. After approval it attaches again, checks the returned `agent_run_id` and uses that turn’s `control_id`. Each frame returns a single-use `frame_revision` valid for ten seconds. Re-observe before another effect. After an uncertain result, inspect the current state before deciding what to do. A Web Console run can use these commands with a new, private PNG path on this computer.

```bash
device-control agent frame host-desktop --control "$control_id" --out "$new_png" --json
device-control agent tap host-desktop --control "$control_id" --frame-revision "$frame_revision" \
  --x "$x" --y "$y" --width "$width" --height "$height" --json
device-control agent release host-desktop --control "$control_id" --json
```

For a navigation key, use `agent key` with the turn, a fresh revision and `--key` set to `up`, `down`, `left`, `right`, `back` or `select`. Keep frames local. Remove temporary copies after use.

### If the desktop does not appear

- **Open locally** means use the computer’s localhost address directly. A tunnel can reach the rest of Studio but cannot confirm desktop setup.
- **Login unavailable** means unlock the intended graphical session, return to it and choose **Check this computer** again. A forwarded display, an SSH session and XWayland cannot substitute for the active desktop.
- **No confirmation window** means check the desktop dialog utility. GNOME uses Zenity. KDE Plasma can use KDialog or Zenity. X11 also supports Xmessage. A decline or timeout creates no owner.
- **Screen sharing unavailable** means check the GNOME or KDE desktop portal, PipeWire and GStreamer for that login. Approval is always up to the person at the computer.
- **Helper unavailable** means wait for the local service to connect, then check again. If the problem persists, verify that the standard service includes its desktop helper. Other device types remain available.
- **A different setup exists** means return to its original login or ask the person who configured it to review it. Preserve its private files until any outstanding control session has ended.

## Advanced setup for Portal

The Studio setup above does not permit Portal account access. For an account-bound deployment, start with a fresh login and use the following administrator procedure instead. The [Bridge companion](../../ops/desktop-companion/README.md) serves remote Web Console desktops separately.

### Verify the selected login

Use Bash at the repository root. Check the exact login before selecting it. An SSH terminal may have a different ID. The login must be graphical, local, active and unlocked. The commands below inspect only the selected login.

```bash
session="${XDG_SESSION_ID:?open a terminal on the intended desktop}"
loginctl show-session "$session" -p Type -p Active -p Remote -p LockedHint
```

For GNOME Wayland, use `gnome` below. For KDE Plasma use `kde`. The host CLI must support `vrooli host desktop-session` with `--wayland-user-peer` and `--stdio`. The optional [login check](../../ops/desktop-companion/check-wayland) verifies the host CLI, portal and a temporary owner. It never opens a grant, captures pixels or sends input.

```bash
compositor=gnome
scenarios/device-control/ops/desktop-companion/check-wayland "$session" "$compositor"
desktop_args=(--session "$session" --wayland "$compositor")
```

For **X11**, skip the Wayland commands. Select the exact numeric display and its private authority file. Never bind XWayland as a substitute for the compositor.

```bash
desktop_args=(--session "$session" --display "${display_number:?select a numeric display}"
  --xauthority "${authority_file:?select the absolute private authority file}")
```

Optional semantic field control requires the local AT-SPI bus. Run `gdbus call --session --dest org.a11y.Bus --object-path /org/a11y/bus --method org.a11y.Bus.GetAddress` only when enabling that feature. For an address beginning with `unix:path=`, take the absolute path up to the next comma and add `desktop_args+=(--accessibility-socket "$bus_path")`. Omit the option if the address has another form. The helper pins the accessibility bus ID and checks the login again before accepting field operations.

Build the setup command in a private directory and run the read-only check. The result should show `login_verified` and, when selected, `accessibility_bus_verified`. On an active portal, the check also verifies that monitor capture and remote interaction are available. A dormant D-Bus service can start on the first approved sharing request.

```bash
stage=$(mktemp -d)
(cd scenarios/device-control/api &&
  go build -mod=readonly -o "$stage/device-control-desktop-helper" ./cmd/desktop-helper)
helper="$stage/device-control-desktop-helper"
"$helper" prepare-portal-owner "${desktop_args[@]}"
```

### Provision one Portal owner

Proceed only with permission to connect this account. Use the enrolled Bridge node ID. The default `host-desktop` ID reserves the local desktop without any hardware scan. If the same desktop already uses another Device Control ID, pass that exact ID with `--device` so both routes respect the same exclusion lease.

Wayland can confirm the first signed-in account on the computer using `/usr/bin/zenity`. For X11 or centrally managed accounts, replace `--confirm-on-desktop` with `--operator-subject "$subject"` using the exact verified account subject.

```bash
owner_dir="${XDG_RUNTIME_DIR:?use the graphical login}/vrooli-desktop-owner"
"$helper" prepare-portal-owner "${desktop_args[@]}" \
  --create "$owner_dir" --host "${node_id:?select the enrolled host}" \
  --confirm-on-desktop
```

Continue only if the helper reports `created` as true. It refuses to replace an existing directory. Preserve an existing owner's state until outstanding leases and cleanup are reconciled. A changed login or accessibility bus requires fresh setup.

Keep the host CLI installed. The standard service uses `$XDG_RUNTIME_DIR/vrooli-desktop-owner/owner.json`. The lifecycle starts the helper even before setup and keeps it idle while unconfigured. If an administrator installed the configuration after the API started, use **Check this computer** to inspect its status. If the API has not loaded the Portal owner, restart only after checking that no sessions are active and obtaining permission.

```bash
vrooli scenario restart device-control
vrooli scenario wait device-control
```

The scenario launcher ignores caller shell exports for owner and helper paths. For a custom deployment, declare the same `.run.env.DEVICE_CONTROL_DESKTOP_OWNER_CONFIG` in the API and desktop-helper process environments. An explicit owner selects the matching helper configuration. Configure Portal with the `PORTAL_DESKTOP_OWNER_SOCKET` path returned during setup for a nonstandard directory. Maintenance variants skip automatic lookup. Remove only the temporary setup binary with `rm -f -- "$helper" && rmdir -- "$stage"`.

### Link a Portal account

**Portal.** Select the desktop under **Available surfaces**, then sign in. **Enable Device Control** grants your account `device-control:read` and `device-control:write` across Device Control. Portal refreshes the login before asking this desktop for access. Approve **Link desktop** only for a request you initiated and an email you recognize. A decline or timeout leaves the owner unpaired. Wait 30 seconds before retrying. Approval pins the verified account subject to the private owner. Screen sharing and input can still require separate compositor consent. See [desktop voice controls](../../../portal/docs/guides/voice-and-device-use.md#other-desktop-applications).

## Recover safely

- If the login check fails, verify the selected login, host CLI version and foreground user. Never substitute an unrelated display.
- If the portal is unavailable, check the GNOME or KDE portal backend, PipeWire and GStreamer in the same login. A missing service cannot grant permission.
- If a person declines sharing, wait for their approval before requesting again. Releasing or switching control invalidates input tied to an earlier screen.
- Use the [desktop acceptance checks](../internal/TESTING.md#desktop-acceptance) with a disposable login to verify an installation. Keep screens, credentials, clipboard data and raw logs private.
