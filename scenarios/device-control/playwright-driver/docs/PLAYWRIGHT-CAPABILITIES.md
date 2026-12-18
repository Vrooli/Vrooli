# Browser capabilities and test boundaries

Device Control uses the pinned [Playwright Core package](../package.json).
The [verified runtime](local-capture.md) pairs it with a sandboxed browser.
Ordinary managed sessions expose browser automation normally. Test J25
checks this directly on a local page and verifies profile continuity using
synthetic cookies. A successful fixture run says nothing about access to
a third-party site or an account.

## Choose a session

Use a fresh managed context for anonymous work. Existing personal tabs,
credentials and account decisions remain with the operator. The
[provider owner](../src/session/browser-provider.ts) enforces the
restrictions for installed and hosted backends. A hosted endpoint is a
short-lived credential and must never appear in a stored profile or log.
Use only the managed backend for the standalone checks described here.

## Diagnose document routing

- Check the active page and selected frame before looking at selectors.
  [J03](../tests/journeys/J03.test.ts) uses the same selector in two
  documents and verifies each click through a page-owned marker.
- Playwright locators can address open shadow trees. A matching selector
  can still be covered by a different control. Inspect the bounding box
  and the element at the contact point before changing a wait.
  [J04](../tests/journeys/J04.test.ts) exercises a shadow button,
  same-document navigation, popups, redirects and a service worker.
- For a missing recording, check the
  [context initializer](../src/recording/io/context-initializer.ts),
  [init script](../src/recording/injection/strategies/init-script-injection.ts)
  and [event route](../src/recording/io/event-route.ts). An installed
  script and an active recording generation are separate conditions.
- Playwright dispatches matching routes in reverse registration order.
  A route that does not own the request should call `route.fallback()`.
  Calling `route.continue()` sends the request immediately and skips older
  routes. Keep credentials out of route overrides because redirects can
  carry those headers to another host. Use the
  [scoped transport](../src/session/header-scope.ts).

See [local checks](../README.md#run-targeted-checks) for the exact launch
commands and [owner separation](ARCHITECTURE.md) for the execution path.
