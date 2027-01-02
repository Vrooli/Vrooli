# Discovery runs

Public-source lead discovery receipts produced by `scripts/outreach_discover.py` (CLI: `outreach.py discover`).

- Uses `web-search research answer ... --effort l0 --json` for candidate URLs and direct public-page HTTP retrieval for verification.
- Records every query, accepted candidate, rejected candidate/reason and score components.
- Never contacts anyone, never uses logins or marketplace posts, never collects personal profile data.
- SCRYR is refused by the automated runner: its discovery must use the private-store workflow and SC3 gates.
- Applying a run appends verified public business/channel leads to the campaign JSON with new IDs, `origin: public_business`, conservative prepared status and unknown manual gates; run `outreach.py db sync` afterward.
- Review `queries.json` before running. Add only permitted public sources; excluded hosts are social, directory/aggregator or login-walled pages that are not reuse-safe as direct leads.
