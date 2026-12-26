# Monetization — Book Studio

Book Studio is the publishing/release owner for the O3 book line. It produces
retained editions and private release packets; commerce, bank receipts and
external approval stay with the owning payment/offer/product surfaces.

## Role In Vrooli

- Direct product: multi-title books and book formats (print, EPUB, interactive
  lesson/print companions).
- Internal capability: shared book production/proof engine used by book lines and
  explored by workbook/magazine work.
- Revenue line: O3 books and classroom licenses (first royalty/sale), with
  approved direct/classroom/employer routes tested separately.

## Customer / Buyer

- Primary user: the defined reader for each approved edition.
- Buyer: retail buyer, instructor/classroom buyer, employer, or other qualified
  buyer with an approved route.
- Pain: the job the specific approved book helps the reader complete.
- Existing alternatives: free editable handouts, other books/courses; compare
  against the approved sample before claiming an advantage.
- Demand evidence: none assumed until an independent buyer/order or qualified
  response is recorded.

## Packaging

| Packaging Option | Status | Details |
|---|---|---|
| Single book edition (print/EPUB) | Prepared per approved edition | Exact edition ID, formats, sample/preview, license checks and listing fields in the release packet |
| Interactive/web book + print companion | Supported by engine | Same structured lesson source emits self-contained HTML, print PDF and EPUB; release only after operator approval |
| Classroom/cohort license | Route hypothesis | Requires seller rights, exact scope, sample and buyer terms |
| Employer/workbook pilot | Route hypothesis | Requires funded scope, rights and approved contact |

## Pricing Hypothesis

- Model: not set globally; each release packet requires an approved price,
  fees/refunds and channel. Do not derive a universal price from production cost
  alone.
- Cost drivers: author/art model licenses and rights, print/manufacturing and
  shipping, platform fees/refunds, storage and operator review time.
- Willingness-to-pay evidence: none recorded until a real buyer/order or qualified
  response exists.

## Validation Plan

- Demand signal needed: one qualified buyer response or real paid order for an
  approved edition, with source, price and terms recorded.
- Channel: exact approved channel in the release packet; no external publication
  or contact before approval.
- Success threshold: live listing plus real order/receipt, or a qualified
  funded buyer for a pilot; separate revenue/royalty from bank settlement.
- Revisit trigger: one approved edition reaches a real listing/sale result, or
  the operator changes the O3 book thesis. Continue generating new editions in
  parallel rather than selecting one title in advance.

## Current Status

Production and release-packet tooling is implemented in Book Studio
(`book_studio.releases`); zero editions are operator-approved production-ready
as of 2026-12-15. The first release starts when the operator marks an exact
edition `publish_as_is: true` in its owner deliverable record.

## Cross-References

- [`../guides/release-and-marketing.md`](../guides/release-and-marketing.md)
- [`GO-TO-MARKET.md`](GO-TO-MARKET.md)
- [`../../PRD.md`](../../PRD.md)
- [`../concepts/DATA.md`](../concepts/DATA.md)
