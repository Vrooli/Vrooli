# Error handling

## Shared contract

Connect handlers translate typed domain errors into RPC status codes. The Manual client in `ui/public/manual/workspace.js` accepts JSON errors and plain HTTP messages. It stops startup and offers a retry if the workspace or catalog cannot load.

## Scenario details

| Failure | Recovery |
|---|---|
| Workspace 400 | Check that the path ID matches the supplied record, the version is a nonnegative integer and the collections are well formed. |
| Workspace 409 | Check the message. Reload the latest version for a conflict, or request a second review when required. Keep a copy of unsaved edits. |
| Workspace 412 | Retain local edits, fetch the new draft or settings, then merge into that revision. Check for an existing identifier when creating a record. |
| Review 503 | Check the configured local model before retrying the same proposal. |
| Catalog repair 409 | Reinspect the app and regenerate the preview. |
| Delivery 422 | Check the approved version, scenario and source artwork. Compare the target with its receipt before retrying. |
| Study checksum mismatch | Preserve both files, compare the source and managed archive, then restart after resolving the discrepancy. |

A failed save can leave a pending operation. Startup replays it only if the snapshot agrees. Never edit an approved document to force a retry.
