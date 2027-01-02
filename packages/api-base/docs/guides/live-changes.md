# Live Changes

`watchLiveChanges` keeps application data in sync with changes made by other
users, agents, or machines. It is framework-neutral: the caller supplies the
typed cursor request and refresh callbacks, and the watch handles sequencing,
retries, cancellation, deferral, and connection state.

```typescript
import { createClient } from '@connectrpc/connect'
import { watchLiveChanges } from '@vrooli/api-base'
import { ChangeFeedService } from './generated/live-change/v1/change_feed_pb'

// The generated Connect client carries the application's normal auth and
// transport configuration.
const client = createClient(ChangeFeedService, transport)
let writesInProgress = 0

const stop = watchLiveChanges({
  request: async (after, signal) => {
    const response = await client.watchChanges(
      { after: after ?? '' },
      { signal },
    )
    return { cursor: response.cursor }
  },
  refresh: async (signal) => {
    const state = await loadApplicationState(signal)
    applyState(state)
  },
  onState: (state) => setConnectionState(state),
  busy: () => writesInProgress > 0,
})

// On unmount or navigation:
stop()
```

## Shared React Query integration

`createLiveQueryWatch(queryKey)` builds a framework-neutral subscription over
`watchLiveChanges` for one React Query key. Call the returned subscribe function
from each active, visible consumer and call its cleanup when that consumer hides
or unmounts. Concurrent consumers of the same query client share one sequential
watch; the watch stops when the last consumer leaves and resumes on reattach.

```typescript
import { createLiveQueryWatch } from '@vrooli/api-base'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'

const watchComputers = createLiveQueryWatch(['computers', 'list'])

function useComputersLive(visible: boolean, generation: object) {
  const client = useQueryClient()
  useEffect(() => {
    if (!visible) return
    return watchComputers(client, {
      request: (after, signal) => live.watchChanges(after, signal),
      generation,
      onDenied: () => resetToSignIn(),
      onUnsupported: () => { /* keep the existing poll */ },
    })
  }, [client, visible, generation])
}
```

- Refreshing cancels in-flight reads for the exact key before
  `invalidateQueries(..., { throwOnError: true })`. A failed refresh does not
  advance the cursor.
- The subscription owns no cache state and never resets queries. A denial or an
  unsupported feed (`Unimplemented` / `NotFound`) stops that generation's watch
  and calls the optional `onDenied` / `onUnsupported` callback once. The latch
  survives unmount and reacquire so a successful list refetch cannot re-arm an
  unauthorized loop.
- Replacing `generation` stops the previous watch immediately. Cleanups and
  late callbacks from the old generation are ignored, and denial/unsupported
  latches reset for the new generation.
- A returning view can set `refreshIfUnavailable` for one normal read when
  the feed is blocked. Concurrent observers share this read.
- State is held in a `WeakMap` per watcher instance keyed by query client, with
  no React imports, hooks, browser globals, or global mutation.

## RPC contract

The request callback uses the application's generated Connect client for
`vrooli.live_change.v1.ChangeFeedService.WatchChanges`:

- Pass `{ after: after ?? '' }` and the supplied `signal` to the generated
  client call.
- Return the typed `{ cursor }` response. The watch does not use `Response`,
  JSON parsing, or response-shaped adapters.
- The server returns the scoped cursor after a change, after at most 8 seconds
  when unchanged, or immediately for the initial/unknown cursor.
- Authentication, dataset scope, and authorization are enforced by the
  generated handler and Connect transport. Keep app auth in the client
  transport; the watch never sees credentials.

The cursor is opaque. Never parse, compare, or log it beyond passing it back as
`after`.

## Behavior

- Starts immediately. The first successful observation refreshes even if the
  cursor matches the local value, closing the race with initial loading.
- Later observations refresh only when the cursor changes or after recovery
  from a transient failure. Payload data is never cached by the watch.
- Cursor fetches and refreshes are serialized. While a refresh is in flight,
  no new cursor fetch starts.
- While `busy()` is true, requests and refreshes are deferred. If a refresh
  overlaps a write, it runs again after `busy()` clears before its cursor is
  accepted.
- A refresh failure keeps the last applied cursor, so the next attempt
  re-observes the same change.
- Network and non-auth Connect failures, malformed typed responses, and
  stalled requests retry with bounded exponential backoff and jitter. Immediate
  unchanged responses are damped so a misbehaving server cannot cause a hot
  loop.
- Both browser `online` and `offline` events wake a backoff wait and interrupt
  a hanging request for an immediate local recheck. Losing WAN does not assume
  a local desktop backend is unreachable.
- A stalled cursor request is aborted after 16 seconds (twice the 8-second
  long-poll bound) and retried with backoff.
- `ConnectError` with `Code.Unauthenticated` or `Code.PermissionDenied` is
  fatal: the state becomes `denied` and the watch stops until a new watch is
  mounted. Other Connect codes retry.
- Calling the returned stop function aborts in-flight work, clears timers,
  removes listeners, and ignores late completions.
- No response data is stored, and nothing is logged.

## States

| State | Meaning |
|-------|---------|
| `connecting` | Initial connection before the first refresh completes. |
| `live` | Data is refreshed and the cursor is being watched. |
| `offline` | A retryable request, parse, or refresh failure is being retried. |
| `denied` | Connect returned `Unauthenticated` or `PermissionDenied`; remount to retry. |

The watch depends only on the structural `{ cursor: string }` return type from
`@connectrpc/connect` errors, so `@vrooli/api-base` stays free of generated
protobuf types.
