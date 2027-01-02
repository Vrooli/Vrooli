# Choose the right surface

A **device** is the machine or hardware. A **surface** is the particular tab, display, application or remote you can observe or control. One TV might offer directional keys over Android TV Remote and screenshots through authorized ADB. A browser can exist without a physical host in your inventory.

## Work in a browser

Use a clean managed browser for a public website or local scenario. A signed Agent Manager run receives the ordinary isolated capability automatically. A person opens Device Control in a browser and works immediately, with no sign-in or terminal step. A shell with no signed run identity does not become somebody else's agent.

```sh
vrooli browser open --backend managed --start-url "$URL"
printf '%s' '{"operation":"read"}' | vrooli browser task "$SESSION"
```

Set `URL` to the authorized application and `SESSION` to the returned session ID. Choose a reference from the current page and read again after the action. The [browser skill](../skills/browser-agent-access/SKILL.md) covers acting, reconnecting, stopping and handling uncertain delivery.

For a signed-in page, approve the tab in **Browser & devices** in Web Console. Keep that exact target. A fresh cloud session cannot replace it. Use **Take control** for authentication or consent. Return control only when the private step is complete.

## Choose a device

| Need | First move |
| --- | --- |
| A disposable Android guest | In a signed run, use `device-control agent emulator --json`. Check the returned status for host prerequisites. |
| A phone or TV you own | Follow [device setup](guides/connecting-a-device.md). A network address alone cannot authorize access. |
| A remote display | Check [the desktop session](guides/portal-desktop-owner.md) for signs of lock, missing permission or an unavailable helper. |
| A command-only television | Use the available remote buttons. Add a capture-capable transport only when a picture is required. |
| A shared device for an agent | Use [an approved target ID](agent-skill.md) and release the turn at the end. |

To reconnect a previously enrolled wireless Android device, run `device-control device reconnect <device-id> --json`. Verify identity before changing its saved endpoint. For approved unlock profiles, provision the credential through the private CLI input and confirm the result with a fresh lock-state observation. Never pass the PIN in command arguments, chat or a saved program.

## Turn a demonstration into a check

1. Open **Live** and select the surface. Take control and start a recording. Stop before any private decision.
2. Stop recording and inspect the steps. Exclude sensitive input. Require a visible outcome for an important change.
3. Open the draft in **Library** and review the target, parameters, environment and actions. Keep the original recording until replay is verified.
4. Run the reviewed version on a clean fixture. In **Runs**, inspect any missing evidence separately from failed expectations.
5. In **Schedules**, choose an eligible version, timing and limits. Pause recurring work before changing target access.

## Where to go next

Use the [CLI reference](reference/cli-commands.md) for application, transport and evidence operations. For a single independent page check, run the [quickstart fixture](QUICKSTART.md). For integration work, start with [the architecture](concepts/ARCHITECTURE.md) and [the operating decisions](internal/DECISIONS.md).
