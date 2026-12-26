# Vault data

## Storage Overview

The normal service uses PostgreSQL through a routed connection. Desktop and private-service installations use SQLite. Both contain encrypted payloads and readable account metadata. Treat either database as sensitive.

## Data Ownership

The vault owns items, earlier encrypted versions, grants, decisions, sessions and audit records. The project authority owns the active versions of declared resource and project keys. Status checks never make personal copies of those keys.

## Schema Map

| Records | Purpose |
|---|---|
| `pm_vaults`, `pm_items`, `pm_item_history` | Lock state, search metadata, password change time, authenticated ciphertext and prior versions |
| `pm_key_limits` | Per-key maximum call cost, UTC day, reserved spend and daily limit in millionths of a US dollar |
| `pm_password_rotations` | Pending encrypted candidate, version, receipt ID and site verification state |
| `pm_access_requests`, `pm_access_request_items`, `pm_grants` | Job scope, digest, decision, expiry and per-place access |
| `pm_assurance_tokens` | Digests of short-lived proofs, their scope and consumption |
| `pm_workspace_members`, `pm_owner_tokens` | Membership and enrolled owner authentication |

See `api/database_schema.go` and `api/desktop_storage.go` for initialization and storage selection.

## Migrations And Compatibility

Retain existing databases during upgrades. The migration to Security Health and Deployment Manager changes responsibility for new work. Historical tables may remain on an upgraded host. Do not drop them as part of startup. Reopening an existing vault requires its original key.

Checkup uses `pm_items.password_changed_at` to flag passwords older than 365 days. Creating or importing an item starts the clock. Replacing a password, including through rotation or version restore, resets it only when the saved value changes. Editing notes, sharing rules or names preserves the original date. The timestamp and ciphertext change in the same transaction.

Older stores record only the last item edit. At upgrade, that date supplies a lower bound on password age. A password may be older than this estimate if the last edit changed something else.

## Import / Export

Preview conflicts before committing an import. Match both address and account. Redeem an export handle once and treat the result as sensitive. Keep exported data out of ordinary audit and troubleshooting output.

## Retention And Deletion

Moving an item to the bin preserves its history. Restoring an earlier payload creates a revision. Revocation stops future authority use. A receiving process may already have retained a copy. Recovery activation invalidates earlier capabilities.

## Privacy Notes

Names, hostnames, worker activity and approval reasons can identify people. Locked views use counts. Never paste a raw database or an export into a diagnostic ticket.

## Cross-References

[Recovery procedure](../operations/RUNBOOK.md) and [storage audit](../internal/STORAGE_AUDIT.md).


## Restoring pending changes

Include the entire vault database and arrange recovery of the original vault key independently. A native item export excludes pending password changes. PostgreSQL coverage comes from the service's enabled database dependency. A private desktop SQLite file requires its own consistent snapshot and restore drill. Never infer desktop coverage from a successful PostgreSQL drill.

A snapshot can predate later charges. Recovery activation reserves the full daily cap on priced keys until the next UTC day. Pending password changes are unconfirmed. The owner can test the candidate in a new session or confirm rollback with the prior password. A restored stage never authorizes another site submission by itself.
