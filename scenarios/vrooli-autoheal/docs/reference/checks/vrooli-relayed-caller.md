# Apps Shown Inside Other Apps (vrooli-relayed-caller)

Finds page servers that show other apps and don't say that the caller is in the
network.

| Property | Value |
|----------|-------|
| Check ID | `vrooli-relayed-caller` |
| Category | Scenario |
| Interval | 900 seconds |
| Platforms | All |
| Recovery actions | None: it names the app, and a person picks the moment to restart it |

## Why it exists

Apps ask nobody to sign in at the computer they run on. A page server reaches
the app it shows over loopback, so it has to state the caller's address
(`packages/api-base/SECURITY.md#who-is-asking`). A process started before that
rule keeps running without it, however right its source is, and every device in
the network then passes for this computer in every app behind it.

## How it asks

It takes the running apps from their lifecycle records and asks each page server
at a network address of this computer, while claiming `Host: localhost` as a
liar would. It asks for this app's own health through `/embedded/` and
`/apps/.../proxy`. The `caller` field in that answer says how this API saw it.
Everything is a `GET`, and no answer is logged or stored.

## Results

| Status | Meaning |
|--------|---------|
| **OK** | Every app that shows others passes the caller's address on |
| **Critical** | The message says which apps to restart |
| **Undetermined** | "can't tell for ..." names the apps that gave no clear answer |

Every relay ends at the page server of `vrooli-autoheal`, so that one is asked
first. While it is at fault or silent, no other app is judged.

If an app is still named after its restart, its installed
`@vrooli/api-base` is old or its `ui/server.js` has a proxy of its own.
