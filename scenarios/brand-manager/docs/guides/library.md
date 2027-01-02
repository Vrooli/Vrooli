# Library and intake

The library reads scenarios from the repository catalog. A discovered icon stays in the app until someone adopts or edits it. Sorting by newest change uses the editor save time, falling back to the date of the latest version. The status board also shows apps that have no screens.

## Starting a brand

- **From an idea** saves the purpose and mood in a draft. Select a family to use an existing selected candidate as a drawing reference. The first round goes to the local Image Tools model. Activity shows progress while the browser stays open. A failed drawing leaves the draft available.
- **From a logo** accepts PNG, JPEG, SVG and WebP up to 12 MB. The browser renders a square copy with transparent padding, up to 1536 pixels per side. The editor stores that copy so a vector upload does not execute scripts. Keep the original artwork separately.
- **From a website** reads public HTTPS HTML without running scripts. Review the name, description, available site icon, theme color and inline font before creating a draft. An unreadable icon falls back to a house mark. The site also appears under Places.
- **From an app** opens an unmanaged catalog entry. Adopt the existing logo, import a file or draw a new one. Bulk house marks start as drafts. Delivery requires a preview and confirmation.

Family changes affect drafts. Each member keeps its own symbol. Removing a member leaves its existing logo intact.

## Screening a name

The browser compares names against the library, scenario identifiers, app titles and the **Names to watch** list. Add a name and its source in Settings to flag it in future checks. US screening includes the dated finding from the December 24, 2026 branding audit. The optional DNS and US App Store searches send the proposed name to those services. A missing DNS record does not establish domain availability. Search trademark registers manually before relying on a name.

## HTTP operations

Send JSON with Content-Type `application/json`. All paths are relative to the scenario API.

| Method | Path | Input or result |
|---|---|---|
| POST | `/api/v1/intake/site` | `{"url":"https://example.org/"}` returns page metadata and an optional raster icon as a data URL |
| POST | `/api/v1/intake/name` | `{"name":"Mizar","US":true,"Web":false,"Store":false}` returns matching watchlist entries and selected public or audit findings. Use `SkipWatchlist` when checking unsaved entries in the editor. An empty array means no findings from the requested sources. |
| GET | `/api/v1/intake/storage` | Managed path and portable byte counts by folder |
| GET | `/api/v1/intake/library.zip` | Portable documents, versions, assets, logo studies and settings |
| GET | `/api/v1/intake/backups` | Saved backups, folder, pending operation and latest scheduler error |
| POST | `/api/v1/intake/backups` | Create and verify a manual backup |
| POST | `/api/v1/intake/storage` | Request a move or restore, applied on the next API startup |
| DELETE | `/api/v1/intake/storage` | Cancel the pending move or staged restore |

## Backups and recovery

Open **Settings → Library and storage**. **Save backup** makes a local ZIP. **Save a copy** downloads the same format. In addition to the portable folders, the ZIP includes a consistent SQLite snapshot for existing asset metadata and candidate provenance. It excludes temporary files, deployment state and earlier backups. Back up the ZIP on another device for protection against disk loss.

Nightly backup is off initially. When enabled, the running API checks at startup and every 15 minutes. It takes one nightly copy per server day at or after 02:10. A successful nightly backup allows older nightly copies to expire after 7, 30 or 365 days. Manual copies stay. **Empty the bin** defaults to **Never**. Selecting 30 or 90 days expires archived drafts with a recorded archive date and no approved versions after a successful nightly backup.

To move a library, select **Move it** and enter an absolute path for a new folder in an existing, nonsymlinked parent directory. To restore, choose **Restore** next to a local backup or **Choose ZIP** for a trusted Brand Manager archive. Restoring replaces the active view of the library, including its settings. It leaves app files untouched. The previous library remains on disk. Drawing charges and review receipts follow the current installation so an older archive cannot reset spending or import approval evidence. Uploaded archives are limited to 2 GB compressed, 8 GB extracted, 100,000 entries and 1 GB per file.

Review the pending change or cancel it on the storage page. Once ready, restart Brand Manager through the scenario lifecycle. Use `vrooli scenario restart brand-manager`, followed by `vrooli scenario wait brand-manager` once. At startup Brand Manager verifies the copy before switching the active path, then opens the index and assets together. Refresh open browser tabs after a change. The default scenario data folder continues to hold placement information and local backups under `library-control/`. Keep this folder available after a move. An external `ASSETS_PATH` must be consolidated before moving or backing up the library.

The storage endpoint accepts JSON such as `{"kind":"move","destination":"/mnt/volume/new-library","confirmed":true}` or `{"kind":"restore","backup":"<name returned by the backups endpoint>","confirmed":true}`. For an uploaded ZIP, send the raw file as `application/zip` with `X-Confirm-Restore: true` instead.
