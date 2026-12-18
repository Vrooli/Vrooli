# When something stops working

## Studio asks me to sign in

Open the assigned local UI directly. A new tab should reach **Devices** without a terminal, sign-in or an agent link. A remote device uses the protected access route. Check the selected instance and the proxy’s origin before changing any access rule. For a service that fails to open, use the [operator runbook](../operations/RUNBOOK.md).

## An agent cannot open a browser

A fresh ordinary Agent Manager run includes an isolated browser. Start there for public sites and local scenarios. Use [the agent guide](../agent-skill.md#browser-sessions) to check the session and read its page. An old run can lack the current launch configuration. Preserve active work while checking the [service route](../reference/configuration.md#api-selection-and-authority). A login in someone’s personal Chrome profile cannot be substituted for an isolated browser.

For a personal page, share only the intended tab through Web Console. Check the extension version and refresh an updated unpacked extension. If approval expired, select the same tab again and review the new request. Take control for passwords and account consent. If the site changed, start with a fresh review.

## The device appears twice or is missing

Check the [connection guide](connecting-a-device.md) and the last-seen time. An address can change without the device changing. A different device can reuse an old address. Confirm the receiver or pairing identity before reconnecting. On a TV, remote keys and casting have separate requirements. A working remote can coexist with an unavailable Cast route.

If a desktop owner is absent, check the [signed-in display session](portal-desktop-owner.md). Review the exact host and display. A locked session should clear the view. Reopen the session on the host before authorizing another turn.

## The screen freezes or input seems delayed

Inspect [connection and frame signals](../operations/OBSERVABILITY.md). Compare the last frame time with the time of the action, then reopen the same surface. A viewer reconnect should preserve the underlying workspace. If ownership changed or the frame is stale, read again before attempting input. Do not resubmit an action with unknown effects.

## A check failed or evidence is missing

In **Runs**, inspect the target, revision, requested checks and individual receipts. A blocked prerequisite, a failed functional check and an unavailable artifact require different repairs. See [release checks](release-checks.md). Reproduce on a disposable environment before changing a workflow or its acceptance conditions.

For missing files or a locked store, preserve the data root and inspect the active instance and job owners. Follow [recovery](../operations/RECOVERY.md) on a private copy. Never delete SQLite journal files or reset storage to recover an evidence link.

## A build or deployment changed behavior

1. Record the build, selected variant and [configuration](../reference/configuration.md). Check [runtime prerequisites](../operations/DEPLOYMENT.md#runtime-requirements) and the [CLI](../reference/cli-commands.md).
2. For a missing generated symbol, run `make -C packages/proto verify-committed-gen` at the repository root. Follow the owner’s instructions if it confirms drift.
3. Keep the current runtime while [rehearsing the candidate](../operations/DEPLOYMENT.md#release-checklist). Check a new workspace, a refused action and a resumed session on that candidate.
4. Capture the first reproducible failure, sanitized evidence and affected version in [open issues](../internal/PROBLEMS.md). Omit page data, secrets and signed URLs.
