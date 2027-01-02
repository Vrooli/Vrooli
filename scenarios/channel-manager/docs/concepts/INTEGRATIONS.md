# What each connected service can confirm

Check the owner before treating an integration as available. A health response only establishes that the service answered. A task, permission, public post and paid receipt each require their own evidence.

## Dependency Inventory

| Capability | Owner | Scope |
| --- | --- | --- |
| Local planning, account policy and evidence | Channel Manager | Stored in SQLite. Manual work can proceed independently of business billing. |
| Editorial revision | Content Desk | Browse draft captions, reference a specific revision and deliver release outcomes and metrics. A preview grants no approval. |
| Released media | Asset Studio | Search and resolve a released reference. Recheck affected media before scheduling. |
| Creative work | Prose Studio, Graphics Studio, Video Studio | Open the owning app for editing. Verify any returned release separately. |
| Assistance | Agent Manager | Save a task for review. Task creation does not start a run. |
| Browser evidence | Device Control | Read an operator-selected execution. Separately authorized queue dispatch uses a declared profile and workflow. |
| Authentication | Secrets Manager, Vrooli Mail, Device Control | Credentials, verification codes and authenticated sessions remain with their owners. |
| Alerts | Vrooli Events | Optional best-effort change notices. A failed notification leaves the workspace commit intact. |
| Preferences | Notification Hub | Channel Manager categories and minimum urgency. The Hub controls delivery, quiet hours and device pairing. |
| Business identity and usage | Landing Page Business Suite | Device sign-in, membership, usage and reservation receipts for the selected account. A balance does not grant spend or publication rights. |
| Site analytics | Landing Page Business Suite | [Check sales](../reference/results.md#check-sales-at-the-source) reads seven UTC days of tagged human visits and paid live checkouts by post. The metrics reader stays on the server. |
| Active offers | Offer Desk | Read active offer names in Results. The catalog establishes availability only. |

## Bring creative work into a post

In **Settings → Integrations**, enable the apps you plan to use. In the composer, choose **Write**.

- **Content Desk** shows the first 120 characters of each draft. Select one to read the full saved revision, then choose **Use this caption**. The post retains the source ID and revision. Later edits in Content Desk leave this copy unchanged.
- **Prose Studio**, **Graphics Studio** and **Video Studio** open in a separate tab. Copy the caption if needed. Return to paste revised text or a public HTTPS file link. There is no automatic upload.
- **Asset Studio** lets you search descriptions or verify a release ID. Check the description and disclosure before attaching. The post stores a reference. Keep the original file available for manual posting. If the asset changes or verification fails, resolve the release again before scheduling.
- **Add media from a link** works independently. Previewing or displaying the file contacts its host from the browser. Avoid private, expiring or credential-bearing URLs.

External link previews cannot enter an executable package. Use **Review handoff** to check the rendered caption, exact released media and destination. **Approve & schedule** reserves the confirmed slot. The operator still publishes and records the receipt.

## Vrooli Resources

The local application requires lifecycle configuration, SQLite and the shipped descriptors. See [configuration](../reference/configuration.md). Optional service discovery can fail independently.

## Scenario Dependencies

[Settings](../../api/handlers/settings) resolves supported services and delegates account and preference requests. [Assistance](../../api/handlers/assistance) uses private service clients for bounded operator requests. [Release clients](../../api/integrations) handle approved delivery, browser workflows and asset references. The [notification declaration](../../.vrooli/notifications.json) defines available categories.

## Third-Party Services

A platform link opens the original destination. Confirm any action there before recording a manual report. Read the [operator preflight](../operations/RUNBOOK.md#live-browser-execution-acceptance-operator-gated) before considering live automation. No platform login, payment or publication follows from discovery.

## Failure Modes

- If a service cannot confirm access, retain the draft and repair the connection at the owner.
- If a delivery response is lost, reconcile the original request before creating another.
- If a usage lookup fails, display unavailable usage and keep local planning accessible.
- If the provider projection is stale, inspect its timestamp and completeness. Missing data cannot establish cancellation.

## Cross-References

[Approved Marketing release scope](../internal/SEAMS.md#accepted-marketing-i16-scope--2026-10-04) · [API](../reference/api-endpoints.md) · [Commercial qualification](../business/MONETIZATION.md)
