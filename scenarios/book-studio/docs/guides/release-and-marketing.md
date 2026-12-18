# Book production readiness, release and marketing

Book Studio can hold and generate many book editions at once. It does **not**
choose one title up front: the gate is an operator's production-readiness OK on
one or more exact retained editions, and the same path must work for *n* books.

## 1. Mark an exact edition production-ready

Only the operator approves a book as production-ready. The approval lives in the
owner `.deliverables` record under the edition store
(`editions/.deliverables/<deliverable_id>/<version>/`), written through
`tools/deliverable-records/deliverable_records.py verdict` from a verified
operator source. The verdict for an exact edition is `publish_as_is: true` (or
an explicit operator `approve` decision); an agent score or proof audit alone is
never approval.

The operator can also approve in the app: completing a concept at an exact
edition (`POST /api/concepts/{key}/complete`, `book-studio concepts complete`)
appends an approval to the book record in the `portfolio` store, which the
catalog counts as an exact-version operator approval. Reopening the concept
withdraws it. See [concepts and books](../reference/concepts-and-books-api.md).

A version that was reviewed and marked `revise` or `publish_as_is: false` stays
`needs_revision`; an unreviewed edition stays `unreviewed`. Book Studio reads the
exact manifest digest and edition ID, so a later proof or cover does not silently
inherit an earlier approval.

```bash
cd scenarios/book-studio
PYTHONPATH=api/src python3 -m book_studio.releases readiness
PYTHONPATH=api/src python3 -m book_studio.library --store-dir ~/.vrooli/data/vrooli/book-studio/editions list
```

`readiness` prints each book and edition with its exact edition ID, deliverable
version, review state and operator verdict. The catalog (`catalog.json`) carries
the same `production_ready`, `review_state`, `primary_deliverable` and
`production_ready_edition_ids` fields.

## 2. Prepare a private release packet

For a production-ready edition, create a private packet under
`<edition-store>/releases/<edition_id>/`. Preparation refuses unreviewed,
`needs_revision`, failed-audit or unknown editions.

```bash
PYTHONPATH=api/src python3 -m book_studio.releases prepare <edition_id>
PYTHONPATH=api/src python3 -m book_studio.releases show <edition_id> --json
```

The packet includes the exact edition and file hashes, the operator verdict,
the deliverable's parts and `made_with` license notes, proof-audit result, listing
fields (title, author/publisher from `config/project.json`, formats, summary,
unknowns for channel/price/SKU) and a marketing checklist. It writes:

- `release.json` — machine-readable packet;
- `release-brief.md` — a short human checklist.

Preparing a packet is local and private. It does not publish a listing, send a
message, open an account or charge money.

## 3. Finish the sale and marketing work

The operator or a commissioned owner still supplies the decisions the packet
marks unknown:

1. Resolve every `rights_and_licenses.license_concerns` entry and record the
   operator's disposition.
2. Pick the exact channel and listing (for example a KDP paperback/ebook, a
   direct storefront, or a classroom/Classful pilot), with exact price, fees,
   refund/return terms and seller/merchant account. No channel is assumed.
3. Approve listing copy and one exact sample/preview/walkthrough asset. Use only
   claims supported by the retained edition; no invented reviews, sales or
   rankings.
4. Prepare a channel-specific marketing plan from the packet's assets and
   verify claims before external use. External contact, posting and spend need
   their own exact approval.
5. Record what happened in the release ledger with evidence:

```bash
PYTHONPATH=api/src python3 -m book_studio.releases record <edition_id> \
  --kind listing_opened --channel <channel> --url <exact-url> --evidence <receipt>
PYTHONPATH=api/src python3 -m book_studio.releases record <edition_id> \
  --kind sale --amount <amount> --currency <USD> --evidence <order-receipt> --reference <id>
```

Event kinds: `note`, `review`, `marketing_post`, `listing_opened`, `sale`,
`royalty`, defined in `config/portfolio.json`. `listing_opened`, `sale` and
`royalty` written by an agent require an evidence reference. Events the operator
enters on a book (`POST /api/books/{key}/events`, `book-studio books record-event`)
may omit it and are stored with `origin: operator` and labelled recorded.
Derived status is `prepared` → `listed` (after a listing event) → `selling`
(after a sale/royalty event). The ledger records claims; it does not verify bank
settlement.

## 4. Scale to n books

Each book is an independent stream: generate editions, let the operator review
the exact versions, mark any approved version(s) production-ready, prepare one
release packet per approved edition, then run the listing/marketing steps for
that edition. There is no single-title pick and no need to wait for all books to
be perfect before one approved edition moves. Keep every decision tied to an
edition ID and file digest so later versions do not inherit stale approvals.
