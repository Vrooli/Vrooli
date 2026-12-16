# Go To Market — Book Studio

Book Studio owns the retained edition library, proof review and release packets
for the O3 book line. It is not a single-title release: books are generated and
improved continuously, and each edition is released only after the operator
marks that exact edition production-ready.

## Audience And Positioning

- **Audience:** readers of the specific approved book type (for example adult
  workplace-English learners, children's picture-book readers, or a qualified
  classroom/employer buyer). Audience is an explicit unknown in each release
  packet until buyer evidence exists.
- **Positioning:** the book's own promise and sample must carry its category; the
  project author/publisher defaults come from `config/project.json`.
- **Proof needed:** exact edition bytes, passed proof audit, operator
  production-readiness verdict, rights/license disposition, and an approved
  listing/sample. Demand proof is a buyer/order or qualified buyer response, not
  a generated cover or an internal rating.

## Channels

| Channel | Hypothesis | Assets Needed | Validation Signal |
|---|---|---|---|
| KDP paperback / Kindle | An approved edition can reach buyers through its retail listing | Exact print/EPUB files, cover, listing copy, sample, seller/account approval | Live listing + qualifying views/orders (not inferred from an ASIN alone) |
| Direct storefront / owned page | A checked buyer route can sell an approved sample or edition | Approved offer, sample/preview, checkout/payment route, refund/terms | Order, payment receipt and matched payout/refund evidence |
| Classful / classroom pilot | A specific instructor or classroom group buys a bounded license | Exact seller eligibility/rights, preview, local/age fit, approved outreach | Independent classroom inquiry/order and license terms |
| Employer/workbook pilot | A funded employer chooses an approved workbook/cohort license | Qualification, sample, funded scope, rights and approved contact | Written scope, accepted delivery and payment |

No channel is active until the operator approves its exact listing, account,
pricing and any external contact or spend.

## Launch Motion

1. Generate and review books in Book Studio; do not choose one title up front.
2. Operator marks one or more exact retained editions production-ready through
   the owner deliverable verdict (`publish_as_is: true`/explicit approval).
3. Run `book_studio.releases prepare <edition-id>` to produce the private release
   packet and checklist.
4. Resolve rights/license concerns; approve channel, price/fees/refund terms,
   seller/merchant account, listing copy and sample.
5. Publish only after exact approval; record `listing_opened` with receipt/URL.
6. Record `sale`, `royalty`, `marketing_post` and `review` events with evidence;
   keep recorded claims separate from bank settlement.

## Messaging

| Message | Audience | Evidence | Status |
|---|---|---|---|
| Use the book's concrete job/task promise and approved sample | Each approved book's defined reader | Only the retained edition and operator-approved listing copy | Prepared per release packet; no blanket claim |
| No invented reviews, sales, rankings or urgency | All channels | Release packet `claims_to_verify` | Required before external use |

## Validation Experiments

| Experiment | Channel | Threshold | Decision |
|---|---|---|---|
| One approved edition listing test | Exact approved channel | Live listing + real order/view evidence; measure conversion and returns separately | Continue only when a real buyer signal is observed |
| Sample-to-buyer route | Approved direct/classroom/employer route | Exact buyer answer/order and funded terms | Retain or reroute based on measured response |

## Cross-References

- [`MONETIZATION.md`](MONETIZATION.md)
- [`../guides/release-and-marketing.md`](../guides/release-and-marketing.md)
- [`../library/CATALOG.md`](../library/CATALOG.md)
- [`../internal/DECISIONS.md`](../internal/DECISIONS.md)
