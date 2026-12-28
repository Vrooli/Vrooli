# Run your first check

Start with an isolated browser. No phone, personal tab, payment or cloud account is required.

## Prerequisites

In a Vrooli checkout, use the workspace Go and Node toolchains, pnpm and the `vrooli` CLI. The managed browser needs the pinned Chromium runtime. The [standalone verification client](../verification/INSTALL.md) has its own installation path for agents and CI.

## 1 — Setup

From `scenarios/device-control`, prepare the service and its local tools.

```sh
make setup
```

If the verification browser is missing, use [the runtime instructions](../verification/README.md). For an offline installation, use the retained archives described in the [packaging guide](../bundle/README.md). Install Android or desktop helpers only for those surfaces.

## 2 — Start

```sh
make start
vrooli scenario wait device-control
```

The wait command returns when startup succeeds or fails. Read the reported failure and consult the [runbook](operations/RUNBOOK.md) if it exits unsuccessfully.

## 3 — Open

Open Device Control in your browser. There is no sign-in and no terminal step: the person who opens it is its local operator. To find or open the address from a shell:

```sh
device-control studio --open
```

From another device, use Web Console through the access-protected tunnel. Try the example first or connect an isolated browser. **Live** shows who has control. Personal Chrome tabs, passwords and account consent stay with you; to connect an existing tab, follow [the sharing steps](../skills/browser-agent-access/SKILL.md#share-a-tab-or-pause-for-the-user).

### Share a tab from your own Chrome

1. Open Device Control on this computer in Chrome. Choose **Devices → Connect → Google Chrome**, then **Connect an existing tab** or **Start a new controlled tab**.
2. If the extension is missing, choose **Add Vrooli to Chrome** and add it once from the configured Chrome Web Store listing. Vrooli detects the extension and continues automatically. For a managed deployment, install the generated policy instead. Only use **Save extension folder** and `chrome://extensions` > **Load unpacked** for advanced development when no Store listing is configured.
3. Choose **Choose a tab**, switch to the page you want to share, and select **Share this tab** in the Vrooli Device Control extension within five minutes. Check the recipient in the popup.
4. Studio shows that tab. Use **Take control** to send input. **Release control** keeps the view open. **Stop sharing** ends access. A share lasts at most eight hours.

For an agent, start the request in the **Web Console conversation** instead. Choose the personal browser there and approve that request in the same extension. Sharing with Studio alone gives the agent no access. Enter passwords and approve consent on the original device. A private checkpoint can temporarily blank the remote view.

### Use a device or choose a host

**Devices** includes computers linked through Bridge. Open a computer to check its login, then choose whether to view or control it. Follow [Connect a desktop](guides/portal-desktop-owner.md) or [Connect a device](guides/connecting-a-device.md) for setup.

In **Settings → Connections**, set up a hosted browser. [Browserbase](guides/browserbase.md) needs a project and spending limit. To rent a computer and see what it costs, follow the link in **Settings → Compute** to Compute Manager. A rented server does not give an agent access to your personal desktop.

Other scenarios open one linked computer at `/devices/by-node/<Bridge machine id>`.

## 4 — Verify a page

The built-in healthy fixture exposes a button that reveals text. This command loads the fixture in fresh desktop and mobile Chromium contexts, checks the initial text, clicks the button and checks the new content.

```sh
device-control verify website fixture://healthy --profile standard --expect Ready \
  --click 'Show details' --then Details --key quickstart-1 --json
device-control verify list --json
```

Save the returned ID to retrieve the result later. Reuse the key for a retry of the same request. Choose a new key for a new check. The mobile view is browser emulation. Real phone interaction requires a separate target.

If a check finds a defect, the CLI returns a nonzero status with the report. If it says `unavailable`, inspect the explanation before drawing a conclusion about the page. See [verification and evidence](../verification/README.md).

## 5 — Run the tests

Use [the targeted checks](internal/TESTING.md) for the boundary you changed. For scenario release validation, use Test Genie and its returned wait command. Keep real devices, personal accounts and paid services out of fixture runs.
