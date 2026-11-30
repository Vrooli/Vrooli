# Scenario QA bug history audit

The November 2026 cutover verified 1,980 published records and 275 closed or retagged case accounts in `agent-memory`. Scenario QA retained the owner and next action for each of the 1,290 open cases. Two investigations retained their original records with no verified report link. The source scope `team:scenario-qa` preserves all historical records, including 59 private draft records. [R4 and R8](../../../../docs/agent-system/RULES.md)

The private audit directory at `~/.vrooli/state/vrooli/vrooli-memory/migrations/legacy-scenario-qa-bugs/` contains the final source-to-memory ID and content-hash mapping in `final-inventory.json`, the original case handoff in `final-triage-seed.json`, and the verification in `source-audit.json` and `cutover-verification.json`.

Use `vrooli-memory recall --category 'bug reports'` to find published evidence and closed case accounts. Zoom the returned node ID to see the immutable constituents. A raw entry ID opens the original text directly. To recover a source-only draft, look up its `legacy_entry_id` in the private inventory and pass it to `source-ledger journal get --scope team:scenario-qa <entry-id>`.

Source Ledger recognizes the sealed import receipts during recall. The imported dispositions predate explicit reconciliation lists, so each sealed closed account reconciles its recorded evidence IDs. The journal keeps the exact bodies, evidence, scopes, and receipts. Source Ledger rejects writes under the retired import namespace. New observations use `vrooli-memory remember`.
