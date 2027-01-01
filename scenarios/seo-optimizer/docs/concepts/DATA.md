# Project records and provenance

## Storage Overview

PostgreSQL stores project data and reviews. The API temporarily retains source bytes for eligible private repairs. The existing due-work ledger and alert log live under the scenario data directory.

## Data Ownership

A verified subject or trusted local workspace owns projects. The primary site URL selects a property. A matching hostname grants no rights over another project or a Google account.

## Schema Map

| Tables | Meaning |
|---|---|
| seo_workspaces, seo_projects | Subject, preferences, project scope and revision |
| seo_properties | Address history and primary binding |
| seo_records, seo_activity | Versioned documents, tombstones and event history |
| seo_reviews, seo_batches, seo_batch_events | Reviewed inputs, durable receipts and progress |

## Migrations And Compatibility

The API applies the earlier schema and independently verifies the workspace migration lineage. Preserve legacy data when rolling back. Attribution to a new owner requires an explicit mapping.

## Import / Export

An imported report replaces entire included dates after review. HTML imports establish source observations. The private JSON export includes project metadata, revision history and local execution receipts. It cannot restore external owner data.

## Retention And Deletion

Captured source bytes expire after 30 minutes or earlier eviction. Deletion hides the project, disables connections and leaves a seven-day recovery window. Backup expiry and permanent purge require separate handling.

## Privacy Notes

Treat queries, goal counts, private HTML and exported files as sensitive. Remove personal data before import. Keep credentials and provider responses outside free-text project notes.

## Cross-References

[Project API and migrations](../workspace.md) · [Results](../guides/results.md) · [Recovery](../operations/RUNBOOK.md)
