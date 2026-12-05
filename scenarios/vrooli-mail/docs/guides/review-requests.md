# Requesting review of a saved email

Before using an account, an independently verified owner selects a connection in Integration Hub and binds it to `vrooli-mail` with context `mailbox`; see the Integration Hub Google account setup documentation. Register the bound connection with `vrooli-mail accounts register --connection CONNECTION_ID --expires-at 2027-01-01T00:00:00Z`, replacing the example with a future expiry within one year. Registration grants the owner read access only. It does not grant draft or send access, and repeating registration does not extend an existing grant. The command prints the local account and binding IDs; retain the binding ID for recovery.

After replacing a Hub binding for the same provider mailbox, use `vrooli-mail accounts rebind --account ACCOUNT_ID --connection CONNECTION_ID --expected-binding OLD_BINDING_ID --expires-at TIMESTAMP`. Rebinding invalidates the previous draft and send grants, which must be granted again. If the old binding is already unavailable and its ID was not retained, the current account read API cannot recover that ID; rebind is unavailable until it can be recovered from trusted records.

Create an account draft with `vrooli-mail drafts create --request-file draft.json`. The file uses `CreateDraftRequest` protobuf JSON, for example:

```json
{"id":"stable-draft-id","accountId":"account-id","content":{"sender":"sender@example.test","to":["recipient@example.test"],"subject":"Subject","textBody":"Message text"}}
```

The caller chooses the draft ID and needs current draft authority for the account. Use `vrooli-mail drafts get --account account-id --id stable-draft-id` to inspect the current content and revision. To update it, supply `vrooli-mail drafts save --request-file save.json` with the same `id`, `accountId`, replacement `content`, and the current `revision`. If a create or save response is lost, inspect the same draft before deciding what to do; do not blindly overwrite a newer revision. Treat these request files and command output as private mail content.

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

An agent needs its baseline Mail capability and an independently issued send grant for its exact run and account. The send grant does not approve a message: the exact proposal still needs a verified human approval. A read grant is also needed to reconcile delivery or inspect follow-up instructions. An owner can manage these grants with the `vrooli-mail accounts` commands.

Use a provider thread ID from a delivery receipt with `vrooli-mail messages thread --account account-id --thread provider-thread-id` to inspect captured message summaries. Follow the printed cursor to continue. The list is limited to the selected account and only reflects captured messages; it does not prove that synchronization is complete, classify a message as a reply, or automatically notify the follow-up owner.

For a verified sent command, `vrooli-mail delivery follow-up --account account-id --command stable-unique-command-id` retrieves the follow-up owner and the approved on-reply and on-silence instructions, together with the provider thread ID. This read rechecks the account grant and binding. It does not itself detect or route replies.

Use `vrooli-mail delivery follow-ups --account account-id` to discover sent commands and their saved plans without already knowing their command IDs. The list is paginated by command ID and checks current access and mailbox identity for every returned item. Plans remain visible after reconnecting the same provider mailbox. The owner is descriptive text; it is not an authenticated notification destination.

To narrow the captured thread to possible replies, pass its Internet Message-ID from that follow-up result with `vrooli-mail messages thread --account account-id --thread provider-thread-id --references '<original-message-id>'`. Matching is based on exact `In-Reply-To` or `References` header tokens and excludes messages labeled sent or draft. Header matches can be forged, and missing captures or unusual headers can hide replies. An empty page may still have a cursor; continue until no cursor remains. This is evidence to inspect, not a verified sender identity.

During synchronization Mail also records matching possible replies in the same transaction as their captured messages, withdrawing a candidate if its message is removed or no longer matches. When a send is confirmed, Mail schedules a durable scan of already captured messages. Bounded passes run after confirmation, reconciliation, sync advances, and in a local background worker. Large or interrupted scans retain their position for a later pass; a damaged captured message can prevent its scan from advancing until repaired.

The review form can request a generic possible-reply alert to the verified account owner. Notification Hub must be configured for that exact owner and Mail must have its sender credential; a mismatch is refused. Mail retries a lost acceptance with the same notice terms, and Hub deduplicates it. A damaged captured reply or uncertain Hub response is deferred for one minute, allowing other pending alerts in the account to proceed. Notifications are attempted in bounded passes after confirmation, reconciliation, and sync advances, so delivery is not guaranteed immediately or while those operations are idle. The descriptive follow-up owner may be different and is not an authenticated routing destination; automatic handoff to that person or agent remains unavailable.

Use `vrooli-mail messages get --account account-id --id message-id` to inspect one captured message. Human output quotes untrusted sender, subject, and UTF-8 plain text and limits its size. Use `--json` for the captured MIME structure, including encoded bodies and headers; provider content must be treated as untrusted, and attachment references are not downloaded files.

The Mail captured-message view also supports literal, case-insensitive search across the selected account scope and message-label view. It searches captured sender, recipient and subject headers, snippets, and bounded UTF-8 plain text; it does not search attachments, HTML, unsupported encodings, or oversized bodies. Capture and search coverage are incomplete, so no match is not evidence that the provider has no matching mail. An empty page with a continuation cursor is not the end of a search.
