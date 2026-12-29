---
name: "tunnel-manager"
description: "Choose whether to save, grant, verify or withdraw remote access to one installed app or loopback listener. Distinguish a local response, a published address, a sign-in challenge and a successful remote session."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["tunnel-manager", "remote-access", "cloudflare"]
  icon: "terminal"
  status: "active"
  revision: 1
  createdAt: "2026-12-28T00:00:00Z"
  updatedAt: "2026-12-28T00:00:00Z"
  requires:
    scenarios: ["tunnel-manager"]
    commands: ["tunnel-manager routes list", "tunnel-manager exposure check-local", "tunnel-manager exposure leases", "tunnel-manager exposure revoke", "tunnel-manager access audit"]
  origin:
    kind: "authored"
---
## Tools focus: Tunnel Manager

Give the intended person access to one app for the requested period. Keep an address off until the operator authorizes sharing it. Use `deployment-coordinator` for a deployment or a permanent publication.

For a read-only request, inspect and report without changing any setting. Use the local operator session with Tunnel Manager running. Never paste credentials, session cookies or sign-in links into a report. Only a human may declare a public exception or restore a saved Access application.

### Choose the next step

Use the first matching row for the requested outcome. After a grant, proceed directly to verification. Stop after confirming the requested outcome. Use the [CLI reference](../../docs/reference/cli-commands.md) for arguments.

| Situation | Next step |
|---|---|
| The operator wants to stop access, but the lease is unclear | [S1] Match the app and requester in `tunnel-manager exposure leases`. |
| The named lease is active and withdrawal is authorized | [S1] Run `tunnel-manager exposure revoke <lease_id>` for that lease alone. |
| The operator wants to discover apps | [S1] Use `tunnel-manager routes list --available-apps`. A stopped app can appear here. |
| The request is only to prepare an address | [S0] Save it with access off. Confirm **Off** in **Your apps** before reporting it saved. |
| A local web app needs identification | [S1] Run `tunnel-manager exposure check-local <port>` for the specified loopback port. The owner ID binds this check to the current process. |
| A proposed grant lacks a clear app, audience or end condition | [S0] Resolve the missing decision with the operator before granting access. |
| A new grant is authorized and access is off | [S0] Use **Your apps** for a saved address or **Add app** for a new one. Limit the grant to the selected app and end condition. |
| A published address has no current audit result | [S1] Check its individual finding in `tunnel-manager access audit`. Require sign-in on the intended private path. |
| The audit confirms the address requires sign-in | [S0] Verify the intended app opens for the authorized account on another network. A QR code alone proves only that the address was shared. |

Report the app, address, end time with zone or explicit indefinite choice, and the strongest observed result. Mark remote use unverified if no second-device test occurred. For withdrawal, confirm the lease ended and the address stopped serving the app. Report either missing check.

### Settings during use

| Symptom | Setting move |
|---|---|
| Access must end at a meeting time | Choose an absolute deadline with the meeting's time zone. |
| An operator requested another hour from now | Set the remaining duration to an hour. The new deadline replaces the previous one. |
| The operator explicitly requested access until manual withdrawal | Choose **Never ends** and identify who will stop access. |

### Troubleshooting & Edge Cases

- [S0] A closing lease can still be reachable. Treat it as pending until withdrawal succeeds. Reconciliation affects other apps too, so check the scope of authorization first.
- [S0] If the owner changes, discard the old ID. Recheck only after identifying the intended listener.
- [S0] If the private path is open, unknown or missing from the audit, withhold the link. Report the exact finding. Do not widen an Access policy to resolve a failed login.
