# Data ownership

## Storage overview

The [service manifest](../../.vrooli/service.json) identifies the scenario's storage entries. Resolve the installation's storage roots before inspecting files. A variant and an isolated test run must each have a separate root.

| Data | Location and owner | Recovery |
|---|---|---|
| Library, jobs, model records, steps and selections | SQLite in the data root | Consistent database backup and the corresponding managed files |
| Copied originals | Library-owned blobs | Full archive or original source |
| Linked originals | The configured external folder | Reconnect or supply bytes matching the recorded digest |
| Step renders and saved results | Referenced blobs | Retain every reachable version |
| Models and adapters | Managed files checked against the local catalog | Explicit install from a permitted source, or the owner's local files |
| Previews and thumbnails | Regenerable cache | Rebuild from available originals |

## Migration and compatibility

[Catalog placement](../../api/internal/database/catalog.go) adopts an existing scenario SQLite database once, through SQLite's online backup API. It includes committed WAL pages. An existing destination takes precedence. Keep the previous file until the owner verifies the upgrade. Switching back to it later would lose all edits made since the copy.

[Revision migration](../../api/internal/steps/migrate.go) reads existing recipes. The selected head and its history are separate. [Steps](../reference/steps.md) documents replay and storage.

## Retention and deletion

Moving a picture to trash makes it restorable. Emptying trash can destroy the library's final copy. It never authorizes writes to the original folder. A kept result and a version reachable from history carry a retention claim. Routine cleanup must leave installed model weights in place. An explicit owner offload is a separate operation with a dry run and receipts.

## Import and export

[Full library backup](../reference/library.md#move-to-another-disk-or-computer) includes private and trashed pictures. Protect the archive. Check restored counts, links, a chosen version and original bytes. A sent picture contains its rendered pixels. To continue editing on another computer, move the library.

## Privacy

A copied file may contain GPS, names and camera information. Search and display are owner-scoped. Removing a name from the library cannot recall a file the owner already sent or a backup they control elsewhere. Refer to [security](../internal/SECURITY.md) before making a shared installation.
