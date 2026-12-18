---
name: "book-studio-release"
description: "Move an operator-approved book edition from production readiness through a private release packet, sale listing and evidence-backed marketing/release tracking."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["book", "release", "marketing", "sales", "deliverables", "readiness"]
  icon: "package"
  status: "active"
  revision: 1
  createdAt: "2026-12-15T00:00:00Z"
  updatedAt: "2026-12-15T00:00:00Z"
  requires:
    scenarios: ["book-studio"]
    commands: []
  origin:
    kind: "authored"
---
## Practice focus: Ready a book edition for sale and marketing

Book Studio is a multi-book pipeline, not a single-title picker. Generate and
improve books continuously; the threshold for moving forward is the operator's
production-readiness OK on **one or more exact retained editions**. Then release
and market each approved edition through a private packet and an evidence ledger.

### Readiness is an operator verdict on exact bytes

- The edition store (`~/.vrooli/data/vrooli/book-studio/editions`) owns immutable
  editions; each edition ID is the manifest hash. Exact owner records live under
  `editions/.deliverables/`.
- Only the operator marks a version production-ready through a verified
  deliverable verdict with `publish_as_is: true` (or explicit operator
  `approve`). Agents do not self-approve, infer approval from a high score, or
  transfer an approval from an older cover/interior.
- Run from `scenarios/book-studio`:
  - `PYTHONPATH=api/src python3 -m book_studio.releases readiness`
  - `PYTHONPATH=api/src python3 -m book_studio.library --store-dir ~/.vrooli/data/vrooli/book-studio/editions list`
- `unreviewed`, `needs_revision` and failed-audit editions stay out of release.

### Prepare one private release packet per approved edition

`PYTHONPATH=api/src python3 -m book_studio.releases prepare <edition-id>` writes
`releases/<edition-id>/release.json` and `release-brief.md` inside the edition
store. It binds the exact edition/files, operator approval, rights/license
concerns, proof audit, listing fields and marketing checklist. It is private and
makes no external change.

### Finish sale and marketing honestly

1. Resolve every license/rights concern and record the operator's disposition.
2. Obtain exact operator approval for the channel, listing, price/fees/refund
   terms, seller/merchant account and any external publication/contact/spend.
3. Use only claims supported by the retained edition and its evidence. No
   invented testimonials, sales, rankings or urgency.
4. Prepare the channel-specific listing and marketing assets from the packet's
   parts/assets; keep unknown audience/channel/price values explicitly unknown
   until evidenced.
5. Record listing, sale, royalty, review and marketing events with evidence:

```bash
PYTHONPATH=api/src python3 -m book_studio.releases record <edition-id> \
  --kind listing_opened --channel <channel> --url <url> --evidence <receipt>
PYTHONPATH=api/src python3 -m book_studio.releases record <edition-id> \
  --kind sale --amount <amount> --currency <USD> --evidence <receipt> --reference <order-id>
```

Derived status: `prepared` → `listed` → `selling`. Event evidence is required
for listing, sale and royalty events; a recorded sale is not bank settlement.

### Anti-patterns

| Anti-pattern | Better |
|---|---|
| Picking one title before any edition is production-ready | Keep generating many books; let the operator approve any exact edition(s) that meet the bar |
| Marking a version ready from an agent score or old approval | Use the exact edition's operator `publish_as_is` verdict |
| Publishing or contacting buyers while preparing a release packet | Keep `prepare` private; get exact approval for each external step |
| Copying old review/rating fields into catalog | Join the current `.deliverables` manifest digest and verdict |
| Estimating royalties as confirmed earnings | Record sale, payout and bank evidence separately |
