# Browser modules and navigation

## Shared contract

The scenario serves a static HTML entry point and ES modules. The same-origin proxy forwards workspace calls and preserves forwarded request context for authentication. The iframe bridge supports embedded operation.

## Scenario details

Edit ui/src/app for browser behavior. The build stages the app subtree, index and bridge in dist. Keep tests in ui/src outside the served subtree. Refresh state from the server when switching projects and ignore late responses from a previous selection. See [the UI guide](../guides/choosing-ui.md).
