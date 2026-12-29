# Remote access

**Atlas 3** is the standalone manager. **Pocket 3** brings the same decision into Web Console settings for one app. Both designs start with the app a person wants to reach. A provider or a tunnel becomes relevant when the person needs to set it up or investigate a problem.

## Find the next action

| Destination | Question |
|---|---|
| Overview | What can I reach away from home? Does anything need attention before I share? |
| Your apps | Which address belongs to this app? How long will it work? How do I stop it? |
| Devices | How do I open an address on another device? |
| Activity | What changed and did it succeed? |
| Connections | Is the provider ready? Which setup step is missing? |
| Diagnostics | Is the problem with the local app, the tunnel or the address? |
| Settings | Which defaults will apply to my next decision? |

## Choose a connection

Cloudflare setup previews the account and tunnel before the operator saves the connection. The Tailscale guide helps you set up a separate private network on both devices. Tunnel Manager cannot revoke or verify those independent connections.

**Devices** records phone tests you confirm in this browser for a current session. It does not inventory devices on your network. **Activity** combines access and recovery records. Changing the number of days shown leaves stored logs intact. The default duration applies to new sessions. Reminders depend on browser notification permission and the manager running.

## Open Web Console on your phone

In **Settings → Remote access**, connect the host and save an address under a domain you control. Saving it leaves access off. Review which accounts can sign in before you enable the link. Those accounts can run commands and use files with your permissions.

Turn off Wi-Fi, scan the code and sign in over mobile data. If the host reports a failed check, close the managed link or contact its owner. Treat pending cleanup as potentially reachable until the manager confirms withdrawal.

## Read an address correctly

A saved address can be inactive. A currently enabled route can point to a stopped app. A working app can still have an unsafe sign-in policy. Keep these observations separate.

1. Check the destination and duration. For a date, show the local time and zone. For indefinite access, require explicit acknowledgement. A startup preference says nothing about permission to publish.
2. Check who may open the app. A working anonymous asset URL under `/public` says nothing about access to the app itself. Review [sign-in evidence](../reference/gated-ui-authentication.md) for the address.
3. Confirm publication. Refresh the server state and show the resulting address or explain the failed step. Displaying a QR code proves only that a link was encoded.
4. Stop or change access from the saved app. If a provider change fails, keep the unresolved address visible and explain how to check it.

## Diagnose a link

Start with the app on this computer. If that fails, inspect the local process and fixed port. If it succeeds, check tunnel readiness, ingress and the external probe. A sign-in redirect can be the expected response to a stranger. It does not establish that an authorized user can load the app.

The [experience index](../../experience/index.json) defines the page and journey checks. The design previews include simulated providers, devices and incidents. An installed capability needs evidence from its owner before it can be offered as working.
