# Shared live-change feed

`livechange` is the shared dataset-change cursor for Vrooli scenarios. It lets an
authorized client learn that a workspace's **committed domain data** changed so
open views can re-read their own API endpoints. It is a change signal, not a
record stream, write API, event log, or offline sync protocol.

Existing implementations: **Nutrition Planner (“Nooch”)** and **Personal
Planner**. Read those before copying plumbing.

## Topology and guarantees

- One persistent SQLite database is the authority for one dataset.
  `InstallSQLite` creates `livechange_state` (random generation + revision) and
  `AFTER INSERT/UPDATE/DELETE` triggers on the selected domain tables. Triggers
  update the state row in the writer's transaction, so a committed write
  advances the cursor and an uncommitted or rolled-back write does not.
- Call `livechange.InstallSQLite` after migrations on every process/database
  that can write the workspace. Pass the domain table allowlist. Exclude
  operational bookkeeping (access grants, idempotency/receipts, delivery and
  job tables, refresh leases) or background work will wake clients in a loop.
- `SQLiteCursor(ctx, db)` reads the opaque dataset cursor.
  `ScopedCursor(scope, datasetCursor)` hashes the authenticated dataset scope
  into it. Treat a cursor as equality-only. Do not parse, format, or log cursors
  or encode workspace names in them; clients send only their last cursor.
- `NewHandler` returns the mount path and generated Connect handler for
  `vrooli.live_change.v1.ChangeFeedService/WatchChanges`. There is no REST
  alias. The client request carries only `after`. The server re-reads the
  caller's scope and cursor on every call. An empty or different `after` returns
  the current cursor immediately. Otherwise the server checks every 400 ms.
  It returns the changed cursor or, on timeout, the original cursor.
  Responses carry `Cache-Control: no-store`.
- An idle anonymous or personal-local watch lasts up to eight seconds.
  For other verified identities the limit is two seconds. The next watch
  goes through ordinary authentication again. This can mean four times as
  many idle requests. It avoids replaying credentials on each cursor read.
  Renewal speed also depends on the client, network and identity provider.
  A known credential expiry ends the current watch, including a local
  session, with Connect `Unauthenticated` and no cursor.
- `WaitForChange(ctx, after, read, WaitOptions{})` is the public generic
  bounded wait behind `NewHandler`; both ordinary handlers and scenario
  endpoints that hold a projection use the same default 8s/400ms limits, while
  `NewHandler` applies its access-aware cap. Callers whose response includes
  data must re-run their full authorization and projection read on every poll
  and, when `WaitResult.TimedOut` is true, revalidate once more before
  returning. Timeout is never permission to skip revocation, expiry, or field
  projection. Personal Planner's shared viewer holds on a cursor computed from
  only the verified recipient/owner/grant scope and deterministic granted
  projection, never the owner-wide database revision, so unrelated writes do
  not wake it.
- Mount the handler behind the scenario's normal authentication, workspace
  resolution, and authorization middleware. Preserve typed auth failures;
  database/internal failures map to `Unavailable` without leaking detail;
  cancellation maps to `Canceled`/`DeadlineExceeded`; an overlong `after` is
  `InvalidArgument`. The watcher only reads: polling never writes data or
  advances the revision.

## Adopt in Go

1. Choose tracked tables and install after migrations:
   - Nutrition Planner: `scenarios/nutrition-planner/api/internal/liveupdates/tables.go`
     (`Install` and the included/excluded table contract); call sites in
     `scenarios/nutrition-planner/api/main.go`.
   - Personal Planner: `scenarios/personal-planner/api/internal/livechanges/livechange.go`
     (workspace pool, `RoutedDB`, bookkeeping exclusions) and
     `scenarios/personal-planner/api/internal/workspaceaccess/store.go`.
2. Mount the handler in a route group that already authenticates the request and
   resolves the active workspace/dataset. Revalidate inside the callback; do
   not capture a startup scope or database:
   - Nutrition Planner: `scenarios/nutrition-planner/api/handlers/live/module.go`
   - Personal Planner: `scenarios/personal-planner/api/internal/livechanges/livechange.go`
3. Publish `livechange.Endpoints()` with the scenario's endpoint descriptors.
   The full contract lives in `packages/api-core/livechange/doc.go`.

```go
if err := livechange.InstallSQLite(ctx, db, trackedTables); err != nil {
    return err
}
path, handler := livechange.NewHandler(func(ctx context.Context) (string, error) {
    // Re-authorize and resolve this request's dataset using the scenario's
    // existing middleware/workspace service; return typed Connect errors.
    scope, pool, err := authorizeDataset(ctx)
    if err != nil {
        return "", err
    }
    datasetCursor, err := livechange.SQLiteCursor(ctx, pool)
    if err != nil {
        return "", err
    }
    return livechange.ScopedCursor(scope, datasetCursor), nil
})
connectx.RegisterServices(router, connectx.ServiceMount{Path: path, Handler: handler})
```

`packages/api-core/livechange/example_test.go` is a runnable actual-SQLite
example covering stable cursor, commit/rollback, dataset scopes, read-only
watch, long-poll wakeup, and access revalidation. Run it from
`packages/api-core` with `go test ./livechange`.

## Adopt in TypeScript

Real paths:

- Generated service: `packages/proto/gen/typescript/live-change/v1/change_feed_pb.ts`
- Framework-neutral watcher: `packages/api-base/src/client/live-changes.ts`
  (exported from `packages/api-base/src/client/index.ts`)
- Shared React Query watcher: `packages/api-base/src/client/live-query-watch.ts`
  used by Onboarding and Device Control for their authorized computer lists
- Nutrition Planner: `scenarios/nutrition-planner/ui/src/api/live.ts` and
  `scenarios/nutrition-planner/ui/src/layout/useLiveChanges.ts`
- Personal Planner: `scenarios/personal-planner/ui/src/api/live.ts` and
  `scenarios/personal-planner/ui/src/observatory/data/liveChanges.tsx`

For one read-only query key, create a single `createLiveQueryWatch(queryKey)`
per resource at module scope. Subscribe with the active query client, authenticated
request function and stable session generation. Unsubscribe when hidden or
unmounted. Each visible consumer of the same key and session shares a watch.
On access denial the watcher drops that cached result and asks the ordinary
list endpoint which rows are still visible. Keep initial data free of private
rows because React Query restores initial data during a reset. An older server
without the feed continues to use normal list refreshes. Keep desktop access,
work authorization and workspace access independent of inventory visibility.

For a workspace with multiple queries or unsaved edits, use the generated
`ChangeFeedService` client with the app's authenticated
Connect transport, then pass the typed request/refresh pair to
`watchLiveChanges`:

```ts
const stop = watchLiveChanges({
  request: (after, signal) =>
    client.watchChanges({ after: after ?? "" }, { signal }),
  refresh: async (signal) => {
    await queryClient.invalidateQueries({ predicate: isWorkspaceQuery })
  },
  busy: () => hasDirtyDraftOrWrite(),
  onState: setLiveState,
})
```

`watchLiveChanges` owns one request at a time, cancellation, retry/backoff,
busy deferral, and `connecting | live | offline | denied` state. It stores no
payloads. Refresh only through the app's existing data layer. A rejected refresh
must reject so the watcher retries the same cursor instead of advancing. Stop
the watcher on unmount or workspace switch and abort in-flight reads so an old
scope cannot overwrite the new view. On `denied`, stop and show the access
state; do not retry with the same credentials.

## Offline drafts and conflicts

The feed is not an offline write queue or conflict resolver. Progress in layers:

1. Keep reads and drafts usable from existing local cache while `offline`, but
   do not apply live refreshes over unsaved editor state (`busy`/draft guards, as
   in Planner's `liveChanges.tsx`).
2. Queue writes only if the domain already supports idempotent retry; otherwise
   keep the draft local and offer retry after reconnect.
3. When reconnecting, refresh and reconcile through the domain's existing
   revision/idempotency contract (for example `REVISION_CONFLICT` or
   `PROPOSAL_STALE`). Show the conflict and let the user choose; never silently
   merge or overwrite. Do not use the live cursor as an optimistic lock.

## Deployment authorization and datasets

- The feed adds no authorization. The deployment serving the app must be an
  authorized deployment (local Vrooli stack, packaged desktop app, or approved
  remote/tunnel exposure), and the watch route must use that deployment's
  existing authentication and workspace authorization. A forwarded hostname
  alone cannot establish identity. Revocation at ingress takes effect on the
  next request. Recheck domain permissions whenever the callback reads them.
- **Local persisted dataset:** one SQLite file on one machine. Processes, tabs,
  and authorized agents using that same dataset and API share the cursor and see
  each other's committed writes on that machine.
- **Cross-machine:** separate local SQLite installs are separate datasets with
  different generations and revisions; they never sync through this feed. True
  cross-machine live updates require every client to use the same authoritative
  remote deployment/dataset and its authorization. Replicating or merging two
  local SQLite files is out of scope. An agent is just another authorized API
  client of that same dataset; a separate agent database will not wake views.

## Limitations

SQLite only; polling long-poll rather than push; change signals collapse
multiple writes and carry no payload or per-record ordering; no history,
replay, retention, or resumable event stream; triggers only cover selected
tables; files replaced or restored from backup can invalidate or rewind the
cursor equality contract; no built-in offline transport or multi-writer merge.
Writes must go through the same authoritative dataset (normally the scenario
API) with installation completed after migrations.

## Proof rubric

| Check | Action | Pass evidence |
| --- | --- | --- |
| Two views stay live | Open the same authorized dataset in two views; commit a write in A. | B refreshes without manual reload; B's `live` state resumes; B's cursor advances; both read the committed value. |
| Agents use the same path | Authorized agent commits through the same API; unauthorized agent calls watch/write. | Same dataset view wakes; unauthorized call gets typed `Unauthenticated`/`PermissionDenied`, no data or cursor leak, and `denied` stops retry. |
| Reconnect recovers | Take a watcher offline, commit a change elsewhere, restore network; also revoke access during an outage. | Offline retries with backoff; recovery refreshes even when the cursor looks unchanged and catches the missed commit; revoked access ends in `denied`, not `live`; failed refresh never advances the cursor. |
| Read-only and safe | Watch on a read-only pool; perform commit, rollback, and repeated polls. | Watch causes no writes; rollback/uncommitted writes leave the cursor stable; commit changes it; reinstall/reopen preserves it; identical revisions in different scopes produce different cursors. |
