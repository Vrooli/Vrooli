# Requesting review of a saved email

Before using an account, an independently verified owner selects a connection in Integration Hub and binds it to `vrooli-mail` with context `mailbox`; see the Integration Hub Google account setup documentation. In an independent owner terminal, first grant your local owner account Mail write authority with `scenario-authenticator auth grant-scope --local-owner --scope vrooli-mail:write` (also grant `vrooli-mail:read` if you want `accounts list` or `access-settings`). Register the bound connection with `vrooli-mail accounts register --local-owner --connection CONNECTION_ID --expires-at 2027-01-01T00:00:00Z`, replacing the example with a future expiry within one year. The `--local-owner` flag exchanges your local machine binding for a one-request Mail owner token; it is refused inside an identified agent run. Registration grants the owner read access only. It does not grant draft or send access, and repeating registration does not extend an existing grant. The command prints the local account and binding IDs; retain the binding ID for recovery. To replace your own read-grant expiry, including after it has expired, use `vrooli-mail accounts renew-read --account ACCOUNT_ID --expires-at TIMESTAMP`. The current Hub binding must still be valid.

After replacing a Hub binding for the same provider mailbox, use `vrooli-mail accounts rebind --account ACCOUNT_ID --connection CONNECTION_ID --expected-binding OLD_BINDING_ID --expires-at TIMESTAMP`. Rebinding invalidates the previous draft and send grants, which must be granted again. If the old binding is unavailable or the IDs were not retained, an independently verified owner with Mail write authority can run `vrooli-mail accounts recovery-list` and follow the printed `--after` cursor. This lists locally recorded account, connection, and binding metadata, including stale bindings; it does not establish that a binding is live or grant mailbox access.

To capture a mailbox, an authorized owner can run `vrooli-mail accounts sync-start --account ACCOUNT_ID --mode full`, then `vrooli-mail accounts sync-advance --account ACCOUNT_ID` for each bounded step. Check progress with `vrooli-mail accounts sync-status --account ACCOUNT_ID`; continue while the phase is `full` or `catchup`, until it reaches `idle`. From idle, start a later update with `--mode incremental`. If a response is lost, check status before choosing the next action. Synchronization is currently explicit and does not run automatically in the background.

Create an account draft with `vrooli-mail drafts create --request-file draft.json`. The file uses `CreateDraftRequest` protobuf JSON, for example:

```json
{"id":"stable-draft-id","accountId":"account-id","content":{"sender":"sender@example.test","to":["recipient@example.test"],"subject":"Subject","textBody":"Message text"}}
```

The caller chooses the draft ID and needs current draft authority for the account. Use `vrooli-mail drafts get --account account-id --id stable-draft-id` to inspect the current content and revision. To update it, supply `vrooli-mail drafts save --request-file save.json` with the same `id`, `accountId`, replacement `content`, and the current `revision`. If a create or save response is lost, inspect the same draft before deciding what to do; do not blindly overwrite a newer revision. Treat these request files and command output as private mail content.

To prepare an unsent reply from a captured incoming message, select it in Mail and choose **Reply**, or use `vrooli-mail drafts reply --account ACCOUNT_ID --message MESSAGE_ID --id NEW_DRAFT_ID`. This requires both account read and draft access. It fills the sender, a single reply address, subject, thread, and reply headers; the body starts empty. The original headers are untrusted, so verify the recipient and message before requesting review. Sent messages, drafts, ambiguous addresses, and malformed headers are refused. If a response is lost, retry the same message and draft ID. Mail returns the original draft only while its initial content and revision remain unchanged; if it was edited, moved or discarded, inspect it in Drafts instead.

Mail decodes supported MIME encoded words in captured subjects and sender names for display, search, replies and forwards. Original header values remain in the captured MIME. An unknown or unsafe encoded subject is left visible as source text in the mailbox and cannot be used to prepare a reply or forward until it can be interpreted safely.

To prepare a forward, choose **Forward** on a captured message or run `vrooli-mail drafts forward --account ACCOUNT_ID --message MESSAGE_ID --id NEW_DRAFT_ID`. Mail converts supported explicitly labelled text and HTML to UTF-8 and copies it and up to 16 attachments into a new unsent draft with no recipients. HTML is retained as untrusted source and may contain remote content; the composer and decision display it as text. If the message has no plain-text alternative, the plain-text part contains the HTML source with an explanatory label. The forward starts a new thread; review both bodies, files, and recipients before requesting a new decision. Inline Content-ID resources are copied when every reference resolves to a captured part, and their IDs are shown in the draft and decision. HTML with unresolved inline references, inaccessible body bytes, unsupported MIME structures, oversized content, and attachments that cannot be copied are refused rather than silently omitted. CSS escapes in Content-ID references are checked without rendering the HTML. Forwarding requires current account read and draft grants; a retry uses the same draft ID and unchanged source.

The draft `content` may also explicitly include `threadId`, `inReplyTo`, and `references`, for example `"threadId":"provider-thread-id","inReplyTo":"<original@example.test>","references":["<original@example.test>"]`. The thread and reply headers are included in the reviewed snapshot and MIME; changing them requires a new review. A thread ID requires an `inReplyTo` message ID. Manually supplied values do not prove that the referenced message belongs to the account. The editor preserves and displays existing reply context.

`vrooli-mail review request --request-file request.json` submits a decision request for one existing, saved account draft revision. It does not send email. The caller needs current draft authority for that account. Each review file must already be a Document Manager original readable by the calling agent under its exact document grant; Mail verifies the bytes and rechecks access before submitting the decision. Review files are for the operator and are not outgoing email attachments.

Use protobuf JSON field names. For example, replace the illustrative IDs, timestamp, and hash with the actual saved draft, future deadline, and authorized original's SHA-256:

```json
{
  "accountId": "account-id",
  "draftId": "draft-id",
  "draftRevision": "1",
  "proposalId": "stable-unique-proposal-id",
  "question": "Should this email be sent?",
  "why": "Explain why this recipient and why now.",
  "verificationStatus": "unverified",
  "verificationDetails": "State what has and has not been checked.",
  "followUpOwner": "Responsible person or team",
  "onReply": "Explain who reviews the reply and what happens next.",
  "onSilence": "Explain the follow-up plan and any further approval.",
  "notifyAccountOwner": true,
  "deadlineUnix": "2000000000",
  "reviewFiles": [{"name": "Material to inspect", "ref": "document-id", "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]
}
```

The deadline must be in the future and within 30 days. For `partial` or `verified` recipient verification, include `verificationCheckedAtUnix` as a Unix timestamp and describe the check in `verificationDetails`. Include no more than 16 review files. Mail validates each reference and hash against Document Manager; an arbitrary path or an account grant does not confer file access. Current review-file access requires a verified agent with the applicable document delegation.

An authorized caller can add outgoing files in the browser composer, or store one with `vrooli-mail drafts upload-attachment --account ACCOUNT_ID --file ./example.pdf --media-type application/pdf` and save the returned reference in that account's draft. This does not send email. Mail includes the filename, media type, size and content digest in the reviewed snapshot, seals the bytes into the decision packet, and verifies them again when building the message. Up to 16 outgoing files and 64 MiB of combined review and outgoing files are supported by this path.

In the Mail browser, an independently authenticated owner can instead select files directly while requesting review. Mail checks the supplied bytes and seals them as reviewer evidence in Notification Hub; they are not outgoing email attachments. The combined limit is 64 MiB across at most 16 files. The Document Manager delegation described above remains the path for agent-supplied document references.

Keep the request file and proposal ID unchanged until the outcome is known. If the response is lost, use `vrooli-mail review reconcile --account account-id --proposal stable-unique-proposal-id`. An unknown result is not proof that no request exists. The same original request can be retried with the same ID and unchanged terms; do not generate a different ID merely because a response was lost. A usable receipt means the review request is usable, not that the operator approved it.

After the operator approves the exact revision in Notification Hub, an authorized caller can explicitly submit it with `vrooli-mail delivery send-approved --account account-id --proposal stable-unique-proposal-id --command stable-unique-command-id`. Mail checks current approval, draft revision, sender and account binding, and the separate send grant before submission. Keep the command ID. If the result is uncertain, use `vrooli-mail delivery reconcile --account account-id --command stable-unique-command-id` to check provider evidence; reconciliation never sends. An inconclusive check is not permission to retry or use a new command ID.

An agent needs the shared `mail-approved-sending` operation grant for the account. The grant does not approve a message: the exact proposal still needs a verified human approval. Read access is also needed to reconcile delivery or inspect follow-up instructions.

An agent can read captured mail through the shared `mail-reading` grant for its account, or through the configured owner-agent read setting. This does not grant drafting or sending authority.

The review request may optionally include `followUpAgentRunId`, an exact agent run ID shown in the decision alongside the descriptive follow-up owner. The ID is part of the retained decision terms and can be read back with the follow-up plan. Recording or approving it does not grant account access or wake the agent; the assigned run must opt into waiting.

A verified agent run with the separate account read grant can use `vrooli-mail delivery follow-ups --account ACCOUNT_ID --mine` to list only plans whose reviewed run ID matches its own identity. Follow the `--after` cursor even when a page is empty: filtering occurs after each bounded page. A possible-reply count reports captured header matches, not verified sender identity or complete mailbox coverage. This command reads work; it does not wake a parked run.

The assigned run can create a durable wait with `vrooli-mail delivery create-reply-wait --account ACCOUNT_ID --command COMMAND_ID --request STABLE_ID --expires-at RFC3339_TIME`, check it with `vrooli-mail delivery reply-wait-status --handle HANDLE`, or use `vrooli-mail delivery await-reply --handle HANDLE` to park a supported Agent Manager run until a possible reply is captured or the wait expires. Keep the opaque handle private and retain the same request ID and expiry if the creation result is uncertain. The expiry must be within 24 hours and within both the current agent identity and account read grant. Each status check revalidates the assignment, grant and mailbox binding. The waiter requires the separately issued `agent-manager-mail-waiter` service credential; it fails closed if that credential or current authority is unavailable. The waiter retries unavailable checks until the deadline; if access remains unavailable, the result is unknown. A possible-reply count is unverified captured evidence and zero does not prove that no reply exists.

An authenticated account owner can record a bounded authorization for unattended synchronization and owner notices using `vrooli-mail accounts grant-background --account ACCOUNT_ID --grant UNIQUE_ID --operations sync|notice|both --expires-at RFC3339_TIME`. The authorization expires within 30 days and no later than the owner's current account read grant. `vrooli-mail accounts revoke-background --account ACCOUNT_ID` revokes the account's background authorizations; replacing the account binding also revokes them. Background work requires the independently issued `vrooli-mail-background` service credential. Background sync also requires an existing owner-started sync; it resumes scans and runs incremental catch-up but does not initiate the first full scan. Background notices require both the notice grant and the individual approved follow-up's owner-notice opt-in. These grants do not permit sending email.

Use `vrooli-mail messages list --account account-id` to inspect captured message summaries, optionally filtering with `--query` or `--label`. Use a provider thread ID from a delivery receipt with `vrooli-mail messages thread --account account-id --thread provider-thread-id` to inspect one captured thread. Follow the printed cursor to continue. The list is limited to the selected account and only reflects captured messages; it does not prove that synchronization is complete, classify a message as a reply, or automatically notify the follow-up owner.

For a verified sent command, `vrooli-mail delivery follow-up --account account-id --command stable-unique-command-id` retrieves the follow-up owner and the approved on-reply and on-silence instructions, together with the provider thread ID. This read rechecks the account grant and binding. It does not itself detect or route replies.

Use `vrooli-mail delivery follow-ups --account account-id` to discover sent commands and their saved plans without already knowing their command IDs. The list is paginated by command ID and checks current access and mailbox identity for every returned item. It includes the number of currently captured possible replies for each plan when that evidence is available; a zero count does not establish that no reply exists. Plans remain visible after reconnecting the same provider mailbox. The owner is descriptive text; it is not an authenticated notification destination.

To narrow the captured thread to possible replies, pass its Internet Message-ID from that follow-up result with `vrooli-mail messages thread --account account-id --thread provider-thread-id --references '<original-message-id>'`. Matching is based on exact `In-Reply-To` or `References` header tokens and excludes messages labeled sent or draft. Header matches can be forged, and missing captures or unusual headers can hide replies. An empty page may still have a cursor; continue until no cursor remains. This is evidence to inspect, not a verified sender identity.

In the follow-up workspace, open a possible reply to read its captured text and download its attachments. **Reply** prepares an unsent draft in the same account and opens it in the composer. Verify the address and content before requesting a new review; an approved earlier message does not approve its reply. If the draft receipt is uncertain, retry from the same message to reuse its draft ID.

During synchronization Mail also records matching possible replies in the same transaction as their captured messages, withdrawing a candidate if its message is removed or no longer matches. When a send is confirmed, Mail schedules a durable scan of already captured messages. Bounded passes run after confirmation, reconciliation, sync advances, and in a local background worker. Large or interrupted scans retain their position for a later pass; a damaged captured message can prevent its scan from advancing until repaired.

The review form can request a generic possible-reply alert to the verified account owner. Notification Hub must be configured for that exact owner and Mail must have its sender credential; a mismatch is refused. Mail retries a lost acceptance with the same notice terms, and Hub deduplicates it. If an expired notice was never accepted, Hub can establish that absence and Mail renews the notice; an uncertain response alone never triggers renewal. A damaged captured reply or uncertain Hub response is deferred for one minute, allowing other pending alerts in the account to proceed. Notifications are attempted in bounded passes after confirmation, reconciliation, and sync advances, and while idle when a current background notice grant and service credential are available. Delivery is not guaranteed immediately. The descriptive follow-up owner may be different and is not an authenticated routing destination; agent wakeup requires the explicit assigned-run wait described above.

Use `vrooli-mail messages get --account account-id --id message-id` to inspect one captured message. Human output quotes untrusted sender, subject, and decoded plain text and limits its size; it includes download IDs for attachments. Use `--json` for the captured MIME structure, including encoded bodies and headers. The captured-message view can download a referenced attachment, or use `vrooli-mail messages download-attachment --account account-id --message message-id --attachment attachment-id --output ./new-file`; for an attachment embedded directly in the MIME payload, use `inline:PART_ID` instead of the provider attachment ID. The CLI refuses to overwrite an existing file. Attachment bytes and filenames are untrusted. Downloads are limited to 20 MiB and require current account access and a live binding.

When a supported HTML message has no readable captured plain-text part, Mail displays a bounded text extraction labelled as derived and potentially incomplete. It does not render HTML or load remote resources. Formatting, hidden content and some links can be omitted; the captured MIME remains the source for inspection and forwarding.

The Mail captured-message view also supports literal, case-insensitive search across the selected account scope and message-label view. It searches captured sender, recipient and subject headers, snippets, and bounded plain text in supported explicitly labelled encodings; it does not search attachments, HTML, unsupported encodings, or oversized bodies. Capture and search coverage are incomplete, so no match is not evidence that the provider has no matching mail. An empty page with a continuation cursor is not the end of a search.

### Agent account access settings

Mail reads installation settings from `.vrooli/config.json` using the shared
scenario configuration loader to seed its runtime settings on first use. Set
`allow_owner_agents_read`, `allow_owner_agents_draft`, and
`allow_owner_agents_read_codes` under `settings` before first use. All three
default to `false`, and each can carry its own optional Unix deadline so access
expires without discarding the owner's intent. Once seeded, the runtime store
owns the values; changing the file does not overwrite them. An authorized human
can change them on the Settings page, or inspect them with `vrooli-mail accounts
access-settings` and update them with `vrooli-mail accounts
update-access-settings --revision REVISION --read true --draft false
--read-codes false`. Updates require the current revision and the
`vrooli-mail:destructive` capability.

When an owner enables a setting, Mail recognizes verified Agent Manager agents
without requiring per-agent approval or a shared operation grant, and grants
the matching Mail read/draft capability for that request. A locally attached
agent whose verified token has no owner subject is attributed to the
installation's mailbox owner only when exactly one owner is registered. The
settings never authorize sending, approve an email, or allow access to another
owner's account. With the settings disabled, agents can still use a shared
Agent Manager operation grant as described below.

With those settings disabled, a verified agent can also use a shared Agent
Manager operation grant for `mail.message.read` or `mail.draft.write` on
`vrooli-mail:account/ACCOUNT_ID`, together with the corresponding Mail
capability. This shared grant path applies to account, message and draft
access, including a reply wait whose expiration does not exceed the grant.
For a parked wait, Mail stores the authorization ID and checks its current
state with Agent Manager; if that check is unavailable, the wait cannot report
status until it recovers. No operation token is stored in Mail.

The shared `mail-approved-sending` policy covers `mail.send.approved` for an
exact account. It permits an agent to submit an independently approved exact
revision; it does not approve a message or authorize changed content. Mail
also requires the current provider send binding and a verified sender alias.

### Delegating message organization

An agent can organize mail using the shared `mail-organizing` operation grant
for the exact `vrooli-mail:account/ACCOUNT` target. It covers `archive`,
`unarchive`, `mark_read`, `mark_unread`, `star`, and `unstar`; the agent also
needs account read access. Revoke the shared grant through Agent Manager. The provider binding
must still have Gmail modify permission. Rebinding invalidates the delegation.
If an operation's result is unknown, synchronize the mailbox and inspect the
message before deciding whether to try again.

## Request read access for a live session

In an independent owner terminal on swarminator, replace SESSION with the
agent's exact live session selector.

```bash
vrooli-mail accounts review-read --local-owner --session SESSION
```

The CLI verifies the local owner against the discovered Mail service and
selects a single registered account. With several mailboxes, add
`--account you@example.com` or the exact account ID. It refuses ambiguous
matches and incomplete pages. Use `accounts recovery-list --local-owner`
to inspect the accounts privately. With no registered account, complete
the Integration Hub binding and Mail registration first.

Review the private approval URL in your browser. The request covers reading
one mailbox for up to one hour. It cannot authorize drafting or sending.
Approval replaces the existing session grant. After approval, the agent
can check `vrooli-mail accounts list`. Installation access settings, binding
health and mailbox access expiry still apply.
