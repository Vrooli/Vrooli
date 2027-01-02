# Resolve deployment issues

Choose **Ask an agent** from the app, website, build review or store setup. Select the issues to investigate and add any constraints. Keep keys and passwords out of the instructions. Choose **Do it myself** to return to setup without creating a task.

## Review access

**Review access** shows the task before it runs. The default investigation is read-only. **Draft changes** lets the agent edit files under the selected scenario in a protected workspace. The run requests no network access, browser, MCP servers or delegated scenario capabilities. Agent Manager holds changes for human review, including after a failure. Review the patch before applying it. Recheck the affected deployment after a fix.

**Approve task** requests one run lasting 1–30 minutes, with limits of 20 turns and 100,000 weighted tokens. Agent Manager applies its own runner and usage policies. These limits apply to model usage separately from enrollment fees.

## Check a website for the agent

When requesting help from the website view, choose **Check [domain] for this task** to approve one anonymous observation. Deployment Manager checks the selected host over HTTPS using the existing website transport. It reads only the homepage status, `/health` and `/api/v1/health`. It rejects private addresses and redirects, limits each health response to 64 KiB and gives the whole check five seconds. The task receives the hostname, time, HTTP codes and readiness flags. A zero code means no response. A missing or mismatched service cannot confirm readiness. These checks leave sign-in, payment and installation unverified.

The initial run view shows the check sent to the agent. Reopen the task in Agent Manager for the recorded observation. Retrying an admitted task reuses the same observation. Request a new task to check again.

## Finish a developer account in your browser

For a **Developer account** task from Store Setup, choose **Set up [store] sign-in**. Open Play Console, Partner Center or App Store Connect. This keeps the provider session in your browser so you can complete identity checks and finish enrollment. You can use this path without starting a run.

To use a private login, open the [Secrets Manager extension](../../../secrets-manager/extension/README.md) in the provider tab. Select **Open private logins**. If it needs pairing, use **Connect a private login** in Deployment Manager for the Settings and vault links. Approve the extension code under Settings → Devices → Extension. Confirm and unlock in the extension. Select the matching account under **This site** or add one. Check the site before filling or saving. Keep your login private. The sandbox never receives browser access.

After checking the provider, choose **Record enrollment** to return to that store’s account form. The Office record shows the saved status and any expiry. Opening a console or vault leaves that record unchanged. If Secrets Manager has no reachable link, continue directly in the provider tab.

## Ask the operator

Select the setup steps that require a person. The options cover sharing one Chrome tab through Device Control, checking a verification email in Vrooli Mail, creating a developer account, storing a signing key in Secrets Manager and reviewing an enrollment fee. For fees, enter the exact amount you reviewed and your ceiling in USD. A quote above the ceiling blocks submission. Removing the fee request clears both amounts.

**Approve task & ask operator** starts the bounded investigation and requests a manual handoff through Notification Hub. The operator can take responsibility or decline. Either answer leaves the agent’s external permissions empty and its spending authority at $0. A person must perform these actions separately in the appropriate service and review any changed quote. Inbox acceptance does not verify setup, permit a purchase or approve a release.

If inbox delivery is unconfirmed, choose **Open manual setup**. Stopping the investigation also requests withdrawal of an unanswered handoff. An already accepted handoff still needs human follow-up.

If Agent Manager cannot accept the task, check your sign-in and access to both scenarios. **Retry task** repeats the same approval. The browser tab retains a lookup reference so reopening the same deployment can recover status. **Stop task** requests cancellation and reports the observed state. Leaving the page does not stop a run. Use the run ID or the review link to inspect the result in Agent Manager.

### Why personal access requires a person

A shared Chrome tab needs a [live Web Console run and owner-bound offer](../../../web-console/api/chrome_agent.go) and [Device Control consent](../../../agent-manager/api/internal/handlers/browser_tab_consent.go). This offline run has no Web Console session. Agent Manager’s [launcher](../../../agent-manager/api/internal/adapters/runner/launcher_selector.go) reports that the localhost setting currently permits unrestricted networking. Deployment Manager keeps networking disabled. The operator can share a tab in a separately approved session.

[Vrooli Mail verification](../../../vrooli-mail/api/internal/mailbox/codes.go) requires its dedicated Secrets Manager service identity or mailbox read authority with code access. Sender filters alone cannot restrict a run to one code. Keep verification, account creation, signing keys and fees with their owners. Never paste codes or credentials into instructions.

## HTTP contract

`GET /api/v1/agent/provider/{shop}` accepts `play`, `win`, `ios` or `mac`. It returns the existing Store Setup dashboard and Office paper ID. Settings and vault URLs appear only when owner discovery resolves a suitable address. No request goes to a credential endpoint. The response cannot confirm enrollment or a successful login.

The [shop API inventory](shops.openapi.json) describes `/api/v1/agent/tasks/{approval}`. Use one new UUID per reviewed request. An independent signed-in operator needs deployment write access. The API forwards verified caller proof only to the required local Agent Manager procedures. Agent Manager independently checks permissions.

| Method | Result |
| --- | --- |
| POST | Submit the reviewed plan for an installed app. Retry with the same UUID and identical body if the response is lost. Changing the brief needs a new UUID. |
| GET | Read the operator’s task and run status. A missing run returns 404. |
| DELETE | Ask Agent Manager to stop that exact run and read back the resulting state. The task and audit history remain available. |

The optional `check_website: true` requires `app` to be `landing-page-business-suite` and `subject` to contain a single lowercase DNS hostname without scheme, credentials, path or port. The POST receipt includes `observation` for these checks. The caller cannot supply observation fields or a runner grant.

Supply requested steps as `setup_requests` with unique values from `browser`, `mail`, `account`, `key` and `fee`. With `fee`, send positive integer `reviewed_fee_cents` and `fee_limit_cents` at least as large. Otherwise both amounts must be absent or zero. Changing these terms requires a fresh approval UUID. The agent prompt receives no requested setup permissions or positive fee amounts from these fields.

A receipt contains the run ID, state, reported progress and changed file count. For a manual handoff, `setup` separates the requested steps, reviewed amount and limit from the empty `granted` list and zero `authorized_fee_cents`. The `deployment-manager.setup.decision_requested.v1` event uses the existing signed reply webhook. Check `setup.status` for requested, accepted, declined, closed or manual. A request confirms event publication. The operator may still be waiting for delivery. When a review address is available it also includes a link. Raw prompts, transcripts and owner errors stay out of status responses. Completion alone never clears a release check. A [shopper repair](shopper.md#preparing-a-repair) remains a separate queued task with its own evidence requirements.

The Go tests in `api/handlers/agent` use a local Connect test service. The UI tests in `ui/src/nashira/Agent.test.tsx` exercise manual setup, explicit selection, limits, recovery and cancellation. Neither test starts a real agent.
