# Feedback API

Feedback on a book is one message. The operator types what they think and may
add a verdict, ratings on any aspects, marks on covers or pages, and files.
The quality ledger stores each message as a **finding**, so root-cause work,
related-book flags and trust all keep working on the same record.

This page is the contract for that message. The rest of the quality ledger
(snapshots, flags, propagation, trust) is in [api-endpoints.md](api-endpoints.md).

Vocabulary is data in `config/quality.json` and is returned by
`GET /api/quality/config`. Nothing here is an enum in code.

## The message

`POST /api/quality/findings` with a JSON body. `edition_id` is required. At
least one of `statement`, `decision`, `ratings`, `marks` or `attachments` must
carry content; everything else is optional.

| Field | Meaning |
|---|---|
| `edition_id` | The exact edition the feedback is about (64 hex). |
| `statement` | The text. May be empty when another field carries content. Up to 6000 characters. |
| `decision` | A verdict id from `decisions` (`keep`, `revise`, `reject`, `discuss`), or absent. |
| `ratings` | Object of aspect id to integer 0–10. Aspect ids are `overall` or any facet id. |
| `marks` | List of marks (below). Up to 24. |
| `attachments` | List of attachment ids returned by the upload endpoint. Up to 12. |
| `facets` | Aspects the message is filed under. Optional; derived when absent. |
| `kind`, `severity`, `status`, `title`, `desired_outcome`, `root_cause`, `tags`, `evidence`, `linked_editions`, `fix_edition_id`, `resolution_note` | Triage fields. Optional; defaults below. |

Accepted aliases, so older writers keep working: `rating` is
`ratings.overall`; `facet` is a one-item `facets`; `scope` with a type other
than `edition` is a one-item `marks`. When an alias and its field are both
sent they must agree (`facet` equals `facets[0]`, `rating` equals
`ratings.overall`); a non-edition `scope` together with `marks` is rejected.

A `null` rating value removes that aspect. Facet ids, rating aspects, mark
types and limits come from `facets`, `rating_aspects`, `mark_types` and
`feedback` in the config.

### Marks

A mark points at one part of the book.

```json
{ "type": "spread", "spread": 2, "page": 7,
  "region": { "x": 0.12, "y": 0.20, "width": 0.30, "height": 0.18 },
  "asset": "spreads/spread-02.png",
  "crop_attachment_id": "…", "note": "the duck" }
```

- `type` is `cover`, `spread`, `page` or `asset`. `cover` needs `cover` (the
  cover slug); `spread` needs `spread` and may carry `page`; `page` needs
  `page`; `asset` needs `asset`.
- `region` is a box and `point` (`{x, y}`) is a pin. Both are fractions of the
  marked image, origin top left, each value from 0 to 1. A region has a
  positive width and height and stays inside the image (`x + width` and
  `y + height` at most 1). A mark with neither means the whole cover, spread
  or page. A mark never carries both.
- `page` is a positive integer no larger than the edition's page count;
  `spread` is a positive integer.
- `asset` is the proof-relative image the fractions refer to. It must be a
  relative path with no `..` segment.
- `crop_attachment_id` is an uploaded image of the marked area, so a reader
  without the proof still sees what was marked. It is named only here, not in
  `attachments`, and counts as referenced by the finding.
- `note` is an optional label of up to 200 characters.
- The server assigns each mark an `id` (8 hex) when the writer does not.

### What the server derives

- **`facets`.** When the writer names none: the facets implied by the marks
  (`mark_facets` in the config; a cover mark implies `cover`), then every rated
  aspect in config order. If that is still empty, every facet whose inference
  keywords appear in the statement, in order of first appearance. If nothing
  matches, `other`. `facet` in the response is `facets[0]`.
- **Triage defaults.** `kind`, `severity` and `status` come from the verdict's
  `defaults` in the config when the writer does not set them, and from
  `finding_defaults` (`defect`, `medium`, `open`) when there is no verdict.
  `keep` records a closed note; the others record open feedback.
- **`title`.** The first 90 characters of the statement, or a summary of the
  verdict, ratings, marks and attachments when there is no statement, joined
  with ` · `, for example `Revise · Overall 4/10, Cover 6/10 · cover v1 · 1
  attachment` (labels from the config; one mark is described, several are
  counted).
- **`rating`** is `ratings.overall`, and **`scope`** is the first mark without
  its region, or `{"type": "edition"}`. Both exist for readers that predate
  this contract.

`assessor` says who made the assessment: `operator` or `ai`. It is derived on
every read and never stored. A message is the operator's when its `actor` is in
`feedback.operator_actors`; an imported deliverable verdict is the operator's
unless it names a judge other than the operator; anything else is an AI's.
The API names the actor itself: a request that offers an agent identity token
or a harness session (every `book-studio` CLI call made from a coding agent
does) is written as `agent:<profile or harness>`, and only a request with
neither is written as `local`.
Wherever both have rated the same aspect of the same edition, the operator's
rating is the one reported, however old it is.

The response is 201 with the stored finding: the fields above, `id`,
`created_at`, `actor`, `assessor`, `snapshot_id`, `history`, the marks with their ids,
and `attachments` as full records (`id`, `name`, `media_type`, `size`,
`sha256`). `auto_flags_created` and `auto_flagged_edition_ids` are present
when the message flagged related books.

`PATCH /api/quality/findings/{id}` accepts the same fields except
`edition_id`. Sending `ratings`, `marks`, `attachments` or `facets` replaces
that whole field; `rating` alone changes only `ratings.overall`. The patched
finding must still carry content. Derived fields follow the new content when
the writer never set them: `facets`, `title`, `kind`, `severity` and `status`
are derived again from the patched message when their stored value still
equals what the server derived before the patch (so changing the verdict from
`discuss` to `keep` closes an untriaged message, but a severity someone chose
stays). Sending `facets: []` or `title: null` asks for derivation.

What a message says (`statement`, `decision`, `ratings`, `marks`) is changed
only by an author of the same kind: an agent may triage the operator's
message but not reword or re-score it, and the operator's client cannot
re-score an AI's. The refusal is a 422 that names the fields; reply with a new
message instead.

Errors are plain text: `422 Could not create finding: <reason>` (or `Could
not update finding: <reason>`), where the reason names the field, for example
`marks[0].region must stay inside the image`. `PATCH` on an unknown finding is
404.

### Related-book flags

A message flags related books when its verdict is in
`auto_flag.flag_decisions` or its severity is in `auto_flag.min_severities`.
Related books are found per facet. Each facet the message is filed under is
judged on its own: a book qualifies for that facet when it scores at least
`propagation.min_score` on that facet's rules and shares one of that facet's
anchors, exactly as a single-facet message. One facet's anchor never counts
for another facet's features. A book is related when any one facet
qualifies; its `score` is the best qualifying facet's score, `matched` merges
the qualifying facets' matches, and `facets` lists the qualifying facets in
the message's facet order. A facet the operator rated at or above
`auto_flag.clear_rating` is not a concern and is not judged; if every facet
is cleared, only `linked_editions` are flagged.

A flag records the facets that qualified for that book as `finding_facets`,
and `finding_facet` is the first of them, so a book that only shares fonts
with a message filed under illustration and typography is flagged under
typography only. Flags raised through `linked_editions` carry the message's
full facet list. Patching `facets`, `ratings` or `decision` re-checks related
books and may add flags; existing flags are never rewritten. Propagation
candidates and shared rows in `check` carry the same qualifying `facets`; a
row matched through `linked_editions` or a confirmed shared entity carries
the message's full facet list.

`GET /api/quality/check/{edition}` rows and the agent prompt describe every
facet, rating and mark: rows carry `facets`, `ratings`, `ratings_text`,
`marks`, `mark_descriptions` (for example `spread 2, page 7, box 12–42%
across, 20–38% down of spreads/spread-02.png “the duck”`) and `attachments`
(`id`, `name`, `media_type`).

## Attachments

`POST /api/quality/attachments?edition={edition_id}` with
`multipart/form-data` and one `file` part. The limit is 25 MB a file. The
response is 201 with `{id, edition_id, name, media_type, size, sha256,
created_at}`. The id is 32 hex.

The server decides `media_type` from the bytes, not from the client: images,
PDF, audio and video by signature; text as `text/plain` unless the client
named another type in `attachments.text_media_types` (Markdown, CSV, JSON);
HTML, SVG and XML as themselves; anything else `application/octet-stream`.
The name is reduced to a base name without control characters, at most 200
characters. A part over 25 MB is 413; an empty or missing `file` part, or a
second one, is 400.

`GET /api/quality/attachments/{id}` returns the bytes. Images (PNG, JPEG,
WebP, GIF), PDF, plain text, audio and video are served inline with their own
type (`attachments.inline_media_types` and `inline_media_prefixes`). Every
other type is served as a download, and HTML, SVG and XML never render inline.
All responses carry `X-Content-Type-Options: nosniff` and
`Content-Security-Policy: sandbox; default-src 'none'`, and honour range
requests. Embed images with `<img>` and media with `<audio>`/`<video>`; a
browser may refuse to show a PDF opened directly under the sandbox policy, so
offer PDFs as a link that also works as a download.

`DELETE /api/quality/attachments/{id}` removes an attachment no finding
refers to and returns 204. It returns 409 when a finding refers to it, as an
attachment or as a mark's `crop_attachment_id`, and 404 when it does not
exist.

A finding may only name attachments uploaded for its own edition. Attachments
no finding refers to after seven days are removed by `quality sync`.

## The shared record

A judgement given here is also written to the edition's owner `.deliverables`
record through `tools/deliverable-records`, which is what `tools/assessment`
and every research climb read. Book Studio keeps the thread, the exact marks,
the pictures and the triage; the owner record keeps what was judged. Creating
or patching a finding returns `shared_record`:

| `status` | Meaning |
|---|---|
| `recorded` | New verdicts were appended; `recorded` lists their refs. |
| `unchanged` | The owner record already says this. |
| `none` | Nothing to record: the finding was imported from that record, carries only attachments, or is an agent's note without a score. |
| `unregistered` | The edition has no deliverable record yet. The message is saved; it is recorded once the edition is registered. |
| `error` | The shared writer refused; `error` says why. The message is saved. |

One finding becomes these verdicts, each with the ref
`book-studio:finding/<id>#<slot>@<time>`:

- **`rating:<aspect>`**, one per score: `rate_only` with the `score`. The
  overall score carries no `aspect`; a facet score carries the facet id, or
  the shared name where `shared_record.aspects` renames it (`typography` is
  `type`).
- **`message`**, when there are words, a verdict or marks: the statement
  (with each mark's note on its own line) as `note`, the marks as `parts`
  (`kind` is the mark type, `ref` the cover, spread, page or image), and the
  decision from `shared_record.decisions`: `keep` is `approve`, `revise` and
  `reject` are `revise`, `discuss` is `feedback_only`.

Three rules keep that honest. `keep` approves the version only when the
message has no marks; with marks it is feedback on those parts. Only the
operator approves or asks for a revision: an agent's finding is recorded under
`critic:<actor>` as a rating or feedback, and only when it carries a score. A
changed score or statement is appended as a later verdict that supersedes the
earlier one; the owner record is append-only, so a score removed from a
finding stays recorded as it was said.

An approval makes the edition production-ready in the catalog, and a later
rating or note does not revoke it: only the operator's latest `approve` or
`revise` (or an explicit `publish_as_is`) decides. `book-studio quality sync`
records anything that was missed and never writes twice (the worker command
alone is `python3 -m book_studio.quality export-verdicts`);
verdicts this bridge wrote are not imported back as findings.

## Review state

A concept stops being "awaiting review" once its featured edition has any
message from the operator (an actor in `feedback.operator_actors`; the UI
writes as `local`), or any message with a verdict or a rating. Open messages
and open flags then keep it in "needs attention".

Per-facet open counts in `GET /api/concepts` count a message under every facet
it is filed under that is still a concern (a facet the message rated at or
above `auto_flag.clear_rating` is not open work), and a flag under every facet
in its `finding_facets`. A
facet's rating is the newest `ratings[facet]`; the concept rating is the
newest `ratings.overall`. A finding written before this contract with one
`rating` reads back as `ratings.overall` only, so it no longer doubles as the
rating of its facet.
