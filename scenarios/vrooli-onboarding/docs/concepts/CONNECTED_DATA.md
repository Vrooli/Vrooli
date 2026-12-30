# Open a shared workspace

Use **Open shared workspace** to work with the copy of an app on another
computer. Everyone who signs in to the same authorized workspace reads and
writes the data on that host. Ordinary **Open** keeps its existing behavior.

The app decides which accounts can work together. Two independent personal
stores remain separate, including after Bridge enrollment. Each app owns its
offline queue, retries, conflict handling and unsaved drafts. See the
[change feed contract](../../../../packages/api-core/livechange/README.md)
for the API, client refresh behavior and verification steps.

## How the button appears

A remote app detail request can return `AppDetail.can_open_shared_dataset`.
Onboarding clears any hint supplied by the other computer and computes a fresh
one for the requested app. The app must be running and its identity must match.
A timeout, missing grant or unavailable publication leaves ordinary app details
usable. The hint conveys no authorization.

The [scope catalog](../../../../packages/api-core/scopecatalog/catalog.go)
derives the eligible set from the app manifests. A binding or explicit
read omission for `ChangeFeedService.WatchChanges` must resolve to the app's
own read scope. Conflicting effects, wildcard grants in a declaration and
implicit defaults cannot establish support.

- A source installation resolves these declarations lazily from the repository.
- The [desktop packager](../../../../internal/applist/stage.go) writes the
  projection into `desktop.v1.json` under `live_read_scopes`. The executable
  pins the descriptor digest. A packaged client needs no checkout, command on
  PATH or per-user permission file. Older catalogs without the projection
  advertise no eligible workspaces.

## What opening the workspace authorizes

1. The UI sends `LibraryService.OpenApp` with the selected Bridge node ID in
   `target` and `shared_dataset = true`. Onboarding checks the current
   inventory again. The selected host must be unique, nonlocal, available
   and active.
2. The grant must cover the app's read scope and its derived transport scope
   `vrooli-bridge:read`. Inventory access alone is insufficient. Separate
   permissions govern screen viewing, input and changes to app data.
3. Onboarding checks the host's existing HTTPS publication through Tunnel
   Manager before asking it to open the app. The operator controls publication.
4. The originating computer clears the shared directive before forwarding
   the ordinary open. It verifies the host in the response and returns only
   the canonical HTTPS page. A desktop-window response or private device
   address cannot satisfy the request.
5. The browser signs in to the published app using that app's authentication.
   Its normal endpoints serve records and changes. If the open fails, the UI
   refreshes the detail for that app on that host. It never silently opens a
   local copy.

## Verify live behavior

Keep two authorized views open before writing. Make a change from each and one
through a supported API. Check both views without reloading, time each result
and verify that unsaved edits survive. Repeat with a lost connection, a stale
edit and a revoked grant. Check separate identities and linked computers
independently. Reopening after a restart tests persistence only.
