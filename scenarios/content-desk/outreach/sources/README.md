# Source-family register

`registry.json` records the allowed source families for outreach discovery and review mining, their allowed fields, reuse conditions and exclusions. It is dated (2026-12-15) and requires operator/terms review before live use.

- `outreach.py sources list [--json]` prints the register.
- Discovery receipts and `source_family` fields should reference a registered family; unknown reuse fails closed.
- A public page is not automatically a reusable dataset. Terms and freshness must be checked; excluded sources (purchased lists, brokers, guessed emails, login-walled pages, LinkedIn automation, off-platform marketplace contacts, personal profiles) are blocked.
- The register supports `outreach_discover.py` (`source_family_key` on newly discovered leads) and `outreach_review_mining.py` method/limits.
- No source-family review substitutes for the campaign's qualification gates, operator exact-revision approval or the send grant.
