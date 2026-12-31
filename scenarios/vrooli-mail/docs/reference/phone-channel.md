# Phone channel — setup-status contract and backend surface

Vrooli Mail owns two communications channels: **email** (Gmail) and **phone
messages** (inbound SMS/iMessage a person's own phone received). This document
publishes the phone channel's stable contract so the guided-setup UX and any
other consumer can build against it.

## Guided-setup status (published contract)

```
GET /api/v1/channels/setup/status?kind=phone&platform=<ios|android>
```

Response (`200 application/json`):

```json
{
  "kind": "phone",
  "platform": "ios",
  "steps": [
    { "id": "mac_signed_in", "status": "done", "detail": "Messages signed in" },
    { "id": "full_disk_access", "status": "todo", "detail": "grant Full Disk Access to the reader" }
  ],
  "messages_signed_in": false,
  "forwarding_enabled": false,
  "fda_granted": false,
  "last_message_at": "2026-12-30T10:00:00Z",
  "ready": false,
  "webhook_url": "https://…/api/v1/channels/phone/inbound"
}
```

Field names are stable once published:

| Field | Type | Meaning |
|---|---|---|
| `kind` | string | The channel kind (`phone`). |
| `platform` | string | `ios` or `android` (the queried platform). |
| `steps` | array | Per-step state, `{id, status, detail}`. |
| `steps[].status` | string | `done`, `todo`, or `blocked`. `blocked` means the service is telling the operator something it cannot infer. |
| `messages_signed_in` | bool | Messages is signed in on the macOS reader node. |
| `forwarding_enabled` | bool | iPhone Text Message Forwarding is evidenced by SMS rows. |
| `fda_granted` | bool | `chat.db` is readable (Full Disk Access). |
| `last_message_at` | string \| null | RFC3339 time of the newest captured message; `null` when unknown. |
| `ready` | bool | Every reported step is `done`. |
| `webhook_url` | string (optional) | The address transports post inbound messages to. Present only when configured. |

Step ids use the guided-setup vocabulary shared with the UX
(`ui/src/features/channels/steps.ts`): `mac_signed_in`, `full_disk_access`,
`forwarding`, `forwarding_code`, `shortcuts_automation`, `shortcuts_webhook`,
`kde_connect_pair`, `sms_access`, `code_received`. A path that does not declare
a reported step simply ignores it.

`400` is returned for an unknown `kind` or a `platform` that is not
`ios`/`android`.

The same status is available as the typed Connect RPC
`vrooli.vrooli_mail.v1.phone.PhoneService/GetSetupStatus` for the CLI and
agents.

## Inbound webhook

```
POST /api/v1/channels/phone/inbound      (alias: /api/v1/channels/phone/ingest)
Authorization: Bearer <VROOLI_MAIL_PHONE_INGEST_TOKEN>
```

Body (JSON): `{platform, source?, sender, body, received_at?, message_id?, account_id?}`.
`received_at` accepts RFC3339 or Unix seconds; `message_id` is derived from the
content when omitted, so a retried post never duplicates a message. Response
`202 {"message_id","account_id"}`. The webhook fails closed (`401`/`503`) unless
`VROOLI_MAIL_PHONE_INGEST_TOKEN` is configured.

`POST /api/v1/channels/phone/reader-status` accepts the macOS reader's
readiness report (same bearer token). It carries no message content.

## macOS reader verb

```
vrooli-mail phone reader [--diagnose-only] [--limit N] [--redact-codes=true]
                         [--db PATH] [--report-url URL] [--ingest-url URL]
                         [--report-token TOKEN] [--json]
```

Runs on the macOS node (`minimouse`). It diagnoses readiness and reads recent
messages from `~/Library/Messages/chat.db` read-only, reading the write-ahead
log so the newest rows are visible, and decoding the `attributedBody`
typedstream blob (it never gates on `text IS NOT NULL`). Codes are redacted by
default so a diagnostic never prints a live verification code.

Bridge dispatch (verb `vrooli-mail phone reader`):

```
vrooli-bridge relay call \
  --node-id 58a4f1d0-2846-46b9-9f9b-4e1ddca963f0 \
  --scenario vrooli-mail \
  --command "vrooli-mail phone reader" \
  --arg --json
```

The node must hold `vrooli-mail:read` and `vrooli-bridge:read`.

## Reader sync (the control plane ingests the reader)

The node cannot reach this API — it is localhost-bound — so the **control
plane** runs the reader and ingests the result. It dispatches the verb above
through Bridge, stores the diagnosis as reader status (so
`/api/v1/channels/setup/status` describes the Mac), and captures every message
it read, deduplicated by message id.

```
vrooli-mail phone sync-reader [--account ID] [--limit N] [--json]
```

Typed form: `vrooli.vrooli_mail.v1.phone.PhoneService/SyncPhoneReader`.

Configuration (scenario environment, `.vrooli/service.json`):

| Variable | Meaning |
|---|---|
| `VROOLI_MAIL_PHONE_NODE_ID` | The bridge node that hosts the reader. **Unset fails closed**: the sync returns a clear error instead of guessing a node. |
| `VROOLI_MAIL_PHONE_SYNC_INTERVAL` | Optional. When set to a duration (e.g. `1m`), the API also syncs on that interval so a texted code arrives without a caller. Off when unset; the interval is clamped to a 15-second floor so it can never spin. |

The reader is dispatched with `--redact-codes false`: the store answers
`WaitForPhoneCode` from captured bodies, and a body is untrusted text, never a
credential. Nothing about a code is stored as its own field.

## persona adapter

`api/cmd/phone-adapter` implements persona's exact contract — `POST /v1/health`,
`/v1/code`, `/v1/send` — so `PERSONA_SMS_ADAPTER_URL` (or
`PERSONA_DEVICE_ADAPTER_URL`) can point at it. `/v1/send` fails closed (`501`)
until a send transport is configured; reading codes never depends on it.

## Verification codes are ephemeral

A code is extracted on demand under the separate phone-code permission
(principal `secrets-manager-phone-code-reader`, scope
`vrooli-mail:phone-verification-code.read`). It is **never** stored as account
data, logged, indexed, or made a credential-rotation target.
