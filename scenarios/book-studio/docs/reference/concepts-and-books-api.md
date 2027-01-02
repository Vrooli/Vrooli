# Concepts and books API

Book Studio has two operator-facing objects above the immutable edition store.

- A **concept** is one book idea and every retained edition of it. The server
  groups editions into concepts; no client rebuilds that grouping.
- A **book** is a concept the operator marked complete at one exact edition. It
  carries what publishing needs afterwards: lifecycle, listings, analytics
  sources and sale or marketing events.

Operator decisions (preferred cover, completion, lifecycle, listings, sources)
live in the durable `portfolio` store. Everything else in these responses is a
projection of the edition store, the proof library and the quality ledger.
Vocabulary (lifecycle states, channels, analytics source kinds, shelf
groupings) is data in `config/portfolio.json`; the API returns it from
`GET /api/portfolio/config` and validates writes against it.

All responses are JSON with `Cache-Control: no-store`. Keys use snake_case.
`edition_id` and `proof_id` are 64-character lowercase hex; listing, source
and event ids are 32-character lowercase hex. A concept or book `key` matches
`^[a-z0-9]+(?:-[a-z0-9]+)*$`. Successful writes return 200 with the updated
detail. Errors are plain text with an operator-readable message: unknown keys
or item ids return 404, invalid bodies 400, a non-JSON body 415, and a write
the vocabulary or a lifecycle rule rejects 422.

## Concept grouping

Concepts group every edition in the quality ledger's snapshot index.
`key` is the slug of the edition's base title: the text before ` · `, with
` — ` parts that start with a copy name (`current print proof`,
`publisher packet`, `publisher review`, `page N candidate`, `seller candidate`)
removed. "A Place Out of the Rain — Board Book" is therefore its own concept.
Concepts are ordered with proofed concepts first, then by title.

For an imported PDF set its document title to the concept title before running `book-studio editions intake-pdf file.pdf --json` and `book-studio quality sync`. Register the resulting exact edition ID in `config/portfolio.json` under `fixed_pdf_reviews` with `version`, `book_type` and boolean `review_requested`. This metadata only applies to fixed PDF handoffs. Registered PDFs stay in the primary comparison list. The newest requested one takes precedence until the request flags are cleared. This changes no audit or approval. A `pdf_only` version offers its source PDF and page review.

Otherwise the **featured** edition is the newest edition with a proof, else the newest
audited template edition that is not a publisher copy, else the newest edition
marked latest, else the newest. "Newest" is a numeric-aware version comparison.

A version is `primary` when it is the featured edition or a sibling an operator
would compare with it; publisher packets, samples and unaudited legacy copies
are `other`. Precisely: a proofed sibling is `other` only when its template
differs from the featured edition's; an unregistered, unproofed sibling is `primary` only
when its audit passed and it is not a publisher copy (version contains
`publisher-packet`, `publisher-review` or `publisher-[packet-]sample`).

## Cover thumbnail

For a fixed PDF with an embedded cover, register a `cover_group` for each distinct interior and a `cover_slug` for each design in `fixed_pdf_reviews`. Only editions in the same concept and group appear side by side. Save a preference with that exact PDF edition ID and slug. The concept list uses page one of `preview_edition_id`, matching the preferred slug within the featured group or falling back to the featured edition. The choice leaves the review target and approved book unchanged.

For standalone proof covers, `thumbnail` represents the concept in lists.

1. The preferred cover, when the operator chose one and the featured edition
   has a cover with the same `style_id` (else the same `slug`). `source` is
   `preferred`.
2. Otherwise the **second** cover of the featured edition's proof when it has
   two or more, else the first. `source` is `default`.
3. When the featured edition's proof has no covers, rules 1 and 2 apply to
   the newest proofed edition that has covers.
4. `null` when no edition of the concept has a proof cover.

## Review state

`review.state` is one of:

| State | Meaning |
|---|---|
| `awaiting` | The featured edition asked for review and has no operator message, verdict or rating yet. |
| `attention` | Open findings or open flags exist, or the featured edition's audit failed. |
| `reviewed` | Reviewable, nothing awaiting and nothing open. |
| `none` | Legacy concept with no proof and no audited edition. |

Precedence is `awaiting`, then `attention`, then `reviewed` (reviewable
concepts) or `none`, so a legacy concept with open findings is in
`attention`. The wait ends with any finding on the featured edition written by
an actor in `config/quality.json` `feedback.operator_actors` (the UI writes as
`local`), or any finding with a `decision` or a non-empty `ratings`. `blockers`
counts open findings whose severity is in `trust_policy.high_severities`; open
flags exclude statuses marked `closed` in `flag_statuses`. `rating` is the
`ratings.overall` of the featured edition and each facet's `rating` is its
`ratings[facet]`: the operator's rating where the operator gave one, else an
AI's, and the most recently updated within either (see `assessor` in the
[feedback contract](feedback-api.md)). A facet's `open` counts
every open finding filed under it (`facets`), and `flagged` every open flag whose
`finding_facets` include it, so one message can count under several facets.
See [feedback-api.md](feedback-api.md).

`priority` sums the weights in `config/portfolio.json` `review.priority`:
`requested` when awaiting, `audit_failed`, `open_blocker` per blocker,
`open_finding` per other open finding and `open_flag` per open flag.
`reasons` lists, in order: "Review requested", "Audit failed", blocker and
finding counts, and one "Flagged by feedback on {source edition} · {facet + facet}"
per distinct flag. The review queue is every concept in `awaiting` or
`attention`, ordered by `review.priority` descending.

## Example library

The API returns one collection with disjoint stage counts. New groups default to `showcase` and open at `/library/:key`. Register an editorial commitment under the concept key in `config/portfolio.json` in `production_briefs` to promote the whole group to `concept`. Existing book records retain their lifecycle. A showcase can receive cover choices, findings and ratings. Completion rejects it with 422. Review counts include all stages. Production scope depends on the reader promise, never an inferred minimum page count.

The CLI splits this collection with `concepts list` and `concepts list --library`. Use `--queue` alone for outstanding review across both. All counts remain global.

## Shapes

```jsonc
// ConceptSummary
{
  "key": "the-very-best-puddle",
  "title": "The Very Best Puddle",
  "subtitle": "…",                      // null when unknown
  "book_type": "early-reader",          // null when unknown
  "template_id": "early-reader",        // null when unknown
  "stage": "showcase",                  // "concept" | "showcase" | "book"
  "production_brief": null,              // registered editorial commitment when available
  "featured_edition_id": "e02b…",
  "featured_version": "0.1.0-generated-proof",
  "version_count": 1,
  "edition_ids": ["e02b…"],             // every edition grouped into this concept, newest first
  "page_count": 32,                     // null when unknown
  "updated_at": "2026-12-16T19:54:08Z", // newest proof update or deliverable date across the concept's
                                        // editions, ISO 8601 date or timestamp as recorded; null when unknown
  "has_proof": true,
  "reviewable": true,
  "audit_passed": true,                 // null when no audit
  "posture": "open",
  "thumbnail": {
    "proof_id": "e02b…", "asset": "covers/…-front.png",
    "cover_slug": "…", "style_id": "bright-activity-cover", "style_name": "Bright Activity",
    "palette": {"paper": "#ffffff", "ink": "#121820", "accent": "#84b2bd"},
    "source": "default"                 // "preferred" | "default"
  },
  "preferred_cover": null,              // or {"style_id","cover_slug","edition_id","chosen_at"}
  "review": {
    "state": "awaiting",
    "requested": true,
    "open_findings": 0,
    "open_flags": 1,
    "blockers": 0,
    "rating": null,                     // latest operator rating on the featured edition, 0-10
    "priority": 120,
    "reasons": ["Review requested", "Flagged by feedback on A Place Out of the Rain · Illustrations"],
    "facets": [                         // every facet in config/quality.json, in config order
      {"id": "cover", "label": "Cover", "open": 0, "flagged": 0, "rating": null}
    ]
  }
}

// ConceptDetail = ConceptSummary plus:
{
  "versions": [{
    "edition_id": "e02b…", "version": "0.1.0-generated-proof",
    "label": "The Very Best Puddle",    // the edition's own title, e.g. "… · Page 7 candidate"
    "template_id": "early-reader", "book_type": "early-reader",
    "kind": "primary",                  // "primary" | "other"
    "is_featured": true, "is_latest": true, "has_proof": true,
    "audit_passed": true, "review_requested": true, "posture": "open",
    "rating": null, "open_findings": 0, "open_flags": 1,
    "ratings": {"overall": {"value": 4, "assessor": "operator"}},  // every rated aspect and who rated it ("operator" | "ai")
    "thumbnail": { /* as above, resolved for this edition */ },
    "covers": [{"proof_id", "asset", "cover_slug", "style_id", "style_name", "palette"}],
                                        // every cover direction of this edition's proof, in proof order; [] without a proof
    "updated_at": "2026-12-16T19:54:08Z"
  }],
  "book": null                          // BookDetail once completed
}

// BookSummary
{
  "key": "the-very-best-puddle",        // same key as the concept
  "title": "The Very Best Puddle", "subtitle": null,
  "book_type": "early-reader", "template_id": "early-reader",
  "edition_id": "e02b…", "version": "0.1.0-generated-proof", "page_count": 32,
  "completed_at": "2026-12-17T18:00:00Z",
  "completed_year": 2026,               // derived from completed_at, for the year grouping
  "lifecycle": "ready",                 // an id from portfolio config `lifecycle`
  "category": null,                     // free operator label, e.g. "Children's"
  "cover": { /* thumbnail shape, resolved at completion and kept current with preferred cover */ },
  "listing_count": 0,
  "primary_listing": null,              // the earliest-added listing {"id","channel","label","url"}, or null
  "metrics": {
    "units": 0,
    "revenue": {"amount": 0, "currency": null, "by_currency": {}},
    "royalties": {"amount": 0, "currency": null, "by_currency": {}},
                                        // amount and currency are null when events mix currencies; by_currency has the totals
    "reviews": 0, "last_event_at": null,
    "evidence": "none"                  // "none" (nothing counted) | "imported" (every counted event came from an import)
                                        // | "recorded" (any counted event was operator- or agent-entered)
  }
}

// BookDetail = BookSummary plus:
{
  "concept_key": "the-very-best-puddle",
  "note": "",
  "listings": [{"id": "…32 hex", "channel": "kdp", "label": "Amazon paperback",
                "url": "https://…", "published_at": null, "added_at": "…"}],
  "analytics_sources": [{"id": "…32 hex", "kind": "manual", "channel": "kdp",
                         "label": "KDP royalty report", "url": null,
                         "status": "manual", "added_at": "…", "last_import_at": null}],
  "events": [{"id": "…32 hex", "edition_id": "e02b…", "kind": "sale", "at": "…", "channel": "kdp",
              "quantity": 1, "amount": 9.99, "currency": "USD",   // null when not recorded
              "note": "", "evidence": null,                     // the evidence reference as entered, or null
              "url": null, "origin": "operator",                // "operator" | "agent" | "import"
              "evidence_label": "recorded",                     // "recorded" | "imported"
              "recorded_at": "…"}],                             // newest first, across every edition the book was completed at
  "files": {"pdf": true, "epub": true, "whole_book": true},     // null fields when unknown
  "release": {"production_ready": true, "packet_prepared": false,
              "quality_status": "pass"},                // null fields when unknown
  "history": [{"at": "…", "actor": "local", "action": "completed", "detail": "…"}]
  // actions: completed, approval_withdrawn, reopened, lifecycle_changed, category_changed,
  // note_changed, listing_added, listing_removed, source_added, source_removed, event_recorded
}
```

## Endpoints

| Method and path | Body | Returns |
|---|---|---|
| `GET /api/portfolio/config` | | `PortfolioConfig` (below) |
| `GET /api/concepts` | | `{schema_version, counts:{concepts, showcases, awaiting, attention, books}, concepts: ConceptSummary[]}` |
| `GET /api/concepts/{key}` | | `ConceptDetail` |
| `PUT /api/concepts/{key}/preferred-cover` | `{edition_id, cover_slug}`; `cover_slug: null` clears it | `ConceptDetail` |
| `POST /api/concepts/{key}/complete` | `{edition_id, note?}` | `ConceptDetail` with `stage: "book"` |
| `POST /api/concepts/{key}/reopen` | `{note?}` or empty | `ConceptDetail` with `stage: "concept"`; the book record is kept with `lifecycle: "withdrawn"` history and leaves the shelf |
| `GET /api/books` | | `{schema_version, counts:{books, by_lifecycle:{…}}, books: BookSummary[]}`; only on-shelf books are listed, `by_lifecycle` counts every record including `withdrawn` |
| `GET /api/books/{key}` | | `BookDetail` |
| `PATCH /api/books/{key}` | any of `{lifecycle, category, note}` | `BookDetail` |
| `POST /api/books/{key}/listings` | `{channel, url, label?, published_at?}` | `BookDetail` |
| `DELETE /api/books/{key}/listings/{id}` | | `BookDetail` |
| `POST /api/books/{key}/analytics-sources` | `{kind, channel?, label, url?}` | `BookDetail` |
| `DELETE /api/books/{key}/analytics-sources/{id}` | | `BookDetail` |
| `POST /api/books/{key}/events` | `{kind, at?, channel?, quantity?, amount?, currency?, note?, evidence?, url?}` | `BookDetail` |

Rules the server enforces:

- `complete` requires an `edition_id` that belongs to the concept (else 422).
  It appends an approval to the book record; `library.build_catalog` reads
  active approvals as exact-version operator approvals (`decision: approve`,
  `publish_as_is: true`, `source: book-studio-completion`), so release
  readiness reports the edition production ready and `releases prepare`
  accepts it. Completing at another edition withdraws the previous approval;
  completing again at the same edition changes nothing. A new or reopened
  book starts at the config's `initial` lifecycle (`ready`); listings,
  sources and history are kept across reopen and completion.
- `reopen` requires a book on the shelf (else 422), withdraws its active
  approvals and sets the lifecycle marked `set_by_reopen` (`withdrawn`).
- A lifecycle must exist (422) and be `operator_settable` (422);
  a reopened book cannot change lifecycle until completed again (422).
- A lifecycle with `requires_listing` (`published`) needs at least one listing
  with a URL, both when set and when its last listing would be removed (422).
- Listing and source URLs must be `https:` or `http:` with a host (400).
  `channel` must be a config channel (422). An analytics source `kind` must
  exist and be `implemented` (422); only `manual` is.
- Events use the release ledger. The first event prepares the edition's
  release packet, so the release gates (production ready, no failed audit,
  no open quality blocker) apply and return 422 with the reason. A reopened
  book records no events (422). `amount` needs a `currency` (400); a sale
  without `quantity` counts `default_quantity` (1). Operator-entered events
  are stored with `origin: "operator"`, may omit evidence, and are labelled
  `recorded`; agent-entered ledger events still require evidence for
  sale, royalty and listing kinds. Nothing is ever presented as imported
  analytics unless an import wrote it (`origin: "import"`).
- Event `counts` in the config map each kind onto metrics (`units` from
  `quantity`, `revenue` and `royalties` from `amount`, `reviews` per event).

## Portfolio config

```jsonc
// PortfolioConfig — GET /api/portfolio/config
{
  "schema_version": 1,
  "lifecycle":    [{"id": "ready", "label": "Ready to publish", "description": "…"}],
                  // also: initial, operator_settable, on_shelf, requires_listing (server rules, informational)
  "channels":     [{"id": "kdp", "label": "Amazon KDP", "description": "…"}],
  "source_kinds": [{"id": "manual", "label": "Manual entry", "description": "…", "implemented": true}],
                  // only `manual` is implemented; also: status
  "event_kinds":  [{"id": "sale", "label": "Sale"}],
                  // also: requires_evidence, default_quantity, counts (metric mapping)
  "groupings": [{
    "id": "lifecycle", "label": "Status",
    "field": "lifecycle",               // a BookSummary field: lifecycle | book_type | category | completed_year
    "order": ["ready", "published", "archived"],   // known group values in display order, always strings
    "labels": {"ready": "Ready to publish"}        // display label per value in `order`
  }],
  "default_grouping": "lifecycle",
  "limits": {"note_chars": 4000, "label_chars": 120, "category_chars": 80, "url_chars": 2048,
             "listings": 50, "analytics_sources": 50}
}
```

`groupings` drives the bookshelf. `config/portfolio.json` names each grouping's
field and where its values come from; the server resolves `order` and `labels`
per request:

| Grouping | `order` | `labels` |
|---|---|---|
| `lifecycle` | on-shelf lifecycle states in config order | lifecycle labels |
| `book_type` | every book type in the snapshot index or on the shelf, by label | ids made readable (`early-reader` → `Early reader`) |
| `category` | categories of shelf books, alphabetical | the category itself |
| `year_completed` | years of shelf books' `completed_at`, newest first | the year |

`order` values are strings; compare a numeric `completed_year` with
`String(value)`. The UI places values missing from `order` after it,
alphabetically, and null values in a last group it labels itself.

### First-page previews

Cards prefer attached cover art. Without usable art, they request
`GET /api/editions/{edition}/preview.jpg` for the featured edition. The API
uses the verified PDF download and Poppler's `pdftoppm` to render page one
at 640 pixels on the longest edge. A preview may show an interior page.
It never enters cover selection or publishing. Edition IDs bind immutable
content, so successful images may be cached privately for a day. Cards
typeset the title if the proof is unavailable (404), rendering fails (422,
including missing Poppler), or the browser cannot load the image.
