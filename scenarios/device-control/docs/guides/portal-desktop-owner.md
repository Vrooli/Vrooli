# Connect a Linux desktop to Portal

Use the desktop account that owns the graphical login. Device Control runs the owner and helper. Portal discovers that owner and requests a short session with the signed-in operator’s credentials. The Bridge companion socket serves a different protocol.

## Verify the login before provisioning

From the repository root, build both tools into a temporary directory. The host CLI must support `--wayland-user-peer` and `--stdio` for Wayland. Inspect the active session and use its exact local graphical login ID. A terminal login over SSH can have a different ID.

```bash
stage=$(mktemp -d)
GOWORK=off go build -o "$stage/vrooli" ./cmd/vrooli
(cd scenarios/device-control/api && go build -o "$stage/device-control-desktop-helper" ./cmd/desktop-helper)
export PATH="$stage:$PATH"
loginctl list-sessions
```

For GNOME Wayland, set `session` to the selected login ID. For KDE use `kde`. Obtain the accessibility bus address from the graphical account. Use the absolute path after `unix:path=` and before any comma. If the address has a different form, omit the accessibility option and leave semantic field control unavailable.

```bash
gdbus call --session --dest org.a11y.Bus --object-path /org/a11y/bus --method org.a11y.Bus.GetAddress
desktop_args=(--session "${session:?select the graphical login}" --wayland gnome
  --accessibility-socket "${bus_path:?select the local AT-SPI socket}")
device-control-desktop-helper prepare-portal-owner "${desktop_args[@]}"
```

For X11 replace `--wayland gnome` with `--display "$display_number" --xauthority "$authority_file"`. Use a numeric display and the private authority file for that login.

The default check reads no pixels or field contents and requests no input grant. Look for `login_verified: true` and, if selected, `accessibility_bus_verified: true`. The helper checks the registry and pins the bus ID when creating the configuration. This check does not establish operator authorization or compositor permission.

## Provision one destination

Use the enrolled Bridge node ID and the existing Device Control device ID for the same desktop. Reusing the device ID keeps desktop and device operations under one exclusion lock. On Wayland, the desktop owner can approve the signed-in account without copying a subject ID. This mode requires Zenity installed at `/usr/bin/zenity` in the graphical login.

```bash
owner_dir="${XDG_RUNTIME_DIR:?use the graphical login}/vrooli-desktop-owner"
device-control-desktop-helper prepare-portal-owner "${desktop_args[@]}" \
  --create "$owner_dir" \
  --host "${node_id:?select the enrolled host}" \
  --device "${device_id:?select the desktop device}" \
  --confirm-on-desktop
export DEVICE_CONTROL_DESKTOP_HELPER_CONFIG="$owner_dir/helper.json"
vrooli scenario restart device-control
vrooli scenario wait device-control
```

The export enables the managed helper launch condition. Keep that condition enabled for subsequent managed restarts. The API and helper discover the private files under the login runtime directory independently of caller environment forwarding. Keep the current host CLI installed. The command refuses to replace an existing directory. Preserve prior state until leases and cleanup are reconciled. A changed graphical login or accessibility bus requires fresh setup.

Select the desktop under **Available surfaces** in Portal. Sign in with your Vrooli account. If prompted, select **Enable Device Control** to grant your own account `device-control:read` and `device-control:write`. These permissions apply across Device Control. Portal refreshes your login before asking this desktop for access. On the computer, confirm **Link desktop** only if you initiated the request and recognize the email. A decline or timeout leaves the owner unpaired. Wait 30 seconds before retrying. Approval records only the verified subject in the private bootstrap file. Other accounts cannot replace it. Screen sharing and input may require separate compositor consent. See [desktop voice controls](../../../portal/docs/guides/voice-and-device-use.md#other-desktop-applications).

For X11 or centrally provisioned deployments, replace `--confirm-on-desktop` with `--operator-subject "$subject"` using the exact authenticated account subject. For custom paths, declare the returned settings in the managed service configuration.

## Test discovery without granting access

The following opt-in test uses a temporary owner, a fixture host and device, an in-memory credential store and the active login. Set the optional AT-SPI socket to check the full accessibility binding across enrollment and helper startup. It checks the actual private discovery RPC, then shuts down both components. It never calls Open, Observe or Act.

```bash
(cd scenarios/device-control/api && \
  DEVICE_CONTROL_TEST_ATSPI_SOCKET="${bus_path:-}" \
  DEVICE_CONTROL_TEST_WAYLAND_SESSION="$session" DEVICE_CONTROL_TEST_WAYLAND_BACKEND=gnome \
  go test ./internal/control -run '^TestPortalWaylandDiscovery$' -count=1 -v)
```
