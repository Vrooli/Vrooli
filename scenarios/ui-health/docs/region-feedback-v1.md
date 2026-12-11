# UX region feedback v1

`region-feedback-v1.schema.json` is the shared event shape used by the RCL
provider, Notification Hub packet notes and UI Health intake. It describes a
single correction with enough evidence to identify and reproduce one region.

## Cross-field rules

The JSON Schema checks field shape. Consumers must also enforce these
relationships:

- For `origin.kind: served-page`, `origin.id` equals `capture.id`.
- For `origin.kind: hub-packet`, `origin.id` identifies the Hub ask and
  `origin.attachment` is the exact attachment name that owns the region.
- `region.bounds` uses normalized coordinates from 0 to 1 and the entire
  rectangle must fit inside the captured image (`x + width <= 1`,
  `y + height <= 1`).
- `capture.image.path` and `region.crop.path` are relative paths within the
  private local evidence bundle. They must use canonical slash-separated
  paths and must not escape that bundle; drive/URL syntax and empty or dot
  path segments are rejected consistently by each consumer.
- `text` is one non-empty line, at most 500 characters. The data stays local
  and private; it must not be sent to a remote service.
- Correction text and the human-readable region label cannot be whitespace
  only, even though JSON Schema only describes their string lengths.

The served-page and packet origins keep different identities on purpose: a
page correction is tied to its capture, while a packet correction is tied to
the ask and attachment that the operator answered. The region ID and note text
from a packet answer remain in the Research Desk inbox as exact attachment
notes, even when the implementing agent reads the answer later.

UI Health intake validates the event before it creates its idempotent local
receipt and owner/EX1 queue entries. A queued receipt establishes durable
local handoff only; it is not evidence of a live owner consuming the item or
EX1 creating a tested rule.

The `202` receipt for a new event and `200` receipt for an identical replay
include the exact correction object from the owner queue plus its SHA-256
digest. The sender can verify that the local queue preserved the selected
region and operator text. The status remains `queued`; it does not mean an
owner agent has read the correction or completed the source fix.

## Producer handoffs

- A served-page RCL host should resolve capture and region evidence, then
  supply a `submitCorrection` callback that posts that event, with the
  operator text, unchanged to `POST /api/v1/ux/region-feedback`. UI Health
  returns `202` for a new queued event and `200` for an identical replay.
- A Notification Hub packet answer stores an attachment name, exact
  `regions/<id>.json` path and note. The Research Desk courier reads those
  fields and carries them into the owner agent's inbox as JSON. This packet
  answer path gives the agent the exact region and text; it is not itself a
  served-page intake request.

The two producer paths share region and capture identities but have different
destinations: served corrections enter the local owner/EX1 queues, while a
packet answer steers the implementing agent. UI Health does not yet have an
EX1 rule-ingestion endpoint. Owner agents use UI Health's existing
api-core/authn request identity path to read and acknowledge exact queued
corrections:

- `GET /api/v1/ux/region-feedback/owners/<owner>/corrections` lists a bounded,
  keyset-paginated inbox. The verified caller needs `<owner>:read`; listing is
  side-effect free and each item includes its exact correction and digest.
- `POST /api/v1/ux/region-feedback/owners/<owner>/corrections/<id>/read`
  records that verified actor's read receipt and returns the same exact event.
- `POST /api/v1/ux/region-feedback/owners/<owner>/corrections/<id>/ack` accepts
  `{"event_sha256":"<digest from the read>"}`. The verified caller needs
  `<owner>:write`, and the same actor must have read the same event digest.
  Replays return the stable acknowledged receipt; another actor cannot
  acknowledge an event read only by the first actor.

Use `vrooli ux corrections --owner <scenario>` to inspect pending receipts
through the UI Health CLI. Pass `--cursor` to continue paging. With the exact
owner read capability, `--json` also includes the private correction event.
Keep that output local. Listing leaves read and acknowledgment receipts
untouched. To record the explicit read, use
`vrooli ux corrections read --owner <scenario> --id <correction> --json`.
The same actor can acknowledge the event with
`vrooli ux corrections ack --owner <scenario> --id <correction> --event-sha256 <digest>`.
The acknowledgment confirms receipt of that exact event. Record implementation
and verification evidence in the target's design decision.

The owner receipt contains the original correction object, correction ID,
owner scenario, event digest, queue timestamp and current queue age in seconds,
verified actor subject and read/ack timestamps. The timestamp and age are
available for an owner-age policy; no SLA threshold or automatic escalation is
configured by this contract. A partial unique index permits only one
acknowledgment for each correction; later authorized reads show that same
acknowledger and timestamp, and a second actor cannot create another ack.
api-core/authn stays passive for other UI Health routes; protected owner routes
fail closed when no verified principal or exact owner capability is present.
No credential was issued for this work. The API uses the scenario-authenticator
provider configured by the runtime; synthetic test identities prove
authorization behavior without representing a real owner run.

This consumer does not claim source-fix completion or EX1 rule creation. The
EX1 queue still awaits the local correction-to-rule workflow and a tested rule.
Do not interpret queue creation, a read receipt or the courier inbox record as
owner completion or rule creation.
