# Data and ownership

Identify which copy to inspect when a library draft, approved version and installed icon differ.

## Storage Overview

The normal workspace lives under `~/.vrooli/data/vrooli/brand-manager/`. API Core resolves the storage namespace for each instance. The [runbook](../operations/RUNBOOK.md) maps files and explains recovery.

## Data Ownership

The workspace owns the complete identity and artwork. An app receives the finished files, a branding reference in `.vrooli/service.json` and a file inventory in `.vrooli/brand.lock.json`. The catalog reads these independently of browser state.

## Schema Map

| Record | Meaning |
|---|---|
| `brands/<id>/brand.json` | Working document. Fields include `id`, `name`, `apps`, status `st`, approval number `ver`, colors `cols`, attempts `att`, model `m` and approved model `pub`. |
| `work/model.json`, `work/layers.json` | Projections under a brand. A logo may have no explicit layers. |
| `directions/candidates.json`, `places.json` | Attempt metadata and linked scenario names |
| `versions/<n>/brand.json` | Immutable approved document |
| `settings.json` | Preferences, families, activity and release policy |
| `index.db` | Connect identities, versions, styles, assignments, candidates and asset metadata |

## Migrations And Compatibility

The first standard startup snapshots the previous scenario-local database, imports brand history and verifies archived studies against the originals. A migrated brand can have a scenario slug as its editor ID and a UUID in `legacyId`. Use the latter for Connect lookups when present. The original databases remain untouched. Imported records retain their source data under `directions/original.json`.

## Import / Export

Website intake returns metadata and an optional image for review. The Files screen exports artwork for recipients. The library ZIP contains portable records, assets and a consistent SQLite snapshot named `snapshot.db`. Keep a full backup including SQLite and any external asset directory for operational recovery.

## Retention And Deletion

Workspace DELETE marks a document archived. Version files remain available. Setting aside an attempt keeps its provenance. Nightly backup settings can expire archived drafts after 30 or 90 days. Approved versions and studies remain outside draft cleanup.

## Privacy Notes

A library may include unpublished marks, prompts, reference images and app descriptions. Inspect recipients and contents before sharing archives. Browser presentation exports can show finishes that never appear in installed files.

## Cross-References

[Flows](FLOWS.md) · [Security](../internal/SECURITY.md) · [Configuration](../reference/configuration.md)
