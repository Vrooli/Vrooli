# Host a scenario through another UI

A host such as Portal serves another scenario at
`/apps/<id>/proxy/`. The browser sees a single origin. The host's catalog
chooses the destination, and the child API still verifies each caller and
authorizes each operation.

Use [createScenarioProxyHost](../api/server.md#createscenarioproxyhost) for
routing, HTML injection, forwarded headers and WebSocket upgrades. Portal's
[UI entry point](../../../../scenarios/portal/ui/server.js) and
[catalog adapter](../../../../scenarios/portal/ui/server/applicationProxy.js)
show a complete host.

## Mount the router before parsing bodies

`createScenarioServer` applies the [browser policy](../../SECURITY.md) before
`setupBeforeProxy`. Run any host access checks before the relay, including
on upgrades. Mount the host router in that hook so the child receives the
original request. Reserve `setupRoutes` for UI-owned endpoints that need
parsed JSON.

```js
import { createScenarioProxyHost, createScenarioServer } from '@vrooli/api-base/server'

const host = createScenarioProxyHost({
  hostScenario: 'my-host',
  fetchAppMetadata,  // Your catalog looks up an admitted app by ID.
  cacheProxyHtml: false,
})

const app = createScenarioServer({
  uiPort: process.env.UI_PORT,
  apiPort: process.env.API_PORT,
  serviceName: 'my-host',
  setupBeforeProxy(app) {
    app.use(host.router)
  },
})

const server = app.listen(Number(process.env.UI_PORT))
server.on('upgrade', (req, socket, head) => {
  host.handleUpgrade(req, socket, head)
    .then(handled => { if (!handled) socket.destroy() })
    .catch(() => socket.destroy())
})
server.on('close', () => host.destroy())
```

The example assumes the host has no WebSockets of its own. If it does,
dispatch its routes and the child upgrades through one listener. Portal
wraps both paths in its home-device policy. A host that already supplies
an HTTP or HTTPS listener can use the Express app as its request handler.

## Resolve targets through the host catalog

Return metadata such as
`{ id: 'notes', port_mappings: { UI_PORT: 21001, API_PORT: 16001 } }`.
Validate the identifier before lookup. Reject unknown apps, self-hosting and
unavailable targets. Use a bounded lookup against the host API. Do not take
an upstream host or arbitrary port from the browser.

| Child request | Destination and handling |
| --- | --- |
| `/api/…` | The child's API port, falling back to its UI port if the catalog only lists that port |
| Connect procedure | The child's UI port, where the built-in Connect route forwards to its API |
| HTML navigation | The UI port with a base tag and proxy metadata injected into the document |
| Assets and other HTTP requests | The UI port, streamed without HTML injection |
| `/apps/<id>/ports/<portKey>/proxy/…` | A port alias in the catalog for this app |
| WebSocket upgrade | The selected port after the host checks the browser origin |

The child should use [client URL resolution](../api/client.md) and the injected
base path for routes, assets, API calls and WebSockets. Use `patchFetch` for
older clients that issue root-relative requests. A missing asset should return
404 instead of the host's HTML. For custom fallbacks, use `isAssetRequest`.

## Preserve the caller and the payload

The host checks the browser origin and drops browser context that describes
its own page before forwarding a cross-origin relay. The address and host
seen by the browser travel separately from the loopback destination. The
[caller rules](../../SECURITY.md#who-is-asking) apply on every hop.
A connection to a local upstream alone cannot establish a local caller.

A readable stream takes precedence over any empty object Express supplied.
The host forwards chunks as they arrive, preserving compression, multipart
boundaries and signed bytes. A parser that runs first can lose those bytes.
The [HTTP proxy](../api/server.md#proxytoapi) can reframe a retained
Buffer, text or JSON value, and rejects an unsupported consumed body before
contacting the child. Mount byte-sensitive relays before parsing.

For unary calls, allow more idle time than the longest expected wait at the
child. The shared default of 15 seconds gives a 10-second long poll room for
both hops. Connect streams and server-sent events can go silent between
frames. A client disconnect cancels upstream work.

## Caching

The catalog lookup is cached for `cacheTtlMs`. Call `host.invalidate(appId)`
when a child restarts or its ports change. `host.clearCache()` clears all
entries. The [server reference](../api/server.md#createscenarioproxyhost)
explains bounded reuse during temporary discovery failures.

Keep `cacheProxyHtml: false` when HTML varies by caller. For shared HTML,
the default cache uses the metadata TTL unless `proxyHtmlCacheTtlMs` is set.
`proxyHtmlCacheMaxEntries` bounds its size. The proxy skips responses with
`Set-Cookie` and checks the UI port before serving cached pages.

## Check a change

From the repository root, build the shared package and run the focused
HTTP tests. The Portal fixture uses the package in the scenario's dependency
tree. A running scenario picks up new code through its normal lifecycle
setup and restart.

```bash
vrooli package build api-base
pnpm --dir packages/api-base exec vitest run src/__tests__/server/proxy-body.test.ts src/__tests__/server/proxy-streaming.test.ts src/__tests__/server/embedded.test.ts
pnpm --dir scenarios/portal/ui exec vitest run server/applicationProxy.http.test.js
```

Test browser behavior through the host address as well. Check that a child
can navigate, load assets, upload a file, receive events, and close a stream.
After an approved restart, run `vrooli scenario wait <scenario>` once to
verify readiness.
